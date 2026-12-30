package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestListAndLoad(t *testing.T) {
	work := t.TempDir()
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("x\n"), 0o644)
	s := newScript(t, toolTurn([2]string{"read", `{"path":"a.txt"}`}), textTurn("All good."))
	o := testOptions(t, s)
	c := startClient(t, o)
	sid := c.newSession(work)
	c.prompt(sid, "check a.txt please")

	res, err := c.call("session/list", ListSessionsRequest{Cwd: work})
	if err != nil {
		t.Fatal(err.Message)
	}
	var l ListSessionsResponse
	json.Unmarshal(res, &l)
	conform(t, "ListSessionsResponse", l)
	if len(l.Sessions) != 1 || l.Sessions[0].SessionID != sid || !strings.Contains(l.Sessions[0].Title, "check a.txt") {
		t.Fatalf("list %+v", l)
	}

	// A fresh process (the first one exited, releasing the single-writer
	// session lock; same data dir) reopens it.
	c.stop()
	c2 := startClient(t, o)
	res, err = c2.call("session/load", LoadSessionRequest{SessionID: sid, Cwd: work, MCPServers: []json.RawMessage{}})
	if err != nil {
		t.Fatal(err.Message)
	}
	var lr LoadSessionResponse
	json.Unmarshal(res, &lr)
	conform(t, "LoadSessionResponse", lr)
	users := c2.updatesOf(updUserMessage)
	if len(users) != 1 || !strings.Contains(mustJSON(users[0]), "check a.txt please") {
		t.Fatalf("user replay %v", users)
	}
	if c2.agentText() != "All good." {
		t.Fatalf("agent replay %q", c2.agentText())
	}
	if starts, ends := c2.updatesOf(updToolCall), c2.updatesOf(updToolUpdate); len(starts) != 1 || len(ends) != 1 || ends[0]["status"] != statusCompleted {
		t.Fatalf("tool replay %v / %v", starts, ends)
	}
	// The loaded session takes prompts.
	s.mu.Lock()
	s.turns = append(s.turns, textTurn("again"))
	s.mu.Unlock()
	if stop, err := c2.prompt(sid, "more"); err != nil || stop != stopEndTurn {
		t.Fatalf("prompt after load: %q %+v", stop, err)
	}
	// The resumed conversation reaches the model: the follow-up request
	// carries the first prompt.
	s.mu.Lock()
	last := mustJSON(s.bodies[len(s.bodies)-1]["messages"])
	s.mu.Unlock()
	if !strings.Contains(last, "check a.txt please") {
		t.Fatalf("follow-up request lost the loaded history: %s", last)
	}
}

// The load response must come after the last replayed update: a client
// that renders on the response would otherwise miss the tail.
func TestLoadRespondsAfterReplay(t *testing.T) {
	work := t.TempDir()
	o := testOptions(t, newScript(t, textTurn("first answer")))
	c := startClient(t, o)
	sid := c.newSession(work)
	c.prompt(sid, "hello")
	c.stop()
	c2 := startClient(t, o)
	if _, err := c2.call("session/load", LoadSessionRequest{SessionID: sid, Cwd: work, MCPServers: []json.RawMessage{}}); err != nil {
		t.Fatal(err.Message)
	}
	// call returns when the response arrives; reading is sequential, so any
	// update recorded by then was written before the response.
	if c2.agentText() != "first answer" {
		t.Fatalf("replay incomplete at response time: %q", c2.agentText())
	}
}

func TestLoadRejectsNonID8(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	for _, id := range []string{"last", "abc", "../../etc"} {
		if _, err := c.call("session/load", LoadSessionRequest{SessionID: id, Cwd: t.TempDir()}); err == nil || err.Code != codeInvalidParams {
			t.Errorf("%q: %+v", id, err)
		}
	}
}

func TestLoadFromOtherWorkdirRefused(t *testing.T) {
	work := t.TempDir()
	o := testOptions(t, newScript(t, textTurn("ok")))
	c := startClient(t, o)
	sid := c.newSession(work)
	c.prompt(sid, "hello")
	c.stop()
	c2 := startClient(t, o)
	if _, err := c2.call("session/load", LoadSessionRequest{SessionID: sid, Cwd: t.TempDir()}); err == nil {
		t.Fatal("loaded a session into another workdir")
	}
}

func TestInitializeAdvertisesLoadAndList(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	res, _ := c.call("initialize", InitializeRequest{ProtocolVersion: 1})
	var r InitializeResponse
	json.Unmarshal(res, &r)
	if !r.AgentCapabilities.LoadSession || r.AgentCapabilities.SessionCapabilities.List == nil {
		t.Fatalf("%s", res)
	}
}

