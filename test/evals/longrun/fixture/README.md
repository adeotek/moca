# ledger

A small CLI that reads an expense ledger CSV (`date,category,amount`) and
prints it as a table.

## Usage

    go run ./cmd/ledger --file data/expenses.csv

Flags:

- `--file`: path to the CSV file (default `data/expenses.csv`)
- `--category`: only include transactions whose category matches exactly

The CSV may contain blank lines and `#` comments; each data line is
`date,category,amount` with optional surrounding whitespace. Dates must be
`YYYY-MM-DD`.

## Development

    go test ./...
