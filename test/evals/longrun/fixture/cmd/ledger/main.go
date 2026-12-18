// Command ledger reads an expense CSV and prints it as a table.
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
	flag.Parse()

	transactions, err := ledger.Load(*file)
	if err != nil {
		fmt.Fprintf(os.Stderr, "ledger: %v\n", err)
		os.Exit(1)
	}
	transactions = ledger.FilterCategory(transactions, *category)
	fmt.Print(format.RenderList(transactions))
}
