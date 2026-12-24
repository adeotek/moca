package tui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/session"
)

// /compact on a fresh session must not send a summary request: the model
// reports nothing to compact.
func TestCompactNothing(t *testing.T) {
	m := newAgentModel(t)
	m.input.SetBuffer("/compact")
	m.syncTextarea()
	_, cmd := m.Update(key("enter"))
	if !m.compacting || cmd == nil {
		t.Fatal("compact must mark the model busy and return a command")
	}
	out, _ := simulate(m, cmd)
	if m.compacting {
		t.Fatal("the busy flag clears when the compaction finishes")
	}
	if !strings.Contains(out, "nothing to compact") {
		t.Fatalf("expected a nothing-to-compact note, got %q", out)
	}
}

// A run must not start (and /clear must not swap sessions) while a /compact
// is in flight — it appends to the transcript.
func TestCompactingBlocksRun(t *testing.T) {
	m := newAgentModel(t)
	m.input.SetBuffer("/compact")
	m.syncTextarea()
	m.Update(key("enter"))
	if !m.compacting {
		t.Fatal("setup: compact in flight")
	}
	settle(m) // flush the command echo the dropped enter cmd left in flight
	old := m.agent
	m.input.SetBuffer("hello")
	m.syncTextarea()
	_, cmd := m.Update(key("enter"))
	if m.running || !strings.Contains(printed(cmd), "/compact") {
		t.Fatalf("a run must not start while compacting: %q", printed(cmd))
	}
	m.input.SetBuffer("/clear")
	m.syncTextarea()
	m.Update(key("enter"))
	if m.agent != old {
		t.Fatal("/clear must wait for the compaction")
	}
	// A `!` note would race the compaction (excluded from its summary, or
	// dropped by the rebuilt context behind its cut boundary).
	settle(m)
	m.input.SetBuffer("!ls")
	m.syncTextarea()
	_, cmd = m.Update(key("enter"))
	if out, _ := simulate(m, cmd); m.shellBusy || !strings.Contains(out, "/compact") {
		t.Fatalf("`!` must be refused while compacting: %q", out)
	}
	m.Update(compactDoneMsg{err: nil})
	if m.compacting {
		t.Fatal("done clears the flag")
	}
}

// A refused submit keeps the draft — and its paste chips — editable, and adds
// nothing to the history (Task 5 row 7).
func TestRefusalKeepsTheDraft(t *testing.T) {
	m := newAgentModel(t)
	big := strings.Repeat("x\n", 60)
	m.input.Paste(big) // a chip: the refusal must not lose the content behind it
	if got := m.input.Buffer(); got != "[paste 60 lines #1]" {
		t.Fatalf("setup: %q", got)
	}
	m.compacting = true
	out := drained(m, m.submit())
	if got := m.input.Buffer(); got != "[paste 60 lines #1]" || !strings.Contains(out, "/compact") {
		t.Fatalf("a refusal during /compact keeps the draft: %q / %q", got, out)
	}
	if len(m.input.History()) != 0 {
		t.Fatalf("a refused line must not enter the history: %v", m.input.History())
	}
	m.compacting = false
	m.shellBusy = true
	out = drained(m, m.submit())
	if got := m.input.Buffer(); got != "[paste 60 lines #1]" || !strings.Contains(out, "! command is still running") {
		t.Fatalf("a refusal during a ! command keeps the draft: %q / %q", got, out)
	}
	// An accepted submit still clears the composer and remembers the line.
	m.shellBusy = false
	if cmd := m.submit(); cmd == nil {
		t.Fatal("an accepted submit starts the run")
	}
	if got := m.input.Buffer(); got != "" {
		t.Fatalf("an accepted submit clears the draft: %q", got)
	}
	if h := m.input.History(); len(h) != 1 || !strings.HasPrefix(h[0], "x\n") {
		t.Fatalf("an accepted submit is remembered, expanded: %v", h)
	}
}

// The shell arm follows the same rule (Task 5 row 7): a `!` command refused
// while a run, a /compact or another shell command is in flight keeps its
// draft, adds no history entry and echoes no user band — the refusal is the
// only output, and only an accepted submission consumes the line.
func TestShellRefusalKeepsTheDraft(t *testing.T) {
	for _, tc := range []struct {
		name string
		set  func(*model)
		want string
	}{
		{"running", func(m *model) { m.running = true }, "finish or interrupt the run first"},
		{"compacting", func(m *model) { m.compacting = true }, "/compact is still running"},
		{"shellBusy", func(m *model) { m.shellBusy = true }, "! command is still running"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newAgentModel(t)
			m.input.SetBuffer("!sleep 5")
			m.syncTextarea()
			tc.set(m)
			out := drained(m, m.submit())
			if got := m.input.Buffer(); got != "!sleep 5" {
				t.Errorf("a refused ! command lost its draft: %q", got)
			}
			if h := m.input.History(); len(h) != 0 {
				t.Errorf("a refused ! command entered the history: %v", h)
			}
			if strings.Contains(out, userMarker+"!sleep 5") {
				t.Errorf("a refused ! command echoed a user band: %q", out)
			}
			if !strings.Contains(out, tc.want) {
				t.Errorf("the refusal must say why: %q", out)
			}
		})
	}
}

