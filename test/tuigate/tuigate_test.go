//go:build tuigate

// Package tuigate drives the built `moca` TUI in tmux against a scripted
// openai-completions provider and asserts the ordinary 8-tool activity,
// navigation, help, typing and resume contracts end to end: a real terminal,
// a real binary, no provider key, no rtk on the child's PATH (the launcher
// filters it), no network beyond the loopback provider.
//
// Every leg is checked by a pure function over an observation the drive
// recorded, so a negative control can feed the same function a mutated
// observation and must see its own clause fail. Run through
// test/tuigate/run.sh.
package tuigate

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	mocaBin = flag.String("moca", "", "path to the built moca binary")
	gateDir = flag.String("gatedir", "", "scratch dir kept for artifacts on failure")
)

const (
	// navToken appears twice in the shell call's output: the nav leg searches
	// the pager for it and walks the 1/2 → 2/2 matches. printf joins the two
	// fragments at run time, so the joined token lives only in the output.
	navFrag1 = "GATETOKEN_"
	navFrag2 = "5V8"
	navToken = navFrag1 + navFrag2
	navShell = "printf '%s%s\\n%s%s\\n' " + navFrag1 + " " + navFrag2 + " " + navFrag1 + " " + navFrag2
	editOld  = "line two"
	editNew  = "line 2"
	editRow  = "edit gate-read.txt [+1 −1]"

	// draftText is typed into the composer before the key list is toggled:
	// the overlay must not eat it.
	draftText = "gate-draft-keep"

	// typingShell is the typing leg's shell call: printf joins two fragments
	// at run time, so typingToken exists only in the command's OUTPUT (the
	// pager body) — never in the scrollback row or the pager title that echo
	// the command text. The leg's Ctrl+O assertion is proved by this token,
	// so a disabled binding cannot pass on the row's echo.
	typingFrag1  = "ORDDETAIL_"
	typingFrag2  = "4X7Q"
	typingToken  = typingFrag1 + typingFrag2
	typingShell  = "printf '%s%s\\n' " + typingFrag1 + " " + typingFrag2
	typingAnswer = "TYPINGANSWER_3B1"

	// mainAnswer is the main fixture's scripted final answer: a token unique
	// to this run, so the waits for "the answer printed" cannot match another
	// row or notice the way a bare " done" could.
	mainAnswer = "GATEANSWER_7Q2"

	rows, cols = 40, 120
)

// ---------------------------------------------------------------------------
// the scripted provider
// ---------------------------------------------------------------------------

// turn is one scripted provider answer: reasoning deltas, then either one
// tool call or one text answer.
type turn struct {
	reasoning string
	tool      string
	args      any
	text      string
}

// scripted serves the turns in order. A turn past the end answers a plain
// "(script exhausted)" text so a stray request cannot hang the TUI.
type scripted struct {
	mu    sync.Mutex
	turns []turn
	n     int
	srv   *httptest.Server
}