func TestLoadUnknownSessionNotFound(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	if _, err := c.call("session/load", LoadSessionRequest{SessionID: "deadbeef", Cwd: t.TempDir()}); err == nil || err.Code != codeResourceNotFound {
		t.Fatalf("%+v", err)
	}
}

// §9.5 `session/load`: the whole conversation is replayed, thinking blocks and
// each tool call's content (a diff for write/edit) included.
func TestLoadReplaysThinkingAndDiffs(t *testing.T) {
	work := t.TempDir()
	s := newScript(t,
		`data: {"choices":[{"delta":{"reasoning_content":"thinking hard"},"finish_reason":""}]}`+"\n\ndata: [DONE]\n\n",
		toolTurn([2]string{"write", `{"path":"n.txt","content":"x"}`}),
		textTurn("done"),
	)
	o := testOptions(t, s)
	c := startClient(t, o)
	sid := c.newSession(work)
	if stop, err := c.prompt(sid, "write n.txt"); err != nil || stop != stopEndTurn {
		t.Fatalf("prompt: %q %+v", stop, err)
	}
	c.stop() // the first process releases the single-writer session lock
	c2 := startClient(t, o)
	if _, err := c2.call("session/load", LoadSessionRequest{SessionID: sid, Cwd: work, MCPServers: []json.RawMessage{}}); err != nil {
		t.Fatalf("session/load: %+v", err)
	}
	if len(c2.updatesOf(updThought)) == 0 {
		t.Fatal("thinking blocks are not replayed")
	}
	ends := c2.updatesOf(updToolUpdate)
	if len(ends) != 1 || ends[0]["status"] != statusCompleted {
		t.Fatalf("tool replay %v", ends)
	}
	if b := mustJSON(ends[0]); !strings.Contains(b, "n.txt") || !strings.Contains(b, `"newText":"x"`) {
		t.Fatalf("the replayed write call lost its diff: %s", b)
	}
}

// M-33: reopen finishes replay and sendCommands before publishing the session
// in srv, so concurrent session/close or session/prompt requests pipelined
// behind session/load cannot race with replay or close s.agent mid-replay.
func TestLoadPublishesSessionAfterReplay(t *testing.T) {
	work := t.TempDir()
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("x\n"), 0o644)
	s := newScript(t,
		toolTurn([2]string{"read", `{"path":"a.txt"}`}),
		textTurn("first answer"),
	)
	o := testOptions(t, s)
	c := startClient(t, o)
	sid := c.newSession(work)
	if _, err := c.prompt(sid, "check a.txt"); err != nil {
		t.Fatalf("prompt: %+v", err)
	}
	c.stop()

	c2 := startClient(t, o)
	var wg sync.WaitGroup
	wg.Add(2)
	var loadErr *RPCError
	go func() {
		defer wg.Done()
		_, loadErr = c2.call("session/load", LoadSessionRequest{SessionID: sid, Cwd: work, MCPServers: []json.RawMessage{}})
	}()
	go func() {
		defer wg.Done()
		// A concurrent close racing with load either gets notFound (before
		// replay finished publishing s) or closes s cleanly after publish —
		// never racing on s.msgIDs/s.toolIDs or closing s.agent mid-replay.
		_, _ = c2.call("session/close", CloseSessionRequest{SessionID: sid})
	}()
	wg.Wait()
	if loadErr != nil {
		t.Fatalf("session/load failed: %+v", loadErr)
	}
	if c2.agentText() != "first answer" {
		t.Fatalf("replay incomplete: %q", c2.agentText())
	}
}

// blockingWriter blocks the first write until release is closed, letting a test
// cancel a load's context mid-replay.
type blockingWriter struct {
	once    sync.Once
	started chan struct{}
	release chan struct{}
}

func (w *blockingWriter) Write(p []byte) (int, error) {
	w.once.Do(func() {
		close(w.started)
		<-w.release
	})
	return len(p), nil
}

// F2: a $/cancel_request that lands while session/load is writing replay
// notifications must fail the request (context.Canceled → -32800), not finish
// replay and answer success with the session registered.
func TestLoadCancelDuringReplayAnswersCancelled(t *testing.T) {
	work := t.TempDir()
	os.WriteFile(filepath.Join(work, "a.txt"), []byte("x\n"), 0o644)
	s := newScript(t, toolTurn([2]string{"read", `{"path":"a.txt"}`}), textTurn("All good."))
	o := testOptions(t, s)
	c := startClient(t, o)
	sid := c.newSession(work)
	c.prompt(sid, "check a.txt please")
	c.stop()

	o2 := o
	srv := &Server{opts: o2, sessions: map[string]*session{}}
	gw := &blockingWriter{started: make(chan struct{}), release: make(chan struct{})}
	srv.conn = NewConn(gw, srv)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	params, _ := json.Marshal(LoadSessionRequest{SessionID: sid, Cwd: work, MCPServers: []json.RawMessage{}})
	done := make(chan error, 1)
	go func() {
		_, err := srv.Request(ctx, "session/load", params)
		done <- err
	}()
	select {
	case <-gw.started:
	case <-time.After(10 * time.Second):
		t.Fatal("session/load never started replay writes")
	}
	cancel()
	close(gw.release)
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("cancelled session/load: err=%v, want context.Canceled", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("session/load did not return after cancellation")
	}
	if _, ok := srv.get(sid); ok {
		t.Fatal("cancelled session/load registered the session anyway")
	}
}