// esc cancels an in-flight /compact; a cancelled compaction reports itself
// instead of looking like an error.
func TestCompactEscapeCancels(t *testing.T) {
	m := newAgentModel(t)
	m.input.SetBuffer("/compact")
	m.syncTextarea()
	m.Update(key("enter"))
	if !m.compacting || m.compactCancel == nil {
		t.Fatal("compact must be cancellable")
	}
	settle(m) // flush the command echo the dropped enter cmd left in flight
	cancelled := false
	m.compactCancel = func() { cancelled = true }
	m.Update(key("esc"))
	if !cancelled {
		t.Fatal("esc must cancel the compaction")
	}
	_, cmd := m.Update(compactDoneMsg{err: context.Canceled})
	if m.compacting || m.compactCancel != nil {
		t.Fatal("cancel clears the busy state")
	}
	if !strings.Contains(printed(cmd), "compaction cancelled") {
		t.Fatalf("cancelled compaction note: %q", printed(cmd))
	}
}

// /compact --all summarizes the whole live window: the compaction entry keeps
// no boundary (FirstKeptEntryID empty) and the focus text reaches the request.
func TestCompactAllParsesAndSummarizes(t *testing.T) {
	m := newAgentModel(t)
	if err := m.agent.AddNote("hello to compact"); err != nil {
		t.Fatal(err)
	}
	m.input.SetBuffer("/compact --all keep the API names")
	m.syncTextarea()
	_, cmd := m.Update(key("enter"))
	if !m.compacting || cmd == nil {
		t.Fatal("compact --all must mark the model busy and return a command")
	}
	simulate(m, cmd)
	if m.compacting {
		t.Fatal("the busy flag clears when the compaction finishes")
	}
	entries, err := session.ReadFile(m.agent.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	c, _ := session.LatestCompaction(entries)
	if c == nil || c.FirstKeptEntryID != "" {
		t.Fatalf("--all compaction must keep no boundary: %+v", c)
	}
}

// /fold reports an empty fold and is refused while a run is in flight; the
// same mid-run refusal guards /compact --all.
func TestFoldCommandAndCompactAllRefusal(t *testing.T) {
	m := newAgentModel(t)
	m.input.SetBuffer("/fold")
	m.syncTextarea()
	_, cmd := m.Update(key("enter"))
	if out, _ := simulate(m, cmd); !strings.Contains(out, "nothing to fold") {
		t.Fatalf("empty /fold output: %q", out)
	}
	m.running = true
	m.input.SetBuffer("/fold")
	m.syncTextarea()
	_, cmd = m.Update(key("enter"))
	if out, _ := simulate(m, cmd); !strings.Contains(out, "finish or interrupt the run first") {
		t.Fatalf("/fold mid-run refusal: %q", out)
	}
	m.input.SetBuffer("/compact --all focus words")
	m.syncTextarea()
	_, cmd = m.Update(key("enter"))
	if out, _ := simulate(m, cmd); !strings.Contains(out, "finish or interrupt the run first") {
		t.Fatalf("/compact --all mid-run refusal: %q", out)
	}
}

// toolCallTurn scripts one streaming tool call (openai-completions deltas).
func toolCallTurn(id, name, args string) string {
	a, _ := json.Marshal(args)
	return fmt.Sprintf("data: {\"choices\":[{\"delta\":{\"tool_calls\":[{\"index\":0,\"id\":%q,"+
		"\"type\":\"function\",\"function\":{\"name\":%q,\"arguments\":%s}}]}}]}\n\n"+
		"data: {\"choices\":[{\"delta\":{},\"finish_reason\":\"tool_calls\"}]}\n\ndata: [DONE]\n\n",
		id, name, a)
}

// M-1: /fold drops context tokens, so the status bar must refresh right away
// instead of waiting for the next run's event.
func TestFoldRefreshesStatusBar(t *testing.T) {
	work := t.TempDir()
	big := strings.Repeat(strings.Repeat("x", 99)+"\n", 400)
	if err := os.WriteFile(filepath.Join(work, "big.txt"), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newGoalServer(t, toolCallTurn("c1", "read", `{"path":"big.txt"}`), goalTextTurn("read it"))
	m, _ := newGoalModel(t, s, work)
	if _, err := m.agent.Run(context.Background(), "read big.txt"); err != nil {
		t.Fatal(err)
	}
	m.refreshStatus()
	m.input.SetBuffer("/fold")
	m.syncTextarea()
	_, cmd := m.Update(key("enter"))
	out, _ := simulate(m, cmd)
	if !strings.Contains(out, "folded 1 tool results") {
		t.Fatalf("/fold output: %q", out)
	}
	// /fold resets the usage anchor, so the live estimate changes while the
	// status bar still holds the old value unless the command refreshes it.
	if want := m.agent.Status().ContextTokens; m.status.Used != want {
		t.Fatalf("/fold left the status bar stale: Used %d, agent has %d", m.status.Used, want)
	}
}