func newScripted(t *testing.T, turns []turn) *scripted {
	t.Helper()
	p := &scripted{turns: turns}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"data":[{"id":"m","limit":{"context":65536,"output":4096}}]}`)
			return
		}
		p.mu.Lock()
		i := p.n
		p.n++
		var tn turn
		if i < len(p.turns) {
			tn = p.turns[i]
		} else {
			tn = turn{text: "(script exhausted)"}
		}
		p.mu.Unlock()

		w.Header().Set("Content-Type", "text/event-stream")
		if tn.reasoning != "" {
			b, _ := json.Marshal(tn.reasoning)
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%s}}]}\n\n", b)
		}
		if tn.tool != "" {
			args, _ := json.Marshal(tn.args)
			inner, _ := json.Marshal(string(args))
			fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_%d\",\"function\":{\"name\":%q,\"arguments\":%s}}]}}]}\n\n"+
				"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", i, tn.tool, inner)
			return
		}
		b, _ := json.Marshal(tn.text)
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n"+
			"data: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n", b)
	}))
	t.Cleanup(p.srv.Close)
	return p
}

// ---------------------------------------------------------------------------
// the tmux driver
// ---------------------------------------------------------------------------

var ansiRe = regexp.MustCompile(`\x1b\[[0-9;?]*[a-zA-Z]`)

type pane struct {
	t          *testing.T
	name       string
	id         string // pane id: every capture/send targets THIS, never the session name
	captureErr error  // the last capture's exec error: a dead pane must not read as an empty screen
}

// tmuxSocket names the private tmux server every tmux call in the gate talks
// to: never the developer's own server or ~/.tmux.conf (a user's
// `destroy-unattached`, `window-size` or `default-terminal` would change what
// a detached session does, and the gate's whole geometry depends on it).
// run.sh exports the same name so its EXIT trap can kill the server; a direct
// `go test` falls back to the run token.
var tmuxSocket = func() string {
	if s := os.Getenv("TUIGATE_TMUX_SOCKET"); s != "" {
		return s
	}
	return "tuigate-" + sessionToken()
}()

// tmuxArgv pins the private socket and an empty config (-f /dev/null is the
// config of the server this run starts; an already-running server ignores it).
func tmuxArgv(args ...string) []string {
	return append([]string{"-L", tmuxSocket, "-f", "/dev/null"}, args...)
}

// tmuxRun is the one tmux executor: every command in this file goes through
// it, so no call can leak onto the developer's server.
func tmuxRun(args ...string) (string, error) {
	out, err := exec.Command("tmux", tmuxArgv(args...)...).CombinedOutput()
	return string(out), err
}

func tmux(t *testing.T, args ...string) (string, error) {
	t.Helper()
	return tmuxRun(args...)
}

func requireTmux(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Fatal("tuigate requires tmux — install it (the gate never skips silently)")
	}
}

// sessionPrefix makes every tmux session this run owns unique: two gates can
// run at once, and a user session named "main" is never killed. run.sh passes
// TUIGATE_SESSION_TOKEN so its EXIT trap can reap exactly this run's sessions
// after an abort; a direct `go test` falls back to pid+time.
var sessionPrefix = "tuigate-" + sessionToken() + "-"

func sessionToken() string {
	if s := os.Getenv("TUIGATE_SESSION_TOKEN"); s != "" {
		return s
	}
	return fmt.Sprintf("%d-%x", os.Getpid(), time.Now().UnixNano()&0xffffff)
}

// start launches a script in a detached tmux session on the gate's private
// server and resolves the pane id once: a session-name target can resolve
// through the window table and land on another pane under a custom tmux
// configuration. The name is run-unique (see sessionPrefix), so the pre-kill
// only reaps a crashed earlier process that held the same token, never another
// run's or the user's session.
func start(t *testing.T, name, work, script string) *pane {
	t.Helper()
	tmux(t, "kill-session", "-t", name)
	out, err := tmuxRun("new-session", "-d", "-s", name,
		"-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows),
		"-c", work, "bash", script)
	if err != nil {
		t.Fatalf("tmux new-session: %v %s", err, out)
	}
	t.Cleanup(func() { tmux(t, "kill-session", "-t", name) })
	panes, err := tmuxRun("list-panes", "-t", name, "-F", "#{pane_id}")
	id := strings.TrimSpace(strings.Split(panes, "\n")[0])
	if err != nil || id == "" {
		t.Fatalf("tmux list-panes %s: %v %s", name, err, panes)
	}
	return &pane{t: t, name: name, id: id}
}

func (p *pane) capture() string {
	out, err := tmuxRun("capture-pane", "-p", "-t", p.id)
	p.captureErr = err
	return ansiRe.ReplaceAllString(out, "")
}

// history captures the scrollback too (the /help text is longer than a screen).
func (p *pane) history(lines int) string {
	out, err := tmuxRun("capture-pane", "-p", "-S", "-"+strconv.Itoa(lines), "-t", p.id)
	p.captureErr = err
	return ansiRe.ReplaceAllString(out, "")
}

// waitFor polls until want appears. The bool says whether it did: a timeout
// returns the last screen but never pretends it is the wanted one, so every
// caller must decide (the probes' mustWait makes a timeout fatal).
func (p *pane) waitFor(want string, timeout time.Duration) (string, bool) {
	p.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if out := p.capture(); strings.Contains(out, want) {
			return out, true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return p.capture(), false
}

// mustWait is the checked wait every probe uses: a screen that never showed
// the anchor is a failure with its own artifact, never a value the caller
// carries on with.
func (p *pane) mustWait(want string, timeout time.Duration) string {
	p.t.Helper()
	out, ok := p.waitFor(want, timeout)
	if !ok {
		dump(p.t, "probe", out)
		dir := *gateDir
		if dir == "" {
			dir = p.t.TempDir()
		}
		captureWidths(p.t, p, dir, "probe")
		if p.captureErr != nil {
			p.t.Fatalf("tmux lost the pane (%v) while waiting for %q; last screen:\n%s", p.captureErr, want, out)
		}
		p.t.Fatalf("tmux pane never showed %q within %s; last screen:\n%s", want, timeout, out)
	}
	return out
}

// waitGone polls until want leaves the screen: a resize is acknowledged when
// the content that only fits the old geometry is gone, which a plain sleep
// cannot prove.
func (p *pane) waitGone(want string, timeout time.Duration) (string, bool) {
	p.t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if out := p.capture(); !strings.Contains(out, want) {
			return out, true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return p.capture(), false
}

// sendKeys is the one sender: a failed send (a dead pane) must fail the probe
// loudly instead of silently dropping the key and timing out later.
func (p *pane) sendKeys(args ...string) {
	p.t.Helper()
	argv := append([]string{"send-keys", "-t", p.id}, args...)
	if out, err := tmuxRun(argv...); err != nil {
		p.t.Fatalf("tmux %v: %v %s", argv, err, out)
	}
}

// send types text literally and presses enter.
func (p *pane) send(line string) {
	p.t.Helper()
	p.sendKeys("-l", line)
	p.sendKeys("Enter")
}

// typeText types text without enter.
func (p *pane) typeText(s string) {
	p.t.Helper()
	p.sendKeys("-l", s)
}

// key sends one tmux key name (C-o, C-c, Escape, ...).
func (p *pane) key(name string) {
	p.t.Helper()
	p.sendKeys(name)
}

// raw sends bytes literally (the ctrl+/ wire spellings).
func (p *pane) raw(s string) {
	p.t.Helper()
	p.sendKeys("-l", s)
}

func (p *pane) resize(w, h int) {
	p.t.Helper()
	// Target the pane id: resize-window resolves a pane to its window, while a
	// session-name target can land on another window under a custom config.
	out, err := tmuxRun("resize-window", "-t", p.id, "-x", strconv.Itoa(w), "-y", strconv.Itoa(h))
	if err != nil {
		p.t.Fatalf("tmux resize-window: %v %s", err, out)
	}
}

func (p *pane) kill() { tmux(p.t, "kill-session", "-t", p.name) }

// ---------------------------------------------------------------------------
// fixture: isolated home/config/data/state/cache, config, script, TUI
// ---------------------------------------------------------------------------

const (
	keyVar   = "TUIGATE_KEY"
	keyDummy = "tuigate-not-a-real-key-4f21"
)

type fixture struct {
	t                     *testing.T
	name                  string
	base, work, cfg, data string
	state, cache          string
	prov                  *scripted
	pane                  *pane
	resume                *pane  // the resumed process's pane, kept for the restart leg's failure captures
	session               string // the id8 the run created, filled by the restart leg
}

// sessionName is this fixture's tmux session: the run-unique prefix plus the
// fixture's own name, so every tmux target in this run stays its own.
func (f *fixture) sessionName() string { return sessionPrefix + f.name }

func newFixture(t *testing.T, name string, turns []turn) *fixture {
	t.Helper()
	base := *gateDir
	if base == "" {
		base = t.TempDir()
	}
	f := &fixture{t: t, name: name, base: filepath.Join(base, name),
		work: filepath.Join(base, name, "work"), cfg: filepath.Join(base, name, "config"),
		data: filepath.Join(base, name, "data"), state: filepath.Join(base, name, "state"),
		cache: filepath.Join(base, name, "cache")}
	// A reused GATE_DIR (an explicit dir from a failed run) must not leak
	// an earlier run's files into this fixture.
	if err := os.RemoveAll(f.base); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{f.work, f.data, f.state, f.cache, filepath.Join(f.cfg, "moca")} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	readme := "line one\nline two\nline three\n"
	if err := os.WriteFile(filepath.Join(f.work, "gate-read.txt"), []byte(readme), 0o600); err != nil {
		t.Fatal(err)
	}
	f.prov = newScripted(t, turns)
	cfg := map[string]any{
		"model": "fake/m",
		"providers": map[string]any{"fake": map[string]any{
			"baseUrl": f.prov.srv.URL, "protocol": "openai-completions",
			"auth": "api_key", "apiKey": "env:" + keyVar,
			"models": map[string]any{"m": map[string]any{"contextWindow": 65536}},
		}},
	}
	raw, _ := json.MarshalIndent(cfg, "", "  ")
	if err := os.WriteFile(filepath.Join(f.cfg, "moca", "config.jsonc"), append(raw, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
	f.pane = start(t, f.sessionName(), f.work, f.script(name, ""))
	if *gateDir != "" {
		// Artifacts survive a failure; a green run leaves no tree behind.
		// The root itself is not removed: run.sh writes its own log there.
		t.Cleanup(func() {
			if !t.Failed() {
				os.RemoveAll(f.base)
			}
		})
	}
	return f
}

// env unset: the child must not inherit an ambient provider key, and .env is
// isolated with the rest of the home: the scripted provider is the only one.
const scrub = `unset OPENAI_API_KEY OPENROUTER_API_KEY ANTHROPIC_API_KEY ANTHROPIC_AUTH_TOKEN GEMINI_API_KEY GOOGLE_API_KEY MISTRAL_API_KEY DEEPSEEK_API_KEY XAI_API_KEY GROQ_API_KEY OPENCODE_API_KEY 2>/dev/null
unset MOCA_CONFIG MOCA_MODEL MOCA_MODE MOCA_LOG 2>/dev/null`

// lookPathIn resolves name against a PATH value — exec.LookPath's rule, but
// against the child's environment instead of this process's.
func lookPathIn(pathEnv, name string) (string, bool) {
	for _, dir := range filepath.SplitList(pathEnv) {
		if dir == "" {
			continue
		}
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() && fi.Mode()&0o111 != 0 {
			return p, true
		}
	}
	return "", false
}

// rtkFreePath is the child's PATH with every directory that resolves an rtk
// executable removed. internal/agent sets the prompt's RTK flag from
// exec.LookPath("rtk"), so on a host where rtk is installed an unfiltered
// PATH would silently exercise the rtk path the gate promises to exclude.
// The rest of PATH is kept intact: the shell tool, ls, read and git still
// resolve exactly as they would without rtk.
func rtkFreePath() string {
	var kept []string
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if dir == "" {
			continue
		}
		if _, found := lookPathIn(dir, "rtk"); found {
			continue
		}
		kept = append(kept, dir)
	}
	return strings.Join(kept, string(os.PathListSeparator))
}

func (f *fixture) script(name, resume string) string {
	path := filepath.Join(f.base, name+".sh")
	args := "--approve --mode yolo"
	if resume != "" {
		args += " --resume " + resume
	}
	body := fmt.Sprintf(`#!/usr/bin/env bash
%s
export PATH=%q
export HOME=%q XDG_CONFIG_HOME=%q XDG_DATA_HOME=%q XDG_STATE_HOME=%q XDG_CACHE_HOME=%q
export %s=%s MOCA_LOG=debug
cd %q
%q %s
echo "__MOCA_EXIT__=$?"
sleep 600
`, scrub, rtkFreePath(), f.base, f.cfg, f.data, f.state, f.cache, keyVar, keyDummy, f.work, *mocaBin, args)
	if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
		f.t.Fatal(err)
	}
	return path
}

// ready waits for the composer and sends the one prompt that drives the
// scripted conversation.
func (f *fixture) ready() {
	f.t.Helper()
	if out, ok := f.pane.waitFor("How can I help you today?", 30*time.Second); !ok {
		saveArtifacts(f.t, f.base, f.pane, out)
		f.t.Fatalf("%s: the TUI did not start:\n%s", f.name, out)
	}
	f.pane.send("run the gate")
}

// waitDone waits for the scripted conversation to reach want.
func (f *fixture) waitDone(want string) string {
	f.t.Helper()
	out, ok := f.pane.waitFor(want, 60*time.Second)
	if !ok {
		saveArtifacts(f.t, f.base, f.pane, out)
		f.t.Fatalf("%s: the run never reached %q:\n%s", f.name, want, out)
	}
	return out
}

// composer waits for the clean composer after a pager close: the placeholder
// (not the status bar, which a draft also shows) is the anchor, so a key that
// fell through into the composer instead of closing the pager is caught here.
func (f *fixture) composer() {
	f.t.Helper()
	out, ok := f.pane.waitFor("Ask moca anything…", 15*time.Second)
	if !ok {
		saveArtifacts(f.t, f.base, f.pane, out)
		f.t.Fatalf("%s: the composer did not return empty (placeholder missing):\n%s", f.name, out)
	}
}

func (f *fixture) closePager() {
	f.t.Helper()
	f.pane.key("q")
	f.composer()
}

// ---------------------------------------------------------------------------
// observation types and the checks each leg runs
// ---------------------------------------------------------------------------

type navObs struct {
	titles []string // #1 shell, #2 thinking, #3 read, #4 edit, #4 after a boundary `]`, #3 after `[`
	// bodyEdit is the whole pane at the edit item (#4); bodyEditAfter is the
	// same after the boundary `]`: a no-op must leave the screen
	// byte-identical, not just the title.
	bodyEdit      string
	bodyEditAfter string
	roundTripPre  string // the whole pager screen (header + body) before the overlay
	roundTripPost string // the same screen after the overlay closes
	draftSeen     string // the key list opened over the draft
	draftAfter    string // the composer after closing it: the draft must still be there
}

func checkNav(o navObs) []string {
	var v []string
	add := func(id, format string, args ...any) { v = append(v, id+": "+fmt.Sprintf(format, args...)) }
	if len(o.titles) < 6 {
		return []string{"nav/open: the bracket walk did not record six titles"}
	}
	if !strings.Contains(o.titles[0], "#1 · shell") {
		add("nav/open", "`/show 1` does not open the shell item: %q", o.titles[0])
	}
	if !strings.Contains(o.titles[1], "#2 · thinking") {
		add("nav/next", "`]` does not walk to the thinking item: %q", o.titles[1])
	}
	if !strings.Contains(o.titles[2], "#3 · read gate-read.txt") {
		add("nav/next", "`]` does not walk on to the read item: %q", o.titles[2])
	}
	if !strings.Contains(o.titles[3], "#4 · "+editRow) {
		add("nav/next", "`]` does not walk on to the edit diff: %q", o.titles[3])
	}
	if o.titles[4] != o.titles[3] {
		add("nav/boundary", "`]` on the last item moved: %q -> %q", o.titles[3], o.titles[4])
	}
	if o.bodyEditAfter != o.bodyEdit {
		add("nav/boundary", "`]` on the last item changed the screen without changing the item: %q -> %q", o.bodyEdit, o.bodyEditAfter)
	}
	if !strings.Contains(o.titles[5], "#3 · read gate-read.txt") {
		add("nav/prev", "`[` does not walk back to the read item: %q", o.titles[5])
	}
	if !strings.Contains(o.bodyEdit, "--- gate-read.txt") || !strings.Contains(o.bodyEdit, "+++ gate-read.txt") ||
		!strings.Contains(o.bodyEdit, "-"+editOld) || !strings.Contains(o.bodyEdit, "+"+editNew) {
		add("nav/diff", "the edit item's pager does not carry the file diff: %q", firstLines(o.bodyEdit, 3))
	}
	if o.roundTripPre == "" || o.roundTripPre != o.roundTripPost {
		add("nav/roundtrip", "closing the key list did not return to the same pager state: %q -> %q",
			o.roundTripPre, o.roundTripPost)
	}
	// The full screen is compared, so the applied query, its match counter
	// and the body's scroll position are all part of the round-trip: a
	// close that resets the search or the offset fails here, not just a
	// changed item title.
	for _, h := range []string{o.roundTripPre, o.roundTripPost} {
		if !strings.Contains(h, "#1 · shell") {
			add("nav/roundtrip", "the round-trip header lost the item title: %q", h)
		}
		if !strings.Contains(h, "/"+navToken+" 2/2") {
			add("nav/roundtrip", "the round-trip header lost the applied search and its 2/2 match: %q", h)
		}
		if !strings.Contains(h, "q close") {
			add("nav/roundtrip", "the round-trip header lost its close affordance: %q", h)
		}
	}
	if !strings.Contains(o.draftSeen, "Key bindings  q close") {
		add("nav/draft", "ctrl+/ over the draft did not open the key list: %q", firstLines(o.draftSeen, 2))
	}
	if !strings.Contains(o.draftAfter, draftText) {
		add("nav/draft", "the draft did not survive the key-list toggle: %q", firstLines(o.draftAfter, 2))
	}
	return v
}

type helpObs struct {
	helpText string // the /help scrollback (commands + skills + catalog)
	overlay  string // the key list alone, at 200 rows
}

var keyGroups = []string{"composer", "run & quit", "command & file completion", "pickers",
	"approvals", "login & setup", "numbered pager", "help overlay"}

const keyHeading = "Key bindings · ctrl+/ opens this list on its own"

// helpRegion returns the key-bindings catalog slice of /help's overlay
// capture (from keyHeading to the end of the alt-screen view).
func helpRegion(help string) string {
	idx := strings.Index(help, keyHeading)
	if idx < 0 {
		return ""
	}
	return help[idx:]
}

// squash removes every space: /help pre-wraps at the terminal width and the
// overlay's viewport soft-wraps, so the two surfaces may break lines anywhere
// (even inside a word); the characters and their order are what must agree.
func squash(s string) string {
	return strings.Join(strings.Fields(s), "")
}

func checkHelp(o helpObs) []string {
	var v []string
	add := func(id, format string, args ...any) { v = append(v, id+": "+fmt.Sprintf(format, args...)) }
	if !strings.Contains(o.helpText, "commands:") {
		add("help/commands", "/help printed no commands block")
	} else if i, j := strings.Index(o.helpText, "commands:"), strings.Index(o.helpText, keyHeading); j < 0 {
		add("help/commands", "/help printed no key-bindings heading")
	} else if i > j {
		add("help/commands", "the key bindings precede the commands in /help")
	}
	region := helpRegion(o.helpText)
	if region == "" {
		add("help/equal", "/help has no catalog region")
	}
	for _, g := range keyGroups {
		if !strings.Contains(region, "\n"+g+"\n") && !strings.HasPrefix(region, g+"\n") {
			add("help/groups", "/help's catalog is missing the %q group", g)
		}
		if !strings.Contains(o.overlay, "\n"+g+"\n") && !strings.HasPrefix(o.overlay, g+"\n") {
			add("help/groups", "the overlay is missing the %q group", g)
		}
	}
	if region != "" && o.overlay != "" {
		idx := strings.Index(o.overlay, keyHeading)
		if idx < 0 {
			add("help/equal", "the overlay does not show the shared heading")
		} else if squash(region) != squash(o.overlay[idx:]) {
			add("help/equal", "the two help surfaces disagree on their content")
		}
	}
	return v
}

type typingObs struct {
	pane string
	body string
	// decoder probes
	chordSlash  string // ESC[47;5u
	chordUnder  string // ESC[95;5u
	chordLegacy string // 0x1f
	bare        string // the composer after typing / ? _
	bareOverlay bool   // an overlay opened from the bare characters
}

func checkTyping(o typingObs) []string {
	var v []string
	add := func(id, format string, args ...any) { v = append(v, id+": "+fmt.Sprintf(format, args...)) }
	if want := "▸ #1 read gate-read.txt 1-3/3"; !strings.Contains(o.pane, want) {
		add("typing/rows", "the read row is not the ordinary one (want %q): %q", want, firstLines(o.pane, 8))
	}
	if want := "▸ #2 shell " + typingShell + " [exit 0]"; !strings.Contains(o.pane, want) {
		add("typing/rows", "the shell row is not the ordinary one (want %q): %q", want, firstLines(o.pane, 8))
	}
	if strings.Contains(o.pane, "retired_tool") {
		add("typing/rows", "a retired tool surface appears on the ordinary screen")
	}
	// The pager title echoes the item line, so a title-only match proves
	// nothing about the body: require the pager's own header and the output
	// token the command builds at run time.
	if !strings.Contains(o.body, "#2 · shell") || !strings.Contains(o.body, "q close") ||
		!strings.Contains(o.body, typingToken) {
		add("typing/pager", "ctrl+o does not open the ordinary shell detail with its output (want `#2 · shell`, `q close` and %q): %q",
			typingToken, firstLines(o.body, 3))
	}
	for name, s := range map[string]string{"ctrl+/ (ESC[47;5u)": o.chordSlash, "ctrl+_ (ESC[95;5u)": o.chordUnder, "ctrl+_ (0x1f)": o.chordLegacy} {
		if !strings.Contains(s, "Key bindings") {
			add("typing/chord", "%s does not open the key list: %q", name, firstLines(s, 2))
		}
	}
	if !strings.Contains(o.bare, "/?_") {
		add("typing/bare", "bare /, ? and _ did not reach the composer: %q", firstLines(o.bare, 3))
	}
	if o.bareOverlay {
		add("typing/bare", "a bare /, ? or _ opened the key list")
	}
	return v
}

