package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

func codemodeConfig(mode string) config.Config {
	cfg := config.Default()
	m := mode
	cfg.Codemode.Mode = &m
	return cfg
}

// mode "on" declares exactly the two outer tools, in order, freezes the surface
// in the header and renders the codemode prompt variant — not the ordinary
// eight-tool prompt.
func TestOnStartDeclaresTheCodemodeSurface(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startWith(t, s, 40, `"codemode":{"mode":"on"}`, "")
	defer a.Session().Close()
	specs := a.opts.Tools.Specs()
	if len(specs) != 2 || specs[0].Name != "codemode" || specs[1].Name != "web" {
		t.Fatalf("mode on declared %v, want exactly [codemode web]", specs)
	}
	if web := tools.Builtins()[6].Spec(); specs[1].Description != web.Description || string(specs[1].Schema) != string(web.Schema) {
		t.Fatal("mode on must declare the frozen web tool")
	}
	for _, want := range []string{"codemode", "await tools.read", "tools.batchRead", "tools.mcp.call"} {
		if !strings.Contains(a.opts.System, want) {
			t.Errorf("the on system prompt does not state %q", want)
		}
	}
	if strings.Contains(a.opts.System, "with the read tool") {
		t.Fatal("the on prompt must not name the read tool as available")
	}
	b, err := os.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Session session.Header `json:"session"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &line); err != nil {
		t.Fatal(err)
	}
	if line.Session.CodemodeSurface != codemodeSurfaceV1 {
		t.Fatalf("header codemodeSurface = %q, want %q", line.Session.CodemodeSurface, codemodeSurfaceV1)
	}
	if line.Session.SelfManagedSkills {
		t.Fatal("a mode-on header must not claim the self-managed skills block")
	}
}

// Off identity, where it is observable without a live surface: an explicit
// `codemode.mode "off"` starts exactly like main — the eight builtins in
// registry order, a system prompt that never mentions codemode, and a header
// with no codemode key.
func TestOffStartDeclaresTheOrdinarySurface(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startWith(t, s, 40, `"codemode":{"mode":"off"}`, "")
	defer a.Session().Close()
	want := []string{"read", "write", "edit", "shell", "search", "ls", "web", "mcp"}
	specs := a.opts.Tools.Specs()
	if len(specs) != len(want) {
		t.Fatalf("declared %d tools, want %d: %v", len(specs), len(want), specs)
	}
	for i, n := range want {
		if specs[i].Name != n {
			t.Fatalf("declared[%d] = %q, want %q (order is the off identity)", i, specs[i].Name, n)
		}
	}
	if strings.Contains(a.opts.System, "codemode") {
		t.Fatalf("an off system prompt must not mention codemode: %.200s", a.opts.System)
	}
	b, err := os.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.SplitN(string(b), "\n", 2)[0], "codemodeSurface") {
		t.Fatal("an off header must carry no codemode surface key")
	}
}

func rewriteHeaderLine(t *testing.T, path, inject string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(b), "\n", 2)
	if !strings.Contains(lines[0], `"workdir":`) {
		t.Fatalf("no header workdir in the first line: %.200s", lines[0])
	}
	lines[0] = strings.Replace(lines[0], `"workdir":`, inject+`,"workdir":`, 1)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A session written by a codemode-enabled build carries header keys this
// build's typed decode drops. Resume must refuse from the raw header — never
// run a session whose stored prompt promises tools this build cannot declare
// — in both modes, and the refusal must not write a single byte of repair.
func TestResumeRefusesDonorHeaderKeys(t *testing.T) {
	dir := t.TempDir()
	w, err := session.Create(dir, session.Header{Workdir: dir}, "donor")
	if err != nil {
		t.Fatal(err)
	}
	path := w.Path()
	w.Close()
	rewriteHeaderLine(t, path, `"codemode":{}`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resume(StartOptions{Workdir: dir}, path)
	if err == nil {
		t.Fatal("a donor-header session must be refused")
	}
	if !strings.Contains(err.Error(), "donor-marked codemode session") || !strings.Contains(err.Error(), "build that wrote it") {
		t.Fatalf("wrong error: %v", err)
	}
	_, err = Resume(StartOptions{Config: codemodeConfig(config.CodemodeOn), Workdir: dir}, path)
	if err == nil || !strings.Contains(err.Error(), "donor-marked codemode session") {
		t.Fatalf("mode on must refuse a donor header too: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused resume must not change the session file")
	}
}

func TestResumeRefusesFrozenCodemodeSurface(t *testing.T) {
	dir := t.TempDir()
	w, err := session.Create(dir, session.Header{Workdir: dir, CodemodeSurface: codemodeSurfaceV1}, "frozen")
	if err != nil {
		t.Fatal(err)
	}
	path := w.Path()
	w.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resume(StartOptions{Workdir: dir}, path)
	if err == nil {
		t.Fatal("a session that froze a codemode surface must be refused by an off build")
	}
	if !strings.Contains(err.Error(), `froze codemode surface "exclusive-surface/1"`) {
		t.Fatalf("wrong error: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused resume must not change the session file")
	}
}

// The other direction: an off session (no frozen surface) is refused by a
// mode-on build, and an unknown on-revision is refused by both.
func TestResumeRefusesMismatchedCodemodeSurfaces(t *testing.T) {
	dir := t.TempDir()
	w, err := session.Create(dir, session.Header{Workdir: dir}, "offsession")
	if err != nil {
		t.Fatal(err)
	}
	path := w.Path()
	w.Close()
	_, err = Resume(StartOptions{Config: codemodeConfig(config.CodemodeOn), Workdir: dir}, path)
	if err == nil || !strings.Contains(err.Error(), `started with codemode.mode "off"`) {
		t.Fatalf("mode on must refuse an off session: %v", err)
	}
	dir2 := t.TempDir()
	w2, err := session.Create(dir2, session.Header{Workdir: dir2, CodemodeSurface: "exclusive-surface/2"}, "future")
	if err != nil {
		t.Fatal(err)
	}
	path2 := w2.Path()
	w2.Close()
	for _, mode := range []string{config.CodemodeOff, config.CodemodeOn} {
		_, err = Resume(StartOptions{Config: codemodeConfig(mode), Workdir: dir2}, path2)
		if err == nil || !strings.Contains(err.Error(), `froze codemode surface "exclusive-surface/2"`) {
			t.Fatalf("mode %s must refuse an unknown revision: %v", mode, err)
		}
	}
}

// A matching surface resumes in mode on, and the resumed run declares exactly
// the pair the stored prompt promised.
func TestResumeAcceptsMatchingCodemodeSurface(t *testing.T) {
	s := newScript(t, textTurn("ok"), textTurn("second"))
	a, work, _ := startWith(t, s, 40, `"codemode":{"mode":"on"}`, "")
	path, cfg := a.Session().Path(), a.opts.Config
	if err := a.Session().Close(); err != nil {
		t.Fatal(err)
	}
	b, err := Resume(StartOptions{Config: cfg, Workdir: work}, path)
	if err != nil {
		t.Fatalf("a matching surface must resume: %v", err)
	}
	defer b.Session().Close()
	specs := b.opts.Tools.Specs()
	if len(specs) != 2 || specs[0].Name != "codemode" || specs[1].Name != "web" {
		t.Fatalf("resumed run declared %v, want exactly [codemode web]", specs)
	}
	if b.opts.System != a.opts.System {
		t.Fatal("a same-surface resume must reuse the stored prompt verbatim")
	}
}

// mode "mixed" declares the eight frozen builtins plus the stage-only codemode
// tool as the ninth, freezes "mixed-stage-surface/1", registers the MCP proxy
// directly (Env.MCP stays nil), and keeps self-managed skills active when
// configured and trusted.
func TestMixedStartDeclaresNineToolsAndHeader(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startWith(t, s, 40,
		`"codemode":{"mode":"mixed"},"skills":{"selfManaged":true},"mcp":{"servers":{"never":{"command":"sh","args":["-c","exit 0"],"description":"docs lookup"}}}`, "",
		func(o *StartOptions) { o.Trusted = true })
	defer a.Session().Close()
	want := []string{"read", "write", "edit", "shell", "search", "ls", "web", "mcp", "codemode"}
	specs := a.opts.Tools.Specs()
	if len(specs) != len(want) {
		t.Fatalf("mode mixed declared %d tools, want %d: %v", len(specs), len(want), specs)
	}
	for i, n := range want {
		if specs[i].Name != n {
			t.Fatalf("mixed[%d] = %q, want %q (builtins order, codemode last)", i, specs[i].Name, n)
		}
	}
	builtin := tools.Builtins()
	for i := range builtin {
		bs := builtin[i].Spec()
		if specs[i].Description != bs.Description || string(specs[i].Schema) != string(bs.Schema) {
			t.Fatalf("mixed[%d] %q is not byte-identical to the frozen builtin", i, specs[i].Name)
		}
	}
	if !strings.Contains(specs[8].Description, ">5 files") {
		t.Fatalf("the ninth tool is not the stage-only mixed declaration: %.120s", specs[8].Description)
	}
	if a.opts.Env.MCP != nil {
		t.Fatal("mixed mode must register the MCP proxy as a direct tool, not inject it for a codemode live lane")
	}
	// The proxy replaced the frozen stub: a search reaches the manager rather
	// than answering "no MCP servers configured".
	res := a.opts.Tools.Run(context.Background(), a.opts.Env,
		llm.ToolCall{Name: "mcp", Input: json.RawMessage(`{"action":"search","query":"x"}`)})
	if !res.IsError || strings.Contains(res.Content, "no MCP servers configured") {
		t.Fatalf("the registered mcp tool must be the proxy: %+v", res)
	}
	if a.opts.Env.SkillGuard == nil || a.opts.Env.SkillDir == "" {
		t.Fatal("mixed mode must keep the self-managed skills guard when configured and trusted")
	}
	if !strings.Contains(a.opts.System, "Tool routing") {
		t.Fatal("mixed mode must render the mixed prompt variant")
	}
	b, err := os.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Session session.Header `json:"session"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &line); err != nil {
		t.Fatal(err)
	}
	if line.Session.CodemodeSurface != codemodeSurfaceMixedV1 {
		t.Fatalf("header codemodeSurface = %q, want %q", line.Session.CodemodeSurface, codemodeSurfaceMixedV1)
	}
	if !line.Session.SelfManagedSkills {
		t.Fatal("a mixed header must record the self-managed skills block")
	}
}

