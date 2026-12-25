package session

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

func txt(r llm.Role, s string) *llm.Message {
	return &llm.Message{Role: r, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: s}}}
}

func TestMessagesRebuild(t *testing.T) {
	es := []Entry{
		{ID: "s", Type: TypeSession},
		{ID: "u1", Type: TypeMessage, Message: txt(llm.RoleUser, "q")},
		{ID: "a1", Type: TypeMessage, Message: txt(llm.RoleAssistant, "looking")},
		{ID: "t1", Type: TypeToolUse, ToolUse: &ToolUse{MessageID: "a1", Call: llm.ToolCall{ID: "c1", Name: "ls", Input: json.RawMessage(`{}`)}}},
		{ID: "t2", Type: TypeToolUse, ToolUse: &ToolUse{MessageID: "a1", Call: llm.ToolCall{ID: "c2", Name: "ls", Input: json.RawMessage(`{}`)}}},
		{ID: "r1", Type: TypeToolResult, ToolResult: &llm.ToolResult{CallID: "c1", Content: "x"}},
		{ID: "sn", Type: TypeSnapshot, Snapshot: &SnapshotRec{Path: "/f"}},
		{ID: "r2", Type: TypeToolResult, ToolResult: &llm.ToolResult{CallID: "c2", Content: "y"}},
		{ID: "u2", Type: TypeMessage, Message: txt(llm.RoleUser, "steer")},
		{ID: "a2", Type: TypeMessage, Message: txt(llm.RoleAssistant, "done")},
	}
	m := Messages(es)
	if len(m) != 4 {
		t.Fatalf("want user, assistant, user, assistant; got %d", len(m))
	}
	if len(m[1].Content) != 3 || m[1].Content[2].ToolCall.ID != "c2" {
		t.Fatalf("assistant + 2 tool_use: %+v", m[1].Content)
	}
	if len(m[2].Content) != 3 || m[2].Content[0].ToolResult.CallID != "c1" || m[2].Content[2].Text != "steer" {
		t.Fatalf("results then steering text: %+v", m[2].Content)
	}
}

func TestMessagesRequestAppliesTrimAuditKeepsOriginal(t *testing.T) {
	full := strings.Repeat("x", 1000)
	es := []Entry{
		{ID: "u1", Type: TypeMessage, Message: txt(llm.RoleUser, full)},
		{ID: "tr", Type: TypeTrim, Trim: &Trim{IDs: []string{"u1"}, HeadBytes: 10, TailBytes: 10, Notice: "[trimmed]"}},
	}
	audit := Messages(es)
	if len(audit) != 1 || len(audit[0].Content) != 1 || audit[0].Content[0].Text != full {
		t.Fatalf("audit must keep the original: %+v", audit)
	}
	req := MessagesRequest(es, nil, false)
	if len(req) != 1 || len(req[0].Content) != 1 {
		t.Fatalf("request shape: %+v", req)
	}
	got := req[0].Content[0].Text
	if len(got) >= len(full) || !strings.Contains(got, "[trimmed]") || !strings.HasPrefix(got, strings.Repeat("x", 10)) {
		t.Fatalf("request trim: %q", got)
	}
}

func TestMessagesFromCompaction(t *testing.T) {
	es := []Entry{
		{ID: "u1", Type: TypeMessage, Message: txt(llm.RoleUser, "old")},
		{ID: "a1", Type: TypeMessage, Message: txt(llm.RoleAssistant, "old answer")},
		{ID: "u2", Type: TypeMessage, Message: txt(llm.RoleUser, "kept question")},
		{ID: "a2", Type: TypeMessage, Message: txt(llm.RoleAssistant, "kept answer")},
		{ID: "cp", Type: TypeCompaction, Compaction: &Compaction{Summary: "S", FirstKeptEntryID: "u2"}},
		{ID: "u3", Type: TypeMessage, Message: txt(llm.RoleUser, "new")},
	}
	m := Messages(es)
	if len(m) != 3 || m[0].Content[0].Text != "[Summary of earlier conversation]\nS" || m[0].Content[1].Text != "kept question" {
		t.Fatalf("%+v", m)
	}
	if m[2].Content[0].Text != "new" {
		t.Fatalf("entries after the cut rebuild unchanged: %+v", m[2])
	}
	if c, i := LatestCompaction(es); c == nil || i != 4 || c.Summary != "S" {
		t.Fatal("latest compaction")
	}
	if c, i := LatestCompaction(es[:3]); c != nil || i != -1 {
		t.Fatal("no compaction → nil, -1")
	}
}