type restartObs struct {
	rows    string // the replayed scrollback rows
	session string // the session transcript alone
	files   string // every session/data/log/config byte, concatenated
}

func checkRestart(o restartObs) []string {
	var v []string
	add := func(id, format string, args ...any) { v = append(v, id+": "+fmt.Sprintf(format, args...)) }
	for _, want := range []string{"▸ #4 edit gate-read.txt", mainAnswer} {
		if !strings.Contains(o.rows, want) {
			add("restart/row", "the replayed screen lacks %q: %q", want, firstLines(o.rows, 6))
		}
	}
	if !strings.Contains(o.session, "1|line one") {
		add("restart/session", "the session transcript lost the read tool result")
	}
	// The scan must be load-bearing: the logs carry the run's own lines, or
	// "no key" proves nothing.
	if !strings.Contains(o.files, "msg=start") {
		add("restart/files", "the logs were not scanned")
	}
	if strings.Contains(o.files, keyDummy) {
		add("restart/files", "the provider key leaked into the session/data/log files")
	}
	return v
}

// navDump is the nav leg's whole observation, in the order the clauses read it.
func navDump(o navObs) string {
	var b strings.Builder
	for i, title := range o.titles {
		fmt.Fprintf(&b, "title[%d] = %q\n", i, title)
	}
	b.WriteString("== pager #4 ==\n" + o.bodyEdit)
	fmt.Fprintf(&b, "\nroundtrip pre  = %q\nroundtrip post = %q\n", o.roundTripPre, o.roundTripPost)
	b.WriteString("== draft overlay ==\n" + o.draftSeen + "\n== draft after ==\n" + o.draftAfter)
	return b.String()
}