// The 3×3 resume matrix: header surface off / on / mixed against a process
// mode off / on / mixed. Only the diagonal resumes; every off-diagonal pair
// refuses without editing the session file. An unknown surface revision is
// refused in all three modes and a donor-keyed header in mixed too.
func TestResumeMixedSurfaceMatrix(t *testing.T) {
	modes := []string{config.CodemodeOff, config.CodemodeOn, config.CodemodeMixed}
	surface := map[string]string{
		config.CodemodeOff:   "",
		config.CodemodeOn:    codemodeSurfaceV1,
		config.CodemodeMixed: codemodeSurfaceMixedV1,
	}
	wantTools := map[string]int{config.CodemodeOff: 8, config.CodemodeOn: 2, config.CodemodeMixed: 9}
	for _, headerMode := range modes {
		for _, procMode := range modes {
			t.Run("header_"+headerMode+"_in_"+procMode, func(t *testing.T) {
				s := newScript(t, textTurn("ok"), textTurn("second"))
				extra := ""
				if headerMode != config.CodemodeOff {
					extra = `"codemode":{"mode":"` + headerMode + `"}`
				}
				a, work, _ := startWith(t, s, 40, extra, "")
				path, cfg := a.Session().Path(), a.opts.Config
				if err := a.Session().Close(); err != nil {
					t.Fatal(err)
				}
				before, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				m := procMode
				cfg.Codemode.Mode = &m
				b, err := Resume(StartOptions{Config: cfg, Workdir: work, HTTP: s.srv.Client()}, path)
				if headerMode == procMode {
					if err != nil {
						t.Fatalf("matching surface (%s) must resume: %v", procMode, err)
					}
					defer b.Session().Close()
					if got := len(b.opts.Tools.Specs()); got != wantTools[procMode] {
						t.Fatalf("resumed run declared %d tools, want %d for mode %s", got, wantTools[procMode], procMode)
					}
					if b.opts.System != a.opts.System {
						t.Fatal("a same-surface resume must reuse the stored prompt verbatim")
					}
					return
				}
				if err == nil {
					t.Fatalf("off-diagonal resume (header %s, mode %s) must refuse", headerMode, procMode)
				}
				if !strings.Contains(err.Error(), "start a new session") {
					t.Fatalf("refusal must offer the new-session remedy: %v", err)
				}
				if headerMode == config.CodemodeOff {
					if !strings.Contains(err.Error(), `started with codemode.mode "off"`) ||
						!strings.Contains(err.Error(), `Resume it with codemode.mode "off"`) {
						t.Fatalf("off-header refusal must name the frozen off mode and the remedy: %v", err)
					}
				} else {
					if !strings.Contains(err.Error(), fmt.Sprintf("froze codemode surface %q", surface[headerMode])) ||
						!strings.Contains(err.Error(), fmt.Sprintf("Resume it with codemode.mode %q", headerMode)) {
						t.Fatalf("mismatched surface refusal must name the frozen surface and the matching mode %q: %v", headerMode, err)
					}
				}
				after, rerr := os.ReadFile(path)
				if rerr != nil {
					t.Fatal(rerr)
				}
				if string(before) != string(after) {
					t.Fatal("a refused resume must not change the session file")
				}
			})
		}
	}

	// An unknown surface revision refuses in every process mode.
	dir := t.TempDir()
	w, err := session.Create(dir, session.Header{Workdir: dir, CodemodeSurface: "mixed-stage-surface/2"}, "future-mixed")
	if err != nil {
		t.Fatal(err)
	}
	path := w.Path()
	w.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, mode := range modes {
		_, err := Resume(StartOptions{Config: codemodeConfig(mode), Workdir: dir}, path)
		if err == nil || !strings.Contains(err.Error(), `froze codemode surface "mixed-stage-surface/2"`) || !strings.Contains(err.Error(), "does not know") {
			t.Fatalf("mode %s must refuse an unknown mixed surface revision: %v", mode, err)
		}
		after, rerr := os.ReadFile(path)
		if rerr != nil {
			t.Fatal(rerr)
		}
		if string(before) != string(after) {
			t.Fatalf("mode %s: a refused resume changed the session file", mode)
		}
	}

	// A donor-keyed header refuses in mixed mode too.
	dir2 := t.TempDir()
	w2, err := session.Create(dir2, session.Header{Workdir: dir2}, "donor-mixed")
	if err != nil {
		t.Fatal(err)
	}
	path2 := w2.Path()
	w2.Close()
	rewriteHeaderLine(t, path2, `"codemode":{}`)
	before2, err := os.ReadFile(path2)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resume(StartOptions{Config: codemodeConfig(config.CodemodeMixed), Workdir: dir2}, path2)
	if err == nil || !strings.Contains(err.Error(), "donor-marked codemode session") {
		t.Fatalf("mixed mode must refuse a donor header: %v", err)
	}
	after2, rerr := os.ReadFile(path2)
	if rerr != nil {
		t.Fatal(rerr)
	}
	if string(before2) != string(after2) {
		t.Fatal("a refused mixed resume of a donor header changed the session file")
	}
}

