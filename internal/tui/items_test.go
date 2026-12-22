package tui

import (
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

func TestItems(t *testing.T) {
	var s Items
	th := s.AddThinking("a\nb\nc", 0)
	if th.N != 1 || th.Line != "⋯ #1 thinking 3 lines" {
		t.Fatal(th.Line)
	}
	ok := s.AddTool(llm.ToolCall{Name: "edit"}, tools.Result{Summary: "main.go [+3 −1]", Detail: "DIFF", Content: "c"})
	if ok.Line != "▸ #2 edit main.go [+3 −1]" || ok.Body != "DIFF" {
		t.Fatal(ok)
	}
	bad := s.AddTool(llm.ToolCall{Name: "read"}, tools.Result{IsError: true, Content: "no such file\nmore"})
	if bad.Line != "✗ #3 read no such file" || bad.Body != "no such file\nmore" {
		t.Fatal(bad)
	}
	if last, _ := s.Last(); last.N != 3 {
		t.Fatal("last")
	}
	if got, ok := s.Get(2); !ok || got.Kind != "tool" {
		t.Fatal("get")
	}
	if _, ok := s.Get(9); ok {
		t.Fatal("missing")
	}
	pct := s.AddTool(llm.ToolCall{Name: "shell"}, tools.Result{Summary: "echo 100% [exit 0]"})
	if pct.Line != "▸ #4 shell echo 100% [exit 0]" {
		t.Fatal("summaries are never format strings:", pct.Line)
	}
	// A streamed thinking block carries its duration; a zero one omits it.
	if d := s.AddThinking("x", 12*time.Second); d.Line != "⋯ #5 thinking 1 line · 12s" {
		t.Fatal(d.Line)
	}
	if d := s.AddThinking("x", 500*time.Millisecond); d.Line != "⋯ #6 thinking 1 line · <1s" {
		t.Fatal(d.Line)
	}
}

// A summary that already names its tool prints one name, not two; a summary
// that does not lead with the tool's own name is untouched.
func TestToolItemDoesNotRepeatTheName(t *testing.T) {
	var s Items
	bad := s.AddTool(llm.ToolCall{Name: "shell"}, tools.Result{IsError: true, Summary: "shell: syntax", Content: "boom"})
	if bad.Line != "✗ #1 shell syntax" {
		t.Fatalf("line = %q", bad.Line)
	}
	ok := s.AddTool(llm.ToolCall{Name: "write"}, tools.Result{Summary: "write: stopped"})
	if ok.Line != "▸ #2 write stopped" {
		t.Fatalf("line = %q", ok.Line)
	}
	plain := s.AddTool(llm.ToolCall{Name: "read"}, tools.Result{Summary: "a/b.go 1-10/40"})
	if plain.Line != "▸ #3 read a/b.go 1-10/40" {
		t.Fatalf("line = %q", plain.Line)
	}
	// A historical tool call replays as an ordinary tool row: the name
	// stands alone, tight, and its stored content is the body.
	legacy := s.AddTool(llm.ToolCall{Name: "legacy_tool"}, tools.Result{Content: `{"version":1}`})
	if legacy.Line != "▸ #4 legacy_tool" || legacy.Body != `{"version":1}` {
		t.Fatalf("legacy row = %+v", legacy)
	}
}

func TestLastOfKind(t *testing.T) {
	var s Items
	if _, ok := s.LastOfKind("thinking"); ok {
		t.Fatal("empty")
	}
	s.AddThinking("one", 0)
	s.AddTool(llm.ToolCall{Name: "ls"}, tools.Result{Summary: "x"})
	th, ok := s.LastOfKind("thinking")
	if !ok || th.N != 1 {
		t.Fatalf("last thinking: %+v", th)
	}
	if tl, _ := s.LastOfKind("tool"); tl.N != 2 {
		t.Fatalf("last tool: %+v", tl)
	}
}

var _ = strings.Contains
