package ledger

import (
	"fmt"
	"time"
)

// FilterRange keeps transactions whose date is within the inclusive range.
// Empty from/to leaves that bound open.
func FilterRange(transactions []Transaction, from, to string) ([]Transaction, error) {
	if from != "" {
		if _, err := time.Parse("2006-01-02", from); err != nil {
			return nil, fmt.Errorf("invalid --from %q (want YYYY-MM-DD)", from)
		}
	}
	if to != "" {
		if _, err := time.Parse("2006-01-02", to); err != nil {
			return nil, fmt.Errorf("invalid --to %q (want YYYY-MM-DD)", to)
		}
	}
	if from != "" && to != "" && from > to {
		return nil, fmt.Errorf("--from must be <= --to")
	}
	if from == "" && to == "" {
		return transactions, nil
	}
	out := make([]Transaction, 0, len(transactions))
	for _, t := range transactions {
		if from != "" && t.Date < from {
			continue
		}
		if to != "" && t.Date > to {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}
