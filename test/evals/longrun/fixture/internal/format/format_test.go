package format

import (
	"strings"
	"testing"

	"example.com/ledger/internal/ledger"
)

func TestRenderList(t *testing.T) {
	out := RenderList([]ledger.Transaction{
		{Date: "2026-01-03", Category: "food", Amount: 12.5},
	})
	for _, want := range []string{"DATE", "CATEGORY", "AMOUNT", "2026-01-03", "food", "12.50", "TOTAL"} {
		if !strings.Contains(out, want) {
			t.Fatalf("RenderList output missing %q:\n%s", want, out)
		}
	}
}
