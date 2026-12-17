package agent

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
)

// seedAnchor installs a provider-usage anchor without a live model turn, so
// the preflight tests exercise the exact boundary math deterministically.
func seedAnchor(a *Agent, tokens int) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.anchorTokens = tokens
	a.anchorEntries = len(a.entries)
	a.anchorValid = true
}

func TestPrepareRequestPressureAndOutputFit(t *testing.T) {
	a, _, evs := startTestWith(t, newScript(t), "", smallModel) // 32768 window, ceiling 26214
	seedAnchor(a, 25000)
	if err := a.prepareRequest(context.Background(), false); err != nil {
		t.Fatalf("25000 is below the ceiling and must fit: %v", err)
	}
	if got := a.turnMaxTokens(); got != 4096 {
		t.Fatalf("25000 leaves 7768 tokens, the configured 4096 must stand; got %d", got)
	}
	var pressure bool
	for _, e := range *evs {
		if _, ok := e.(ContextPressure); ok {
			pressure = true
		}
	}
	if !pressure {
		t.Fatal("a request between the trigger and the ceiling must emit ContextPressure")
	}

	// 30000 is above the ceiling but fits the fixed-overhead exception; the
	// output budget is capped to the remaining room.
	a2, _, _ := startTestWith(t, newScript(t), "", smallModel)
	seedAnchor(a2, 30000)
	if err := a2.prepareRequest(context.Background(), false); err != nil {
		t.Fatalf("fixed-overhead exception must keep this possible: %v", err)
	}
	if got := a2.turnMaxTokens(); got != 2768 {
		t.Fatalf("output must fit the room (2768), got %d", got)
	}

	// 32700 leaves less than minUsefulOutput; the request cannot fit.
	a3, _, _ := startTestWith(t, newScript(t), "", smallModel)
	seedAnchor(a3, 32700)
	if err := a3.prepareRequest(context.Background(), false); err == nil {
		t.Fatal("a request with no useful output room must return contextCannotFit")
	}
}

func TestContextTokensCalibratesFromUsage(t *testing.T) {
	s := newScript(t, textTurnUsage("ok", 4000, 10))
	a, _, _ := startTestWith(t, s, "", "")
	if _, err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	cpt := a.charsPerToken
	a.mu.Unlock()
	if cpt <= 0 {
		t.Fatal("a provider usage report must calibrate the fallback ratio")
	}
}

func TestPromptPasteTrimsRequestButAuditKeepsOriginal(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startTestWith(t, s, "", minWindowModel)
	full := strings.Repeat("x", 100_000)
	out, err := a.Run(context.Background(), full)
	if err != nil || out.Text != "ok" {
		t.Fatalf("the oversized prompt must be trimmed, not fail: %v %q", err, out.Text)
	}
	if len(s.bodies) != 1 {
		t.Fatalf("one request expected, got %d", len(s.bodies))
	}
	body, _ := json.Marshal(s.bodies[0]["messages"])
	if strings.Count(string(body), "x") >= 100_000 || !strings.Contains(string(body), "prompt trimmed") {
		t.Fatal("the request must carry the head/tail trim and its notice")
	}
	var audit string
	for _, m := range a.History() {
		if m.Role == llm.RoleUser {
			for _, c := range m.Content {
				audit += c.Text
			}
		}
	}
	if !strings.Contains(audit, full) {
		t.Fatal("the audit view must keep the original prompt")
	}
}

func TestDeterministicCompactionReducesAndPersists(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", minWindowModel)
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText(strings.Repeat("x", 60_000))}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText(strings.Repeat("y", 10_000))}); err != nil {
		t.Fatal(err)
	}
	before := a.ContextTokens()
	if err := a.compactDeterministic(); err != nil {
		t.Fatalf("deterministic fallback: %v", err)
	}
	if after := a.ContextTokens(); after >= before {
		t.Fatalf("deterministic fallback must reduce the estimate: %d -> %d", before, after)
	}
	entries, err := session.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	c, _ := session.LatestCompaction(entries)
	if c == nil || !strings.Contains(c.Summary, "deterministic compaction fallback") {
		t.Fatalf("no deterministic compaction entry: %+v", c)
	}
}

