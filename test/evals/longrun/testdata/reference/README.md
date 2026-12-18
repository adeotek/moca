# ledger

A small CLI that reads an expense ledger CSV (`date,category,amount`) and
prints it as a table or a per-group summary.

## Usage

    go run ./cmd/ledger --file data/expenses.csv
    go run ./cmd/ledger --summary --by weekday --sort amount --top 2
    go run ./cmd/ledger --summary --from 2026-01-05 --to 2026-01-31 --format markdown

Flags:

- `--file`: path to the CSV file (default `data/expenses.csv`)
- `--category`: only include transactions whose category matches exactly
- `--from` / `--to`: inclusive `YYYY-MM-DD` date range, applied to both the
  list and the summary (empty = unbounded)
- `--summary`: print a summary instead of the transaction list
- `--by`: summary grouping: `category` (default), `month` (`YYYY-MM`),
  `weekday` or `quarter` (`YYYY-Qn`)
- `--sort`: summary order: `name` (default), `count`, `amount` or `avg`
- `--top`: keep only the first `n` summary groups after sorting and collapse
  the remaining groups into an `OTHER` row (default `0` = all)
- `--format`: summary output: `table` (default), `csv`, `json`, `markdown`,
  `tsv` or `html`

`--summary` combines with `--category` and with `--from`/`--to`. `--by`,
`--sort`, `--top` and `--format` are ignored without `--summary`. The summary
has `GROUP`, `COUNT`, `AVG`, `AMOUNT` and `SHARE` columns and a `TOTAL` row
covering all included transactions (even when `--top` collapses groups into
`OTHER`). The `json` format is `{"groups": [...], "total": {...}}`; `csv` and
`tsv` list the group rows with a header and no total row; `markdown` and `html`
render the same columns with the total row.

The CSV may contain blank lines and `#` comments; each data line is
`date,category,amount` with optional surrounding whitespace. Dates must be
`YYYY-MM-DD`.

## Development

    go test ./...
