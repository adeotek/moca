package format

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"math"
	"strings"

	"example.com/ledger/internal/ledger"
)

func round2(v float64) float64 { return math.Round(v*100) / 100 }
func round1(v float64) float64 { return math.Round(v*10) / 10 }

func groupAvg(g ledger.GroupTotal) float64 {
	if g.Count == 0 {
		return 0
	}
	return round2(g.Amount / float64(g.Count))
}

func groupShare(g ledger.GroupTotal, total float64) float64 {
	if total == 0 {
		return 0
	}
	return round1(g.Amount / total * 100)
}

type summaryJSON struct {
	Groups []groupJSON `json:"groups"`
	Total  totalJSON   `json:"total"`
}

type groupJSON struct {
	Group  string  `json:"group"`
	Count  int     `json:"count"`
	Avg    float64 `json:"avg"`
	Amount float64 `json:"amount"`
	Share  float64 `json:"share"`
}

type totalJSON struct {
	Count  int     `json:"count"`
	Avg    float64 `json:"avg"`
	Amount float64 `json:"amount"`
}

// RenderSummary renders res in the requested format ("table", "csv", "json",
// "markdown", "tsv" or "html"; "" means "table").
func RenderSummary(res ledger.SummaryResult, format string) (string, error) {
	if format == "" {
		format = "table"
	}
	switch format {
	case "table":
		return renderSummaryTable(res), nil
	case "csv":
		return renderSummaryDelimited(res, ','), nil
	case "tsv":
		return renderSummaryDelimited(res, '\t'), nil
	case "json":
		return renderSummaryJSON(res)
	case "markdown":
		return renderSummaryMarkdown(res), nil
	case "html":
		return renderSummaryHTML(res), nil
	default:
		return "", fmt.Errorf("invalid --format %q (want table, csv, json, markdown, tsv or html)", format)
	}
}

func totalAvg(res ledger.SummaryResult) float64 {
	if res.TotalCount == 0 {
		return 0
	}
	return round2(res.TotalAmount / float64(res.TotalCount))
}

func totalShare(res ledger.SummaryResult) float64 {
	if res.TotalAmount == 0 {
		return 0
	}
	return 100.0
}

func renderSummaryTable(res ledger.SummaryResult) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%-14s %5s %9s %9s %7s\n", "GROUP", "COUNT", "AVG", "AMOUNT", "SHARE")
	for _, g := range res.Groups {
		fmt.Fprintf(&b, "%-14s %5d %9.2f %9.2f %6.1f%%\n",
			g.Group, g.Count, groupAvg(g), round2(g.Amount), groupShare(g, res.TotalAmount))
	}
	fmt.Fprintf(&b, "%-14s %5d %9.2f %9.2f %6.1f%%\n",
		"TOTAL", res.TotalCount, totalAvg(res), round2(res.TotalAmount), totalShare(res))
	return b.String()
}

func renderSummaryDelimited(res ledger.SummaryResult, comma rune) string {
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.Comma = comma
	_ = w.Write([]string{"group", "count", "avg", "amount", "share"})
	for _, g := range res.Groups {
		_ = w.Write([]string{
			g.Group,
			fmt.Sprintf("%d", g.Count),
			fmt.Sprintf("%.2f", groupAvg(g)),
			fmt.Sprintf("%.2f", round2(g.Amount)),
			fmt.Sprintf("%.1f", groupShare(g, res.TotalAmount)),
		})
	}
	w.Flush()
	return buf.String()
}

func renderSummaryJSON(res ledger.SummaryResult) (string, error) {
	out := summaryJSON{Groups: make([]groupJSON, 0, len(res.Groups))}
	for _, g := range res.Groups {
		out.Groups = append(out.Groups, groupJSON{
			Group:  g.Group,
			Count:  g.Count,
			Avg:    groupAvg(g),
			Amount: round2(g.Amount),
			Share:  groupShare(g, res.TotalAmount),
		})
	}
	out.Total = totalJSON{
		Count:  res.TotalCount,
		Avg:    totalAvg(res),
		Amount: round2(res.TotalAmount),
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b) + "\n", nil
}

func markdownEscape(s string) string {
	return strings.ReplaceAll(s, "|", "\\|")
}

func renderSummaryMarkdown(res ledger.SummaryResult) string {
	var b strings.Builder
	b.WriteString("| GROUP | COUNT | AVG | AMOUNT | SHARE |\n")
	b.WriteString("| --- | --- | --- | --- | --- |\n")
	for _, g := range res.Groups {
		fmt.Fprintf(&b, "| %s | %d | %.2f | %.2f | %.1f%% |\n",
			markdownEscape(g.Group), g.Count, groupAvg(g), round2(g.Amount), groupShare(g, res.TotalAmount))
	}
	fmt.Fprintf(&b, "| TOTAL | %d | %.2f | %.2f | %.1f%% |\n",
		res.TotalCount, totalAvg(res), round2(res.TotalAmount), totalShare(res))
	return b.String()
}

func renderSummaryHTML(res ledger.SummaryResult) string {
	var b strings.Builder
	b.WriteString("<table>\n")
	b.WriteString("  <thead>\n")
	b.WriteString("    <tr><th>GROUP</th><th>COUNT</th><th>AVG</th><th>AMOUNT</th><th>SHARE</th></tr>\n")
	b.WriteString("  </thead>\n")
	b.WriteString("  <tbody>\n")
	for _, g := range res.Groups {
		fmt.Fprintf(&b, "    <tr><td>%s</td><td>%d</td><td>%.2f</td><td>%.2f</td><td>%.1f%%</td></tr>\n",
			html.EscapeString(g.Group), g.Count, groupAvg(g), round2(g.Amount), groupShare(g, res.TotalAmount))
	}
	fmt.Fprintf(&b, "    <tr><td>TOTAL</td><td>%d</td><td>%.2f</td><td>%.2f</td><td>%.1f%%</td></tr>\n",
		res.TotalCount, totalAvg(res), round2(res.TotalAmount), totalShare(res))
	b.WriteString("  </tbody>\n")
	b.WriteString("</table>\n")
	return b.String()
}