func firstLines(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[:n]
	}
	return strings.Join(lines, "⏎")
}

// dump writes a leg's whole observation beside the run log: a failure keeps
// the captures it judged, not just the lines that failed.
func dump(t *testing.T, name, text string) {
	t.Helper()
	dir := *gateDir
	if dir == "" {
		dir = t.TempDir()
	}
	path := filepath.Join(dir, name+"-failure.txt")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Logf("failure capture %s: %v", path, err)
		return
	}
	t.Logf("failure capture: %s", path)
}

// captureWidths keeps the failing pane at the run width and at two narrower
// readings (60 and 40 columns): a layout defect at 120 columns is often only
// visible narrow. Only called on a failure: it resizes the pane, reads it
// three times and restores the run size.
func captureWidths(t *testing.T, p *pane, dir, name string) {
	t.Helper()
	if p == nil {
		return
	}
	for _, w := range []int{cols, 60, 40} {
		if out, err := tmuxRun("resize-window", "-t", p.id,
			"-x", strconv.Itoa(w), "-y", strconv.Itoa(rows)); err != nil {
			t.Logf("narrow capture %s: resize to %d columns failed: %v %s", name, w, err, out)
			return
		}
		time.Sleep(200 * time.Millisecond) // let the TUI repaint at this width
		text := p.capture()
		path := filepath.Join(dir, fmt.Sprintf("%s-pane-%d.txt", name, w))
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Logf("narrow capture %s: %v", path, err)
			continue
		}
		t.Logf("failure capture: %s", path)
	}
	_, _ = tmuxRun("resize-window", "-t", p.id,
		"-x", strconv.Itoa(cols), "-y", strconv.Itoa(rows))
}

