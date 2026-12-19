package ledger

import (
	"math"
	"strings"
	"testing"
	"time"
)

func sampleTransactions() []Transaction {
	return []Transaction{
		{Date: "2026-01-03", Category: "food", Amount: 12.50},
		{Date: "2026-01-04", Category: "transport", Amount: 3.20},
		{Date: "2026-01-05", Category: "food", Amount: 7.30},
		{Date: "2026-01-06", Category: "books", Amount: 18.00},
		{Date: "2026-01-07", Category: "transport", Amount: 24.60},
		{Date: "2026-02-02", Category: "food", Amount: 5.00},
		{Date: "2026-02-03", Category: "books", Amount: 9.50},
	}
}

func groupNames(groups []GroupTotal) string {
	names := make([]string, 0, len(groups))
	for _, g := range groups {
		names = append(names, g.Group)
	}
	return strings.Join(names, ",")
}

func TestSummary(t *testing.T) {
	txs := sampleTransactions()

	res, err := Summary(txs, SummaryOptions{})
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if got := groupNames(res.Groups); got != "books,food,transport" {
		t.Fatalf("default order = %s", got)
	}
	if res.TotalCount != 7 || math.Abs(res.TotalAmount-80.10) > 1e-9 {
		t.Fatalf("totals = %d/%.2f", res.TotalCount, res.TotalAmount)
	}
	want := map[string]GroupTotal{
		"books":     {Group: "books", Count: 2, Amount: 27.50},
		"food":      {Group: "food", Count: 3, Amount: 24.80},
		"transport": {Group: "transport", Count: 2, Amount: 27.80},
	}
	for _, g := range res.Groups {
		w := want[g.Group]
		if g.Count != w.Count || math.Abs(g.Amount-w.Amount) > 1e-9 {
			t.Fatalf("group %s = %+v, want %+v", g.Group, g, w)
		}
	}

	byCount, err := Summary(txs, SummaryOptions{Sort: "count"})
	if err != nil {
		t.Fatalf("Summary(sort=count): %v", err)
	}
	if got := groupNames(byCount.Groups); got != "food,books,transport" {
		t.Fatalf("count order = %s", got)
	}
	byAmount, err := Summary(txs, SummaryOptions{Sort: "amount"})
	if err != nil {
		t.Fatalf("Summary(sort=amount): %v", err)
	}
	if got := groupNames(byAmount.Groups); got != "transport,books,food" {
		t.Fatalf("amount order = %s", got)
	}
	byAvg, err := Summary(txs, SummaryOptions{Sort: "avg"})
	if err != nil {
		t.Fatalf("Summary(sort=avg): %v", err)
	}
	if got := groupNames(byAvg.Groups); got != "transport,books,food" {
		t.Fatalf("avg order = %s", got)
	}

	top, err := Summary(txs, SummaryOptions{Sort: "amount", Top: 2})
	if err != nil {
		t.Fatalf("Summary(top=2): %v", err)
	}
	if got := groupNames(top.Groups); got != "transport,books,OTHER" {
		t.Fatalf("top order = %s", got)
	}
	if top.Groups[2].Count != 3 || math.Abs(top.Groups[2].Amount-24.80) > 1e-9 {
		t.Fatalf("OTHER = %+v", top.Groups[2])
	}
	if top.TotalCount != 7 || math.Abs(top.TotalAmount-80.10) > 1e-9 {
		t.Fatalf("top totals = %d/%.2f, want 7/80.10", top.TotalCount, top.TotalAmount)
	}
	all, err := Summary(txs, SummaryOptions{Top: 9})
	if err != nil {
		t.Fatalf("Summary(top=9): %v", err)
	}
	if got := groupNames(all.Groups); got != "books,food,transport" {
		t.Fatalf("top >= len should add no OTHER: %s", got)
	}

	months, err := Summary(txs, SummaryOptions{By: "month"})
	if err != nil {
		t.Fatalf("Summary(by=month): %v", err)
	}
	if got := groupNames(months.Groups); got != "2026-01,2026-02" {
		t.Fatalf("month order = %s", got)
	}
	if months.Groups[0].Count != 5 || math.Abs(months.Groups[0].Amount-65.60) > 1e-9 {
		t.Fatalf("2026-01 = %+v", months.Groups[0])
	}
	if months.Groups[1].Count != 2 || math.Abs(months.Groups[1].Amount-14.50) > 1e-9 {
		t.Fatalf("2026-02 = %+v", months.Groups[1])
	}

	weekdays, err := Summary(txs, SummaryOptions{By: "weekday"})
	if err != nil {
		t.Fatalf("Summary(by=weekday): %v", err)
	}
	if got := groupNames(weekdays.Groups); got != "Monday,Saturday,Sunday,Tuesday,Wednesday" {
		t.Fatalf("weekday order = %s", got)
	}
	if weekdays.Groups[0].Count != 2 || math.Abs(weekdays.Groups[0].Amount-12.30) > 1e-9 {
		t.Fatalf("Monday = %+v", weekdays.Groups[0])
	}
	if weekdays.Groups[3].Count != 2 || math.Abs(weekdays.Groups[3].Amount-27.50) > 1e-9 {
		t.Fatalf("Tuesday = %+v", weekdays.Groups[3])
	}

	quarters, err := Summary([]Transaction{
		{Date: "2026-01-15", Category: "a", Amount: 10.00},
		{Date: "2026-04-15", Category: "b", Amount: 20.00},
	}, SummaryOptions{By: "quarter"})
	if err != nil {
		t.Fatalf("Summary(by=quarter): %v", err)
	}
	if got := groupNames(quarters.Groups); got != "2026-Q1,2026-Q2" {
		t.Fatalf("quarter order = %s", got)
	}
	if quarters.Groups[1].Count != 1 || math.Abs(quarters.Groups[1].Amount-20.00) > 1e-9 {
		t.Fatalf("2026-Q2 = %+v", quarters.Groups[1])
	}

	empty, err := Summary(nil, SummaryOptions{})
	if err != nil {
		t.Fatalf("Summary(empty): %v", err)
	}
	if empty.Groups == nil || len(empty.Groups) != 0 || empty.TotalCount != 0 || empty.TotalAmount != 0 {
		t.Fatalf("empty summary = %+v", empty)
	}

	if _, err := Summary(txs, SummaryOptions{By: "week"}); err == nil ||
		err.Error() != `invalid --by "week" (want category, month, weekday or quarter)` {
		t.Fatalf("bad --by error = %v", err)
	}
	if _, err := Summary(txs, SummaryOptions{Sort: "date"}); err == nil ||
		err.Error() != `invalid --sort "date" (want name, count, amount or avg)` {
		t.Fatalf("bad --sort error = %v", err)
	}
	if _, err := Summary(txs, SummaryOptions{Top: -1}); err == nil ||
		err.Error() != "--top must be >= 0" {
		t.Fatalf("bad --top error = %v", err)
	}
}

