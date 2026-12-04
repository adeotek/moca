//go:build !windows

package tools

// This suite lives on the live lane's real shell calls (liveEnv, shell_test.go),
// which is POSIX-shaped; the windows-tagged set is the shell containment
// contract, not the live lane.
//
// MCP discovery inside a codemode program (P6a): tools.mcp.search and
// tools.mcp.describe read the proxy's index in the live lane, ask no approval
// question, touch no effect journal, and let the manager's own cold-start
// handshake be the only clock pause. Hermetic: the real reactor, a fake index
// proxy, no network.

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"
)

// fakeMCPIndex is the live lane's MCP proxy in these tests: it serves the
// proxy's index operations and reports what it was asked. Run is present only
// because Env.MCP is an MCPProxy; discovery must never reach it.
type fakeMCPIndex struct {
	mu       sync.Mutex
	runs     int
	lookups  []string
	pauses   int
	cold     bool
	coldWait time.Duration
	hits     []MCPHit
	info     MCPToolInfo
	err      error
	describe func(server, tool string) (MCPToolInfo, error)
}

func (f *fakeMCPIndex) Run(context.Context, *Env, json.RawMessage) Result {
	f.mu.Lock()
	f.runs++
	f.mu.Unlock()
	return Result{Content: "an MCP call was not expected", IsError: true}
}

func (f *fakeMCPIndex) SearchIndex(ctx context.Context, server, query string) ([]MCPHit, error) {
	f.mu.Lock()
	f.lookups = append(f.lookups, "search:"+server+":"+query)
	cold, wait := f.cold, f.coldWait
	f.cold = false
	hits, err := append([]MCPHit(nil), f.hits...), f.err
	f.mu.Unlock()
	if cold {
		// What the manager's cold ensure→start does: suspend the budget for
		// the handshake alone, then resume it.
		resume := PauseActiveClock(ctx)
		f.mu.Lock()
		f.pauses++
		f.mu.Unlock()
		time.Sleep(wait)
		resume()
	}
	return hits, err
}

func (f *fakeMCPIndex) DescribeIndex(_ context.Context, server, tool string) (MCPToolInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.lookups = append(f.lookups, "describe:"+server+":"+tool)
	if f.describe != nil {
		return f.describe(server, tool)
	}
	return f.info, f.err
}

func (f *fakeMCPIndex) counts() (runs, pauses, lookups int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.runs, f.pauses, len(f.lookups)
}