func TestRepair(t *testing.T) {
	es := []Entry{
		{ID: "a1", Type: TypeMessage, Message: txt(llm.RoleAssistant, "")},
		{ID: "t1", Type: TypeToolUse, ToolUse: &ToolUse{MessageID: "a1", Call: llm.ToolCall{ID: "c1"}}},
		{ID: "t2", Type: TypeToolUse, ToolUse: &ToolUse{MessageID: "a1", Call: llm.ToolCall{ID: "c2"}}},
		{ID: "r1", Type: TypeToolResult, ToolResult: &llm.ToolResult{CallID: "c1", Content: "ok"}},
	}
	fix := Repair(es, Interrupted)
	if len(fix) != 1 || fix[0].ToolResult.CallID != "c2" || fix[0].ToolResult.Content != Interrupted || !fix[0].ToolResult.IsError {
		t.Fatalf("%+v", fix)
	}
	if len(Repair(append(es, fix...), Interrupted)) != 0 {
		t.Fatal("idempotent")
	}
}

// TestMessagesWithAppendsPerEntry: the extra hook runs per user message entry
// and its blocks land right after that entry's own blocks, before a later
// entry merges in — the property that makes the plan envelope append-only
// across toggles (B1.1).
func TestMessagesWithAppendsPerEntry(t *testing.T) {
	extra := func(e Entry) []llm.ContentBlock {
		if !e.Plan {
			return nil
		}
		return []llm.ContentBlock{{Type: llm.BlockText, Text: "[env]"}}
	}
	es := []Entry{
		{ID: "r1", Type: TypeToolResult, ToolResult: &llm.ToolResult{CallID: "c1", Content: "x"}},
		{ID: "u1", Type: TypeMessage, Plan: true, Message: txt(llm.RoleUser, "a")},
		{ID: "u2", Type: TypeMessage, Plan: true, Message: txt(llm.RoleUser, "b")},
	}
	m := MessagesWith(es, extra, false)
	if len(m) != 1 || m[0].Role != llm.RoleUser || len(m[0].Content) != 5 {
		t.Fatalf("merged user message: %+v", m)
	}
	if m[0].Content[0].Type != llm.BlockToolResult || m[0].Content[1].Text != "a" ||
		m[0].Content[2].Text != "[env]" || m[0].Content[3].Text != "b" || m[0].Content[4].Text != "[env]" {
		t.Fatalf("per-entry placement: %+v", m[0].Content)
	}
	plain := MessagesWith([]Entry{{ID: "u", Type: TypeMessage, Message: txt(llm.RoleUser, "p")}}, extra, false)
	if len(plain) != 1 || len(plain[0].Content) != 1 {
		t.Fatalf("an unflagged entry gets no extra blocks: %+v", plain[0].Content)
	}
	if noHook := Messages(es); len(noHook) != 1 || len(noHook[0].Content) != 3 {
		t.Fatalf("Messages must equal MessagesWith(entries, nil, false): %+v", noHook[0].Content)
	}
}