// Mixed mode's journaling follows the mode-on contract for codemode calls
// while keeping the direct rules: read-only direct calls open no sidecar, a
// direct write whose journal cannot be opened refuses through journalRefusal
// before dispatch, and a codemode call opens and journals its staged batch and
// retires cleanly after the durable result.
func TestMixedJournalBehavior(t *testing.T) {
	// A read-only direct call leaves no journal or lock sidecar.
	s := newScript(t, toolTurn([2]string{"read", `{"path":"a.txt"}`}), textTurn("done"))
	a, work, _ := startWith(t, s, 40, `"codemode":{"mode":"mixed"}`, "")
	defer a.Session().Close()
	if a.codemode || !a.hasCodemode() {
		t.Fatalf("mixed agent flags: codemode=%v hasCodemode=%v, want false/true", a.codemode, a.hasCodemode())
	}
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), "look"); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{session.ChangesetJournalPath(a.Session().Path()), session.ChangesetLockPath(a.Session().Path())} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a mixed read-only session grew %s: %v", p, err)
		}
	}

	// A direct write with the journal held refuses via journalRefusal before
	// dispatch and writes nothing.
	s2 := newScript(t)
	b, work2, _ := startWith(t, s2, 10, `"codemode":{"mode":"mixed"}`, "")
	defer b.Session().Close()
	m, err := b.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	call := llm.ToolCall{ID: "call_0", Name: "write", Input: json.RawMessage(`{"path":"new.txt","content":"x\n"}`)}
	use, err := b.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m.ID, Call: call}})
	if err != nil {
		t.Fatal(err)
	}
	entries, err := session.ReadFile(b.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	held, err := session.OpenChangesetJournal(b.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	// Begin claims the exclusive lock and materializes the sidecar: an idle
	// handle (no journal file yet) claims nothing.
	if err := held.Begin(use.ID, session.ToolUseOrdinal(entries, use.ID),
		[]session.JournalTarget{{Op: "create", Path: "held.txt", Absent: true, Bytes: 1, SHA256: hexDigest("x")}}, "write"); err != nil {
		t.Fatal(err)
	}
	r, j := b.runTool(context.Background(), call, use)
	_ = held.Close()
	if j != nil {
		t.Fatal("a refused direct write returned a journal handle")
	}
	if !r.IsError || !strings.Contains(r.Content, "refused: the changeset journal could not be opened with verified exclusive ownership") ||
		!strings.Contains(r.Content, "the write call was not dispatched") || !strings.Contains(r.Content, "another moca process") {
		t.Fatalf("a held journal must refuse the direct write: %q", r.Content)
	}
	if _, err := os.Stat(filepath.Join(work2, "new.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused write created its target: %v", err)
	}

	// A codemode call opens a journal, lands its staged batch, and retires the
	// sidecar after the durable result.
	s3 := newScript(t)
	c, work3, _ := startWith(t, s3, 10, `"codemode":{"mode":"mixed"}`, "")
	defer c.Session().Close()
	m3, err := c.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	call3 := llm.ToolCall{ID: "call_0", Name: "codemode", Input: json.RawMessage(`{"program":"await tools.stageWrite({path:\"staged.txt\", content:\"hi\\n\"}); return 1;"}`)}
	use3, err := c.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m3.ID, Call: call3}})
	if err != nil {
		t.Fatal(err)
	}
	r3, j3 := c.runTool(context.Background(), call3, use3)
	if r3.IsError {
		t.Fatalf("the mixed codemode call failed: %s", r3.Content)
	}
	if j3 == nil || !j3.Started() {
		t.Fatalf("the mixed codemode call must open and start a journal: %+v", r3)
	}
	if recs := j3.Records(); len(recs) == 0 || recs[0].Type != "begin" || recs[0].Tool != "codemode" {
		t.Fatalf("begin record = %+v, want tool codemode", recs)
	}
	if bts, err := os.ReadFile(filepath.Join(work3, "staged.txt")); err != nil || string(bts) != "hi\n" {
		t.Fatalf("staged.txt = %q / %v, want the staged write landed", bts, err)
	}
	if err := c.resultWithJournal(call3, r3, j3); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{session.ChangesetJournalPath(c.Session().Path()), session.ChangesetLockPath(c.Session().Path())} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("a durable result must retire %s: %v", p, err)
		}
	}

	// A codemode call whose journal cannot be opened still reaches the tool:
	// the stage lane refuses its batch cleanly (typed refused), never the
	// outer journalRefusal that would have answered in off mode.
	s4 := newScript(t)
	d, work4, _ := startWith(t, s4, 10, `"codemode":{"mode":"mixed"}`, "")
	defer d.Session().Close()
	m4, err := d.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	if err != nil {
		t.Fatal(err)
	}
	call4 := llm.ToolCall{ID: "call_0", Name: "codemode", Input: json.RawMessage(`{"program":"await tools.stageWrite({path:\"blocked.txt\", content:\"x\"}); return 1;"}`)}
	use4, err := d.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m4.ID, Call: call4}})
	if err != nil {
		t.Fatal(err)
	}
	entries4, err := session.ReadFile(d.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	held4, err := session.OpenChangesetJournal(d.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := held4.Begin(use4.ID, session.ToolUseOrdinal(entries4, use4.ID),
		[]session.JournalTarget{{Op: "create", Path: "held4.txt", Absent: true, Bytes: 1, SHA256: hexDigest("x")}}, "codemode"); err != nil {
		t.Fatal(err)
	}
	r4, j4 := d.runTool(context.Background(), call4, use4)
	_ = held4.Close()
	if j4 != nil {
		t.Fatal("a codemode call with a held journal must not yield a journal handle")
	}
	if !r4.IsError || !strings.Contains(r4.Content, `"class":"refused"`) || !strings.Contains(r4.Content, "the crash journal is unavailable") || !strings.Contains(r4.Content, "nothing was written") {
		t.Fatalf("the codemode tool itself must refuse its staging: %q", r4.Content)
	}
	if strings.Contains(r4.Content, "not dispatched") {
		t.Fatalf("a codemode journal failure must not be the outer journalRefusal: %q", r4.Content)
	}
	if _, err := os.Stat(filepath.Join(work4, "blocked.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a journal-refused staging wrote its target: %v", err)
	}
}

// Mixed mode installs the admission barrier: a steer queued when the codemode
// call starts stops the program before any staged change lands, and the later
// sibling is skipped with one factual result.
func TestMixedSteerStopsCodemodeProgram(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"codemode", `{"program":"await tools.stageWrite({path:\"staged.txt\", content:\"x\"}); return 1;"}`},
			[2]string{"codemode", `{"program":"return 2;"}`}),
		textTurn("done"))
	var a *Agent
	steer := &steerOnce{text: "hold on"}
	a, work, _ := startWith(t, s, 10, `"codemode":{"mode":"mixed"}`, "", func(o *StartOptions) {
		o.Emit = func(e Event) {
			if _, ok := e.(ToolStart); ok {
				steer.fire(a)
			}
		}
	})
	defer a.Session().Close()
	if a.opts.Env.Interrupt == nil {
		t.Fatal("mixed mode must install the admission barrier on Env")
	}
	out, err := a.Run(context.Background(), "run two programs")
	if err != nil || out.Text != "done" {
		t.Fatalf("run = %+v, %v", out, err)
	}
	if _, err := os.Stat(filepath.Join(work, "staged.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the stopped program staged a file: %v", err)
	}
	_, ids, users := transcriptShape(t, a.Session().Path())
	if len(ids) != 2 {
		t.Fatalf("tool results = %v, want one per sibling", ids)
	}
	if n := countText(users, steer.text); n != 1 {
		t.Fatalf("steering text appears %d times, want once: %v", n, users)
	}
	entries, err := session.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	var results []string
	for _, e := range entries {
		if e.Type == session.TypeToolResult && e.ToolResult != nil {
			results = append(results, e.ToolResult.Content)
		}
	}
	if len(results) != 2 {
		t.Fatalf("results = %d, want 2", len(results))
	}
	if !strings.Contains(results[0], `"stop":"steer"`) || !strings.Contains(results[0], `"status":"stopped"`) {
		t.Fatalf("the admitted codemode call's result must be its stop: %q", results[0])
	}
	if !strings.HasPrefix(results[1], "not executed:") {
		t.Fatalf("the skipped sibling must get a factual result, not silence: %q", results[1])
	}
}