// A warm search returns the index's hits as typed records and pauses nothing:
// discovery is a read, not an effect.
func TestLiveMCPSearchReturnsTheIndexHits(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCPIndex{hits: []MCPHit{{Server: "docs", Tool: "read_doc", Description: "Read a document"}}}
	env.MCP = proxy
	j := env.Journal.(*liveJournal)
	r := liveRun(t, env, `const r = await tools.mcp.search({query:"doc"}); return {n:r.hits.length, s:r.hits[0].server, t:r.hits[0].tool, d:r.hits[0].description};`)
	if r.IsError {
		t.Fatalf("live search: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"n":1`) || !strings.Contains(string(out.Value), `"s":"docs"`) ||
		!strings.Contains(string(out.Value), `"t":"read_doc"`) || !strings.Contains(string(out.Value), `"d":"Read a document"`) {
		t.Fatalf("guest value = %s", out.Value)
	}
	if runs, pauses, lookups := proxy.counts(); runs != 0 || pauses != 0 || lookups != 1 {
		t.Fatalf("runs/pauses/lookups = %d/%d/%d, want 0/0/1", runs, pauses, lookups)
	}
	if len(out.Effects) != 0 || len(j.calls) != 0 {
		t.Fatalf("an index read produced effects %+v / journal %v", out.Effects, j.calls)
	}
}

// A cold search suspends the program's budget for the handshake exactly once;
// the second, warm search neither pauses again nor loses its hits.
func TestLiveMCPSearchColdStartPausesOnceAndReturns(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCPIndex{
		hits:     []MCPHit{{Server: "docs", Tool: "read_doc", Description: "Read a document"}},
		cold:     true,
		coldWait: 1200 * time.Millisecond, // longer than the 1 s minimum budget
	}
	env.MCP = proxy
	r := liveRun(t, env, `const a = await tools.mcp.search({query:"doc"});`+
		` const b = await tools.mcp.search({query:"read"});`+
		` return {a:a.hits.length, b:b.hits.length, t:a.hits[0].tool};`, map[string]any{"timeout_ms": 1000})
	if r.IsError {
		t.Fatalf("the paused handshake still tripped the budget: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"a":1`) || !strings.Contains(string(out.Value), `"b":1`) ||
		!strings.Contains(string(out.Value), `"t":"read_doc"`) {
		t.Fatalf("guest value = %s", out.Value)
	}
	if runs, pauses, lookups := proxy.counts(); runs != 0 || pauses != 1 || lookups != 2 {
		t.Fatalf("runs/pauses/lookups = %d/%d/%d, want 0/1/2 (one cold pause, never a second)", runs, pauses, lookups)
	}
}

// Discovery never asks: search and describe are index reads, so the asker is
// not called even though the live lane installed its pausing wrapper.
func TestLiveMCPDiscoveryAsksNoQuestion(t *testing.T) {
	env, _ := liveEnv(t)
	var asked int
	env.Ask = func(context.Context, Question) Answer {
		asked++
		return Deny
	}
	proxy := &fakeMCPIndex{
		hits: []MCPHit{{Server: "docs", Tool: "read_doc", Description: "Read a document"}},
		info: MCPToolInfo{Server: "docs", Tool: "read_doc", Description: "Read a document",
			InputSchema: json.RawMessage(`{"type":"object"}`)},
	}
	env.MCP = proxy
	r := liveRun(t, env, `const s = await tools.mcp.search({query:"doc"});`+
		` const d = await tools.mcp.describe({server:s.hits[0].server, tool:s.hits[0].tool});`+
		` return {n:s.hits.length, desc:d.description, schema:d.input_schema.type};`)
	if r.IsError {
		t.Fatalf("live discovery: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"n":1`) || !strings.Contains(string(out.Value), `"desc":"Read a document"`) ||
		!strings.Contains(string(out.Value), `"schema":"object"`) {
		t.Fatalf("guest value = %s", out.Value)
	}
	if asked != 0 {
		t.Fatalf("discovery asked %d approval question(s), want 0", asked)
	}
	if _, _, lookups := proxy.counts(); lookups != 2 {
		t.Fatalf("lookups = %d, want search then describe", lookups)
	}
}

// A one-character query is refused by the live lane before the proxy is
// touched, and the refusal names the minimum.
func TestLiveMCPSearchRefusesAShortQuery(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCPIndex{hits: []MCPHit{{Server: "docs", Tool: "read_doc"}}}
	env.MCP = proxy
	r := liveRun(t, env, `let c="", m=""; try { await tools.mcp.search({query:"x"}); } catch(e) { c=e.class; m=e.message; } return {c:c, m:m};`)
	if r.IsError {
		t.Fatalf("the program caught the refusal: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"c":"invalid_args"`) ||
		!strings.Contains(string(out.Value), "at least 2 characters") {
		t.Fatalf("guest value = %s, want invalid_args naming the minimum", out.Value)
	}
	if _, _, lookups := proxy.counts(); lookups != 0 {
		t.Fatalf("a refused query reached the index %d time(s)", lookups)
	}
}

// Describe returns the published schema, and an unknown tool carries the
// manager's own message (the `use action=search` remedy) unchanged.
func TestLiveMCPDescribeReturnsTheSchemaAndTheProxyMessage(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCPIndex{describe: func(server, tool string) (MCPToolInfo, error) {
		if tool == "nope" {
			return MCPToolInfo{}, &MCPIndexError{Class: "invalid_args",
				Message: `server docs has no tool "nope"; use action=search`}
		}
		return MCPToolInfo{Server: server, Tool: tool, Description: "Read a document",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"lib":{"type":"string"}}}`)}, nil
	}}
	env.MCP = proxy
	r := liveRun(t, env, `const d = await tools.mcp.describe({server:"docs", tool:"read_doc"});`+
		` let c="", m=""; try { await tools.mcp.describe({server:"docs", tool:"nope"}); } catch(e) { c=e.class; m=e.message; }`+
		` return {schema:d.input_schema, c:c, m:m};`)
	if r.IsError {
		t.Fatalf("live describe: %s", r.Content)
	}
	out := decodeLive(t, r)
	if !strings.Contains(string(out.Value), `"schema":{"type":"object","properties":{"lib":{"type":"string"}}}`) {
		t.Fatalf("the schema did not reach the program: %s", out.Value)
	}
	if !strings.Contains(string(out.Value), `"c":"invalid_args"`) ||
		!strings.Contains(string(out.Value), `server docs has no tool \"nope\"; use action=search`) {
		t.Fatalf("the proxy's unknown-tool text was not reused: %s", out.Value)
	}
}

// Search bounds: at most 20 hits, every description within 240 bytes and
// still valid UTF-8 even when the clip lands mid-rune.
func TestLiveMCPSearchBoundsHitsAndClipsDescriptions(t *testing.T) {
	env, _ := liveEnv(t)
	hits := make([]MCPHit, 0, 25)
	for i := 0; i < 25; i++ {
		hits = append(hits, MCPHit{Server: "docs", Tool: "t", Description: strings.Repeat("é", 200)})
	}
	env.MCP = &fakeMCPIndex{hits: hits}
	r := liveRun(t, env, `return await tools.mcp.search({query:"doc"});`)
	if r.IsError {
		t.Fatalf("live search: %s", r.Content)
	}
	out := decodeLive(t, r)
	var got struct {
		Hits []MCPHit `json:"hits"`
	}
	if err := json.Unmarshal(out.Value, &got); err != nil {
		t.Fatalf("value is not {hits:[…]}: %v (%s)", err, out.Value)
	}
	if len(got.Hits) != 20 {
		t.Fatalf("hits = %d, want the 20 cap", len(got.Hits))
	}
	for i, h := range got.Hits {
		if n := len(h.Description); n > 240 || !utf8.ValidString(h.Description) {
			t.Fatalf("hit %d description is %d bytes, valid=%v", i, n, utf8.ValidString(h.Description))
		}
	}
}

// The stage lane has no remote reads: both methods refuse before the proxy is
// touched and no effect row or journal record is invented.
func TestStageLaneRefusesMCPDiscovery(t *testing.T) {
	env, _ := liveEnv(t)
	proxy := &fakeMCPIndex{hits: []MCPHit{{Server: "docs", Tool: "read_doc"}},
		info: MCPToolInfo{Server: "docs", Tool: "read_doc"}}
	env.MCP = proxy
	j := env.Journal.(*liveJournal)
	r := stageRunLane(t, env, "stage", `let a="", b="";`+
		` try { await tools.mcp.search({query:"doc"}); } catch(e) { a=e.class; }`+
		` try { await tools.mcp.describe({server:"docs", tool:"read_doc"}); } catch(e) { b=e.class; }`+
		` return {a:a, b:b};`)
	if r.IsError {
		t.Fatalf("the program caught both refusals: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if string(out.Value) != `{"a":"refused","b":"refused"}` {
		t.Fatalf("guest value = %s, want both refused", out.Value)
	}
	if runs, _, lookups := proxy.counts(); runs != 0 || lookups != 0 {
		t.Fatalf("the stage lane reached the proxy: runs=%d lookups=%d", runs, lookups)
	}
	if len(j.calls) != 0 {
		t.Fatalf("a refused stage-lane read journaled: %v", j.calls)
	}
}

// searchTools and describeTool see the two new declared methods like any other
// catalog entry: the remote discovery path is discoverable from inside a
// program, not a hole in the rendered API table.
func TestSearchToolsListsTheMCPDiscoveryMethods(t *testing.T) {
	env, _ := liveEnv(t)
	r := stageRunLane(t, env, "stage", `const names = searchTools("mcp").map(t => t.name);`+
		` const d = describeTool("tools.mcp.search");`+
		` return {names:names, args:d.args.map(a => a.name)};`)
	if r.IsError {
		t.Fatalf("catalog program: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	got := string(out.Value)
	for _, want := range []string{`"tools.mcp.call"`, `"tools.mcp.search"`, `"tools.mcp.describe"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("searchTools(\"mcp\") does not list %s: %s", want, got)
		}
	}
	if !strings.Contains(got, `"args":["server","query"]`) {
		t.Fatalf("describeTool lost the declared arguments: %s", got)
	}
}
