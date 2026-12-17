package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

func newProxy(t *testing.T, approve []string) *ProxyTool {
	s := fakeServer("")
	s.Approve = approve
	servers := map[string]config.MCPServer{"docs": s}
	ix, _ := LoadIndex(filepath.Join(t.TempDir(), "ix.json"))
	m := NewManager(servers, time.Minute, ix, Options{BaseEnv: os.Environ()})
	t.Cleanup(m.Close)
	return NewTool(m, servers)
}

func runP(p *ProxyTool, env *tools.Env, args map[string]any) tools.Result {
	b, _ := json.Marshal(args)
	return p.Run(context.Background(), env, b)
}

func TestProxySpecFrozen(t *testing.T) {
	a, _ := json.Marshal(newProxy(t, nil).Spec())
	b, _ := json.Marshal(tools.MCPSpec())
	if string(a) != string(b) {
		t.Fatal("proxy must return the frozen schema")
	}
}

func TestProxySearchDescribeCall(t *testing.T) {
	p := newProxy(t, nil)
	env := &tools.Env{}
	r := runP(p, env, map[string]any{"action": "search", "query": "documentation"})
	if !strings.Contains(r.Content, "docs/read_doc — Read library documentation") {
		t.Fatal(r.Content)
	}
	r = runP(p, env, map[string]any{"action": "describe", "server": "docs", "tool": "read_doc"})
	if !strings.Contains(r.Content, `"lib"`) || !strings.Contains(r.Content, "readOnly=true") {
		t.Fatal(r.Content)
	}
	r = runP(p, env, map[string]any{"action": "call", "server": "docs", "tool": "read_doc", "args": map[string]any{"lib": "go"}})
	if r.IsError || !strings.Contains(r.Content, "read_doc(map[lib:go])") || !strings.Contains(r.Content, "[image omitted]") {
		t.Fatal(r)
	}
}

// The codemode guest's discovery surface is the proxy's own search/describe
// index read: the same manager, the same miss text, no approval question, and
// exactly one cold-start pause that a warm hit does not repeat.
func TestProxyIndexSurfaceServesTheGuest(t *testing.T) {
	p := newProxy(t, nil)
	// The index surface takes no env and no asker: an index read cannot ask.
	clk := &pauseClock{}
	ctx := tools.WithActiveClock(context.Background(), clk)
	hits, err := p.SearchIndex(ctx, "", "documentation")
	if err != nil || len(hits) != 1 || hits[0].Server != "docs" || hits[0].Tool != "read_doc" ||
		!strings.Contains(hits[0].Description, "library documentation") {
		t.Fatalf("cold search = %+v / %v", hits, err)
	}
	if clk.count() != 1 {
		t.Fatalf("cold search pauses = %d, want exactly 1", clk.count())
	}
	if hits, err := p.SearchIndex(ctx, "", "documentation"); err != nil || len(hits) != 1 || clk.count() != 1 {
		t.Fatalf("warm search = %+v / %v / pauses %d, want a hit and no second pause", hits, err, clk.count())
	}

	info, err := p.DescribeIndex(context.Background(), "docs", "read_doc")
	if err != nil || info.Server != "docs" || info.Tool != "read_doc" || !strings.Contains(string(info.InputSchema), `"lib"`) {
		t.Fatalf("describe = %+v / %v", info, err)
	}
	_, err = p.DescribeIndex(context.Background(), "docs", "nope")
	var ie *tools.MCPIndexError
	if !errors.As(err, &ie) || ie.Class != "invalid_args" || ie.Message != `server docs has no tool "nope"; use action=search` {
		t.Fatalf("unknown tool = %v, want the manager's own invalid_args text", err)
	}
	_, err = p.SearchIndex(context.Background(), "zzz", "x")
	if !errors.As(err, &ie) || ie.Class != "invalid_args" || !strings.Contains(ie.Message, `unknown MCP server "zzz" (configured: docs)`) {
		t.Fatalf("unknown server = %v, want the manager's configured list", err)
	}
}