// Folded turns replay as their persisted stubs on session/load, and the
// follow-up prompt keeps the stub on the wire (zero drift across restart).
func TestLoadReplaysFoldedStubsAndKeepsThemOnPrompt(t *testing.T) {
	work := t.TempDir()
	writeBigFile(t, work, "big.txt", 400)
	s := newScript(t, toolTurn([2]string{"read", `{"path":"big.txt"}`}), textTurn("done"))
	o := testOptions(t, s)
	c := startClient(t, o)
	sid := c.newSession(work)
	if stop, err := c.prompt(sid, "read it"); err != nil || stop != stopEndTurn {
		t.Fatalf("prompt: %q %+v", stop, err)
	}
	if stop, err := c.prompt(sid, "/fold"); err != nil || stop != stopEndTurn {
		t.Fatalf("/fold: %q %+v", stop, err)
	}
	c.stop()
	c2 := startClient(t, o)
	if _, err := c2.call("session/load", LoadSessionRequest{SessionID: sid, Cwd: work, MCPServers: []json.RawMessage{}}); err != nil {
		t.Fatalf("load: %+v", err)
	}
	ends := c2.updatesOf(updToolUpdate)
	if len(ends) != 1 || ends[0]["status"] != statusCompleted {
		t.Fatalf("replayed tool result: %v", ends)
	}
	for _, u := range c2.allUpdates() {
		if strings.Contains(mustJSON(u), strings.Repeat("x", 150)) {
			t.Fatalf("replay leaked the folded content: %v", u)
		}
	}
	s.mu.Lock()
	s.turns = append(s.turns, textTurn("again"))
	s.mu.Unlock()
	if stop, err := c2.prompt(sid, "next"); err != nil || stop != stopEndTurn {
		t.Fatalf("prompt after load: %q %+v", stop, err)
	}
	s.mu.Lock()
	last := mustJSON(s.bodies[len(s.bodies)-1]["messages"])
	s.mu.Unlock()
	if !strings.Contains(last, "[pruned read: big.txt") {
		t.Fatal("the follow-up request lost the folded stub")
	}
	if strings.Contains(last, strings.Repeat("x", 150)) {
		t.Fatal("the follow-up request replayed the full folded content")
	}
}

// A /compact --all session (summary with an empty kept tail) replays as its
// compaction summary without panicking or emitting an empty message, and the
// next prompt sends only the summary plus its own text.
func TestLoadReplaysAllCompactionSummary(t *testing.T) {
	work := t.TempDir()
	s := newScript(t,
		textTurn("old answer"),
		textTurn("## Goal\nall summary\n<session-state>\n<read-files>\n</read-files>\n</session-state>"),
		textTurn("new answer"),
	)
	o := testOptions(t, s)
	caps := map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{"session": map[string]any{
		"notices": map[string]any{}, "compaction": map[string]any{}}}}
	c := startClient(t, o)
	c.call("initialize", caps)
	sid := c.newSession(work)
	if stop, err := c.prompt(sid, "old question"); err != nil || stop != stopEndTurn {
		t.Fatalf("first prompt: %q %+v", stop, err)
	}
	if stop, err := c.prompt(sid, "/compact --all"); err != nil || stop != stopEndTurn {
		t.Fatalf("/compact --all: %q %+v", stop, err)
	}
	c.stop()
	c2 := startClient(t, o)
	c2.call("initialize", caps)
	if _, err := c2.call("session/load", LoadSessionRequest{SessionID: sid, Cwd: work, MCPServers: []json.RawMessage{}}); err != nil {
		t.Fatalf("load: %+v", err)
	}
	chunks := c2.updatesOf(updCompactionChunk)
	if len(chunks) != 1 || !strings.Contains(fmt.Sprint(chunks[0]), "<session-state>") || !strings.Contains(fmt.Sprint(chunks[0]), "all summary") {
		t.Fatalf("replayed summary: %v", chunks)
	}
	for _, u := range c2.updatesOf(updAgentMessage) {
		if strings.TrimSpace(fmt.Sprint(u["content"].(map[string]any)["text"])) == "" {
			t.Fatalf("empty agent_message_chunk during replay: %v", u)
		}
	}
	if stop, err := c2.prompt(sid, "next question"); err != nil || stop != stopEndTurn {
		t.Fatalf("prompt after load: %q %+v", stop, err)
	}
	s.mu.Lock()
	last := mustJSON(s.bodies[len(s.bodies)-1]["messages"])
	s.mu.Unlock()
	if !strings.Contains(last, "all summary") || !strings.Contains(last, "next question") {
		t.Fatalf("post --all request missing summary or prompt: %s", last)
	}
	if strings.Contains(last, "old question") || strings.Contains(last, "old answer") {
		t.Fatalf("--all kept summarized messages on the wire: %s", last)
	}
}