func requireClean(t *testing.T, leg string, violations []string, artifact string, p *pane) {
	t.Helper()
	// The leg's captured screens are part of the key-leak scan: a key
	// printed to the pane rides none of the files scanFiles walks.
	if strings.Contains(artifact, keyDummy) {
		violations = append(violations, "screen: the provider key reached a captured screen")
	}
	if len(violations) > 0 {
		dump(t, leg, artifact)
		dir := *gateDir
		if dir == "" {
			dir = t.TempDir()
		}
		captureWidths(t, p, dir, leg)
		t.Fatalf("%s leg:\n  %s", leg, strings.Join(violations, "\n  "))
	}
	t.Logf("%s leg: PASS", leg)
}

// requireClause fails unless the mutated observation trips exactly the named
// clause: a control that fails for an unrelated reason proves nothing.
func requireClause(t *testing.T, name, clause string, violations []string) {
	t.Helper()
	for _, v := range violations {
		if strings.HasPrefix(v, clause+":") {
			t.Logf("negative control %q fails its own clause: %s", name, v)
			return
		}
	}
	t.Fatalf("negative control %q did not trip %q; violations: %v", name, clause, violations)
}

// ---------------------------------------------------------------------------
// the drive
// ---------------------------------------------------------------------------

func runNavProbe(t *testing.T, f *fixture) navObs {
	t.Helper()
	o := navObs{}
	f.pane.send("/show 1")
	o.titles = append(o.titles, titleLine(f.pane.mustWait("#1 · shell", 10*time.Second)))
	f.pane.key("]")
	o.titles = append(o.titles, titleLine(f.pane.mustWait("#2 · thinking", 10*time.Second)))
	f.pane.key("]")
	o.titles = append(o.titles, titleLine(f.pane.mustWait("#3 · read gate-read.txt", 10*time.Second)))
	f.pane.key("]")
	o.bodyEdit = f.pane.mustWait("#4 · "+editRow, 10*time.Second)
	o.titles = append(o.titles, titleLine(o.bodyEdit))
	f.pane.key("]")
	// A no-op must stay put over a stable window: one capture after a fixed
	// sleep could miss a move that only lands later.
	time.Sleep(100 * time.Millisecond)
	title := titleLine(f.pane.capture())
	boundaryDeadline := time.Now().Add(900 * time.Millisecond)
	for time.Now().Before(boundaryDeadline) {
		if now := titleLine(f.pane.capture()); now != title {
			title = now
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	o.titles = append(o.titles, title)
	// The boundary's no-op is proven on the whole screen, not just the
	// title: a `]` that re-opened the pager (same item, reset scroll or
	// search state) would keep the title byte-identical.
	o.bodyEditAfter = f.pane.capture()
	f.pane.key("[")
	o.titles = append(o.titles, titleLine(f.pane.mustWait("#3 · read gate-read.txt", 10*time.Second)))

	// Back to #1 with a live search, then the key list over it: closing must
	// land on the same query and the same match.
	f.pane.key("q")
	f.composer()
	f.pane.send("/show 1")
	f.pane.mustWait("#1 · shell", 10*time.Second)
	f.pane.typeText("/" + navToken)
	f.pane.key("Enter")
	f.pane.mustWait("/"+navToken+" 1/2", 5*time.Second)
	f.pane.key("n")
	f.pane.mustWait("/"+navToken+" 2/2", 5*time.Second)
	o.roundTripPre = f.pane.capture()
	f.pane.raw("\x1b[47;5u")
	f.pane.mustWait("Key bindings  q close", 10*time.Second)
	f.pane.typeText("/numbered pager")
	f.pane.key("Enter")
	f.pane.mustWait("/numbered pager 1/", 5*time.Second)
	f.pane.raw("\x1b[47;5u")
	// The close lands back on the pager, not the composer: same item, same
	// query, same match. The full screen is captured so the comparison
	// keeps the search state and the body's scroll position.
	f.pane.mustWait("#1 · shell", 10*time.Second)
	f.pane.mustWait("/"+navToken+" 2/2", 5*time.Second)
	// The whole screen is compared, not just the header: closing must
	// restore the origin exactly — the same query, the same selected
	// match, and the same viewport offset over the same body rows.
	o.roundTripPost = f.pane.capture()
	f.closePager()

	// From the composer: a draft survives the toggle.
	f.pane.typeText(draftText)
	f.pane.mustWait(draftText, 5*time.Second)

	f.pane.raw("\x1b[47;5u")
	o.draftSeen = f.pane.mustWait("Key bindings  q close", 10*time.Second)
	f.pane.raw("\x1b[47;5u")
	o.draftAfter = f.pane.mustWait(draftText, 10*time.Second)

	// Clear the draft without arming the quit.
	f.pane.key("C-c")
	f.pane.mustWait("Ask moca anything…", 5*time.Second)
	return o
}

// composerWait waits for the composer view after an alt-screen close. The
// first capture after leaving the alt screen can race the renderer, so it
// polls for a marker of the normal screen — and fails, never returns blind,
// when neither anchor appears.
func composerWait(t *testing.T, p *pane) {
	t.Helper()
	if _, ok := p.waitFor("Ask moca anything…", 10*time.Second); ok {
		return
	}
	out, ok := p.waitFor("Yolo ·", 5*time.Second)
	if !ok {
		dump(t, "probe", out)
		t.Fatalf("the composer did not return after the alt-screen close:\n%s", out)
	}
}

func runHelpProbe(t *testing.T, f *fixture) helpObs {
	t.Helper()
	o := helpObs{}
	f.pane.mustWait("Ask moca anything…", 10*time.Second)
	f.pane.send("/help")
	f.pane.mustWait("Help  q close", 10*time.Second)
	f.pane.resize(cols, 300)
	f.pane.mustWait("help overlay", 10*time.Second)
	o.helpText = f.pane.capture()
	f.pane.resize(cols, rows)
	if out, ok := f.pane.waitGone("help overlay", 5*time.Second); !ok {
		saveArtifacts(t, f.base, f.pane, out)
		t.Fatalf("the /help overlay did not repaint after the resize back to %dx%d:\n%s",
			cols, rows, tail(out, 10))
	}
	f.pane.raw("q")
	composerWait(t, f.pane)
	if hist := f.pane.history(200); strings.Contains(hist, "❯ /help") || strings.Contains(hist, "commands:") {
		saveArtifacts(t, f.base, f.pane, hist)
		t.Fatalf("/help must leave nothing in scrollback once closed:\n%s", tail(hist, 20))
	}
	// The Ctrl+/ overlay, at a tall window so the whole catalog is one screen:
	// the comparison is content equality, and scrolling a viewport would leave
	// duplicate and partial rows behind.
	f.pane.raw("\x1b[47;5u")
	f.pane.mustWait("Key bindings  q close", 10*time.Second)
	f.pane.resize(cols, 200)
	f.pane.mustWait("help overlay", 10*time.Second)
	o.overlay = f.pane.capture()
	f.pane.resize(cols, rows)
	// The catalog is taller than the restored window, so its last group
	// leaving the screen acknowledges the repaint; a fixed sleep could fire
	// the closing chord into a half-repainted frame.
	if out, ok := f.pane.waitGone("help overlay", 5*time.Second); !ok {
		saveArtifacts(t, f.base, f.pane, out)
		t.Fatalf("the overlay did not repaint after the resize back to %dx%d (`help overlay` is still on screen):\n%s",
			cols, rows, tail(out, 10))
	}
	f.pane.raw("\x1b[47;5u")
	composerWait(t, f.pane)
	return o
}

func runRestartProbe(t *testing.T, f *fixture) restartObs {
	t.Helper()
	o := restartObs{}
	f.pane.send("/exit")
	if out, ok := f.pane.waitFor("__MOCA_EXIT__=0", 20*time.Second); !ok {
		saveArtifacts(t, f.base, f.pane, out)
		t.Fatalf("the TUI did not quit cleanly:\n%s", tail(out, 10))
	}
	f.pane.kill()
	f.session = onlySession(t, f.data)

	script := f.script(f.name+"-resume", f.session)
	p := start(t, f.sessionName()+"-resume", f.work, script)
	f.resume = p // kept alive for the restart leg's failure captures
	if out, ok := p.waitFor("resumed "+f.session, 30*time.Second); !ok {
		saveArtifacts(t, f.base, p, out)
		t.Fatalf("the session did not resume:\n%s", out)
	}
	// The resume replays the transcript as a queue of prints: wait for the
	// replay's LAST row, its final answer and the composer anchor, so the
	// print queue is drained before the screen is judged.
	if out, ok := p.waitFor("▸ #4 edit gate-read.txt", 30*time.Second); !ok {
		saveArtifacts(t, f.base, p, out)
		t.Fatalf("the replayed transcript never reached its last row (`▸ #4 edit gate-read.txt`):\n%s", tail(out, 12))
	}
	if out, ok := p.waitFor(mainAnswer, 30*time.Second); !ok {
		saveArtifacts(t, f.base, p, out)
		t.Fatalf("the replayed transcript never printed its final answer:\n%s", tail(out, 12))
	}
	if out, ok := p.waitFor("Ask moca anything…", 10*time.Second); !ok {
		saveArtifacts(t, f.base, p, out)
		t.Fatalf("the resumed composer never appeared:\n%s", tail(out, 12))
	}
	if out, ok := p.waitFor("Yolo · fake/m", 10*time.Second); !ok {
		saveArtifacts(t, f.base, p, out)
		t.Fatalf("the resumed status bar never appeared:\n%s", tail(out, 12))
	}
	o.rows = p.capture()
	o.files = scanFiles(t, f.data, f.state, f.cfg)
	for _, name := range mustGlob(t, filepath.Join(f.data, "moca", "sessions", "*-"+f.session+".jsonl")) {
		if b, err := os.ReadFile(name); err == nil {
			o.session += string(b)
		}
	}
	return o
}

func runTypingProbe(t *testing.T, f *fixture) typingObs {
	t.Helper()
	o := typingObs{}
	o.pane = f.pane.capture()
	f.pane.key("C-o")
	// The pager's own header, then the runtime token its body carries: the
	// title echo alone is not the detail. A binding that never opened the
	// pager leaves the composer screen here and checkTyping's typing/pager
	// clause reports it.
	body, pagerOpen := f.pane.waitFor("#2 · shell", 10*time.Second)
	if pagerOpen {
		body, _ = f.pane.waitFor(typingToken, 5*time.Second)
		f.closePager()
	}
	o.body = body

	for i, spelling := range []string{"\x1b[47;5u", "\x1b[95;5u", "\x1f"} {
		f.pane.raw(spelling)
		out := f.pane.mustWait("Key bindings  q close", 10*time.Second)
		switch i {
		case 0:
			o.chordSlash = out
		case 1:
			o.chordUnder = out
		default:
			o.chordLegacy = out
		}
		f.pane.raw(spelling)
		composerWait(t, f.pane)
	}
	f.pane.typeText("/?_")
	o.bare = f.pane.mustWait("/?_", 5*time.Second)
	o.bareOverlay = strings.Contains(o.bare, "Key bindings  q close")
	f.pane.key("C-c")
	return o
}

// ---------------------------------------------------------------------------
// helpers over observations
// ---------------------------------------------------------------------------

// titleLine is the pager's header row: the first non-empty line of the alt
// screen, cut before the dim state suffix.
func titleLine(s string) string {
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) == "" {
			continue
		}
		if i := strings.Index(l, "  q close"); i > 0 {
			return strings.TrimSpace(l[:i])
		}
		return strings.TrimSpace(l)
	}
	return ""
}

