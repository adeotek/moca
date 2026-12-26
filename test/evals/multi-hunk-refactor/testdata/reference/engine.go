package pipeline

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// engine.go holds the report's calculation and rendering core. The helpers
// below compose the public formatting pieces into the lines the parser and
// the header formatter assemble into a report.
//
// Every formatter takes the caller's FormatOptions explicitly: there is no
// package-level state, so two renders with different options can run
// concurrently.

const (
	labelGap   = 1   // spaces between the label column and the value column
	emptyLabel = "-" // placeholder for an empty label
	minWidth   = 8   // narrowest label column any report may use
)

// NormalizeLabel trims a label, collapses internal whitespace and falls back
// to "-" for an empty result.
func NormalizeLabel(label string) string {
	out := strings.Join(strings.Fields(label), " ")
	if out == "" {
		return emptyLabel
	}
	return out
}

// FormatWithOptions renders one numeric value in opts.Currency with
// opts.Precision decimals, e.g. "USD 12.35".
func FormatWithOptions(value float64, opts FormatOptions) string {
	return opts.Currency + " " + strconv.FormatFloat(value, 'f', opts.Precision, 64)
}

// FormatDefault is the compatibility wrapper for callers written against the
// old package defaults: precision 2, currency "USD".
func FormatDefault(value float64) string {
	return FormatWithOptions(value, FormatOptions{Precision: 2, Currency: "USD"})
}

// PadRight pads s with spaces to width. A string already at or past the
// width is returned unchanged.
func PadRight(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return s + strings.Repeat(" ", width-len(s))
}

// PadLeft pads s with spaces on the left to width. A string already at or
// past the width is returned unchanged.
func PadLeft(s string, width int) string {
	if len(s) >= width {
		return s
	}
	return strings.Repeat(" ", width-len(s)) + s
}

// isBlankRow reports whether a row carries no data: an empty label and a
// zero value.
func isBlankRow(r Row) bool {
	return strings.TrimSpace(r.Label) == "" && r.Value == 0
}

// FilterRows returns a copy of rows without the blank ones.
func FilterRows(rows []Row) []Row {
	out := make([]Row, 0, len(rows))
	for _, r := range rows {
		if isBlankRow(r) {
			continue
		}
		out = append(out, r)
	}
	return out
}

// SortRows returns a copy of rows ordered by label (case-insensitive),
// breaking ties on the value.
func SortRows(rows []Row) []Row {
	out := make([]Row, len(rows))
	copy(out, rows)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := strings.ToLower(out[i].Label), strings.ToLower(out[j].Label)
		if a != b {
			return a < b
		}
		return out[i].Value < out[j].Value
	})
	return out
}

// RoundTo rounds v to the given number of decimal places. A negative number
// of places is treated as zero.
func RoundTo(v float64, places int) float64 {
	if places < 0 {
		places = 0
	}
	scale := math.Pow10(places)
	return math.Round(v*scale) / scale
}

// LabelWidth is the column width labels are padded to: wide enough for the
// header line ("Report (" + currency + ")") and the fixed summary labels, so
// the header, the row labels and the summary labels share one column.
func LabelWidth(opts FormatOptions) int {
	w := len("Report (" + opts.Currency + ")")
	for _, s := range []string{"total", "summary", "count"} {
		if len(s) > w {
			w = len(s)
		}
	}
	if w < minWidth {
		w = minWidth
	}
	return w
}

// FormatRow renders one label/value pair: the label padded to the report's
// column width, one gap space, then the formatted value.
func FormatRow(r Row, opts FormatOptions) string {
	return PadRight(NormalizeLabel(r.Label), LabelWidth(opts)) + strings.Repeat(" ", labelGap) + FormatWithOptions(r.Value, opts)
}

// sumValues totals every row's value. An empty slice sums to zero.
func sumValues(rows []Row) float64 {
	total := 0.0
	for _, r := range rows {
		total += r.Value
	}
	return total
}

// average returns the arithmetic mean of the rows' values, or zero when
// there are no rows.
func average(rows []Row) float64 {
	if len(rows) == 0 {
		return 0
	}
	return sumValues(rows) / float64(len(rows))
}

// minMax returns the smallest and largest value across the rows. An empty
// slice yields (0, 0).
func minMax(rows []Row) (float64, float64) {
	if len(rows) == 0 {
		return 0, 0
	}
	lo, hi := rows[0].Value, rows[0].Value
	for _, r := range rows[1:] {
		if r.Value < lo {
			lo = r.Value
		}
		if r.Value > hi {
			hi = r.Value
		}
	}
	return lo, hi
}

