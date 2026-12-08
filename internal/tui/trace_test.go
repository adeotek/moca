package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

// A codemode call prints one item — the compact action summary — and the
// per-call trace stays in the pager rather than adding scrollback items.
func TestCodemodeSummaryIsOneItem(t *testing.T) {
	m := newAgentModel(t)
	res := tools.Result{
		Summary: "ran 2 commands (rtk grep <args>; ls <args>) (4840ms)",
		Detail:  "codemode trace: 2 calls\n▸ shell rtk grep <args> [exit 0]\n▸ shell ls <args> [exit 0]",
		Trace: []tools.TraceRow{
			{Name: "shell", Summary: "rtk grep <args> [exit 0]", Subject: "rtk grep <args>"},
			{Name: "shell", Summary: "ls <args> [exit 0]", Subject: "ls <args>"},
		},
	}
	_, cmd := m.Update(agentEventMsg{agent.ToolEnd{
		Call:   llm.ToolCall{Name: "codemode"},
		Result: res,
	}})
	out := ansi.Strip(drained(m, cmd))
	if !strings.Contains(out, "codemode ran 2 commands (rtk grep <args>; ls <args>) (4840ms)") {
		t.Fatalf("scrollback:\n%s", out)
	}
	if it, ok := m.items.Get(1); !ok || it.Line != "▸ #1 codemode ran 2 commands (rtk grep <args>; ls <args>) (4840ms)" {
		t.Fatalf("item #1 = %+v", it)
	}
	if _, ok := m.items.Get(2); ok {
		t.Fatal("a trace must not add scrollback items")
	}
	if it, _ := m.items.Get(1); !strings.Contains(it.Body, "codemode trace: 2 calls") {
		t.Fatalf("pager body = %q", it.Body)
	}
}

// A summary that already names its tool prints one name, not two.
func TestToolItemDoesNotRepeatTheName(t *testing.T) {
	var items Items
	it := items.AddTool(llm.ToolCall{Name: "codemode"}, tools.Result{Summary: "codemode: stopped (steer)", Content: "{}"})
	if it.Line != "▸ #1 codemode stopped (steer)" {
		t.Fatalf("line = %q", it.Line)
	}
}

// The replayed item (and the live activity row) names the program's lane and
// size instead of an empty suffix.
func TestCodemodeToolArgSummary(t *testing.T) {
	got := toolArgSummary(llm.ToolCall{Name: "codemode", Input: []byte(`{"program":"a\nb\n","lane":"live"}`)})
	if got != "program (live lane, 2 lines)" {
		t.Fatalf("toolArgSummary = %q", got)
	}
	if got := toolArgSummary(llm.ToolCall{Name: "codemode", Input: []byte(`{"program":"return 1"}`)}); got != "program (stage lane, 1 lines)" {
		t.Fatalf("default-lane summary = %q", got)
	}
}