// The runtime toggle (Branch 3C): --codemode starts a codemode.mode off
// session with the stage-only ninth tool active while the frozen off prompt
// and header surface stay off, and a codemode_toggle entry records the state
// for resume (§4).
func TestCodemodeToggleStartKeepsTheOffPromptAndAddsTheNinthTool(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startWith(t, s, 40, "", "", func(o *StartOptions) { o.Codemode = true })
	defer a.Session().Close()
	want := []string{"read", "write", "edit", "shell", "search", "ls", "web", "mcp", "codemode"}
	specs := a.opts.Tools.Specs()
	if len(specs) != len(want) {
		t.Fatalf("toggled start declared %d tools, want %d: %v", len(specs), len(want), specs)
	}
	for i, n := range want {
		if specs[i].Name != n {
			t.Fatalf("toggled[%d] = %q, want %q", i, specs[i].Name, n)
		}
	}
	if strings.Contains(a.opts.System, "codemode") || strings.Contains(a.opts.System, "Tool routing") {
		t.Fatalf("a toggled off session must keep the frozen off prompt: %.200s", a.opts.System)
	}
	if a.codemode || !a.hasCodemode() {
		t.Fatalf("toggled flags: codemode=%v hasCodemode=%v, want false/true", a.codemode, a.hasCodemode())
	}
	if on, fixed := a.Codemode(); !on || fixed {
		t.Fatalf("Codemode() = %v/%v, want on and not fixed", on, fixed)
	}
	if a.opts.Env.Interrupt == nil {
		t.Fatal("the toggled session must wire the admission barrier")
	}
	b, err := os.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.SplitN(string(b), "\n", 2)[0], "codemodeSurface") {
		t.Fatal("a toggled off-config session must not freeze a codemode surface in the header")
	}
	entries, err := session.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	if on, ok := session.LatestCodemodeToggle(entries); !ok || !on {
		t.Fatalf("LatestCodemodeToggle = %v/%v, want the --codemode entry on", on, ok)
	}
}