func TestProxyGating(t *testing.T) {
	p := newProxy(t, nil)
	r := runP(p, &tools.Env{}, map[string]any{"action": "call", "server": "docs", "tool": "create_issue"})
	if !r.IsError || !strings.Contains(r.Content, "mcp.servers.docs.approve") {
		t.Fatal("non-read-only refused without asker (-p)", r.Content)
	}
	var asked []tools.Question
	env := &tools.Env{Ask: func(_ context.Context, q tools.Question) tools.Answer {
		asked = append(asked, q)
		return tools.AllowAlways
	}}
	if r := runP(p, env, map[string]any{"action": "call", "server": "docs", "tool": "create_issue"}); r.IsError {
		t.Fatal(r.Content)
	}
	runP(p, env, map[string]any{"action": "call", "server": "docs", "tool": "create_issue"})
	if len(asked) != 1 || asked[0].Kind != "mcp" || asked[0].Subject != "docs/create_issue" {
		t.Fatal("allow-always sticks for the session", asked)
	}
	if r := runP(newProxy(t, []string{"*"}), &tools.Env{}, map[string]any{"action": "call", "server": "docs", "tool": "create_issue"}); r.IsError {
		t.Fatal(`approve ["*"] trusts the server`)
	}
	if r := runP(newProxy(t, nil), &tools.Env{Ask: tools.AutoAllow}, map[string]any{"action": "call", "server": "docs", "tool": "create_issue"}); r.IsError {
		t.Fatal("yolo (AutoAllow asker) runs non-read-only tools without asking")
	}
	// AllowSession sticks for the session too, through the proxy's own
	// session map (the agent's wrapper remembers the question as well).
	p2 := newProxy(t, nil)
	sessionAsks := 0
	envS := &tools.Env{Ask: func(_ context.Context, _ tools.Question) tools.Answer {
		sessionAsks++
		return tools.AllowSession
	}}
	for i := 0; i < 2; i++ {
		if r := runP(p2, envS, map[string]any{"action": "call", "server": "docs", "tool": "create_issue"}); r.IsError {
			t.Fatalf("call %d: %s", i, r.Content)
		}
	}
	if sessionAsks != 1 {
		t.Fatalf("allow-for-this-session must stick, asked %d times", sessionAsks)
	}
}

// An Answer this build does not know must refuse, as it does in the shell
// tool: the gate tested only `case Deny`, so an out-of-range value fell out
// of the switch and ran a non-read-only server tool unapproved.
func TestProxyUnrecognisedAnswerRefuses(t *testing.T) {
	p := newProxy(t, nil)
	env := &tools.Env{Ask: func(context.Context, tools.Question) tools.Answer { return tools.Answer(99) }}
	r := runP(p, env, map[string]any{"action": "call", "server": "docs", "tool": "create_issue"})
	if !r.IsError || !strings.Contains(r.Content, "refused") {
		t.Fatalf("an unrecognised answer must refuse, got %+v", r)
	}
	if p.Allowed("docs", "create_issue", Annotations{}) {
		t.Fatal("nothing may be remembered from an unrecognised answer")
	}
}

func TestProxyArgErrors(t *testing.T) {
	p := newProxy(t, nil)
	if r := runP(p, &tools.Env{}, map[string]any{"action": "describe", "server": "docs"}); !r.IsError || !strings.Contains(r.Content, "tool") {
		t.Fatal(r.Content)
	}
	if r := runP(p, &tools.Env{}, map[string]any{"action": "search", "server": "zzz"}); !r.IsError || !strings.Contains(r.Content, "configured: docs") {
		t.Fatal(r.Content)
	}
}

func TestCutRunesSafe(t *testing.T) {
	if got := cutRunes("hello", 10); got != "hello" {
		t.Fatal(got)
	}
	if got := cutRunes("é"+strings.Repeat("x", 200), 1); got != "" {
		t.Fatalf("a cut inside a rune must back off: %q", got)
	}
	if got := cutRunes("日本語", 4); got != "日" {
		t.Fatalf("%q", got)
	}
}

// A long multibyte description must not be cut mid-rune in search output
// (pass-1 L4 / pass-2 L3).
func TestProxySearchDescriptionRuneSafe(t *testing.T) {
	s := fakeServer("")
	servers := map[string]config.MCPServer{"docs": s}
	ix, _ := LoadIndex(filepath.Join(t.TempDir(), "ix.json"))
	ix.Put("docs", ConfigHash(s), []Tool{{Name: "read_doc", Description: strings.Repeat("é", 100) + strings.Repeat("x", 100)}})
	m := NewManager(servers, time.Minute, ix, Options{BaseEnv: os.Environ()})
	t.Cleanup(m.Close)
	p := NewTool(m, servers)
	r := runP(p, &tools.Env{}, map[string]any{"action": "search"})
	if r.IsError || !utf8.ValidString(r.Content) || !strings.Contains(r.Content, "...") {
		t.Fatalf("search output must stay valid UTF-8 and truncate: %q", r.Content)
	}
}

