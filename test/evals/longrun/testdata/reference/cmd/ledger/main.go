// Command ledger reads an expense CSV and prints it as a table or summary.
package main

import (
	"flag"
	"fmt"
	"os"

	"example.com/ledger/internal/format"
	"example.com/ledger/internal/ledger"
)

func main() {
	file := flag.String("file", "data/expenses.csv", "path to the CSV file")
	category := flag.String("category", "", "only include transactions in this category")
	from := flag.String("from", "", "keep transactions on or after this date (YYYY-MM-DD)")
	to := flag.String("to", "", "keep transactions on or before this date (YYYY-MM-DD)")
	summary := flag.Bool("summary", false, "print a summary instead of the list")
	by := flag.String("by", "category", "summary grouping: category, month, weekday or quarter")
	sortKey := flag.String("sort", "name", "summary order: name, count, amount or avg")
	top := flag.Int("top", 0, "keep only the first N summary groups, collapsing the rest into OTHER (0 = all)")
	formatName := flag.String("format", "table", "summary output: table, csv, json, markdown, tsv or html")
	flag.Parse()

	transactions, err := ledger.Load(*file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ledger: %v\n", err)
		os.Exit(1)
	}
	if *from != "" || *to != "" {
		transactions, err = ledger.FilterRange(transactions, *from, *to)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ledger: %v\n", err)
			os.Exit(1)
		}
	}
	transactions = ledger.FilterCategory(transactions, *category)
	if *summary {
		res, err := ledger.Summary(transactions, ledger.SummaryOptions{
			By:   *by,
			Sort: *sortKey,
			Top:  *top,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "ledger: %v\n", err)
			os.Exit(1)
		}
		out, err := format.RenderSummary(res, *formatName)
		if err != nil {
			fmt.Fprintf(os.Stderr, "ledger: %v\n", err)
			os.Exit(1)
		}
		fmt.Print(out)
		return
	}
	fmt.Print(format.RenderList(transactions))
}
