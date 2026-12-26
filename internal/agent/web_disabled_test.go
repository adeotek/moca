package agent

import (
	"context"
	"os"
	"testing"
)

// A disabled web tool (web.enabled:false) is left out of the session
// registry — the model never sees its schema — and skips resolving the search
// key: an unset env: variable no longer fails Start (SPECS §4/§10).
func TestWebDisabledOmitsToolAndSkipsSearchKey(t *testing.T) {
	if os.Getenv("MOCA_UNSET_WEB_KEY_TEST") != "" {
		t.Skip("the unset-key canary must be unset")
	}
	s := newScript(t, textTurn("ok"))
	a, _, _ := startTestWith(t, s,
		`"web":{"enabled":false,"search":{"provider":"exa","apiKey":"env:MOCA_UNSET_WEB_KEY_TEST"}}`, "")
	defer a.Close()
	if !a.opts.Env.WebDisabled {
		t.Fatal("env.WebDisabled must be set when web.enabled is false")
	}
	if _, err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	tools := s.bodies[0]["tools"].([]any)
	var names []string
	for _, raw := range tools {
		tm := raw.(map[string]any)
		// openai-completions wraps each spec as {"type":"function","function":{...}}.
		if fn, ok := tm["function"].(map[string]any); ok {
			tm = fn
		}
		names = append(names, tm["name"].(string))
	}
	if len(names) != 7 {
		t.Fatalf("want the other 7 built-in tools, got %d: %v", len(names), names)
	}
	want := map[string]bool{"read": false, "write": false, "edit": false, "shell": false, "search": false, "ls": false, "mcp": false}
	for _, n := range names {
		if n == "web" {
			t.Fatalf("the web tool must not be offered when disabled: %v", names)
		}
		if _, ok := want[n]; ok {
			want[n] = true
		}
	}
	for n, seen := range want {
		if !seen {
			t.Fatalf("tool %q missing from %v", n, names)
		}
	}
}
