package format

import (
	"encoding/json"
	"strings"
	"testing"

	"example.com/ledger/internal/ledger"
)

func sampleSummary() ledger.SummaryResult {
	return ledger.SummaryResult{
		Groups: []ledger.GroupTotal{
			{Group: "books", Count: 2, Amount: 27.50},
			{Group: "food", Count: 3, Amount: 24.80},
			{Group: "transport", Count: 2, Amount: 27.80},
		},
		TotalCount:  7,
		TotalAmount: 80.10,
	}
}

func TestRenderSummary(t *testing.T) {
	res := sampleSummary()

	table := "GROUP          COUNT       AVG    AMOUNT   SHARE\n" +
		"books              2     13.75     27.50   34.3%\n" +
		"food               3      8.27     24.80   31.0%\n" +
		"transport          2     13.90     27.80   34.7%\n" +
		"TOTAL              7     11.44     80.10  100.0%\n"
	got, err := RenderSummary(res, "table")
	if err != nil || got != table {
		t.Fatalf("table = %q, err %v\nwant %q", got, err, table)
	}
	if got, err := RenderSummary(res, ""); err != nil || got != table {
		t.Fatalf("default format != table: %q, err %v", got, err)
	}

	csvOut := "group,count,avg,amount,share\n" +
		"books,2,13.75,27.50,34.3\n" +
		"food,3,8.27,24.80,31.0\n" +
		"transport,2,13.90,27.80,34.7\n"
	got, err = RenderSummary(res, "csv")
	if err != nil || got != csvOut {
		t.Fatalf("csv = %q, err %v\nwant %q", got, err, csvOut)
	}

	tsvOut := "group\tcount\tavg\tamount\tshare\n" +
		"books\t2\t13.75\t27.50\t34.3\n" +
		"food\t3\t8.27\t24.80\t31.0\n" +
		"transport\t2\t13.90\t27.80\t34.7\n"
	got, err = RenderSummary(res, "tsv")
	if err != nil || got != tsvOut {
		t.Fatalf("tsv = %q, err %v\nwant %q", got, err, tsvOut)
	}

	md := "| GROUP | COUNT | AVG | AMOUNT | SHARE |\n" +
		"| --- | --- | --- | --- | --- |\n" +
		"| books | 2 | 13.75 | 27.50 | 34.3% |\n" +
		"| food | 3 | 8.27 | 24.80 | 31.0% |\n" +
		"| transport | 2 | 13.90 | 27.80 | 34.7% |\n" +
		"| TOTAL | 7 | 11.44 | 80.10 | 100.0% |\n"
	got, err = RenderSummary(res, "markdown")
	if err != nil || got != md {
		t.Fatalf("markdown = %q, err %v\nwant %q", got, err, md)
	}
	pipes := ledger.SummaryResult{
		Groups:      []ledger.GroupTotal{{Group: "a|b", Count: 1, Amount: 1.00}},
		TotalCount:  1,
		TotalAmount: 1.00,
	}
	if got, err := RenderSummary(pipes, "markdown"); err != nil ||
		!strings.Contains(got, "| a\\|b | 1 | 1.00 | 1.00 | 100.0% |\n") {
		t.Fatalf("markdown pipe escape = %q, err %v", got, err)
	}

	htmlOut := "<table>\n" +
		"  <thead>\n" +
		"    <tr><th>GROUP</th><th>COUNT</th><th>AVG</th><th>AMOUNT</th><th>SHARE</th></tr>\n" +
		"  </thead>\n" +
		"  <tbody>\n" +
		"    <tr><td>books</td><td>2</td><td>13.75</td><td>27.50</td><td>34.3%</td></tr>\n" +
		"    <tr><td>food</td><td>3</td><td>8.27</td><td>24.80</td><td>31.0%</td></tr>\n" +
		"    <tr><td>transport</td><td>2</td><td>13.90</td><td>27.80</td><td>34.7%</td></tr>\n" +
		"    <tr><td>TOTAL</td><td>7</td><td>11.44</td><td>80.10</td><td>100.0%</td></tr>\n" +
		"  </tbody>\n" +
		"</table>\n"
	got, err = RenderSummary(res, "html")
	if err != nil || got != htmlOut {
		t.Fatalf("html = %q, err %v\nwant %q", got, err, htmlOut)
	}
	escaped := ledger.SummaryResult{
		Groups:      []ledger.GroupTotal{{Group: "a&b<c", Count: 1, Amount: 1.00}},
		TotalCount:  1,
		TotalAmount: 1.00,
	}
	if got, err := RenderSummary(escaped, "html"); err != nil ||
		!strings.Contains(got, "<tr><td>a&amp;b&lt;c</td><td>1</td><td>1.00</td><td>1.00</td><td>100.0%</td></tr>\n") {
		t.Fatalf("html escape = %q, err %v", got, err)
	}

	jsonOut, err := RenderSummary(res, "json")
	if err != nil {
		t.Fatalf("json: %v", err)
	}
	var parsed struct {
		Groups []struct {
			Group  string  `json:"group"`
			Count  int     `json:"count"`
			Avg    float64 `json:"avg"`
			Amount float64 `json:"amount"`
			Share  float64 `json:"share"`
		} `json:"groups"`
		Total struct {
			Count  int     `json:"count"`
			Avg    float64 `json:"avg"`
			Amount float64 `json:"amount"`
		} `json:"total"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &parsed); err != nil {
		t.Fatalf("json decode: %v\n%s", err, jsonOut)
	}
	if len(parsed.Groups) != 3 || parsed.Groups[0].Group != "books" ||
		parsed.Groups[0].Avg != 13.75 || parsed.Groups[2].Share != 34.7 ||
		parsed.Total.Count != 7 || parsed.Total.Avg != 11.44 || parsed.Total.Amount != 80.1 {
		t.Fatalf("json values = %+v", parsed)
	}

	empty := ledger.SummaryResult{Groups: []ledger.GroupTotal{}}
	emptyTable := "GROUP          COUNT       AVG    AMOUNT   SHARE\n" +
		"TOTAL              0      0.00      0.00    0.0%\n"
	if got, err := RenderSummary(empty, "table"); err != nil || got != emptyTable {
		t.Fatalf("empty table = %q, err %v", got, err)
	}
	emptyJSON, err := RenderSummary(empty, "json")
	if err != nil || !strings.Contains(emptyJSON, `"groups": []`) {
		t.Fatalf("empty json = %q, err %v", emptyJSON, err)
	}
	emptyCSV := "group,count,avg,amount,share\n"
	if got, err := RenderSummary(empty, "csv"); err != nil || got != emptyCSV {
		t.Fatalf("empty csv = %q, err %v", got, err)
	}

	if _, err := RenderSummary(res, "xml"); err == nil ||
		err.Error() != `invalid --format "xml" (want table, csv, json, markdown, tsv or html)` {
		t.Fatalf("bad format error = %v", err)
	}
}