func TestFilterRange(t *testing.T) {
	txs := sampleTransactions()
	got, err := FilterRange(txs, "2026-01-05", "2026-01-31")
	if err != nil {
		t.Fatalf("FilterRange: %v", err)
	}
	if len(got) != 3 || got[0].Date != "2026-01-05" || got[2].Date != "2026-01-07" {
		t.Fatalf("range = %+v", got)
	}
	if got, err := FilterRange(txs, "", "2026-01-04"); err != nil || len(got) != 2 {
		t.Fatalf("upper bound = %d rows, err %v", len(got), err)
	}
	if got, err := FilterRange(txs, "2026-02-01", ""); err != nil || len(got) != 2 {
		t.Fatalf("lower bound = %d rows, err %v", len(got), err)
	}
	if got, err := FilterRange(txs, "", ""); err != nil || len(got) != len(txs) {
		t.Fatalf("open range = %d rows, err %v", len(got), err)
	}
	if _, err := FilterRange(txs, "bad", ""); err == nil ||
		err.Error() != `invalid --from "bad" (want YYYY-MM-DD)` {
		t.Fatalf("bad --from error = %v", err)
	}
	if _, err := FilterRange(txs, "", "bad"); err == nil ||
		err.Error() != `invalid --to "bad" (want YYYY-MM-DD)` {
		t.Fatalf("bad --to error = %v", err)
	}
	if _, err := FilterRange(txs, "2026-02-01", "2026-01-01"); err == nil ||
		err.Error() != "--from must be <= --to" {
		t.Fatalf("reversed range error = %v", err)
	}
	if _, err := time.Parse("2006-01-02", "2026-01-05"); err != nil {
		t.Fatal(err)
	}
}