// /codemode toggles between runs: the declared tools flip between the eight
// builtins and the nine-tool mixed declaration, the codemode mechanics
// (journal, barrier) follow, and a real stage-only program lands its file.
func TestSetCodemodeTogglesToolsAndRunsAStageProgram(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"codemode", `{"program":"await tools.stageWrite({path:\"toggled.txt\", content:\"hi\\n\"}); return 1;"}`}),
		textTurn("done"))
	a, work, _ := startWith(t, s, 40, "", "")
	defer a.Session().Close()
	if on, fixed := a.Codemode(); on || fixed {
		t.Fatalf("off start: Codemode() = %v/%v, want off and not fixed", on, fixed)
	}
	if err := a.SetCodemode(true); err != nil {
		t.Fatal(err)
	}
	if on, fixed := a.Codemode(); !on || fixed {
		t.Fatalf("after SetCodemode(true): Codemode() = %v/%v", on, fixed)
	}
	if specs := a.opts.Tools.Specs(); len(specs) != 9 || specs[8].Name != "codemode" {
		t.Fatalf("toggled-on specs: %v", specs)
	}
	if !a.hasCodemode() || a.opts.Env.Interrupt == nil {
		t.Fatal("the toggled session must wire the codemode mechanics")
	}
	out, err := a.Run(context.Background(), "stage it")
	if err != nil || out.Text != "done" {
		t.Fatalf("run: %+v %v", out, err)
	}
	if b, err := os.ReadFile(filepath.Join(work, "toggled.txt")); err != nil || string(b) != "hi\n" {
		t.Fatalf("toggled.txt = %q / %v, want the staged write landed", b, err)
	}
	if err := a.SetCodemode(false); err != nil {
		t.Fatal(err)
	}
	if specs := a.opts.Tools.Specs(); len(specs) != 8 || specs[0].Name != "read" || specs[7].Name != "mcp" {
		t.Fatalf("toggled-off specs: %v", specs)
	}
	if a.hasCodemode() || a.opts.Env.Interrupt != nil {
		t.Fatal("toggling off must clear the codemode mechanics")
	}
	entries, err := session.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	if on, ok := session.LatestCodemodeToggle(entries); !ok || on {
		t.Fatalf("LatestCodemodeToggle = %v/%v, want the last entry off", on, ok)
	}
}