func mustGlob(t *testing.T, pattern string) []string {
	t.Helper()
	files, err := filepath.Glob(pattern)
	if err != nil || len(files) == 0 {
		t.Fatalf("no file matches %s (%v)", pattern, err)
	}
	return files
}

// onlySession is the single session file the first run wrote: the fixture data
// dir is fresh, so anything else means the wrong run (or a reused GATE_DIR),
// and a name-ordered pick would silently resume another session.
func onlySession(t *testing.T, data string) string {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(data, "moca", "sessions", "*.jsonl"))
	if len(files) != 1 {
		t.Fatalf("want exactly one session file under %s before the resume, found %v", data, files)
	}
	base := strings.TrimSuffix(filepath.Base(files[0]), ".jsonl")
	if len(base) < 8 {
		t.Fatalf("session file name %q is too short", base)
	}
	return base[len(base)-8:]
}

// scanFiles concatenates every session, log and config byte moca wrote.
func scanFiles(t *testing.T, dirs ...string) string {
	t.Helper()
	var b strings.Builder
	for _, dir := range dirs {
		filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() || info.Size() > 8<<20 {
				return nil
			}
			// The overflow area is the shell tool's own full-output spill
			// (§10), not a trace.
			if strings.Contains(path, string(filepath.Separator)+"overflow"+string(filepath.Separator)) {
				return nil
			}
			// The auth store legitimately holds a credential the user
			// typed: a key scan must not flag moca's own store.
			if strings.HasSuffix(path, filepath.Join("moca", "auth.json")) {
				return nil
			}
			if data, err := os.ReadFile(path); err == nil {
				b.Write(data)
				b.WriteString("\n")
			}
			return nil
		})
	}
	return b.String()
}