// TestMessagesStripKeptTailThinking: a compaction's kept tail replays without
// its thinking blocks on a route that is not history-bound (the summary
// stands in for that stretch), while post-compaction turns keep theirs; a
// history-bound route keeps the tail verbatim — the provider binds thinking
// to the exact prefix it was produced against (B1.2).
func TestMessagesStripKeptTailThinking(t *testing.T) {
	asst := func(id, text string) Entry {
		return Entry{ID: id, Type: TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "think " + id}, {Type: llm.BlockText, Text: text}}}}
	}
	es := []Entry{
		{ID: "u1", Type: TypeMessage, Message: txt(llm.RoleUser, "go")},
		asst("a1", "tail"),
		{ID: "c1", Type: TypeCompaction, Compaction: &Compaction{Summary: "sum", FirstKeptEntryID: "a1"}},
		asst("a2", "post"),
	}
	m := Messages(es)
	if len(m) != 3 {
		t.Fatalf("summary, kept tail, post-compaction turn: %d", len(m))
	}
	if len(m[1].Content) != 1 || m[1].Content[0].Type == llm.BlockThinking {
		t.Fatalf("kept tail must drop thinking: %+v", m[1].Content)
	}
	if len(m[2].Content) != 2 || m[2].Content[0].Type != llm.BlockThinking {
		t.Fatalf("post-compaction turns keep thinking: %+v", m[2].Content)
	}
	b := MessagesWith(es, nil, true)
	if len(b[1].Content) != 2 || b[1].Content[0].Type != llm.BlockThinking {
		t.Fatalf("history-bound keeps the kept tail verbatim: %+v", b[1].Content)
	}
	if plain := Messages([]Entry{asst("a3", "no compaction")}); len(plain[0].Content) != 2 {
		t.Fatalf("without a compaction nothing is stripped: %+v", plain[0].Content)
	}
}

// TestMessagesKeepOpenToolTurnThinking: a compaction that lands mid-run (after
// a tool batch) leaves the kept tail's last assistant message as the one the
// next request's tool results answer; a thinking-enabled anthropic route
// rejects that final assistant message without its leading thinking block, so
// it keeps its thinking while earlier kept-tail turns are still stripped.
func TestMessagesKeepOpenToolTurnThinking(t *testing.T) {
	asst := func(id string) Entry {
		return Entry{ID: id, Type: TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "think " + id}, {Type: llm.BlockText, Text: id}}}}
	}
	use := func(id, msg, call string) Entry {
		return Entry{ID: id, Type: TypeToolUse, ToolUse: &ToolUse{MessageID: msg, Call: llm.ToolCall{ID: call, Name: "ls", Input: json.RawMessage(`{}`)}}}
	}
	res := func(id, call string) Entry {
		return Entry{ID: id, Type: TypeToolResult, ToolResult: &llm.ToolResult{CallID: call, Content: "x"}}
	}
	es := []Entry{
		{ID: "u1", Type: TypeMessage, Message: txt(llm.RoleUser, "go")},
		asst("a1"), use("t1", "a1", "c1"), res("r1", "c1"),
		asst("a2"), use("t2", "a2", "c2"), res("r2", "c2"),
		{ID: "c", Type: TypeCompaction, Compaction: &Compaction{Summary: "sum", FirstKeptEntryID: "a1"}},
	}
	m := Messages(es)
	// summary, a1, r1, a2, r2
	if len(m) != 5 {
		t.Fatalf("summary, a1, r1, a2, r2: got %d messages", len(m))
	}
	if m[1].Content[0].Type == llm.BlockThinking {
		t.Fatalf("an earlier kept-tail turn is still stripped: %+v", m[1].Content)
	}
	if m[3].Content[0].Type != llm.BlockThinking {
		t.Fatalf("the open tool turn must keep its leading thinking block: %+v", m[3].Content)
	}
}

// L-18: ApplyTrim must clamp negative HeadBytes/TailBytes to 0 instead of
// panicking or returning slices out of bounds.
func TestApplyTrimClampsNegativeBounds(t *testing.T) {
	got := ApplyTrim("hello world", Trim{HeadBytes: -5, TailBytes: -3, Notice: "[cut]"})
	if got != "\n[cut]\n" {
		t.Fatalf("ApplyTrim negative head+tail = %q, want %q", got, "\n[cut]\n")
	}
	got2 := ApplyTrim("hello world", Trim{HeadBytes: -5, TailBytes: 5, Notice: "[cut]"})
	if got2 != "\n[cut]\nworld" {
		t.Fatalf("ApplyTrim negative head = %q, want %q", got2, "\n[cut]\nworld")
	}
	got3 := ApplyTrim("hello world", Trim{HeadBytes: 5, TailBytes: -5, Notice: "[cut]"})
	if got3 != "hello\n[cut]\n" {
		t.Fatalf("ApplyTrim negative tail = %q, want %q", got3, "hello\n[cut]\n")
	}
}