// Resume restores the toggle from the session's latest codemode_toggle entry;
// the --codemode flag forces it on and records the change, and a config mode
// (on/mixed) fixes the surface and refuses the runtime toggle.
func TestCodemodeToggleResumesAndConfigModesRefuse(t *testing.T) {
	// --codemode start -> resume without the flag restores the toggle on and
	// keeps the stored off prompt verbatim.
	s := newScript(t, textTurn("ok"))
	a, work, _ := startWith(t, s, 40, "", "", func(o *StartOptions) { o.Codemode = true })
	path, cfg, system := a.Session().Path(), a.opts.Config, a.opts.System
	if err := a.Session().Close(); err != nil {
		t.Fatal(err)
	}
	b, err := Resume(StartOptions{Config: cfg, Workdir: work, HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	if on, fixed := b.Codemode(); !on || fixed {
		t.Fatalf("resumed toggle = %v/%v, want on and not fixed", on, fixed)
	}
	if specs := b.opts.Tools.Specs(); len(specs) != 9 || specs[8].Name != "codemode" {
		t.Fatalf("resumed tool list: %v", specs)
	}
	if b.opts.System != system {
		t.Fatal("resume must keep the stored off prompt verbatim")
	}

	// A mid-session toggle (no flag) resumes on.
	s2 := newScript(t, textTurn("ok"))
	c, work2, _ := startWith(t, s2, 40, "", "")
	cpath, ccfg := c.Session().Path(), c.opts.Config
	if err := c.SetCodemode(true); err != nil {
		t.Fatal(err)
	}
	if err := c.Session().Close(); err != nil {
		t.Fatal(err)
	}
	d, err := Resume(StartOptions{Config: ccfg, Workdir: work2, HTTP: s2.srv.Client()}, cpath)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Session().Close()
	if on, _ := d.Codemode(); !on {
		t.Fatal("a mid-session toggle must resume on")
	}

	// An off session resumed with --codemode is forced on and records it.
	s3 := newScript(t, textTurn("ok"))
	e, work3, _ := startWith(t, s3, 40, "", "")
	epath, ecfg := e.Session().Path(), e.opts.Config
	if err := e.Session().Close(); err != nil {
		t.Fatal(err)
	}
	f, err := Resume(StartOptions{Config: ecfg, Workdir: work3, HTTP: s3.srv.Client(), Codemode: true}, epath)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Session().Close()
	if on, _ := f.Codemode(); !on {
		t.Fatal("--codemode on resume must force the toggle on")
	}
	entries, err := session.ReadFile(epath)
	if err != nil {
		t.Fatal(err)
	}
	if on, ok := session.LatestCodemodeToggle(entries); !ok || !on {
		t.Fatal("the forced flag must be recorded for the next resume")
	}

	// Config on/mixed: the surface is fixed; SetCodemode refuses and changes
	// nothing.
	for _, mode := range []string{config.CodemodeOn, config.CodemodeMixed} {
		sm := newScript(t, textTurn("ok"))
		g, _, _ := startWith(t, sm, 40, `"codemode":{"mode":"`+mode+`"}`, "")
		if _, fixed := g.Codemode(); !fixed {
			t.Fatalf("mode %s: Codemode() must report fixed", mode)
		}
		before := len(g.opts.Tools.Specs())
		if err := g.SetCodemode(false); err == nil || !strings.Contains(err.Error(), "codemode.mode") {
			t.Fatalf("mode %s: SetCodemode must refuse: %v", mode, err)
		}
		if after := len(g.opts.Tools.Specs()); after != before {
			t.Fatalf("mode %s: a refused toggle changed the tool list %d -> %d", mode, before, after)
		}
		g.Session().Close()
	}
}
