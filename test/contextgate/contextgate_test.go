//go:build contextgate

// Package contextgate drives the built moca binary against a scripted
// provider and checks the context governor end to end. Hermetic: no key, no
// network beyond the local test server.
package contextgate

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
	"reflect"
	"strings"
	"sync"
	"testing"
)

var mocaBin = flag.String("moca", "", "path to the built moca binary")

type recorder struct {
	mu     sync.Mutex
	bodies [][]byte
}

func (r *recorder) add(b []byte) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.bodies = append(r.bodies, append([]byte(nil), b...))
}

func (r *recorder) all() [][]byte {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([][]byte(nil), r.bodies...)
}

func sseText(w http.ResponseWriter, text string) {
	b, _ := json.Marshal(text)
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n\n", b)
}

func sseTool(w http.ResponseWriter, id, name, args string) {
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":%q,\"function\":{\"name\":%q,\"arguments\":%q}}]}}]}\n\ndata: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n", id, name, args)
}

// sseTools streams several tool calls in one assistant turn.
func sseTools(w http.ResponseWriter, calls [][3]string) {
	for i, c := range calls {
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":%q,\"function\":{\"name\":%q,\"arguments\":%q}}]}}]}\n\n", i, c[0], c[1], c[2])
	}
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n")
}

// scriptProvider is the shared gateway: GET serves a model list, POST records
// the body and hands it to work (which returns true when it answered). Work
// requests without tools (summarizer) always get a fixed summary.
type scriptProvider struct {
	rec   *recorder
	ctx   int
	mu    sync.Mutex
	works int
	work  func(t *testing.T, w http.ResponseWriter, body []byte, workNo int) bool
}

func newProvider(t *testing.T, ctxWindow int, work func(t *testing.T, w http.ResponseWriter, body []byte, workNo int) bool) (*scriptProvider, *httptest.Server) {
	p := &scriptProvider{rec: &recorder{}, ctx: ctxWindow, work: work}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":[{"id":"m","limit":{"context":%d,"output":4096}}]}`, p.ctx)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			http.Error(w, "body", http.StatusBadRequest)
			return
		}
		p.rec.add(body)
		var req struct {
			Tools []json.RawMessage `json:"tools"`
		}
		json.Unmarshal(body, &req)
		w.Header().Set("Content-Type", "text/event-stream")
		if len(req.Tools) == 0 {
			sseText(w, "## Goal\ncompacted")
			return
		}
		p.mu.Lock()
		p.works++
		n := p.works
		p.mu.Unlock()
		if p.work(t, w, body, n) {
			return
		}
		sseText(w, "done")
	}))
	t.Cleanup(srv.Close)
	return p, srv
}

