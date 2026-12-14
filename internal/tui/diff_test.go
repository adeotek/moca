package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

const sampleDiff = "--- a.go\n+++ a.go\n@@ -1,4 +1,4 @@\n ctx\n-old one\n-old two\n+new one\n+new\x1b[2J two\n ctx2\n"

func TestDiffPreview(t *testing.T) {
	got := ansi.Strip(diffPreview(DefaultTheme(), true, sampleDiff, 80, 8))
	want := "    -old one\n    -old two\n    +new one\n    +new^[[2J two"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
	capped := ansi.Strip(diffPreview(DefaultTheme(), true, sampleDiff, 80, 3))
	if !strings.Contains(capped, "… 2 more changed lines · ctrl+o") || strings.Count(capped, "\n") != 2 {
		t.Fatalf("overflow: %q", capped)
	}
	// Inside a hunk, "----" is a removed "---" line, not a file header.
	if got := ansi.Strip(diffPreview(DefaultTheme(), true, "--- a.md\n+++ a.md\n@@ -1,1 +0,0 @@\n----\n", 80, 8)); got != "    ----" {
		t.Fatalf("removed --- line: %q", got)
	}
	if diffPreview(DefaultTheme(), true, "--- a\n+++ a\n", 80, 8) != "" || diffPreview(DefaultTheme(), true, "", 80, 8) != "" {
		t.Fatal("no changes, no preview")
	}
}

func TestEditItemShowsDiff(t *testing.T) {
	m := newTestModel()
	out, _ := simulate(m, m.handleAgent(agent.ToolEnd{
		Call:   llm.ToolCall{Name: "edit"},
		Result: tools.Result{Summary: "a.go [+2 −2]", Detail: sampleDiff},
	}))
	out = ansi.Strip(out)
	if !strings.Contains(out, "▸ #1 edit a.go [+2 −2]") || !strings.Contains(out, "    +new one") {
		t.Fatalf("edit item: %q", out)
	}
	out, _ = simulate(m, m.handleAgent(agent.ToolEnd{
		Call:   llm.ToolCall{Name: "read"},
		Result: tools.Result{Summary: "a.go", Detail: sampleDiff},
	}))
	out = ansi.Strip(out)
	if strings.Contains(out, "+new one") {
		t.Fatalf("only edit items preview a diff: %q", out)
	}
}

// Opening an edit item's pager pages the item's body — Result.Detail, already
// sanitized once at add — byte for byte, with the item line as the title. The
// record path in newPager must never touch an ordinary tool body (plan Task 2
// Step 5: "the existing direct-edit diff body [is] byte-unchanged").
func TestPagerKeepsTheDirectEditDiffBody(t *testing.T) {
	var s Items
	edit := s.AddTool(llm.ToolCall{Name: "edit"}, tools.Result{Summary: "a.go [+2 −2]", Detail: sampleDiff}, 0)
	p := newPager(edit, 80, 24, "#00ff00")
	if p.body != edit.Body || p.vp.GetContent() != edit.Body {
		t.Fatalf("the edit pager body is not the item body:\n got %q\nwant %q", p.body, edit.Body)
	}
	if p.body != Sanitize(sampleDiff) {
		t.Fatalf("the edit pager re-serializes the diff:\n got %q\nwant %q", p.body, Sanitize(sampleDiff))
	}
	if want := "#1 · edit a.go [+2 −2]"; p.title != want {
		t.Fatalf("the edit pager title draws the number once: %q != %q", p.title, want)
	}

	// A diff with no control bytes reaches the viewport exactly as Result.Detail
	// carried it: the extra Sanitize is a no-op, never a rewrite.
	plain := "--- a.go\n+++ a.go\n@@ -1 +1 @@\n-old one\n+new one\n"
	editPlain := s.AddTool(llm.ToolCall{Name: "edit"}, tools.Result{Summary: "a.go [+1 −1]", Detail: plain}, 0)
	if editPlain.Body != plain {
		t.Fatalf("the edit item body is not Result.Detail: %q", editPlain.Body)
	}
	p = newPager(editPlain, 80, 24, "#00ff00")
	if p.body != plain || p.vp.GetContent() != plain {
		t.Fatalf("the direct-edit pager body is not Result.Detail byte for byte:\n got %q\nwant %q", p.body, plain)
	}
	read := s.AddTool(llm.ToolCall{Name: "read"}, tools.Result{Summary: "a.go", Detail: plain}, 0)
	if read.Body != plain {
		t.Fatalf("the ordinary item body is not Result.Detail: %q", read.Body)
	}
	p = newPager(read, 80, 24, "#00ff00")
	if p.body != plain || p.vp.GetContent() != plain {
		t.Fatalf("an ordinary tool pager body is not Result.Detail byte for byte:\n got %q\nwant %q", p.body, plain)
	}
	if want := "#3 · read a.go"; p.title != want {
		t.Fatalf("the ordinary pager title draws the number once: %q != %q", p.title, want)
	}
}
