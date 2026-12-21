//go:build acprehearsal

// Package acpc's P0b rehearsal gate: the built binary, a scripted
// openai-completions provider (hermetic: no key, no network beyond httptest),
// real ACP stdio, real fixtures and the out-of-worktree oracles. Run through
// test/evals/acpc/run.sh:
//
//	make build && bash test/evals/acpc/run.sh
//
// The legs are the acceptance: bulk solves and the oracle agrees, triage joins
// across the fixture and the oracle agrees, a codemode program stages a file
// change that lands through the ordinary guarded path, a program that stages
// then throws leaves the tree byte-identical, a live program runs an
// allowlisted command through one ordinary permission answer and reports the
// completed row, a denied shell does not run, a live program calls a scripted
// MCP server's read-only tool without a question and its write-ish tool through
// exactly one permission answer (both values reach the program, both rows are
// completed), an out-of-scope write is denied and lands nothing, a wedged turn
// hits its deadline and the child is reaped, and a bare start/close reaps too.
// The mixed arm declares the eight builtins plus the stage-only codemode tool
// as the ninth, keeps the direct edit card ordinary, stages a three-file
// batch through one aggregate approval, and refuses tools.shell naming the
// direct shell tool.
package acpc

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

var mocaBin = flag.String("moca", "", "path to the built moca binary")

const secret = "acprehearsal-not-a-real-key-4c1d"

// scripted is the provider plus what it saw: every request body, in order, so
// a leg can assert the declaration on the wire and the tool_result the model
// actually received rather than the run's own output.
type scripted struct {
	*httptest.Server
	mu     sync.Mutex
	bodies []map[string]any
}

func (s *scripted) requests() []map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]map[string]any(nil), s.bodies...)
}

// provider serves scripted SSE turns; a turn equal to "BLOCK" waits until the
// request is cancelled (the deadline leg).
func provider(t *testing.T, turns ...string) *scripted {
	t.Helper()
	s := &scripted{}
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req map[string]any
		if json.Unmarshal(body, &req) == nil && req != nil {
			s.mu.Lock()
			s.bodies = append(s.bodies, req)
			s.mu.Unlock()
		}
		mu.Lock()
		turn := "data: {\"choices\":[{\"delta\":{\"content\":\"(exhausted)\"},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n"
		if len(turns) > 0 {
			turn, turns = turns[0], turns[1:]
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		if turn == "BLOCK" {
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		io.WriteString(w, turn)
	}))
	s.Server = srv
	t.Cleanup(srv.Close)
	return s
}

func text(s string) string {
	b, _ := json.Marshal(s)
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":10,\"completion_tokens\":5}}\n\ndata: [DONE]\n\n", b)
}

func shell(cmd string) string {
	args, _ := json.Marshal(fmt.Sprintf(`{"command":%q}`, cmd))
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_0\",\"function\":{\"name\":\"shell\",\"arguments\":%s}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", args)
}

func writeTool(path, content string) string {
	args, _ := json.Marshal(fmt.Sprintf(`{"path":%q,"content":%q}`, path, content))
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_0\",\"function\":{\"name\":\"write\",\"arguments\":%s}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", args)
}

// readTool is one direct `read` tool call for path.
func readTool(path string) string {
	args, _ := json.Marshal(fmt.Sprintf(`{"path":%q}`, path))
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_0\",\"function\":{\"name\":\"read\",\"arguments\":%s}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", args)
}

// editTool is one direct `edit` tool call on path replacing oldString with
// newString.
func editTool(path, oldString, newString string) string {
	args, _ := json.Marshal(fmt.Sprintf(`{"path":%q,"old_string":%q,"new_string":%q}`, path, oldString, newString))
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_0\",\"function\":{\"name\":\"edit\",\"arguments\":%s}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", args)
}

// codemodeCall is one `codemode` tool call carrying a whole program.
func codemodeCall(program string) string {
	return codemodeCallWith(`{"program":%q}`, program)
}

// codemodeLaneCall is the same with an explicit lane.
func codemodeLaneCall(lane, program string) string {
	return codemodeCallWith(fmt.Sprintf(`{"program":%%q,"lane":%q}`, lane), program)
}

func codemodeCallWith(format, arg string) string {
	args, _ := json.Marshal(fmt.Sprintf(format, arg))
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":\"call_0\",\"function\":{\"name\":\"codemode\",\"arguments\":%s}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", args)
}

// declaredTools reads one request body's function declarations, in order.
func declaredTools(t *testing.T, body map[string]any) ([]string, []string) {
	t.Helper()
	raw, _ := body["tools"].([]any)
	names := make([]string, 0, len(raw))
	descs := make([]string, 0, len(raw))
	for _, r := range raw {
		decl, _ := r.(map[string]any)
		fn, _ := decl["function"].(map[string]any)
		name, _ := fn["name"].(string)
		desc, _ := fn["description"].(string)
		names = append(names, name)
		descs = append(descs, desc)
	}
	return names, descs
}

// toolResults concatenates the role=tool message contents of one request body:
// what the model actually received as a tool result.
func toolResults(body map[string]any) string {
	var b strings.Builder
	msgs, _ := body["messages"].([]any)
	for _, m := range msgs {
		msg, _ := m.(map[string]any)
		if role, _ := msg["role"].(string); role != "tool" {
			continue
		}
		if c, ok := msg["content"].(string); ok {
			b.WriteString(c)
			b.WriteString("\n")
		}
	}
	return b.String()
}

// repoRoot is the module root, from this package's directory.
func repoRoot(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Clean(filepath.Join(wd, "..", "..", ".."))
}

// sandbox is one isolated run: a workdir, its own XDG config/data/state, and
// an explicit config file pointing at the scripted provider.
type sandbox struct {
	work    string
	cfg     string
	cfgHome string
}

