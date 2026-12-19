package ledger

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Transaction is one ledger row.
type Transaction struct {
	Date     string
	Category string
	Amount   float64
}

// Load parses a CSV ledger file (date,category,amount per line).
func Load(path string) ([]Transaction, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	var out []Transaction
	sc := bufio.NewScanner(f)
	lineNo := 0
	for sc.Scan() {
		lineNo++
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		parts := strings.Split(line, ",")
		if len(parts) != 3 {
			return nil, fmt.Errorf("line %d: want date,category,amount", lineNo)
		}
		date := strings.TrimSpace(parts[0])
		if _, err := time.Parse("2006-01-02", date); err != nil {
			return nil, fmt.Errorf("line %d: invalid date %q", lineNo, date)
		}
		amount, err := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
		if err != nil {
			return nil, fmt.Errorf("line %d: invalid amount %q", lineNo, parts[2])
		}
		out = append(out, Transaction{
			Date:     date,
			Category: strings.TrimSpace(parts[1]),
			Amount:   amount,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// FilterCategory keeps transactions whose category equals category exactly.
// An empty category keeps everything.
func FilterCategory(transactions []Transaction, category string) []Transaction {
	if category == "" {
		return transactions
	}
	var out []Transaction
	for _, t := range transactions {
		if t.Category == category {
			out = append(out, t)
		}
	}
	return out
}