func tail(s string, n int) string {
	lines := strings.Split(s, "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}

// saveArtifacts keeps a failed drive's screen: the run width first, then the
// two narrow widths, so a rendering failure is inspectable at all three. The
// pane is the artifact; the script's own stdout/stderr are the same screen.
func saveArtifacts(t *testing.T, base string, p *pane, pane string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(base, "pane.txt"), []byte(pane), 0o600); err != nil {
		t.Logf("failure capture pane.txt: %v", err)
	}
	captureWidths(t, p, base, "pane")
	t.Logf("artifacts kept under %s", base)
}

// ---------------------------------------------------------------------------
// the scripted programs
// ---------------------------------------------------------------------------

// fixtureSelfCheck pins the properties the legs' claims rest on that cannot
// be seen from the run itself. The launcher's PATH cannot resolve rtk on a
// host where rtk is installed.
func fixtureSelfCheck(t *testing.T) {
	t.Helper()
	// internal/agent sets the prompt's RTK flag from exec.LookPath("rtk").
	// The gate must take the no-rtk path even on a host where rtk is
	// installed: the child's PATH is filtered, and the filter must leave the
	// tools the gate actually uses — the shell tool runs bash.
	path := rtkFreePath()
	if found, ok := lookPathIn(path, "rtk"); ok {
		t.Fatalf("the gate's PATH still resolves rtk at %s: the no-rtk contract would not be exercised", found)
	}
	if _, ok := lookPathIn(path, "bash"); !ok {
		t.Fatal("the gate's PATH no longer resolves bash: the filter must drop only the rtk directory")
	}
}

func mainTurns() []turn {
	return []turn{
		{tool: "shell", args: map[string]any{"command": navShell}},
		{reasoning: "the read and the edit are next", tool: "read", args: map[string]any{"path": "gate-read.txt"}},
		{tool: "edit", args: map[string]any{"path": "gate-read.txt", "old_string": editOld, "new_string": editNew}},
		{text: mainAnswer},
	}
}

func typingTurns() []turn {
	return []turn{
		{tool: "read", args: map[string]any{"path": "gate-read.txt"}},
		{tool: "shell", args: map[string]any{"command": typingShell}},
		{text: typingAnswer},
	}
}

// ---------------------------------------------------------------------------
// the test
// ---------------------------------------------------------------------------

func TestTuigate(t *testing.T) {
	if *mocaBin == "" {
		t.Fatal("usage: go test -tags tuigate ./test/tuigate -args -moca <binary>")
	}
	requireTmux(t)
	fixtureSelfCheck(t)

	// legWanted: run.sh exports TUIGATE_LEG when one leg is selected, so a
	// named leg runs its own probes only — the parent body skips the others
	// instead of driving every leg behind a filtered -run. Unset or empty
	// selects every leg, and "negative" wants them all (its controls
	// consume every leg's observation).
	legWanted := func(name string) bool {
		leg := os.Getenv("TUIGATE_LEG")
		return leg == "" || leg == "negative" || leg == name
	}

	var f *fixture
	if legWanted("nav") || legWanted("help") || legWanted("restart") {
		f = newFixture(t, "main", mainTurns())
		f.ready()
		f.waitDone("▸ #4 " + editRow)
		if out, ok := f.pane.waitFor(mainAnswer, 30*time.Second); !ok {
			saveArtifacts(t, f.base, f.pane, out)
			t.Fatalf("the scripted run did not finish:\n%s", out)
		}
	}
	var obsNav navObs
	if legWanted("nav") {
		obsNav = runNavProbe(t, f)
	}
	var obsHelp helpObs
	if legWanted("help") {
		obsHelp = runHelpProbe(t, f)
	}

	var typing *fixture
	var obsTyping typingObs
	if legWanted("typing") {
		typing = newFixture(t, "typing", typingTurns())
		typing.ready()
		typing.waitDone("▸ #2 shell")
		if out, ok := typing.pane.waitFor(typingAnswer, 30*time.Second); !ok {
			saveArtifacts(t, typing.base, typing.pane, out)
			t.Fatalf("the typing run did not finish:\n%s", out)
		}
		obsTyping = runTypingProbe(t, typing)
	}

	// The at-rest legs run while their pane is still alive: a failure keeps
	// the pane at the run width and at two narrow widths. Restart runs last
	// because it quits the main TUI.
	if legWanted("nav") {
		t.Run("nav", func(t *testing.T) {
			requireClean(t, "nav", checkNav(obsNav), navDump(obsNav), f.pane)
		})
	}
	if legWanted("help") {
		t.Run("help", func(t *testing.T) {
			t.Logf("the two surfaces agree on %d non-space characters", len(squash(helpRegion(obsHelp.helpText))))
			requireClean(t, "help", checkHelp(obsHelp), "== /help ==\n"+obsHelp.helpText+"\n== overlay ==\n"+obsHelp.overlay, f.pane)
		})
	}
	if legWanted("typing") {
		t.Run("typing", func(t *testing.T) {
			requireClean(t, "typing", checkTyping(obsTyping), "== scrollback ==\n"+obsTyping.pane+"\n== pager ==\n"+obsTyping.body+"\n== bare ==\n"+obsTyping.bare, typing.pane)
		})
	}

	var obsRestart restartObs
	if legWanted("restart") {
		obsRestart = runRestartProbe(t, f)
		t.Run("restart", func(t *testing.T) {
			requireClean(t, "restart", checkRestart(obsRestart), "== rows ==\n"+obsRestart.rows+"\n== session ==\n"+obsRestart.session+"\n== files ==\n"+obsRestart.files, f.resume)
		})
	}
	if legWanted("negative") {
		t.Run("negative", func(t *testing.T) {
			negativeControls(t, obsNav, obsHelp, obsTyping, obsRestart)
		})
	}
}

// negativeControls mutates one recorded observation per named defect and
// requires the draft's own clause to fail.
func negativeControls(t *testing.T, nav navObs, help helpObs, typing typingObs, restart restartObs) {
	if v := checkNav(nav); len(v) != 0 {
		t.Fatalf("the nav observation is already dirty: %v", v)
	}
	if v := checkHelp(help); len(v) != 0 {
		t.Fatalf("the help observation is already dirty: %v", v)
	}
	if v := checkTyping(typing); len(v) != 0 {
		t.Fatalf("the typing observation is already dirty: %v", v)
	}
	if v := checkRestart(restart); len(v) != 0 {
		t.Fatalf("the restart observation is already dirty: %v", v)
	}

	// 1. `[`/`]` disabled: the pager stays on the item it opened.
	stuck := nav
	stuck.titles = append([]string(nil), nav.titles...)
	stuck.titles[1] = stuck.titles[0]
	requireClause(t, "brackets disabled", "nav/next", checkNav(stuck))

	// 2. A boundary `]` that re-opened the last item.
	moved := nav
	moved.bodyEditAfter = nav.bodyEdit + "\nre-rendered"
	requireClause(t, "boundary moved the screen", "nav/boundary", checkNav(moved))

	// 3. The diff body lost its hunk.
	noDiff := nav
	noDiff.bodyEdit = strings.Replace(nav.bodyEdit, "+"+editNew, "", 1)
	requireClause(t, "diff hunk dropped", "nav/diff", checkNav(noDiff))

	// 4. One binding group removed from one surface.
	short := help
	short.helpText = dropGroup(help.helpText, "numbered pager")
	if strings.Contains(short.helpText, "numbered pager") {
		t.Fatal("the mutation did not remove the group")
	}
	requireClause(t, "binding group removed", "help/equal", checkHelp(short))
	requireClause(t, "binding group removed", "help/groups", checkHelp(short))

	// 5. The commands block dropped from /help.
	noCommands := help
	noCommands.helpText = strings.Replace(help.helpText, "commands:", "", 1)
	requireClause(t, "commands block dropped", "help/commands", checkHelp(noCommands))

	// 6. A chord spelling dropped.
	noChord := typing
	noChord.chordLegacy = "Ask moca anything…"
	requireClause(t, "chord spelling dropped", "typing/chord", checkTyping(noChord))

	// C1: a harness whose Ctrl+O never opened the pager records the composer
	// screen as the body. The old `ordinary` check passed on the row's echo;
	// this control must trip the pager clause alone.
	noPager := typing
	noPager.body = typing.pane
	v := checkTyping(noPager)
	requireClause(t, "ctrl+o never opened the pager", "typing/pager", v)
	if len(v) != 1 {
		t.Fatalf("the ctrl+o control must trip typing/pager alone (the body is the only mutation); violations: %v", v)
	}

	// 7. The rows lost their tails (the line count, the command and the exit
	// status) — the prefix-only assertion the old check shipped.
	stripped := typing
	stripped.pane = "▸ #1 read gate-read.txt\n▸ #2 shell\n"
	requireClause(t, "row tails stripped", "typing/rows", checkTyping(stripped))

	// 8. A retired tool surface reappears on the ordinary screen.
	retiredLeft := typing
	retiredLeft.pane = strings.Replace(typing.pane, "▸ #2 shell", "▸ #2 retired_tool shell", 1)
	requireClause(t, "retired tool left on", "typing/rows", checkTyping(retiredLeft))

	// 9. The provider key persisted in the scanned files.
	leaky := restart
	leaky.files += keyDummy
	requireClause(t, "provider key persisted", "restart/files", checkRestart(leaky))

	// 10. The replay lost its last row.
	noRow := restart
	noRow.rows = strings.Replace(restart.rows, "▸ #4 edit gate-read.txt", "▸ #4 edit-missing", 1)
	requireClause(t, "replayed row missing", "restart/row", checkRestart(noRow))

	// I1: the key-list close reset the pager search.
	if !strings.Contains(nav.roundTripPost, "/"+navToken+" 2/2") {
		t.Fatalf("the nav round-trip observation does not carry the applied search state: %q", nav.roundTripPost)
	}
	reset := nav
	reset.roundTripPost = strings.Replace(nav.roundTripPost, "/"+navToken+" 2/2", "0% · / search", 1)
	if reset.roundTripPost == nav.roundTripPost {
		t.Fatal("the search-reset control changed nothing")
	}
	requireClause(t, "search reset on close", "nav/roundtrip", checkNav(reset))
}

// dropGroup removes one catalog group (its heading and its rows) from the
// /help text the way a surface that forgot it would render.
func dropGroup(help, name string) string {
	lines := strings.Split(help, "\n")
	var out []string
	skipping := false
	for _, l := range lines {
		if l == name {
			skipping = true
			continue
		}
		if skipping {
			if strings.HasPrefix(l, "  ") || l == "" {
				continue
			}
			skipping = false
		}
		out = append(out, l)
	}
	return strings.Join(out, "\n")
}
