package format

import (
	"fmt"
	"strings"

	"example.com/ledger/internal/ledger"
)

// RenderList formats the transactions as an aligned table with a TOTAL row.
func RenderList(transactions []ledger.Transaction) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-10s %-12s %8s\n", "DATE", "CATEGORY", "AMOUNT")
	total := 0.0
	for _, t := range transactions {
		fmt.Fprintf(&b, "%-10s %-12s %8.2f\n", t.Date, t.Category, t.Amount)
		total += t.Amount
	}
	fmt.Fprintf(&b, "%-23s %8.2f\n", "TOTAL", total)
	return b.String()
}
