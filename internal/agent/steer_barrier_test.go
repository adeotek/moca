package agent

// Steering at the level the model sees: a queued message lets the call in
// flight run, lands after its complete tool batch (never between a call and
// its result) and is delivered exactly once.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
)

// steerOnce queues text from whatever hook runs first, exactly once.
type steerOnce struct {
	text string
	done bool
}

func (s *steerOnce) fire(a *Agent) {
	if s.done || a == nil {
		return
	}
	s.done = true
	a.Steer(s.text, "")
}

// transcriptShape returns the entry kinds in order plus the tool_result call ids
// and the user texts — the evidence for "pairs before text".
func transcriptShape(t *testing.T, path string) ([]string, []string, []string) {
	t.Helper()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var kinds, resultIDs, userTexts []string
	for _, e := range entries {
		switch e.Type {
		case session.TypeToolUse:
			if e.ToolUse != nil {
				kinds = append(kinds, "use:"+e.ToolUse.Call.ID)
			}
		case session.TypeToolResult:
			if e.ToolResult != nil {
				kinds = append(kinds, "result:"+e.ToolResult.CallID)
				resultIDs = append(resultIDs, e.ToolResult.CallID)
			}
		case session.TypeMessage:
			if e.Message != nil && e.Message.Role == llm.RoleUser {
				if txt := llm.TextOf(*e.Message); txt != "" {
					kinds = append(kinds, "user:"+txt)
					userTexts = append(userTexts, txt)
				}
			}
		}
	}
	return kinds, resultIDs, userTexts
}

func countText(list []string, s string) int {
	n := 0
	for _, v := range list {
		if strings.Contains(v, s) {
			n++
		}
	}
	return n
}

// Off scheduling is untouched: a message queued before the call still lets the
// call run, and lands after its result — exactly main's behavior.
func TestOffSteerSchedulingIsUnchanged(t *testing.T) {
	s := newScript(t, toolTurn([2]string{"read", `{"path":"a.txt"}`}), textTurn("read it"))
	var a *Agent
	steer := &steerOnce{text: "also check b.txt"}
	a, work, _ := startWith(t, s, 10, "", "", func(o *StartOptions) {
		o.Emit = func(e Event) {
			if _, ok := e.(ToolStart); ok {
				steer.fire(a)
			}
		}
	})
	defer a.Session().Close()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := a.Run(context.Background(), "read a.txt")
	if err != nil || out.Text != "read it" {
		t.Fatalf("run = %+v, %v", out, err)
	}
	_, ids, users := transcriptShape(t, a.Session().Path())
	if len(ids) != 1 {
		t.Fatalf("tool results = %v, want the read's result", ids)
	}
	bodies := s.bodies
	if len(bodies) < 2 {
		t.Fatalf("provider requests = %d", len(bodies))
	}
	got := ""
	for _, m := range bodies[1]["messages"].([]any) {
		mm, _ := m.(map[string]any)
		if mm != nil && mm["role"] == "tool" {
			got = mm["content"].(string)
		}
	}
	if !strings.Contains(got, "1|alpha") {
		t.Fatalf("off must still run the call the steer arrived before: %q", got)
	}
	if n := countText(users, steer.text); n != 1 {
		t.Fatalf("steering text appears %d times, want once", n)
	}
}