// reportMCP runs one proxy call with a host-fact sink and returns both.
func reportMCP(t *testing.T, p *ProxyTool, env *tools.Env, args map[string]any) (tools.Result, tools.MCPFact) {
	t.Helper()
	var got tools.MCPFact
	ctx := tools.WithMCPFact(context.Background(), func(f tools.MCPFact) { got = f })
	b, _ := json.Marshal(args)
	return p.Run(ctx, env, b), got
}

// The proxy's host fact is the one a nested live lane records: completed when
// the server answered, refused when the proxy's own gate refused, and
// not_started when tools/call was never sent.
func TestProxyReportsTheCallHostFact(t *testing.T) {
	p := newProxy(t, nil)
	env := &tools.Env{}
	r, f := reportMCP(t, p, env, map[string]any{"action": "call", "server": "docs", "tool": "read_doc"})
	if r.IsError || f.Outcome != tools.EffectCompleted {
		t.Fatalf("read-only: result %+v fact %+v", r, f)
	}
	r, f = reportMCP(t, p, env, map[string]any{"action": "call", "server": "docs", "tool": "create_issue"})
	if !r.IsError || f.Outcome != tools.EffectRefused {
		t.Fatalf("refused: result %+v fact %+v", r, f)
	}
	r, f = reportMCP(t, p, env, map[string]any{"action": "call", "server": "docs", "tool": "nope"})
	if !r.IsError || f.Outcome != tools.EffectNotStarted {
		t.Fatalf("unknown tool: result %+v fact %+v", r, f)
	}
	// The fact follows the call, not the proxy's lifetime: a second read-only
	// call reports completed again.
	r, f = reportMCP(t, p, env, map[string]any{"action": "call", "server": "docs", "tool": "read_doc"})
	if r.IsError || f.Outcome != tools.EffectCompleted {
		t.Fatalf("second read-only: result %+v fact %+v", r, f)
	}
}

// A call stopped on the manager's own deadline may have executed: the fact is
// outcome_unknown with cause timeout, not a not-started refusal.
func TestProxyReportsACallTimeoutAsUnknown(t *testing.T) {
	skipWindows(t)
	s := fakeServer("hangcall")
	servers := map[string]config.MCPServer{"docs": s}
	ix, _ := LoadIndex(filepath.Join(t.TempDir(), "ix.json"))
	m := NewManager(servers, time.Minute, ix, Options{BaseEnv: os.Environ(), CallTimeout: 200 * time.Millisecond})
	t.Cleanup(m.Close)
	r, f := reportMCP(t, NewTool(m, servers), &tools.Env{}, map[string]any{"action": "call", "server": "docs", "tool": "read_doc"})
	if !r.IsError || !strings.Contains(r.Content, "did not answer within") {
		t.Fatalf("result = %+v", r)
	}
	if f.Outcome != tools.EffectUnknown || f.Cause != "timeout" {
		t.Fatalf("fact = %+v, want outcome_unknown + timeout", f)
	}
}

// directJournal is the structural tools.Journal the direct proxy call writes
// through in P6b; it records the phases and can fail one.
type directJournal struct {
	live    int
	effects []string
	failAt  string
}

func (d *directJournal) Begin(tools.JournalBatch) error   { return nil }
func (d *directJournal) Intent(tools.JournalTarget) error { return nil }
func (d *directJournal) Landed(tools.JournalTarget) error { return nil }
func (d *directJournal) Abort(string) error               { return nil }
func (d *directJournal) BeginLive() error {
	if d.failAt == "live" {
		return errors.New("injected journal failure")
	}
	d.live++
	return nil
}
func (d *directJournal) EffectIntent(e tools.JournalEffect) error {
	if d.failAt == "intent" {
		return errors.New("injected journal failure")
	}
	d.effects = append(d.effects, fmt.Sprintf("intent:%d:%s", e.Seq, e.Op))
	return nil
}
func (d *directJournal) EffectOutcome(e tools.JournalEffect, outcome, cause string) error {
	d.effects = append(d.effects, fmt.Sprintf("outcome:%d:%s:%s:%s", e.Seq, e.Op, outcome, cause))
	return nil
}