// H-24: fixedOverhead must account for prior compaction summaries and the
// calibrated charsPerToken ratio, so mutable dense history cannot trip the
// fixed-overhead escape hatch and bypass the 80% hard ceiling.
func TestFixedOverheadIncludesCompactionSummaryAndCalibratedRatio(t *testing.T) {
	const model100K = `"m":{"contextWindow":100000,"maxOutputTokens":4096}`
	a, _, _ := startTestWith(t, newScript(t), "", model100K)
	// Calibrate to dense 1 char/token (e.g. CJK/JSON) and plant a 30K-byte
	// prior summary plus a 60K-byte live assistant message (~90K history tokens,
	// ~10K real fixed overhead, well below the 80K ceiling).
	a.mu.Lock()
	a.charsPerToken = 1.0
	a.mu.Unlock()
	kept, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
		Role:    llm.RoleAssistant,
		Content: []llm.ContentBlock{{Type: llm.BlockText, Text: strings.Repeat("a", 60_000)}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeCompaction, Compaction: &session.Compaction{
		Summary:          strings.Repeat("s", 30_000),
		FirstKeptEntryID: kept.ID,
	}}); err != nil {
		t.Fatal(err)
	}
	est := a.ContextTokens()
	b := a.Budget() // ceiling = 80_000
	if est <= b.Ceiling() {
		t.Fatalf("setup: estimate %d must exceed ceiling %d", est, b.Ceiling())
	}
	if ovh := a.fixedOverhead(est); ovh >= b.Ceiling() {
		t.Fatalf("fixedOverhead(%d) = %d must stay below ceiling %d (history+summary are mutable)", est, ovh, b.Ceiling())
	}
	err = a.prepareRequest(context.Background(), false)
	if !errors.Is(err, errContextCannotFit) {
		t.Fatalf("mutable dense history + summary must not bypass 80%% ceiling; got err=%v", err)
	}
}

// M-18: trimOversizedPrompt must scan all untrimmed RoleUser messages in the
// live window, not break after checking only the newest one (otherwise an
// earlier oversized `!` note or steering paste stays untrimmed and fails).
func TestTrimOversizedPromptTrimsEarlierNote(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startTestWith(t, s, "", minWindowModel)
	full := strings.Repeat("z", 100_000)
	if err := a.AddNote(full); err != nil {
		t.Fatal(err)
	}
	out, err := a.Run(context.Background(), "short follow-up")
	if err != nil || out.Text != "ok" {
		t.Fatalf("earlier oversized note must be trimmed, not fail: %v %q", err, out.Text)
	}
	body, _ := json.Marshal(s.bodies[0]["messages"])
	if strings.Count(string(body), "z") >= 100_000 || !strings.Contains(string(body), "prompt trimmed") {
		t.Fatal("request must carry the trimmed earlier note and its notice")
	}
	var audit string
	for _, m := range a.History() {
		if m.Role == llm.RoleUser {
			for _, c := range m.Content {
				audit += c.Text
			}
		}
	}
	if !strings.Contains(audit, full) {
		t.Fatal("audit view must keep the original earlier note")
	}
}

// The oversized-prompt check and its retained window use the session-calibrated
// chars-per-token ratio, not a hardcoded chars/4: dense text must still be
// trimmed and the window must stay within budgetTokens.
func TestTrimOversizedPromptUsesCalibratedRatio(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startTestWith(t, s, "", minWindowModel)
	a.mu.Lock()
	a.charsPerToken = 1.0
	a.mu.Unlock()
	const n = 60_000 // 60K tokens at 1 char/token, over the 16K budget; 15K at chars/4
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
		Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: strings.Repeat("x", n)}},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := a.trimOversizedPrompt(a.Budget()); err != nil {
		t.Fatal(err)
	}
	var trims []*session.Trim
	for _, e := range a.entries {
		if e.Type == session.TypeTrim && e.Trim != nil {
			trims = append(trims, e.Trim)
		}
	}
	if len(trims) != 1 {
		t.Fatalf("trim entries = %d, want 1 for a dense 60K-token prompt", len(trims))
	}
	if got, maxBytes := trims[0].HeadBytes+trims[0].TailBytes, min(a.Budget().Effective/4, 32_000); got > maxBytes || got == 0 {
		t.Fatalf("retained window = %d bytes, want in (0, %d] at 1 char/token", got, maxBytes)
	}

	// Already-sent user messages (before an assistant reply) must NOT be
	// retroactively trimmed on normal preflight after charsPerToken calibrates
	// downward (preserving HistoryBound prefix binding and prompt cache).
	a2, _, _ := startTestWith(t, newScript(t), "", `"m":{"contextWindow":1000000,"maxOutputTokens":4096}`)
	if _, err := a2.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
		Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: strings.Repeat("x", 110_000)}},
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a2.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{
		Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "answered"}},
	}}); err != nil {
		t.Fatal(err)
	}
	a2.mu.Lock()
	a2.charsPerToken = 2.0
	a2.mu.Unlock()
	if err := a2.trimOversizedPrompt(a2.Budget()); err != nil {
		t.Fatal(err)
	}
	for _, e := range a2.entries {
		if e.Type == session.TypeTrim {
			t.Fatalf("normal preflight retroactively trimmed already-sent user message: %+v", e.Trim)
		}
	}
}