// Multi-prompt ACP session with a soft working-set target: prompt 2's start
// folds prompt 1's completed turn (no compaction), its active tool results
// then cross the target and compactions fire with a reason surfaced as a
// Notice + UsageUpdate.
func TestACPSoftTargetMultiPrompt(t *testing.T) {
	work := t.TempDir()
	for i := 1; i <= 5; i++ {
		writeBigFile(t, work, fmt.Sprintf("big%d.txt", i), 400)
	}
	s := newScript(t,
		toolTurn([2]string{"read", `{"path":"big1.txt"}`}),
		textTurn("done one"),
		toolTurn([2]string{"read", `{"path":"big3.txt"}`}, [2]string{"read", `{"path":"big4.txt"}`}, [2]string{"read", `{"path":"big5.txt"}`}),
		textTurn("## Goal\nsoft-target summary\n<session-state>\n</session-state>"),
		textTurn("## Current turn\nsoft-target prefix\n<session-state>\n</session-state>"),
		textTurn("done two"),
	)
	// R = 4 (input 1 / cacheRead 0.25): a moderate-discount route, so a warm
	// SoftTarget escalation still folds and compacts to the target. At R >= 10
	// a warm high-discount route defers that escalation (softTargetWarmDeferred).
	o := testOptionsWith(t, s, `{"model":"fake/m","context":{"maxSteps":40,"targetTokens":24000},
		"providers":{"fake":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY",
		"models":{"m":{"contextWindow":200000,"cost":{"input":1,"output":3,"cacheRead":0.25,"cacheWrite":0}}}}}}`, s.srv.URL)
	c := startClient(t, o)
	c.call("initialize", map[string]any{"protocolVersion": 1, "clientCapabilities": map[string]any{"session": map[string]any{
		"notices": map[string]any{}, "compaction": map[string]any{}}}})
	sid := c.newSession(work)
	if stop, err := c.prompt(sid, "read two"); err != nil || stop != stopEndTurn {
		t.Fatalf("prompt1: %q %+v", stop, err)
	}
	if stop, err := c.prompt(sid, "read three"); err != nil || stop != stopEndTurn {
		t.Fatalf("prompt2: %q %+v", stop, err)
	}
	s.mu.Lock()
	if len(s.bodies) != 6 {
		var info []string
		for i, b := range s.bodies {
			info = append(info, fmt.Sprintf("#%d tools=%v len=%d", i, b["tools"] != nil, len(mustJSON(b))))
		}
		t.Fatalf("requests = %d, want 6 (two prompts + prompt2's batch + two summary calls + post-compaction work): %v", len(s.bodies), info)
	}
	body6 := mustJSON(s.bodies[5])
	s.mu.Unlock()
	if !strings.Contains(body6, "soft-target summary") || !strings.Contains(body6, "session-state") {
		t.Fatal("the post-compaction request did not carry the summary and state block")
	}
	// The deterministic SummaryState carried prompt1's read fact into the
	// summary even though the summarizer text is scripted.
	if !strings.Contains(body6, "big1.txt") {
		t.Fatalf("SummaryState lost prompt1's read-file fact: %s", body6[:min(len(body6), 600)])
	}
	foundNotice := false
	for _, n := range c.updatesOf(updNotice) {
		if n["title"] == "Context compacted (target 24k)" && strings.Contains(fmt.Sprint(n["description"]), "tokens") {
			foundNotice = true
		}
		conform(t, "SessionNotification", SessionNotification{SessionID: sid, Update: n})
	}
	if !foundNotice {
		t.Fatalf("soft-target compaction Notice with reason missing: %v", c.updatesOf(updNotice))
	}
	// A UsageUpdate follows the compaction update (immediate meter refresh).
	ups := c.allUpdates()
	compIdx, usageAfter := -1, false
	for i, u := range ups {
		if u["sessionUpdate"] == updCompaction && compIdx < 0 {
			compIdx = i
		}
		if compIdx >= 0 && i > compIdx && u["sessionUpdate"] == updUsage {
			usageAfter = true
		}
	}
	if compIdx < 0 || !usageAfter {
		t.Fatalf("compaction update / following UsageUpdate missing (compIdx=%d usageAfter=%v)", compIdx, usageAfter)
	}
}