func writeBig(t *testing.T, dir, name string) {
	t.Helper()
	line := strings.Repeat("x", 99) + "\n"
	if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat(line, 2000)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// runMoca runs moca -p in the workdir with the given config JSON.
func runMoca(t *testing.T, srv *httptest.Server, work, cfg string) string {
	t.Helper()
	out, _ := runMocaDirs(t, srv, work, cfg)
	return out
}

// runMocaDirs is runMoca returning the isolated XDG_DATA_HOME so a test can
// inspect the session transcript.
func runMocaDirs(t *testing.T, srv *httptest.Server, work, cfg string) (out, dataDir string) {
	t.Helper()
	cfgDir := t.TempDir()
	dataDir = t.TempDir()
	if err := os.MkdirAll(filepath.Join(cfgDir, "moca"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg = strings.ReplaceAll(cfg, "SRVURL", srv.URL)
	if err := os.WriteFile(filepath.Join(cfgDir, "moca", "config.jsonc"), []byte(cfg), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(*mocaBin, "-p", "read the files", "--approve")
	cmd.Dir = work
	cmd.Env = append(os.Environ(),
		"XDG_CONFIG_HOME="+cfgDir,
		"XDG_DATA_HOME="+dataDir,
		"MOCA_T_KEY=k",
		"MOCA_T_BROKEN=",
	)
	b, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("moca -p: %v\n%s", err, b)
	}
	return string(b), dataDir
}

func cfgJSON() string {
	return `{"model":"fake/m","context":{"maxWindowTokens":32000,"compactAtPercent":75},
		"providers":{"fake":{"baseUrl":"SRVURL","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY",
		"models":{"m":{"contextWindow":65536,"maxOutputTokens":4096}}}}}`
}

func checkBodyCeiling(t *testing.T, bodies [][]byte, ceiling int) {
	t.Helper()
	for i, body := range bodies {
		// The request body is JSON; chars/4 is a conservative independent
		// estimate for the gate. The agent's own estimate is not trusted here.
		if len(body)/4 > ceiling {
			t.Fatalf("request %d is %d estimated tokens, above the %d ceiling", i, len(body)/4, ceiling)
		}
	}
}

func ToolGatePrereq(t *testing.T) {
	if *mocaBin == "" {
		t.Fatal("usage: go test -tags contextgate ./test/contextgate -args -moca <binary>")
	}
}

// The classic 32K-capped leg: growing read history forces the compaction
// trigger; every request stays under the 80% ceiling.
func TestContextGate(t *testing.T) {
	ToolGatePrereq(t)
	p, srv := newProvider(t, 65536, func(t *testing.T, w http.ResponseWriter, body []byte, n int) bool {
		switch n {
		case 1:
			sseTools(w, [][3]string{
				{"c1", "read", `{"path":"big1.txt","limit":2000}`},
				{"c2", "read", `{"path":"big2.txt","limit":2000}`},
				{"c3", "read", `{"path":"big3.txt","limit":2000}`},
			})
			return true
		case 2:
			sseTools(w, [][3]string{
				{"c4", "read", `{"path":"big4.txt","limit":2000}`},
				{"c5", "read", `{"path":"big5.txt","limit":2000}`},
				{"c6", "read", `{"path":"big6.txt","limit":2000}`},
			})
			return true
		}
		return false
	})
	work := t.TempDir()
	for i := 1; i <= 6; i++ {
		writeBig(t, work, fmt.Sprintf("big%d.txt", i))
	}
	out := runMoca(t, srv, work, cfgJSON())
	if p.works < 2 {
		t.Fatalf("scripted work turns not reached: %d", p.works)
	}
	const ceiling = 32000 * 80 / 100
	checkBodyCeiling(t, p.rec.all(), ceiling)
	var summaries int
	for _, body := range p.rec.all() {
		var req struct {
			Tools []json.RawMessage `json:"tools"`
		}
		json.Unmarshal(body, &req)
		if len(req.Tools) == 0 {
			summaries++
		}
	}
	if summaries == 0 {
		t.Fatal("the compaction trigger must issue at least one summary request")
	}
	if strings.Contains(out, "MOCA_T_KEY") {
		t.Fatal("the provider key leaked into the run output")
	}
}

// The 32K small-window leg: the compact profile scales read's default window
// (150 lines) and the tool caps down and keeps every request under the 80%
// ceiling.
func TestContextGateSmallWindow32K(t *testing.T) {
	ToolGatePrereq(t)
	p, srv := newProvider(t, 32000, func(t *testing.T, w http.ResponseWriter, body []byte, n int) bool {
		switch n {
		case 1:
			sseTool(w, "c1", "read", `{"path":"big1.txt"}`)
			return true
		case 2:
			sseTools(w, [][3]string{
				{"c2", "read", `{"path":"big2.txt"}`},
				{"c3", "read", `{"path":"big3.txt"}`},
			})
			return true
		}
		return false
	})
	work := t.TempDir()
	for i := 1; i <= 3; i++ {
		writeBig(t, work, fmt.Sprintf("big%d.txt", i))
	}
	cfg := `{"model":"fake/m","context":{"compactAtPercent":75},
		"providers":{"fake":{"baseUrl":"SRVURL","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY",
		"models":{"m":{"contextWindow":32000,"maxOutputTokens":4096}}}}}` + "\n"
	out := runMoca(t, srv, work, cfg)
	if p.works < 2 {
		t.Fatalf("scripted work turns not reached: %d", p.works)
	}
	checkBodyCeiling(t, p.rec.all(), 32000*80/100)
	// The compact profile's 150-line read default is visible in a later
	// request body (the first read result replayed).
	var sawDefault bool
	var footers []string
	for _, body := range p.rec.all() {
		if strings.Contains(string(body), "lines 1-150 of 2000") {
			sawDefault = true
		}
		if i := strings.Index(string(body), "lines 1-"); i >= 0 {
			footers = append(footers, string(body[i:min(len(body), i+40)]))
		}
	}
	if !sawDefault {
		t.Fatalf("compact profile at 32K must default read to 150 lines; footers seen: %v (bodies %d)", footers, len(p.rec.all()))
	}
	if strings.Contains(out, "MOCA_T_KEY") {
		t.Fatal("the provider key leaked into the run output")
	}
}

// The 120K soft-target leg: on a 1M window, crossing context.targetTokens
// fires a compaction with a reason long before the 75% trigger.
func TestContextGateSoftTarget120K(t *testing.T) {
	ToolGatePrereq(t)
	p, srv := newProvider(t, 1_000_000, func(t *testing.T, w http.ResponseWriter, body []byte, n int) bool {
		if n == 1 {
			var calls [][3]string
			for i := 1; i <= 14; i++ {
				calls = append(calls, [3]string{fmt.Sprintf("c%d", i), "read", fmt.Sprintf(`{"path":"big%d.txt"}`, i)})
			}
			sseTools(w, calls)
			return true
		}
		return false
	})
	work := t.TempDir()
	for i := 1; i <= 14; i++ {
		writeBig(t, work, fmt.Sprintf("big%d.txt", i))
	}
	cfg := `{"model":"fake/m","providers":{"fake":{"baseUrl":"SRVURL","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY",
		"models":{"m":{"contextWindow":1000000,"maxOutputTokens":4096}}}}}`
	out := runMoca(t, srv, work, cfg)
	if p.works < 2 {
		t.Fatalf("scripted work turns not reached: %d", p.works)
	}
	checkBodyCeiling(t, p.rec.all(), 1_000_000*80/100)
	var summaries int
	for _, body := range p.rec.all() {
		var req struct {
			Tools []json.RawMessage `json:"tools"`
		}
		json.Unmarshal(body, &req)
		if len(req.Tools) == 0 {
			summaries++
		}
	}
	if summaries == 0 {
		t.Fatal("crossing the 120K soft target must issue a compaction summary")
	}
	if strings.Contains(out, "MOCA_T_KEY") {
		t.Fatal("the provider key leaked into the run output")
	}
}

// sseUsageChunk writes the trailing usage chunk (cache telemetry included).
func sseUsageChunk(w http.ResponseWriter, prompt, cached int) {
	fmt.Fprintf(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":%d,\"completion_tokens\":16,\"prompt_tokens_details\":{\"cached_tokens\":%d}}}\n\ndata: [DONE]\n\n", prompt, cached)
}

func sseToolsUsage(w http.ResponseWriter, calls [][3]string, prompt, cached int) {
	for i, c := range calls {
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":%q,\"function\":{\"name\":%q,\"arguments\":%q}}]}}]}\n\n", i, c[0], c[1], c[2])
	}
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
	sseUsageChunk(w, prompt, cached)
}

func sseTextUsage(w http.ResponseWriter, text string, prompt, cached int) {
	b, _ := json.Marshal(text)
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"content\":%s},\"finish_reason\":\"stop\"}]}\n\n", b)
	sseUsageChunk(w, prompt, cached)
}

// Warm elision cache guard: a 200K balanced model (input 0.15, cacheRead
// 0.003 → R clamps to 20) whose provider reports cached prompt tokens. Seven
// replace_all edits generate four stale 8 KB diff receipts (>6K stale tokens)
// behind a warm cache. The unified warm gate must not elide mid-run (a prefix
// mutation would bust the cache), the request history must stay strictly
// append-only across warm turns, and the transcript must carry no elision.
func TestContextGateWarmElisionCacheGuard(t *testing.T) {
	ToolGatePrereq(t)
	// data.txt: 150 lines; each replace_all edit changes every line, so the
	// diff is capped at 8 KB (~2K tokens) while the tool-call input is tiny.
	var sb strings.Builder
	for i := 0; i < 150; i++ {
		fmt.Fprintf(&sb, "line-%04d %s\n", i, strings.Repeat("x", 40))
	}
	var mu sync.Mutex
	var bodies [][]byte
	works := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"data":[{"id":"m","limit":{"context":200000,"output":4096}}]}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			http.Error(w, "body", http.StatusBadRequest)
			return
		}
		mu.Lock()
		bodies = append(bodies, body)
		works++
		n := works
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		total := len(body) / 4
		cached := max(0, total-500)
		switch {
		case n == 1:
			sseToolsUsage(w, [][3]string{{"c1", "read", `{"path":"data.txt"}`}}, total, 0)
		case n >= 2 && n <= 8:
			old, neu := "line-", "row01-"
			if n > 2 {
				old = fmt.Sprintf("row%02d-", n-2)
				neu = fmt.Sprintf("row%02d-", n-1)
			}
			args, _ := json.Marshal(map[string]any{"path": "data.txt", "old_string": old, "new_string": neu, "replace_all": true})
			sseToolsUsage(w, [][3]string{{fmt.Sprintf("e%d", n), "edit", string(args)}}, total, cached)
		default:
			sseTextUsage(w, "done", total, cached)
		}
	}))
	defer srv.Close()

	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "data.txt"), []byte(sb.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg := `{"model":"fake/m","providers":{"fake":{"baseUrl":"SRVURL","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY",
		"models":{"m":{"contextWindow":200000,"maxOutputTokens":4096,"cost":{"input":0.15,"output":0.6,"cacheRead":0.003,"cacheWrite":0}}}}}}`
	out, dataDir := runMocaDirs(t, srv, work, cfg)
	if strings.Contains(out, "MOCA_T_KEY") {
		t.Fatal("the provider key leaked into the run output")
	}
	mu.Lock()
	reqs := append([][]byte(nil), bodies...)
	mu.Unlock()
	if len(reqs) < 9 {
		t.Fatalf("work requests = %d, want at least 9", len(reqs))
	}
	// Strictly append-only: every request's messages start with the previous
	// request's messages verbatim.
	msgsOf := func(body []byte) []any {
		var req struct {
			Messages []any `json:"messages"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatalf("parse request: %v", err)
		}
		return req.Messages
	}
	prev := msgsOf(reqs[0])
	for i := 1; i < len(reqs); i++ {
		cur := msgsOf(reqs[i])
		if len(cur) < len(prev) {
			t.Fatalf("request %d shrank the message list: %d < %d", i+1, len(cur), len(prev))
		}
		for k := range prev {
			if !reflect.DeepEqual(prev[k], cur[k]) {
				t.Fatalf("request %d rewrote message %d (a mid-run prefix mutation)", i+1, k)
			}
		}
		prev = cur
	}
	// The stale diffs stayed live: all seven diff receipts are still present
	// in the final request, with no "[superseded: …]" stub.
	last := string(reqs[len(reqs)-1])
	if got := strings.Count(last, "+++ data.txt"); got != 7 {
		t.Fatalf("final request carries %d edit diff headers, want 7", got)
	}
	if strings.Contains(last, "superseded: this call ran again") {
		t.Fatal("a warm low-yield sweep stubbed the stale diffs mid-run")
	}
	// The session transcript carries no elision entry and all seven edits.
	sessions, _ := filepath.Glob(filepath.Join(dataDir, "moca", "sessions", "*.jsonl"))
	if len(sessions) == 0 {
		t.Fatal("no session transcript written")
	}
	raw, err := os.ReadFile(sessions[0])
	if err != nil {
		t.Fatal(err)
	}
	elisions, edits := 0, 0
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e struct {
			Type       string `json:"type"`
			ToolResult *struct {
				Content string `json:"content"`
			} `json:"toolResult"`
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("session line: %v", err)
		}
		switch e.Type {
		case "elision":
			elisions++
		case "tool_result":
			if e.ToolResult != nil && strings.Contains(e.ToolResult.Content, "+++ data.txt") {
				edits++
			}
		}
	}
	if elisions != 0 {
		t.Fatalf("session has %d elision entries; want none on a warm low-yield sweep", elisions)
	}
	if edits != 7 {
		t.Fatalf("session has %d edit diff results, want 7", edits)
	}
}

// sseReasonToolUsage streams one reasoning block, a tool-call batch and usage.
func sseReasonToolUsage(w http.ResponseWriter, reasoning string, calls [][3]string, prompt, cached int) {
	fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":%q}}]}\n\n", reasoning)
	for i, c := range calls {
		fmt.Fprintf(w, "data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":%d,\"id\":%q,\"function\":{\"name\":%q,\"arguments\":%q}}]}}]}\n\n", i, c[0], c[1], c[2])
	}
	fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\n")
	sseUsageChunk(w, prompt, cached)
}

// Thinking-replay bound: a 20-turn single-prompt reasoning loop on a scripted
// deepseek-* route (ReplayReasoning + MidLoopStripSafe, compact 48K window)
// stays under the 80% ceiling because the standalone reasoning-pressure sweep
// strips older reasoning_content while the newest 2 assistants keep theirs.
// Every request is valid on the wire (tool results answer pending calls,
// omitted reasoning is a monotonic prefix, kept reasoning matches what the
// model produced) and the audit transcript keeps all 20 thinking blocks.
func TestContextGateThinkingReplayBound(t *testing.T) {
	ToolGatePrereq(t)
	const (
		turns      = 20
		thinkChars = 8_000
		window     = 48_000
	)
	thoughts := make([]string, turns)
	for i := range thoughts {
		marker := fmt.Sprintf("r%02d ", i)
		thoughts[i] = marker + strings.Repeat("x", thinkChars-len(marker))
	}
	var mu sync.Mutex
	var bodies [][]byte
	works := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			io.WriteString(w, `{"data":[{"id":"deepseek-v4.1-flash","limit":{"context":48000,"output":4096},`+
				`"cost":{"text":{"input":{"price":0.15,"cache":{"read":0.003}},"output":{"price":0.6}}},`+
				`"capabilities":{"reasoning":{"supported":true,"effort":["low","high","max"]}}}]}`)
			return
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
			http.Error(w, "body", http.StatusBadRequest)
			return
		}
		mu.Lock()
		bodies = append(bodies, body)
		works++
		n := works
		mu.Unlock()
		w.Header().Set("Content-Type", "text/event-stream")
		prompt := len(body) / 4
		cached := 0
		if n > 1 && prompt > 500 {
			cached = prompt - 500
		}
		if n <= turns {
			sseReasonToolUsage(w, thoughts[n-1], [][3]string{{fmt.Sprintf("c%d", n), "ls", `{}`}}, prompt, cached)
			return
		}
		sseTextUsage(w, "done", prompt, cached)
	}))
	defer srv.Close()

	work := t.TempDir()
	// The builtin opencode-go provider with its base URL pointed at the
	// scripted gateway: discovery supplies the row, so the deepseek family
	// quirk (ReplayReasoning + MidLoopStripSafe) applies exactly as it does
	// against the real zen/go endpoints.
	cfg := `{"model":"opencode-go/deepseek-v4.1-flash","context":{"progressNudgeAt":0},
		"providers":{"opencode-go":{"baseUrl":"SRVURL","apiKey":"env:MOCA_T_KEY"}}}`
	out, dataDir := runMocaDirs(t, srv, work, cfg)
	if strings.Contains(out, "MOCA_T_KEY") {
		t.Fatal("the provider key leaked into the run output")
	}
	mu.Lock()
	reqs := append([][]byte(nil), bodies...)
	mu.Unlock()
	if len(reqs) != turns+1 {
		t.Fatalf("work requests = %d, want %d (no compaction/nudge requests)", len(reqs), turns+1)
	}
	checkBodyCeiling(t, reqs, window*80/100)

	type wireMsg struct {
		Role             string  `json:"role"`
		ReasoningContent *string `json:"reasoning_content"`
		ToolCalls        []struct {
			ID       string `json:"id"`
			Function struct {
				Name string `json:"name"`
			} `json:"function"`
		} `json:"tool_calls"`
		ToolCallID string `json:"tool_call_id"`
	}
	sawOmitted := false
	for bi, body := range reqs {
		var req struct {
			Messages []wireMsg `json:"messages"`
		}
		if err := json.Unmarshal(body, &req); err != nil {
			t.Fatalf("request %d: parse: %v", bi+1, err)
		}
		pending := map[string]bool{}
		var callsCount int
		var omitted []bool
		var kept []string
		for mi, m := range req.Messages {
			switch m.Role {
			case "assistant":
				if len(m.ToolCalls) > 0 {
					callsCount++
					for _, tc := range m.ToolCalls {
						if tc.ID == "" || tc.Function.Name == "" {
							t.Fatalf("request %d message %d: incomplete tool_call %+v", bi+1, mi, tc)
						}
						pending[tc.ID] = true
					}
					omit := m.ReasoningContent == nil || *m.ReasoningContent == ""
					omitted = append(omitted, omit)
					if !omit {
						kept = append(kept, *m.ReasoningContent)
					} else {
						sawOmitted = true
					}
				}
			case "tool":
				if !pending[m.ToolCallID] {
					t.Fatalf("request %d message %d: tool result %q answers no pending call", bi+1, mi, m.ToolCallID)
				}
				delete(pending, m.ToolCallID)
			}
		}
		if len(pending) != 0 {
			t.Fatalf("request %d: %d tool calls left unanswered: %v", bi+1, len(pending), pending)
		}
		if len(omitted) != callsCount {
			t.Fatalf("request %d: %d reasoning entries for %d tool-calling assistants", bi+1, len(omitted), callsCount)
		}
		// Omitted reasoning is a prefix: once dropped, every older assistant
		// stays dropped; the newest two assistants keep their reasoning.
		for k := 1; k < len(omitted); k++ {
			if omitted[k] && !omitted[k-1] {
				t.Fatalf("request %d: omitted reasoning is not an oldest-first prefix: %v", bi+1, omitted)
			}
		}
		keptWant := min(2, callsCount)
		if len(kept) < keptWant {
			t.Fatalf("request %d: kept %d reasoning blocks, want at least the newest %d", bi+1, len(kept), keptWant)
		}
		for j, got := range kept {
			idx := callsCount - len(kept) + j
			if got != thoughts[idx] {
				t.Fatalf("request %d: assistant %d replays wrong reasoning_content (%d chars, want thought r%02d)", bi+1, idx, len(got), idx)
			}
		}
	}
	if !sawOmitted {
		t.Fatal("no request dropped older reasoning_content: the reasoning-pressure strip never fired")
	}

	// The audit transcript keeps every thinking block verbatim.
	sessions, _ := filepath.Glob(filepath.Join(dataDir, "moca", "sessions", "*.jsonl"))
	if len(sessions) == 0 {
		t.Fatal("no session transcript written")
	}
	raw, err := os.ReadFile(sessions[0])
	if err != nil {
		t.Fatal(err)
	}
	var audit []string
	elisions := 0
	for _, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var e struct {
			Type    string `json:"type"`
			Message *struct {
				Role    string `json:"role"`
				Content []struct {
					Type string `json:"type"`
					Text string `json:"text"`
				} `json:"content"`
			} `json:"message"`
		}
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("session line: %v", err)
		}
		switch e.Type {
		case "elision":
			elisions++
		case "message":
			if e.Message != nil && e.Message.Role == "assistant" {
				for _, c := range e.Message.Content {
					if c.Type == "thinking" {
						audit = append(audit, c.Text)
					}
				}
			}
		}
	}
	if elisions == 0 {
		t.Fatal("no mid-loop reasoning strip marker persisted")
	}
	if len(audit) != turns {
		t.Fatalf("audit transcript has %d thinking blocks, want all %d", len(audit), turns)
	}
	for i, got := range audit {
		if got != thoughts[i] {
			t.Fatalf("audit thinking %d differs from the produced reasoning (len %d vs %d)", i, len(got), len(thoughts[i]))
		}
	}
}
