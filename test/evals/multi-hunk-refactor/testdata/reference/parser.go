package pipeline

import (
	"fmt"
	"strconv"
	"strings"
)

// Row is one input record: a label and a numeric value.
type Row struct {
	Label string
	Value float64
}

// ParseRows parses "label,value" lines. Blank lines and lines starting with
// "#" are comments and are skipped; every other line must hold exactly one
// comma followed by a parseable number.
func ParseRows(input string) ([]Row, error) {
	var rows []Row
	for i, line := range strings.Split(input, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		label, raw, ok := strings.Cut(line, ",")
		if !ok {
			return nil, fmt.Errorf("line %d: missing comma", i+1)
		}
		raw = strings.TrimSpace(raw)
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("line %d: bad value %q", i+1, raw)
		}
		rows = append(rows, Row{Label: NormalizeLabel(label), Value: v})
	}
	return rows, nil
}

// FormatReport parses input and renders the full report: the header line, one
// line per row, the totals line and the summary line, all with opts.
func FormatReport(input string, opts FormatOptions) (string, error) {
	rows, err := ParseRows(input)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(Header(opts))
	b.WriteString("\n")
	for _, r := range rows {
		b.WriteString(FormatRow(r, opts))
		b.WriteString("\n")
	}
	b.WriteString(RenderTotals(rows, opts))
	b.WriteString("\n")
	b.WriteString(RenderSummary(rows, opts))
	b.WriteString("\n")
	return b.String(), nil
}