// An --all compaction keeps no boundary: the request starts after the
// compaction entry itself with just the summary, and nothing old leaks back.
func TestMessagesAllCompactionEmptyBoundary(t *testing.T) {
	es := []Entry{
		{ID: "u1", Type: TypeMessage, Message: txt(llm.RoleUser, "old")},
		{ID: "a1", Type: TypeMessage, Message: txt(llm.RoleAssistant, "old answer")},
		{ID: "cp", Type: TypeCompaction, Compaction: &Compaction{Summary: "S"}},
		{ID: "u2", Type: TypeMessage, Message: txt(llm.RoleUser, "new")},
	}
	m := Messages(es)
	if len(m) != 1 || m[0].Content[0].Text != "[Summary of earlier conversation]\nS" || m[0].Content[1].Text != "new" {
		t.Fatalf("--all rebuild: %+v", m)
	}
}

// L-6: the thinking-strip boundary is the monotonic maximum index over every
// marker: a later unresolvable StripThinkingBeforeID must not shadow an
// earlier valid boundary.
func TestMessagesStripThinkingBoundaryTakesMaxResolvedIndex(t *testing.T) {
	asst := func(id, text string) Entry {
		return Entry{ID: id, Type: TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "think " + id}, {Type: llm.BlockText, Text: text}}}}
	}
	es := []Entry{
		{ID: "u1", Type: TypeMessage, Message: txt(llm.RoleUser, "go")},
		asst("a1", "one"),
		{ID: "e1", Type: TypeElision, Elision: &Elision{StripThinkingBeforeID: "a2"}},
		asst("a2", "two"),
		{ID: "e2", Type: TypeElision, Elision: &Elision{StripThinkingBeforeID: "gone"}},
		asst("a3", "three"),
	}
	var kept []string
	for _, m := range MessagesRequest(es, nil, false) {
		for _, c := range m.Content {
			if c.Type == llm.BlockThinking {
				kept = append(kept, c.Text)
			}
		}
	}
	if strings.Join(kept, ",") != "think a2,think a3" {
		t.Fatalf("thinking kept = %v, want a1 stripped and a2/a3 kept", kept)
	}
}

// StrippedThinkingIDs mirrors the request view's thinking strip: the
// compaction's implicit strip over the kept tail when the route does not keep
// tail thinking (except the preserved open tool turn), plus the persisted
// boundary; a route that keeps tail thinking strips only by boundary.
func TestStrippedThinkingIDsMirrorsRequestStrip(t *testing.T) {
	asst := func(id, text string) Entry {
		return Entry{ID: id, Type: TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{
			{Type: llm.BlockThinking, Text: "think " + id}, {Type: llm.BlockText, Text: text}}}}
	}
	es := []Entry{
		{ID: "u1", Type: TypeMessage, Message: txt(llm.RoleUser, "go")},
		asst("a1", "one"),
		{ID: "cp", Type: TypeCompaction, Compaction: &Compaction{Summary: "S", FirstKeptEntryID: "a1"}},
		asst("a2", "two"),
	}
	ids := StrippedThinkingIDs(es, false)
	if !ids["a1"] || ids["a2"] {
		t.Fatalf("keepTailThinking=false ids = %v, want only a1 (the kept-tail compaction strip)", ids)
	}
	if ids := StrippedThinkingIDs(es, true); len(ids) != 0 {
		t.Fatalf("keepTailThinking=true ids = %v, want none", ids)
	}
	// Request view agreement: a1 loses its thinking, a2 keeps it.
	var kept []string
	for _, m := range MessagesRequest(es, nil, false) {
		for _, c := range m.Content {
			if c.Type == llm.BlockThinking {
				kept = append(kept, c.Text)
			}
		}
	}
	if strings.Join(kept, ",") != "think a2" {
		t.Fatalf("request thinking kept = %v, want only a2", kept)
	}
	// A persisted boundary adds ids on a keeping route too (the marker hides
	// entries strictly before its target, a2's own block stays).
	withBoundary := append([]Entry{}, es...)
	withBoundary = append(withBoundary, Entry{ID: "e1", Type: TypeElision, Elision: &Elision{StripThinkingBeforeID: "a2"}})
	if ids := StrippedThinkingIDs(withBoundary, true); !ids["a1"] || ids["a2"] {
		t.Fatalf("boundary-only ids = %v, want only a1 (before the a2 boundary)", ids)
	}
}