// variance returns the population variance of the rows' values, or zero for
// fewer than two rows.
func variance(rows []Row) float64 {
	if len(rows) < 2 {
		return 0
	}
	mean := average(rows)
	total := 0.0
	for _, r := range rows {
		d := r.Value - mean
		total += d * d
	}
	return total / float64(len(rows))
}

// StdDev returns the population standard deviation of the rows' values.
func StdDev(rows []Row) float64 {
	return math.Sqrt(variance(rows))
}

// Range returns the span between the largest and the smallest value.
func Range(rows []Row) float64 {
	lo, hi := minMax(rows)
	return hi - lo
}

// RenderTotals renders the line that closes the table: the total label in
// the label column and the sum of every row in the value column.
func RenderTotals(rows []Row, opts FormatOptions) string {
	label := PadRight("total", LabelWidth(opts)) + strings.Repeat(" ", labelGap)
	if len(rows) == 0 {
		return label + FormatWithOptions(0, opts)
	}
	return label + FormatWithOptions(sumValues(rows), opts)
}

// FormatShare renders a value's share of a total as an unsigned percentage
// with one decimal, e.g. "25.0%"; a zero total reads as "0%".
func FormatShare(v, total float64) string {
	if total == 0 {
		return "0%"
	}
	return strconv.FormatFloat(v/total*100, 'f', 1, 64) + "%"
}

// FormatDelta renders a signed difference in opts' currency: positive values
// carry an explicit "+" so a reader can tell growth from loss.
func FormatDelta(v float64, opts FormatOptions) string {
	if v > 0 {
		return "+" + FormatWithOptions(v, opts)
	}
	return FormatWithOptions(v, opts)
}

// Count returns how many rows carry data (blank rows excluded).
func Count(rows []Row) int {
	return len(FilterRows(rows))
}

// RenderCount renders the count line: how many rows contributed to the
// report, padded like the other summary lines.
func RenderCount(rows []Row, opts FormatOptions) string {
	label := PadRight("count", LabelWidth(opts)) + strings.Repeat(" ", labelGap)
	return label + strconv.Itoa(Count(rows))
}

// Highest returns the row with the largest value, or the empty row when
// there are none.
func Highest(rows []Row) Row {
	if len(rows) == 0 {
		return Row{}
	}
	best := rows[0]
	for _, r := range rows[1:] {
		if r.Value > best.Value {
			best = r
		}
	}
	return best
}

// Lowest returns the row with the smallest value, or the empty row when
// there are none.
func Lowest(rows []Row) Row {
	if len(rows) == 0 {
		return Row{}
	}
	worst := rows[0]
	for _, r := range rows[1:] {
		if r.Value < worst.Value {
			worst = r
		}
	}
	return worst
}

// RenderDetail renders an extended line for one label: the value, the row's
// share of the total and its distance from the average.
func RenderDetail(r Row, rows []Row, opts FormatOptions) string {
	line := PadRight(NormalizeLabel(r.Label), LabelWidth(opts)) + strings.Repeat(" ", labelGap) + FormatWithOptions(r.Value, opts)
	line += fmt.Sprintf("  (%s, %s)", FormatShare(r.Value, sumValues(rows)), FormatDelta(r.Value-average(rows), opts))
	return line
}

// RenderSummary renders the line below the totals: the average, smallest and
// largest value in the value column, each formatted like a row value.
func RenderSummary(rows []Row, opts FormatOptions) string {
	label := PadRight("summary", LabelWidth(opts)) + strings.Repeat(" ", labelGap)
	if len(rows) == 0 {
		return label + "(no rows)"
	}
	lo, hi := minMax(rows)
	return label + fmt.Sprintf("avg %s, min %s, max %s",
		FormatWithOptions(average(rows), opts), FormatWithOptions(lo, opts), FormatWithOptions(hi, opts))
}

// FindLabel returns the first row carrying the given label (matched
// case-insensitively after normalization) and whether it was found.
func FindLabel(rows []Row, label string) (Row, bool) {
	want := strings.ToLower(NormalizeLabel(label))
	for _, r := range rows {
		if strings.ToLower(NormalizeLabel(r.Label)) == want {
			return r, true
		}
	}
	return Row{}, false
}
