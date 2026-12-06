package tools

import "testing"

// The off surface is the identity the mode switch must preserve: eight builtins,
// in registry order, and nothing else. A later phase adds a tool only in mode
// "on" — this test is what makes "off is main" checkable rather than asserted.
func TestBuiltinsAreTheOffSurface(t *testing.T) {
	want := []string{"read", "write", "edit", "shell", "search", "ls", "web", "mcp"}
	specs := NewRegistry(Builtins()...).Specs()
	if len(specs) != len(want) {
		t.Fatalf("Builtins declares %d tools, want %d", len(specs), len(want))
	}
	for i, n := range want {
		if specs[i].Name != n {
			t.Fatalf("Builtins[%d] = %q, want %q (order is part of the identity)", i, specs[i].Name, n)
		}
	}
}
