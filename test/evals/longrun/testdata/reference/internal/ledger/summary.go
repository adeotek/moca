package ledger

import (
	"fmt"
	"sort"
	"time"
)

// GroupTotal is one summary group's count and amount.
type GroupTotal struct {
	Group  string
	Count  int
	Amount float64
}

// SummaryResult is the ordered summary with overall totals.
type SummaryResult struct {
	Groups      []GroupTotal
	TotalCount  int
	TotalAmount float64
}

// SummaryOptions selects grouping, ordering and limit.
type SummaryOptions struct {
	By   string // "category" (default), "month" or "weekday"
	Sort string // "name" (default), "count", "amount" or "avg"
	Top  int    // 0 = all groups
}

// Summary groups transactions, sorts the groups and applies Top.
func Summary(transactions []Transaction, opts SummaryOptions) (SummaryResult, error) {
	by := opts.By
	if by == "" {
		by = "category"
	}
	if by != "category" && by != "month" && by != "weekday" && by != "quarter" {
		return SummaryResult{}, fmt.Errorf("invalid --by %q (want category, month, weekday or quarter)", opts.By)
	}
	order := opts.Sort
	if order == "" {
		order = "name"
	}
	if order != "name" && order != "count" && order != "amount" && order != "avg" {
		return SummaryResult{}, fmt.Errorf("invalid --sort %q (want name, count, amount or avg)", opts.Sort)
	}
	if opts.Top < 0 {
		return SummaryResult{}, fmt.Errorf("--top must be >= 0")
	}

	res := SummaryResult{Groups: make([]GroupTotal, 0)}
	byGroup := map[string]*GroupTotal{}
	for _, t := range transactions {
		key := t.Category
		switch by {
		case "month":
			key = t.Date
			if len(key) >= 7 {
				key = key[:7]
			}
		case "weekday":
			key = t.Date
			if d, err := time.Parse("2006-01-02", t.Date); err == nil {
				key = d.Weekday().String()
			}
		case "quarter":
			key = t.Date
			if d, err := time.Parse("2006-01-02", t.Date); err == nil {
				key = fmt.Sprintf("%d-Q%d", d.Year(), (int(d.Month())-1)/3+1)
			}
		}
		g := byGroup[key]
		if g == nil {
			g = &GroupTotal{Group: key}
			byGroup[key] = g
		}
		g.Count++
		g.Amount += t.Amount
		res.TotalCount++
		res.TotalAmount += t.Amount
	}
	for _, g := range byGroup {
		res.Groups = append(res.Groups, *g)
	}
	sort.Slice(res.Groups, func(i, j int) bool {
		a, b := res.Groups[i], res.Groups[j]
		switch order {
		case "count":
			if a.Count != b.Count {
				return a.Count > b.Count
			}
		case "amount":
			if a.Amount != b.Amount {
				return a.Amount > b.Amount
			}
		case "avg":
			aa, ba := a.Amount/float64(max(a.Count, 1)), b.Amount/float64(max(b.Count, 1))
			if aa != ba {
				return aa > ba
			}
		}
		return a.Group < b.Group
	})
	if opts.Top > 0 && len(res.Groups) > opts.Top {
		other := GroupTotal{Group: "OTHER"}
		for _, g := range res.Groups[opts.Top:] {
			other.Count += g.Count
			other.Amount += g.Amount
		}
		kept := make([]GroupTotal, 0, opts.Top+1)
		kept = append(kept, res.Groups[:opts.Top]...)
		kept = append(kept, other)
		res.Groups = kept
	}
	return res, nil
}