// A direct action=call is journaled as one content-free effect: the intent is
// recorded before dispatch and the host's completed outcome after. An index
// read and a policy refusal are not effects and record nothing.
func TestProxyDirectCallJournalsTheEffect(t *testing.T) {
	p := newProxy(t, nil)
	// The identity is bound by the real Registry.Run, exactly as the agent
	// wires a direct call — one identity mechanism, not a test-only one.
	reg := tools.NewRegistry(p)
	env := &tools.Env{Effect: tools.EffectIdentity{Session: "s", Entry: "use-1", Ordinal: 0}}
	j := &directJournal{}
	env.Journal, env.JournalRequired = j, true
	call := func(args map[string]any) tools.Result {
		b, _ := json.Marshal(args)
		return reg.Run(context.Background(), env, llm.ToolCall{ID: "call_0", Name: "mcp", Input: b})
	}
	if r := call(map[string]any{"action": "call", "server": "docs", "tool": "read_doc", "args": map[string]any{"lib": "go"}}); r.IsError {
		t.Fatalf("read_doc: %s", r.Content)
	}
	if got, want := strings.Join(j.effects, ","), "intent:1:mcp,outcome:1:mcp:completed:"; got != want || j.live != 1 {
		t.Fatalf("journal phases = %q (begins %d), want %q", got, j.live, want)
	}
	// An index read is not an effect.
	j.live, j.effects = 0, nil
	if r := call(map[string]any{"action": "search", "query": "documentation"}); r.IsError {
		t.Fatalf("search: %s", r.Content)
	}
	if j.live != 0 || len(j.effects) != 0 {
		t.Fatalf("an index read was journaled: %+v", j)
	}
	// A refused call was never admitted: no journal record either.
	if r := call(map[string]any{"action": "call", "server": "docs", "tool": "create_issue"}); !r.IsError {
		t.Fatal("create_issue must refuse without an asker")
	}
	if j.live != 0 || len(j.effects) != 0 {
		t.Fatalf("a refused call was journaled: %+v", j)
	}
}

// A required journal that cannot record the intent refuses the MCP call
// before it reaches the server.
func TestProxyDirectCallRefusesWhenTheJournalCannotRecordIntent(t *testing.T) {
	p := newProxy(t, nil)
	reg := tools.NewRegistry(p)
	env := &tools.Env{Effect: tools.EffectIdentity{Session: "s", Entry: "use-1", Ordinal: 0}}
	j := &directJournal{failAt: "intent"}
	env.Journal, env.JournalRequired = j, true
	b, _ := json.Marshal(map[string]any{"action": "call", "server": "docs", "tool": "read_doc"})
	r := reg.Run(context.Background(), env, llm.ToolCall{ID: "call_0", Name: "mcp", Input: b})
	if !r.IsError || !strings.Contains(r.Content, "intent") {
		t.Fatalf("result = %q, want the journal-intent refusal", r.Content)
	}
}

// L-7: tools.MCPBeforeDispatch runs after Describe and user approval, and
// immediately before p.m.Call. When it returns an error, the proxy sets
// EffectRefused and returns an error without dispatching tools/call.
func TestProxyMCPBeforeDispatchHook(t *testing.T) {
	skipWindows(t)
	// Use crashcall so if p.m.Call were ever dispatched, the subprocess would
	// crash and return a transport error instead of our hook refusal.
	s := fakeServer("crashcall")
	servers := map[string]config.MCPServer{"docs": s}
	ix, _ := LoadIndex(filepath.Join(t.TempDir(), "ix.json"))
	m := NewManager(servers, time.Minute, ix, Options{BaseEnv: os.Environ()})
	t.Cleanup(m.Close)
	p := NewTool(m, servers)

	// 1. User denies -> hook must NOT be called.
	hookCalls := 0
	var gotFact tools.MCPFact
	ctx := tools.WithMCPFact(context.Background(), func(f tools.MCPFact) { gotFact = f })
	ctx = tools.WithMCPBeforeDispatch(ctx, func() error {
		hookCalls++
		return errors.New("refused: pre-dispatch hook")
	})
	b, _ := json.Marshal(map[string]any{"action": "call", "server": "docs", "tool": "create_issue"})
	r := p.Run(ctx, &tools.Env{Ask: func(context.Context, tools.Question) tools.Answer { return tools.Deny }}, b)
	if !r.IsError || hookCalls != 0 || gotFact.Outcome != tools.EffectRefused {
		t.Fatalf("denied call: hookCalls=%d fact=%+v res=%+v", hookCalls, gotFact, r)
	}

	// 2. User approves -> hook runs, returns error -> refused without calling p.m.Call.
	r = p.Run(ctx, &tools.Env{Ask: func(context.Context, tools.Question) tools.Answer { return tools.AllowOnce }}, b)
	if !r.IsError || hookCalls != 1 || gotFact.Outcome != tools.EffectRefused || !strings.Contains(r.Content, "pre-dispatch hook") {
		t.Fatalf("hook error: hookCalls=%d fact=%+v res=%+v", hookCalls, gotFact, r)
	}
	// Server is still running (crashcall was never invoked).
	if len(m.Running()) != 1 {
		t.Fatalf("p.m.Call was dispatched despite hook refusal (running=%v)", m.Running())
	}
}