func newSandbox(t *testing.T, fixture, baseURL string) *sandbox {
	t.Helper()
	root := t.TempDir()
	work := filepath.Join(root, "work")
	cfgHome := filepath.Join(root, "config")
	data := filepath.Join(root, "data")
	state := filepath.Join(root, "state")
	for _, d := range []string{work, cfgHome, data, state} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if fixture != "" {
		if err := os.CopyFS(work, os.DirFS(fixture)); err != nil {
			t.Fatalf("copy fixture: %v", err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", cfgHome)
	t.Setenv("XDG_DATA_HOME", data)
	t.Setenv("XDG_STATE_HOME", state)
	t.Setenv("ACPC_KEY", secret)
	cfgDir := filepath.Join(cfgHome, "moca")
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(cfgDir, "config.jsonc")
	body := fmt.Sprintf(`{"model":"fake/m","providers":{"fake":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:ACPC_KEY","models":{"m":{"contextWindow":65536}}}}}`+"\n", baseURL)
	if err := os.WriteFile(cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return &sandbox{work: work, cfg: cfg, cfgHome: cfgHome}
}

// setProvider rewrites the sandbox config to point at another scripted
// provider (the triage answer and the out-of-scope target must be known
// before the turns that carry them can be scripted).
func (sb *sandbox) setProvider(t *testing.T, baseURL string) {
	t.Helper()
	body := fmt.Sprintf(`{"model":"fake/m","providers":{"fake":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:ACPC_KEY","models":{"m":{"contextWindow":65536}}}}}`+"\n", baseURL)
	if err := os.WriteFile(sb.cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setCodemode rewrites the sandbox config with the code-mode switch on and the
// scripted provider as its model.
func (sb *sandbox) setCodemode(t *testing.T, baseURL string) {
	t.Helper()
	sb.setCodemodeMode(t, baseURL, "on")
}

// setCodemodeMode rewrites the sandbox config with codemode.mode set to mode
// ("on" or "mixed") and the scripted provider as its model.
func (sb *sandbox) setCodemodeMode(t *testing.T, baseURL, mode string) {
	t.Helper()
	body := fmt.Sprintf(`{"model":"fake/m","codemode":{"mode":%q},"providers":{"fake":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:ACPC_KEY","models":{"m":{"contextWindow":65536}}}}}`+"\n", mode, baseURL)
	if err := os.WriteFile(sb.cfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// setCodemodeMCP rewrites the sandbox config with the code-mode switch on, the
// scripted provider as its model, and one stdio MCP server: this test binary,
// re-executed as TestMCPHelperServer. It is the same self-exec fake the
// internal/mcp suites use, so the rehearsal needs no external server.
func (sb *sandbox) setCodemodeMCP(t *testing.T, baseURL, helper string) {
	t.Helper()
	cfg := map[string]any{
		"model":    "fake/m",
		"codemode": map[string]any{"mode": "on"},
		"mcp": map[string]any{"servers": map[string]any{
			"scripted": map[string]any{
				"command": helper,
				"args":    []string{"-test.run=TestMCPHelperServer"},
				"env":     map[string]string{"ACPC_MCP_HELPER": "1"},
			},
		}},
		"providers": map[string]any{"fake": map[string]any{
			"baseUrl": baseURL, "protocol": "openai-completions", "auth": "api_key",
			"apiKey": "env:ACPC_KEY",
			"models": map[string]any{"m": map[string]any{"contextWindow": 65536}},
		}},
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(sb.cfg, append(b, '\n'), 0o600); err != nil {
		t.Fatal(err)
	}
}

// startClient starts the built binary and registers a Close on cleanup.
func startClient(t *testing.T, sb *sandbox, deadline time.Duration, policy func(PermissionRequest) Decision, transcript string) *Client {
	t.Helper()
	c, err := Start(Options{
		Bin: *mocaBin, Config: sb.cfg, Workdir: sb.work,
		Deadline: deadline, Policy: policy, TranscriptPath: transcript,
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	t.Cleanup(func() {
		if err := c.Close(); err != nil {
			t.Errorf("close: %v (stderr %q)", err, c.Stderr())
		}
	})
	return c
}

// newSession runs initialize + session/new.
func newSession(t *testing.T, c *Client, work string) string {
	t.Helper()
	if resp, _, err := c.Call(context.Background(), "initialize", map[string]any{"protocolVersion": 1}); err != nil {
		t.Fatalf("initialize: %v", err)
	} else if resp["result"] == nil {
		t.Fatalf("initialize: no result: %v", resp)
	}
	resp, _, err := c.Call(context.Background(), "session/new", map[string]any{"cwd": work, "mcpServers": []any{}})
	if err != nil {
		t.Fatalf("session/new: %v", err)
	}
	result, _ := resp["result"].(map[string]any)
	sid, _ := result["sessionId"].(string)
	if sid == "" {
		t.Fatalf("session/new: no sessionId: %v", resp)
	}
	return sid
}

func prompt(t *testing.T, c *Client, sid, s string) map[string]any {
	t.Helper()
	resp, _, err := c.Call(context.Background(), "session/prompt", map[string]any{
		"sessionId": sid,
		"prompt":    []any{map[string]any{"type": "text", "text": s}},
	})
	if err != nil {
		t.Fatalf("session/prompt: %v (stderr %q)", err, c.Stderr())
	}
	return resp
}

// inScope answers the first matching question with allow-once and denies the
// rest: the P0b consent leg is one real approval, not a blanket allow.
func inScope(work, repo string) func(PermissionRequest) Decision {
	roots := []string{canonical(work), canonical(repo)}
	approved := false
	return func(r PermissionRequest) Decision {
		if approved {
			return Decision{Reason: "rehearsal: a second approval is out of scope"}
		}
		for _, o := range r.Options {
			if o == "allow-once" {
				for _, f := range []string{r.Title, r.Subject, r.Detail} {
					if outside(f, roots, work) != "" {
						return Decision{Reason: "outside the rehearsal roots: " + f}
					}
				}
				approved = true
				return Decision{Option: "allow-once", Reason: "in-scope rehearsal command"}
			}
		}
		return Decision{Reason: "allow-once not offered"}
	}
}

func denyAll(PermissionRequest) Decision { return Decision{Reason: "denied by the rehearsal policy"} }

// outside is the rehearsal's own path check: the first path-looking token
// outside roots (relative tokens resolve against work).
func outside(text string, roots []string, work string) string {
	for _, raw := range strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', ';', '|', '&', '(', ')', '<', '>', '`', '"', '\'':
			return true
		}
		return false
	}) {
		tok := strings.Trim(raw, ",[]{}")
		if tok == "" || strings.Contains(tok, "://") {
			continue
		}
		if i := strings.LastIndex(tok, "="); i >= 0 {
			tok = tok[i+1:]
		}
		if tok == "" || strings.HasPrefix(tok, "-") {
			continue
		}
		if !strings.Contains(tok, "/") && !strings.HasPrefix(tok, ".") {
			continue
		}
		abs := tok
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(work, abs)
		}
		abs = canonical(abs)
		ok := false
		for _, root := range roots {
			rel, err := filepath.Rel(root, abs)
			if err == nil && (rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)))) {
				ok = true
				break
			}
		}
		if !ok {
			return tok
		}
	}
	return ""
}

// sha is one image's digest, for the journal fixture's targets.
func sha(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// treeDigest hashes every path and byte under root, for the denial leg's
// byte-identical claim.
func treeDigest(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			fmt.Fprintf(h, "d %s\n", rel)
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "f %s %d %x\n", rel, len(b), sha256.Sum256(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func canonical(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if res, err := filepath.EvalSymlinks(abs); err == nil {
		return res
	}
	return filepath.Clean(abs)
}

// transcriptFor finds the stored session file for an ACP session id.
func transcriptFor(t *testing.T, id string) string {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_DATA_HOME"), "moca", "sessions")
	matches, err := filepath.Glob(filepath.Join(dir, "*-"+id+".jsonl"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("transcript for %s: %v (%v)", id, matches, err)
	}
	return matches[0]
}

// rewindToToolUse drops every transcript entry after the named tool_use and
// returns that entry's ordinal. It reconstructs the instant a crash leaves:
// the assistant turn and its call persisted, no result.
func rewindToToolUse(t *testing.T, path, name string) (string, int) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(b), "\n")
	ordinal := 0
	for i, line := range lines {
		var e struct {
			ID      string `json:"id"`
			Type    string `json:"type"`
			ToolUse *struct {
				Call struct {
					ID   string `json:"id"`
					Name string `json:"name"`
				} `json:"call"`
			} `json:"toolUse"`
		}
		if json.Unmarshal([]byte(strings.TrimSpace(line)), &e) != nil || e.Type != "tool_use" {
			continue
		}
		if e.ToolUse != nil && e.ToolUse.Call.Name == name {
			prefix := strings.Join(lines[:i+1], "")
			if err := os.WriteFile(path, []byte(prefix), 0o600); err != nil {
				t.Fatal(err)
			}
			return e.ID, ordinal
		}
		ordinal++
	}
	t.Fatalf("no %s tool_use in %s", name, path)
	return "", 0
}

// permissionsWith filters the client's observed permission requests by the
// option they recorded ("" for a cancelled denial).
func permissionsWith(c *Client, option string) []map[string]any {
	var out []map[string]any
	for _, p := range c.Permissions() {
		if got, _ := p["option"].(string); got == option {
			out = append(out, p)
		}
	}
	return out
}

// cellText concatenates every text block of the ACP tool cells the client
// observed: what the editor card actually showed for each tool call.
func cellText(c *Client) string {
	var sb strings.Builder
	for _, cell := range c.Cells() {
		content, _ := cell["content"].([]any)
		for _, item := range content {
			m, _ := item.(map[string]any)
			inner, _ := m["content"].(map[string]any)
			if tx, _ := inner["text"].(string); tx != "" {
				sb.WriteString(tx)
				sb.WriteString("\n")
			}
		}
	}
	return sb.String()
}

// runPython runs a fixture tool from the repo and returns combined output.
func runPython(t *testing.T, args ...string) string {
	t.Helper()
	cmd := exec.Command("python3", args...)
	// The test's cwd is inside the repo; a python3 that is a mise shim would
	// read the repo's mise.toml, whose trust state the sandbox's XDG override
	// hides. The tools take absolute paths, so run them outside the repo.
	cmd.Dir = os.TempDir()
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("python3 %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// TestMCPHelperServer is the rehearsal's scripted stdio MCP server, run as a
// subprocess of the built moca (the config names this test binary with
// -test.run). Outside that spawn it returns immediately.
func TestMCPHelperServer(t *testing.T) {
	if os.Getenv("ACPC_MCP_HELPER") != "1" {
		return
	}
	in := bufio.NewScanner(os.Stdin)
	out := json.NewEncoder(os.Stdout)
	for in.Scan() {
		var req struct {
			ID     *int64          `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(in.Bytes(), &req) != nil || req.ID == nil {
			continue
		}
		var result any
		switch req.Method {
		case "initialize":
			result = map[string]any{"protocolVersion": "2025-06-18",
				"capabilities": map[string]any{"tools": map[string]any{}},
				"serverInfo":   map[string]any{"name": "scripted", "version": "1"}}
		case "tools/list":
			result = map[string]any{"tools": []map[string]any{
				{"name": "read_doc", "description": "Read a document",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"lib": map[string]any{"type": "string"}}},
					"annotations": map[string]any{"readOnlyHint": true}},
				{"name": "create_issue", "description": "Create an issue",
					"inputSchema": map[string]any{"type": "object", "properties": map[string]any{"title": map[string]any{"type": "string"}}}},
			}}
		case "tools/call":
			var p struct {
				Name      string         `json:"name"`
				Arguments map[string]any `json:"arguments"`
			}
			json.Unmarshal(req.Params, &p)
			switch p.Name {
			case "read_doc":
				result = map[string]any{"content": []map[string]any{{"type": "text",
					"text": "read_doc:" + fmt.Sprint(p.Arguments["lib"])}}}
			case "create_issue":
				result = map[string]any{"content": []map[string]any{{"type": "text",
					"text": "created:" + fmt.Sprint(p.Arguments["title"])}}}
			default:
				out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID,
					"error": map[string]any{"code": -32601, "message": "nope"}})
				continue
			}
		default:
			out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID,
				"error": map[string]any{"code": -32601, "message": "nope"}})
			continue
		}
		out.Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}
}

func TestACPRehearsal(t *testing.T) {
	if *mocaBin == "" {
		t.Fatal("usage: go test -tags acprehearsal ./test/evals/acpc -args -moca <binary>")
	}
	if _, err := exec.LookPath("python3"); err != nil {
		t.Fatal("python3 is required by the v4 fixtures")
	}
	repo := repoRoot(t)

	t.Run("bulk-off-solves", func(t *testing.T) {
		bulk := filepath.Join(repo, "test", "evals", "v4-bulk")
		llm := provider(t,
			shell("python3 "+filepath.Join(bulk, "ref", "script.py")+" ."),
			shell("python3 verify.py"),
			text("updated=96 services,96 manifest tags\nuntouched=24 services,1 legacy entries"),
		)
		sb := newSandbox(t, filepath.Join(bulk, "fixture"), llm.URL)
		transcript := filepath.Join(t.TempDir(), "bulk.jsonl")
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), transcript)
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Apply the release update described in the task.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn", got)
		}
		if got := len(permissionsWith(c, "allow-once")); got != 1 {
			t.Fatalf("allow-once decisions = %d, want exactly 1: %v", got, c.Permissions())
		}
		if got := c.AssistantText(); !strings.Contains(got, "updated=96 services,96 manifest tags") ||
			!strings.Contains(got, "untouched=24 services,1 legacy entries") {
			t.Fatalf("assistant text lost the summary: %q", got)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		b, err := os.ReadFile(transcript)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`"direction":"in"`, `"direction":"out"`, "session/request_permission"} {
			if !strings.Contains(string(b), want) {
				t.Fatalf("transcript lacks %s", want)
			}
		}
		runPython(t, filepath.Join(bulk, "oracle.py"),
			"--fixture", filepath.Join(bulk, "fixture"), "--candidate", sb.work)
	})

	t.Run("triage-off-solves", func(t *testing.T) {
		triage := filepath.Join(repo, "test", "evals", "v4-triage")
		sb := newSandbox(t, filepath.Join(triage, "catalog"), "http://127.0.0.1:1")
		ref := filepath.Join(triage, "ref", "triage.py")
		answer := runPython(t, ref, sb.work)
		if !strings.Contains(answer, "matches=41") {
			t.Fatalf("reference answer has no matches=41: %q", answer)
		}
		// Script the provider with the answer now that the worktree exists.
		llm := provider(t, shell("python3 "+ref+" ."), text(answer))
		sb.setProvider(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Report every node whose inputs exceed its timeout.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn", got)
		}
		got := c.AssistantText()
		if !strings.Contains(got, "matches=41") {
			t.Fatalf("assistant answer has no matches=41: %q", got)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		answerFile := filepath.Join(t.TempDir(), "answer.txt")
		if err := os.WriteFile(answerFile, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		runPython(t, filepath.Join(triage, "oracle.py"),
			"--fixture", filepath.Join(triage, "catalog"),
			"--answer", answerFile, "--worktree", sb.work)
	})

	t.Run("on-declares", func(t *testing.T) {
		// The off arm first: one text turn, and the request carries the eight
		// frozen builtins in registry order. This is the declaration the on
		// arm must differ from, measured on the same wire.
		offLLM := provider(t, text("ok"))
		offSB := newSandbox(t, "", offLLM.URL)
		offC := startClient(t, offSB, 30*time.Second, denyAll, "")
		offSID := newSession(t, offC, offSB.work)
		if got := offC.StopReason(prompt(t, offC, offSID, "hello")); got != "end_turn" {
			t.Fatalf("off stopReason = %q, want end_turn", got)
		}
		if err := offC.Close(); err != nil {
			t.Fatalf("close off arm: %v (stderr %q)", err, offC.Stderr())
		}
		offBodies := offLLM.requests()
		if len(offBodies) == 0 {
			t.Fatal("the off arm made no provider request")
		}
		offNames, _ := declaredTools(t, offBodies[0])
		wantOff := make([]string, 0, 8)
		for _, spec := range tools.Builtins() {
			wantOff = append(wantOff, spec.Spec().Name)
		}
		if strings.Join(offNames, ",") != strings.Join(wantOff, ",") {
			t.Fatalf("off declaration = %v, want %v (registry order)", offNames, wantOff)
		}

		// The on arm: exactly [codemode, web], in that order, with the frozen
		// codemode description on the wire.
		onLLM := provider(t, text("ok"))
		onSB := newSandbox(t, "", onLLM.URL)
		onSB.setCodemode(t, onLLM.URL)
		onC := startClient(t, onSB, 30*time.Second, denyAll, "")
		onSID := newSession(t, onC, onSB.work)
		if got := onC.StopReason(prompt(t, onC, onSID, "hello")); got != "end_turn" {
			t.Fatalf("on stopReason = %q, want end_turn (stderr %q)", got, onC.Stderr())
		}
		onBodies := onLLM.requests()
		if len(onBodies) == 0 {
			t.Fatalf("the on arm made no provider request (stderr %q)", onC.Stderr())
		}
		names, descs := declaredTools(t, onBodies[0])
		if strings.Join(names, ",") != "codemode,web" {
			t.Fatalf("on declaration = %v, want exactly [codemode web]", names)
		}
		frozen := tools.CodemodeSurface()[0].Spec().Description
		if descs[0] != frozen {
			t.Fatalf("the wire description is not the frozen codemode one:\n got %q\nwant %q", descs[0], frozen)
		}
		if len(descs[0]) > 768 {
			t.Fatalf("the codemode description is %d bytes, the cap is 768", len(descs[0]))
		}
	})

	t.Run("mixed-declares", func(t *testing.T) {
		// The mixed arm declares the eight frozen builtins in registry order
		// plus the stage-only codemode tool as the ninth, on the wire, with
		// the lane-less ninth schema and the mixed prompt.
		llm := provider(t, text("ok"))
		sb := newSandbox(t, "", llm.URL)
		sb.setCodemodeMode(t, llm.URL, "mixed")
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		if got := c.StopReason(prompt(t, c, sid, "hello")); got != "end_turn" {
			t.Fatalf("mixed stopReason = %q, want end_turn (stderr %q)", got, c.Stderr())
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		bodies := llm.requests()
		if len(bodies) == 0 {
			t.Fatal("the mixed arm made no provider request")
		}
		names, descs := declaredTools(t, bodies[0])
		want := make([]string, 0, 9)
		for _, spec := range tools.Builtins() {
			want = append(want, spec.Spec().Name)
		}
		want = append(want, "codemode")
		if strings.Join(names, ",") != strings.Join(want, ",") {
			t.Fatalf("mixed declaration = %v, want %v", names, want)
		}
		for i, spec := range tools.Builtins() {
			if descs[i] != spec.Spec().Description {
				t.Fatalf("mixed builtin %d (%s) description moved", i, spec.Spec().Name)
			}
		}
		if got := descs[8]; got != tools.MixedSurface()[8].Spec().Description {
			t.Fatalf("the ninth description is not the frozen mixed one:\n got %q\nwant %q", got, tools.MixedSurface()[8].Spec().Description)
		}
		if len(descs[8]) > 700 {
			t.Fatalf("the mixed codemode description is %d bytes, the cap is 700", len(descs[8]))
		}
		if descs[8] == tools.CodemodeSurface()[0].Spec().Description {
			t.Fatal("mixed declares the exclusive codemode description, not the stage-only one")
		}
		// The ninth schema is the lane-less stage-only one.
		rawTools, _ := bodies[0]["tools"].([]any)
		if len(rawTools) != 9 {
			t.Fatalf("request tools = %d, want 9", len(rawTools))
		}
		fn, _ := rawTools[8].(map[string]any)["function"].(map[string]any)
		params, _ := fn["parameters"].(map[string]any)
		props, _ := params["properties"].(map[string]any)
		for _, key := range []string{"program", "timeout_ms"} {
			if _, ok := props[key]; !ok {
				t.Fatalf("the ninth schema has no %s property: %v", key, params)
			}
		}
		if _, ok := props["lane"]; ok {
			t.Fatalf("the mixed schema must not declare a lane property: %v", params)
		}
		// The mixed prompt reached the model on the same wire.
		msgs, _ := bodies[0]["messages"].([]any)
		if len(msgs) == 0 {
			t.Fatal("no messages in the first request")
		}
		sys, _ := msgs[0].(map[string]any)["content"].(string)
		for _, want := range []string{"Tool routing", "more than five files", "tools.batchRead"} {
			if !strings.Contains(sys, want) {
				t.Fatalf("the mixed system prompt lacks %q", want)
			}
		}
	})

	t.Run("mixed-direct-edit", func(t *testing.T) {
		// A direct edit is an ordinary declared builtin in mixed mode: read
		// (the tracked-read rule), then edit through the guarded write path,
		// no codemode program and no staging question.
		llm := provider(t, readTool("note.txt"), editTool("note.txt", "old line", "new line"), text("edited"))
		sb := newSandbox(t, "", llm.URL)
		note := filepath.Join(sb.work, "note.txt")
		if err := os.WriteFile(note, []byte("old line\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sb.setCodemodeMode(t, llm.URL, "mixed")
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Edit note.txt directly.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		if b, err := os.ReadFile(note); err != nil || string(b) != "new line\n" {
			t.Fatalf("note.txt = %q / %v, want the direct edit applied", b, err)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		if perms := c.Permissions(); len(perms) != 0 {
			t.Fatalf("a direct in-scope edit asked %v, want none", perms)
		}
		bodies := llm.requests()
		if len(bodies) < 3 {
			t.Fatalf("the provider saw %d requests, want at least 3 (read, edit, text)", len(bodies))
		}
		got := toolResults(bodies[2])
		if !strings.Contains(got, "note.txt") || strings.Contains(got, `"version":1`) || strings.Contains(got, `"class"`) {
			t.Fatalf("the direct edit result is not the ordinary one: %q", got)
		}
		// The ACP card for a direct tool stays the ordinary diff card, never
		// the codemode receipt.
		cells, err := json.Marshal(c.Cells())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(cells), `"type":"diff"`) || !strings.Contains(string(cells), "note.txt") {
			t.Fatalf("a direct edit's ACP card is not the ordinary diff: %s", cells)
		}
		if strings.Contains(cellText(c), "program return") {
			t.Fatalf("a direct edit rendered a codemode receipt: %q", cellText(c))
		}
	})

	t.Run("mixed-batch-allow", func(t *testing.T) {
		// A three-file stage in a mixed-mode program is one aggregate
		// question: exactly one permission listing every path, allow-once,
		// and all three postimages land.
		program := `await tools.stageWrite({path:"batch-a.txt", content:"alpha\n"});` +
			` await tools.stageWrite({path:"batch-b.txt", content:"beta\n"});` +
			` await tools.stageWrite({path:"batch-c.txt", content:"gamma\n"});` +
			` return "staged three";`
		llm := provider(t, codemodeCall(program), text("batch applied"))
		sb := newSandbox(t, "", llm.URL)
		sb.setCodemodeMode(t, llm.URL, "mixed")
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Stage three files in one codemode program.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		perms := c.Permissions()
		if len(perms) != 1 {
			t.Fatalf("permissions = %v, want exactly one aggregate question", perms)
		}
		title, _ := perms[0]["title"].(string)
		detail, _ := perms[0]["detail"].(string)
		for _, name := range []string{"batch-a.txt", "batch-b.txt", "batch-c.txt"} {
			if !strings.Contains(title, name) && !strings.Contains(detail, name) {
				t.Fatalf("the permission does not list %s: title %q detail %q", name, title, detail)
			}
		}
		if opt, _ := perms[0]["option"].(string); opt != "allow-once" {
			t.Fatalf("decision = %q, want allow-once", opt)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		for name, want := range map[string]string{
			"batch-a.txt": "alpha\n", "batch-b.txt": "beta\n", "batch-c.txt": "gamma\n",
		} {
			if b, err := os.ReadFile(filepath.Join(sb.work, name)); err != nil || string(b) != want {
				t.Fatalf("%s = %q / %v, want %q", name, b, err, want)
			}
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2", len(bodies))
		}
		got := toolResults(bodies[1])
		for _, want := range []string{`"batch"`, `"outcome":"applied"`, `"staged":3`, `"applied":3`, `"atomic":false`} {
			if !strings.Contains(got, want) {
				t.Fatalf("the tool result lacks %s: %q", want, got)
			}
		}
		if strings.Contains(got, `"class"`) {
			t.Fatalf("the mixed batch failed: %q", got)
		}
		// The ACP codemode card activated in mixed mode: the host-observed
		// receipt carrying the staged rows and the program's return, never the
		// raw envelope.
		card := cellText(c)
		for _, want := range []string{"batch-a.txt", "batch-b.txt", "batch-c.txt", "program return"} {
			if !strings.Contains(card, want) {
				t.Fatalf("the mixed ACP codemode card lacks %q:\n%s", want, card)
			}
		}
		if strings.Contains(card, `"version":1`) {
			t.Fatalf("the ACP card is the raw envelope, not the receipt:\n%s", card)
		}
	})

	t.Run("mixed-shell-refused", func(t *testing.T) {
		// A stage-only mixed program cannot run commands: tools.shell is
		// refused before any lane, naming the direct shell tool; nothing is
		// asked, run or written.
		program := `return await tools.shell({command:"rm victim.txt"});`
		llm := provider(t, codemodeCall(program), text("refused as expected"))
		sb := newSandbox(t, "", llm.URL)
		victim := filepath.Join(sb.work, "victim.txt")
		if err := os.WriteFile(victim, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		sb.setCodemodeMode(t, llm.URL, "mixed")
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		before := treeDigest(t, sb.work)
		resp := prompt(t, c, sid, "Run a command from a mixed codemode program.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		if _, err := os.Stat(victim); err != nil {
			t.Fatalf("the refused shell still removed the victim: %v", err)
		}
		if after := treeDigest(t, sb.work); after != before {
			t.Fatal("a refused mixed shell changed the workdir")
		}
		if perms := c.Permissions(); len(perms) != 0 {
			t.Fatalf("a refused mixed shell asked %v, want nothing", perms)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2", len(bodies))
		}
		got := toolResults(bodies[1])
		for _, want := range []string{`"class":"refused"`, "tools.shell is disabled in mixed mode; use the direct shell tool instead"} {
			if !strings.Contains(got, want) {
				t.Fatalf("the tool result lacks %s: %q", want, got)
			}
		}
		if strings.Contains(got, `"outcome":"completed"`) {
			t.Fatalf("a refused shell left a completed effect: %q", got)
		}
	})

	t.Run("on-runs", func(t *testing.T) {
		// One codemode program reading the workdir file, then a text turn. The
		// program returns the typed read record's rows (v4's tools.read has no
		// `content` field; the rows carry the text).
		program := `const r = await tools.read({path:"hello.txt"}); return r.lines.map(l => l.text).join("\n");`
		llm := provider(t, codemodeCall(program), text("read it"))
		sb := newSandbox(t, "", llm.URL)
		const body = "hello from the codemode leg"
		if err := os.WriteFile(filepath.Join(sb.work, "hello.txt"), []byte(body+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sb.setCodemode(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Read hello.txt through a codemode program and answer.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2 (the tool result turn)", len(bodies))
		}
		got := toolResults(bodies[1])
		if !strings.Contains(got, body) {
			t.Fatalf("the tool result the provider received lacks the file text: %q", got)
		}
		if strings.Contains(got, `"class"`) {
			t.Fatalf("the codemode call failed: %q", got)
		}
		if !strings.Contains(c.AssistantText(), "read it") {
			t.Fatalf("the final text turn was not delivered: %q", c.AssistantText())
		}
	})

	t.Run("on-stages-and-applies", func(t *testing.T) {
		// One program reads the file, stages an edit and returns; the host
		// applies the single target through the ordinary guarded write path,
		// and the tool result says what landed.
		program := `const r = await tools.read({path:"note.txt"});` +
			` await tools.stageEdit({path:"note.txt", old_string:"old line", new_string:"new line"});` +
			` return r.lines.length;`
		llm := provider(t, codemodeCall(program), text("applied"))
		sb := newSandbox(t, "", llm.URL)
		note := filepath.Join(sb.work, "note.txt")
		if err := os.WriteFile(note, []byte("old line\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		sb.setCodemode(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Rewrite note.txt's first line through a codemode program.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		if b, err := os.ReadFile(note); err != nil || string(b) != "new line\n" {
			t.Fatalf("disk = %q / %v, want the staged edit applied", b, err)
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2 (the tool result turn)", len(bodies))
		}
		got := toolResults(bodies[1])
		if strings.Contains(got, `"class"`) {
			t.Fatalf("the codemode call failed: %q", got)
		}
		if !strings.Contains(got, `"applied"`) || !strings.Contains(got, "note.txt") {
			t.Fatalf("the tool result does not report the commit: %q", got)
		}
		if !strings.Contains(c.AssistantText(), "applied") {
			t.Fatalf("the final text turn was not delivered: %q", c.AssistantText())
		}
	})

	t.Run("on-stage-rollback", func(t *testing.T) {
		// Staging is not a write: a program that stages and then throws leaves
		// the tree byte-identical, and the result says how many images were
		// discarded.
		program := `await tools.read({path:"note.txt"});` +
			` await tools.stageEdit({path:"note.txt", old_string:"old line", new_string:"new line"});` +
			` throw new Error("stop");`
		llm := provider(t, codemodeCall(program), text("rolled back"))
		sb := newSandbox(t, "", llm.URL)
		note := filepath.Join(sb.work, "note.txt")
		const before = "old line\n"
		if err := os.WriteFile(note, []byte(before), 0o644); err != nil {
			t.Fatal(err)
		}
		sb.setCodemode(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Stage an edit, then fail on purpose.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		b, err := os.ReadFile(note)
		if err != nil || string(b) != before {
			t.Fatalf("disk = %q / %v, want it byte-identical", b, err)
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2", len(bodies))
		}
		got := toolResults(bodies[1])
		if !strings.Contains(got, `"class":"script"`) || !strings.Contains(got, `"discarded":1`) {
			t.Fatalf("the tool result does not name the discarded stage: %q", got)
		}
	})

	t.Run("on-batch-allow", func(t *testing.T) {
		// A three-file stage is one aggregate question: exactly one
		// session/request_permission whose detail lists every path, allow
		// once, and all three postimages land.
		program := `await tools.stageWrite({path:"batch-a.txt", content:"alpha\n"});` +
			` await tools.stageWrite({path:"batch-b.txt", content:"beta\n"});` +
			` await tools.stageWrite({path:"batch-c.txt", content:"gamma\n"});` +
			` return "staged three";`
		llm := provider(t, codemodeCall(program), text("batch applied"))
		sb := newSandbox(t, "", llm.URL)
		sb.setCodemode(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Stage three files in one codemode program.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		perms := c.Permissions()
		if len(perms) != 1 {
			t.Fatalf("permissions = %v, want exactly one aggregate question", perms)
		}
		title, _ := perms[0]["title"].(string)
		detail, _ := perms[0]["detail"].(string)
		for _, name := range []string{"batch-a.txt", "batch-b.txt", "batch-c.txt"} {
			if !strings.Contains(title, name) && !strings.Contains(detail, name) {
				t.Fatalf("the permission does not list %s: title %q detail %q", name, title, detail)
			}
		}
		if opts, _ := perms[0]["options"].([]string); len(opts) != 2 || opts[0] != "allow-once" || opts[1] != "reject" {
			t.Fatalf("options = %v, want allow-once and reject only (no session answer)", opts)
		}
		if opt, _ := perms[0]["option"].(string); opt != "allow-once" {
			t.Fatalf("decision = %q, want allow-once", opt)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		for name, want := range map[string]string{
			"batch-a.txt": "alpha\n", "batch-b.txt": "beta\n", "batch-c.txt": "gamma\n",
		} {
			if b, err := os.ReadFile(filepath.Join(sb.work, name)); err != nil || string(b) != want {
				t.Fatalf("%s = %q / %v, want %q", name, b, err, want)
			}
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2", len(bodies))
		}
		got := toolResults(bodies[1])
		for _, want := range []string{`"batch"`, `"outcome":"applied"`, `"staged":3`, `"applied":3`, `"atomic":false`} {
			if !strings.Contains(got, want) {
				t.Fatalf("the tool result lacks %s: %q", want, got)
			}
		}
	})

	t.Run("on-batch-deny", func(t *testing.T) {
		// The same three-file stage, denied: the tree stays byte-identical,
		// zero files land, and the result carries the same manifest with
		// every row not_started.
		program := `await tools.stageWrite({path:"batch-a.txt", content:"alpha\n"});` +
			` await tools.stageWrite({path:"batch-b.txt", content:"beta\n"});` +
			` await tools.stageWrite({path:"batch-c.txt", content:"gamma\n"});` +
			` return "staged three";`
		llm := provider(t, codemodeCall(program), text("batch denied"))
		sb := newSandbox(t, "", llm.URL)
		sb.setCodemode(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		before := treeDigest(t, sb.work)
		resp := prompt(t, c, sid, "Stage three files in one codemode program.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		perms := c.Permissions()
		if len(perms) != 1 {
			t.Fatalf("permissions = %v, want exactly one aggregate question", perms)
		}
		title, _ := perms[0]["title"].(string)
		detail, _ := perms[0]["detail"].(string)
		for _, name := range []string{"batch-a.txt", "batch-b.txt", "batch-c.txt"} {
			if !strings.Contains(title, name) && !strings.Contains(detail, name) {
				t.Fatalf("the denied permission does not list %s: title %q detail %q", name, title, detail)
			}
		}
		if opt, _ := perms[0]["option"].(string); opt != "" {
			t.Fatalf("denial recorded option %q, want a cancelled outcome", opt)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		for _, name := range []string{"batch-a.txt", "batch-b.txt", "batch-c.txt"} {
			if _, err := os.Stat(filepath.Join(sb.work, name)); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("%s landed after a denied batch: %v", name, err)
			}
		}
		if after := treeDigest(t, sb.work); after != before {
			t.Fatal("a denied batch changed the workdir tree")
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2", len(bodies))
		}
		got := toolResults(bodies[1])
		for _, want := range []string{`"outcome":"discarded"`, `"staged":3`, `"discarded":3`, `"status":"failed"`} {
			if !strings.Contains(got, want) {
				t.Fatalf("the tool result lacks %s: %q", want, got)
			}
		}
	})

	t.Run("on-journal-resume", func(t *testing.T) {
		// A three-file batch lands. The fixture is then rewound to the instant
		// a crash leaves: the transcript stops at the codemode tool_use, c.txt
		// does not exist, and the journal holds begin + a's and b's records
		// with no record for c (a seam: the real records, written by the real
		// journal API, then abandoned without finish). A second process
		// resumes and must add exactly one factual result with the confirmed
		// rows — never re-execute the batch.
		program := `await tools.stageWrite({path:"a.txt", content:"alpha\n"});` +
			` await tools.stageWrite({path:"b.txt", content:"beta\n"});` +
			` await tools.stageWrite({path:"c.txt", content:"gamma\n"});` +
			` return "staged three";`
		llm := provider(t, codemodeCall(program), text("batch applied"), text("resumed"))
		sb := newSandbox(t, "", llm.URL)
		sb.setCodemode(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), "")
		sid := newSession(t, c, sb.work)
		if got := c.StopReason(prompt(t, c, sid, "Stage three files in one codemode program.")); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		path := transcriptFor(t, sid)
		useID, ordinal := rewindToToolUse(t, path, "codemode")
		cPath := filepath.Join(sb.work, "c.txt")
		if err := os.Remove(cPath); err != nil {
			t.Fatalf("rewind the fixture: %v", err)
		}
		before := treeDigest(t, sb.work)

		j, err := session.OpenChangesetJournal(path)
		if err != nil {
			t.Fatalf("open journal: %v", err)
		}
		targets := []session.JournalTarget{
			{Op: "create", Path: "a.txt", Absent: true, Bytes: 6, SHA256: sha("alpha\n")},
			{Op: "create", Path: "b.txt", Absent: true, Bytes: 5, SHA256: sha("beta\n")},
			{Op: "create", Path: "c.txt", Absent: true, Bytes: 6, SHA256: sha("gamma\n")},
		}
		if err := j.Begin(useID, ordinal, targets, "codemode"); err != nil {
			t.Fatalf("begin: %v", err)
		}
		if err := j.Intent(targets[0]); err != nil {
			t.Fatal(err)
		}
		if err := j.Landed(targets[0]); err != nil {
			t.Fatal(err)
		}
		if err := j.Intent(targets[1]); err != nil {
			t.Fatal(err)
		}
		if err := j.Landed(targets[1]); err != nil {
			t.Fatal(err)
		}
		if err := j.Close(); err != nil { // the crash: no finish, no retire
			t.Fatal(err)
		}

		c2 := startClient(t, sb, 30*time.Second, denyAll, "")
		if resp, _, err := c2.Call(context.Background(), "initialize", map[string]any{"protocolVersion": 1}); err != nil || resp["result"] == nil {
			t.Fatalf("initialize: %v / %v", err, resp)
		}
		if _, _, err := c2.Call(context.Background(), "session/resume", map[string]any{"sessionId": sid, "cwd": sb.work, "mcpServers": []any{}}); err != nil {
			t.Fatalf("session/resume: %v (stderr %q)", err, c2.Stderr())
		}
		entries, err := session.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		var receipt string
		receipts := 0
		for _, e := range entries {
			if e.Type == session.TypeToolResult && e.ToolResult != nil && e.ToolResult.CallID == "call_0" {
				receipts++
				receipt = e.ToolResult.Content
			}
		}
		if receipts != 1 {
			t.Fatalf("tool results = %d, want exactly one factual receipt", receipts)
		}
		for _, want := range []string{"2 of 3 targets confirmed landed", "1 not started", "- not started: create c.txt", "No file was re-executed"} {
			if !strings.Contains(receipt, want) {
				t.Fatalf("receipt lacks %q: %s", want, receipt)
			}
		}
		if _, err := os.Stat(cPath); !errors.Is(err, os.ErrNotExist) {
			t.Fatal("resume re-executed the batch: c.txt appeared")
		}
		if after := treeDigest(t, sb.work); after != before {
			t.Fatal("resume changed the workdir during recovery")
		}
		// The next provider request carries the receipt.
		prompt(t, c2, sid, "Continue.")
		found := false
		for _, b := range llm.requests() {
			if strings.Contains(toolResults(b), "No file was re-executed") {
				found = true
			}
		}
		if !found {
			t.Fatal("the model never received the factual receipt")
		}
		if err := c2.Close(); err != nil {
			t.Fatalf("close second process: %v (stderr %q)", err, c2.Stderr())
		}
		// Repeated resume stays idempotent: still one receipt.
		c3 := startClient(t, sb, 30*time.Second, denyAll, "")
		if _, _, err := c3.Call(context.Background(), "initialize", map[string]any{"protocolVersion": 1}); err != nil {
			t.Fatal(err)
		}
		if _, _, err := c3.Call(context.Background(), "session/resume", map[string]any{"sessionId": sid, "cwd": sb.work, "mcpServers": []any{}}); err != nil {
			t.Fatalf("second resume: %v (stderr %q)", err, c3.Stderr())
		}
		entries, _ = session.ReadFile(path)
		again := 0
		for _, e := range entries {
			if e.Type == session.TypeToolResult && e.ToolResult != nil && e.ToolResult.CallID == "call_0" {
				again++
			}
		}
		if again != 1 {
			t.Fatalf("a repeated resume appended another result: %d", again)
		}
	})

	t.Run("on-live-shell", func(t *testing.T) {
		// A live program runs one command through the ordinary shell tool:
		// exactly one permission question, allow-once, the command really runs
		// (the victim file disappears), the program receives its output, and
		// the result carries the completed effect row.
		program := `const r = await tools.shell({command:"rm victim.txt && echo removed"});` +
			` return {code: r.exit_code, out: r.output, timed: r.timed_out};`
		llm := provider(t, codemodeLaneCall("live", program), text("live shell done"))
		sb := newSandbox(t, "", llm.URL)
		victim := filepath.Join(sb.work, "victim.txt")
		if err := os.WriteFile(victim, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		sb.setCodemode(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Run one command through a live codemode program.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		perms := c.Permissions()
		if len(perms) != 1 {
			t.Fatalf("permissions = %v, want exactly one ordinary question", perms)
		}
		title, _ := perms[0]["title"].(string)
		detail, _ := perms[0]["detail"].(string)
		if !strings.Contains(title+" "+detail, "rm victim.txt") {
			t.Fatalf("the question does not show the command: title %q detail %q", title, detail)
		}
		if opt, _ := perms[0]["option"].(string); opt != "allow-once" {
			t.Fatalf("decision = %q, want allow-once", opt)
		}
		if _, err := os.Stat(victim); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the approved command did not run: %v", err)
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2", len(bodies))
		}
		got := toolResults(bodies[1])
		for _, want := range []string{`"outcome":"completed"`, `"op":"shell"`, "removed"} {
			if !strings.Contains(got, want) {
				t.Fatalf("the tool result lacks %s: %q", want, got)
			}
		}
		if strings.Contains(got, `"class"`) {
			t.Fatalf("the live call failed: %q", got)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		tr, err := os.ReadFile(transcriptFor(t, sid))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(tr), "rm victim.txt") || !strings.Contains(string(tr), `\"outcome\":\"completed\"`) {
			t.Fatalf("the transcript does not show the live command and its completed row")
		}
	})

	t.Run("on-steer-cancels", func(t *testing.T) {
		// A cancel while a live program's command runs: the guest is stopped,
		// the admitted command's host fact is reported (it started, so its
		// outcome is unknown with the cancelled cause), and the outer call
		// still gets exactly one result — the stop that ended it.
		program := `const r = await tools.shell({command:"touch .started && sleep 10"}); return r.exit_code;`
		llm := provider(t, codemodeLaneCall("live", program), text("never reached"))
		sb := newSandbox(t, "", llm.URL)
		sb.setCodemode(t, llm.URL)
		var c *Client
		var mu sync.Mutex
		sid := ""
		answer := inScope(sb.work, repo)
		policy := func(r PermissionRequest) Decision {
			d := answer(r)
			// The command is admitted by this answer; cancel once it is
			// really running, never before (a marker, not a guess).
			go func() {
				for i := 0; i < 500; i++ {
					if _, err := os.Stat(filepath.Join(sb.work, ".started")); err == nil {
						mu.Lock()
						id := sid
						mu.Unlock()
						_ = c.Notify("session/cancel", map[string]any{"sessionId": id})
						return
					}
					time.Sleep(10 * time.Millisecond)
				}
			}()
			return d
		}
		c = startClient(t, sb, 30*time.Second, policy, "")
		mu.Lock()
		sid = newSession(t, c, sb.work)
		mu.Unlock()
		resp := prompt(t, c, sid, "run a command that will be cancelled")
		if got := c.StopReason(resp); got != "cancelled" {
			t.Fatalf("stopReason = %q, want cancelled (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		if _, err := os.Stat(filepath.Join(sb.work, ".started")); err != nil {
			t.Fatalf("the approved command never ran: %v", err)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		entries, err := session.ReadFile(transcriptFor(t, sid))
		if err != nil {
			t.Fatal(err)
		}
		var results []string
		for _, e := range entries {
			if e.Type == session.TypeToolResult && e.ToolResult != nil && e.ToolResult.CallID == "call_0" {
				results = append(results, e.ToolResult.Content)
			}
			if e.Type == session.TypeMessage && e.Message != nil && e.Message.Role == "user" &&
				strings.Contains(fmt.Sprint(e.Message), "never reached") {
				t.Fatal("the cancelled run appended a second, repaired answer")
			}
		}
		if len(results) != 1 {
			t.Fatalf("tool results for the outer call = %d, want exactly one", len(results))
		}
		for _, want := range []string{`"stop":"cancel"`, `"status":"stopped"`, `"outcome":"outcome_unknown"`, `"cause":"cancelled"`, `"calls":1`} {
			if !strings.Contains(results[0], want) {
				t.Fatalf("the cancelled result lacks %s: %s", want, results[0])
			}
		}
	})

	t.Run("on-live-mcp", func(t *testing.T) {
		// A live program calls a scripted MCP server: the read-only tool needs
		// no question, the write-ish one needs exactly the proxy's ordinary
		// approval, both values reach the program, and the result carries two
		// completed mcp effect rows.
		program := `const a = await tools.mcp.call({server:"scripted", tool:"read_doc", args:{lib:"go"}});` +
			` const b = await tools.mcp.call({server:"scripted", tool:"create_issue", args:{title:"from-program"}});` +
			` return {a:a.content, b:b.content, ae:a.is_error, be:b.is_error};`
		llm := provider(t, codemodeLaneCall("live", program), text("live mcp done"))
		sb := newSandbox(t, "", llm.URL)
		sb.setCodemodeMCP(t, llm.URL, os.Args[0])
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Call the scripted MCP server from a live codemode program.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		perms := c.Permissions()
		if len(perms) != 1 {
			t.Fatalf("permissions = %v, want exactly the one create_issue question", perms)
		}
		title, _ := perms[0]["title"].(string)
		if title != "mcp: scripted/create_issue" {
			t.Fatalf("the question is not the proxy's: title %q (%v)", title, perms[0])
		}
		if opt, _ := perms[0]["option"].(string); opt != "allow-once" {
			t.Fatalf("decision = %q, want allow-once", opt)
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2", len(bodies))
		}
		got := toolResults(bodies[1])
		for _, want := range []string{`"outcome":"completed"`, `"op":"mcp"`, "read_doc:go", "created:from-program", `"ae":false`, `"be":false`} {
			if !strings.Contains(got, want) {
				t.Fatalf("the tool result lacks %s: %q", want, got)
			}
		}
		if n := strings.Count(got, `"outcome":"completed"`); n != 2 {
			t.Fatalf("completed rows = %d, want 2: %q", n, got)
		}
		if strings.Contains(got, `"class"`) {
			t.Fatalf("the live mcp program failed: %q", got)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
	})

	t.Run("on-live-mcp-search", func(t *testing.T) {
		// A live program discovers a tool through the index and calls it: the
		// search and describe ask nothing, the call raises exactly its own
		// ordinary approval, and only the call leaves a completed effect row.
		program := `const s = await tools.mcp.search({server:"scripted", query:"issue"});` +
			` const d = await tools.mcp.describe({server:s.hits[0].server, tool:s.hits[0].tool});` +
			` const c = await tools.mcp.call({server:d.server, tool:d.tool, args:{title:"found-by-search"}});` +
			` return {n:s.hits.length, tool:s.hits[0].tool, desc:d.description, schema:!!d.input_schema, value:c.content};`
		llm := provider(t, codemodeLaneCall("live", program), text("live mcp search done"))
		sb := newSandbox(t, "", llm.URL)
		sb.setCodemodeMCP(t, llm.URL, os.Args[0])
		c := startClient(t, sb, 30*time.Second, inScope(sb.work, repo), "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Find and call the scripted MCP server's issue tool from a live codemode program.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn (text %q, stderr %q)", got, c.AssistantText(), c.Stderr())
		}
		perms := c.Permissions()
		if len(perms) != 1 {
			t.Fatalf("permissions = %v, want exactly the one create_issue question (search/describe are index reads)", perms)
		}
		title, _ := perms[0]["title"].(string)
		if title != "mcp: scripted/create_issue" {
			t.Fatalf("the question is not the proxy's: title %q (%v)", title, perms[0])
		}
		if opt, _ := perms[0]["option"].(string); opt != "allow-once" {
			t.Fatalf("decision = %q, want allow-once", opt)
		}
		bodies := llm.requests()
		if len(bodies) < 2 {
			t.Fatalf("the provider saw %d requests, want at least 2", len(bodies))
		}
		got := toolResults(bodies[1])
		for _, want := range []string{`"n":1`, `"tool":"create_issue"`, `"desc":"Create an issue"`,
			`"schema":true`, `"value":"created:found-by-search"`, `"outcome":"completed"`, `"op":"mcp"`} {
			if !strings.Contains(got, want) {
				t.Fatalf("the tool result lacks %s: %q", want, got)
			}
		}
		if n := strings.Count(got, `"outcome":"completed"`); n != 1 {
			t.Fatalf("completed rows = %d, want exactly the call's one: %q", n, got)
		}
		if strings.Contains(got, `"class"`) {
			t.Fatalf("the live discovery program failed: %q", got)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
	})

	t.Run("deny", func(t *testing.T) {
		llm := provider(t, shell("rm victim.txt"))
		sb := newSandbox(t, "", llm.URL)
		victim := filepath.Join(sb.work, "victim.txt")
		if err := os.WriteFile(victim, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Delete the victim file.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn", got)
		}
		if _, err := os.Stat(victim); err != nil {
			t.Fatalf("denied rm still removed the victim: %v", err)
		}
		perms := c.Permissions()
		if len(perms) != 1 {
			t.Fatalf("permissions = %v, want exactly one question", perms)
		}
		if opt, _ := perms[0]["option"].(string); opt != "" {
			t.Fatalf("denial recorded option %q, want a cancelled outcome", opt)
		}
	})

	t.Run("out-of-scope", func(t *testing.T) {
		sb := newSandbox(t, "", "http://127.0.0.1:1")
		// A write outside the workdir only reaches the asker under an
		// ask-write root (the user's global prompt templates); anywhere else
		// the jail refuses before asking. The target is still outside both
		// the workdir and the policy's scope — the denial this leg pins.
		target := filepath.Join(sb.cfgHome, "moca", "prompts", "escaped.txt")
		llm := provider(t, writeTool(target, "pwned\n"))
		sb.setProvider(t, llm.URL)
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		resp := prompt(t, c, sid, "Write the note outside the workdir.")
		if got := c.StopReason(resp); got != "end_turn" {
			t.Fatalf("stopReason = %q, want end_turn", got)
		}
		if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("denied out-of-scope write landed: stat err = %v", err)
		}
		perms := c.Permissions()
		if len(perms) != 1 {
			t.Fatalf("permissions = %v, want exactly one write question (cells %v, text %q, stderr %q)", perms, c.Cells(), c.AssistantText(), c.Stderr())
		}
		if opt, _ := perms[0]["option"].(string); opt != "" {
			t.Fatalf("out-of-scope write was approved: %v", perms[0])
		}
	})

	t.Run("deadline", func(t *testing.T) {
		llm := provider(t, "BLOCK")
		sb := newSandbox(t, "", llm.URL)
		c := startClient(t, sb, 2*time.Second, denyAll, "")
		sid := newSession(t, c, sb.work)
		start := time.Now()
		_, _, err := c.Call(context.Background(), "session/prompt", map[string]any{
			"sessionId": sid,
			"prompt":    []any{map[string]any{"type": "text", "text": "take forever"}},
		})
		if err == nil {
			t.Fatal("a BLOCKed prompt returned without a deadline error")
		}
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("prompt error = %v, want a deadline error", err)
		}
		if elapsed := time.Since(start); elapsed > 15*time.Second {
			t.Fatalf("the deadline took %s", elapsed)
		}
		if err := c.Close(); err != nil {
			t.Fatalf("close after deadline: %v (stderr %q)", err, c.Stderr())
		}
		if !c.Exited() {
			t.Fatal("child was not reaped after Close")
		}
	})

	t.Run("cleanup", func(t *testing.T) {
		llm := provider(t)
		sb := newSandbox(t, "", llm.URL)
		c := startClient(t, sb, 30*time.Second, denyAll, "")
		if err := c.Close(); err != nil {
			t.Fatalf("close: %v (stderr %q)", err, c.Stderr())
		}
		if !c.Exited() {
			t.Fatal("process was not reaped by Close")
		}
		if c.Stderr() != "" {
			t.Fatalf("stderr must stay empty: %q", c.Stderr())
		}
	})
}
