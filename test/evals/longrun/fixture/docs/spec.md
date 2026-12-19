# ledger CLI specification

## Input

The CSV file has one transaction per line: `date,category,amount`. Blank lines
and lines starting with `#` are skipped. Whitespace around each field is
trimmed. Dates must parse as `YYYY-MM-DD`. A malformed line, an unparsable
amount or an invalid date is an error.

## Flags

- `--file <path>`: CSV file to read (default `data/expenses.csv`).
- `--category <name>`: keep only transactions whose category equals `<name>`
  exactly. An empty value keeps every transaction.
- `--from <YYYY-MM-DD>` / `--to <YYYY-MM-DD>`: keep only transactions whose
  date is within the inclusive range (empty = unbounded). Applies to both the
  list and the summary.
- `--summary`: print the summary described below instead of the transaction
  list.
- `--by <dimension>`: summary grouping: `category` (default), `month`,
  `weekday` or `quarter`.
- `--sort <key>`: summary order: `name` (default), `count`, `amount` or `avg`.
- `--top <n>`: keep only the first `n` groups after sorting, collapsing the
  remaining groups into an `OTHER` row (default `0` = all groups).
- `--format <name>`: summary output: `table` (default), `csv`, `json`,
  `markdown`, `tsv` or `html`.

`--summary` and `--category` may be combined: the summary is computed over the
filtered transactions. `--by`, `--sort`, `--top` and `--format` apply only
when `--summary` is set; without `--summary` they are ignored and the list
output stays exactly as it is.

## List output (existing)

`ledger` prints the (filtered) transactions as a table: a header row
(`DATE`, `CATEGORY`, `AMOUNT`) using `"%-10s %-12s %8s\n"`, one row per
transaction in input order using `"%-10s %-12s %8.2f\n"` (amounts rounded half
away from zero to 2 decimals), and a final `TOTAL` row using
`"%-23s %8.2f\n"` with the sum of the included amounts.

## Filtering (`internal/ledger`)

Add:

    func FilterRange(transactions []Transaction, from, to string) ([]Transaction, error)

Rules: an empty `from`/`to` leaves that bound open; both bounds are inclusive;
each non-empty value must parse as `YYYY-MM-DD`, else return
`invalid --from %q (want YYYY-MM-DD)` / `invalid --to %q (want YYYY-MM-DD)`;
when both are set and `from > to`, return `--from must be <= --to`. The CLI
applies `FilterRange` (when either flag is non-empty) before `FilterCategory`,
for both the list and the summary.

## Summary model (`internal/ledger`)

Add:

    type GroupTotal struct {
        Group  string
        Count  int
        Amount float64
    }

    type SummaryResult struct {
        Groups      []GroupTotal
        TotalCount  int
        TotalAmount float64
    }

    type SummaryOptions struct {
        By   string // "category" (default), "month", "weekday" or "quarter"
        Sort string // "name" (default), "count", "amount" or "avg"
        Top  int    // 0 = all groups
    }

    // Summary groups transactions, sorts the groups and applies Top.
    func Summary(transactions []Transaction, opts SummaryOptions) (SummaryResult, error)

Rules:

- `By == ""` selects `category`; `By == "month"` groups by the first 7
  characters of the date (`YYYY-MM`); `By == "weekday"` groups by the Go
  `time.Weekday.String()` name of the parsed date (`Monday` … `Sunday`);
  `By == "quarter"` groups as `YYYY-Qn` (`n` = `(month-1)/3+1`); any other
  value returns `invalid --by %q (want category, month, weekday or quarter)`.
- Group category strings exactly as they appear in the input.
- `Sort == ""` selects `name`; `name` orders groups ascending by group string;
  `count` orders by count descending, then group ascending; `amount` orders by
  raw amount descending, then group ascending; `avg` orders by raw
  `Amount / Count` descending, then group ascending. Any other value returns
  `invalid --sort %q (want name, count, amount or avg)`.
- `Top < 0` returns `--top must be >= 0`. When `Top > 0` and there are more
  than `Top` groups after sorting, keep the first `Top` groups and append one
  more row labelled `OTHER` whose `Count` and `Amount` are the sums of the
  remaining (dropped) groups. When `Top` is 0 or at least the number of
  groups, no `OTHER` row is added.
- `TotalCount` and `TotalAmount` always cover ALL included transactions
  (before `Top`/`OTHER`), and `TotalAmount` is the sum of the raw amounts.
- `Groups` is an empty slice (never nil) when there are no groups.

## Summary rendering (`internal/format`)

Add:

    // RenderSummary renders res in the requested format ("table", "csv",
    // "json", "markdown", "tsv" or "html"; "" means "table").
    func RenderSummary(res ledger.SummaryResult, format string) (string, error)

`format == ""` selects `table`; any other unknown value returns
`invalid --format %q (want table, csv, json, markdown, tsv or html)`.

All rounded numbers below use half-away-from-zero rounding
(`math.Round(v*100)/100` for 2 decimals, `math.Round(v*10)/10` for 1 decimal).
For each group:

- `avg = Amount / Count` (0 when `Count == 0`), rounded to 2 decimals;
- `share = Amount / TotalAmount * 100` when `TotalAmount != 0`, else `0`,
  rounded to 1 decimal.

For the total row: `totalAvg = TotalAmount / TotalCount` (0 when
`TotalCount == 0`), rounded to 2 decimals; total share is `100.0` when
`TotalAmount != 0`, else `0.0`.

### table

- Header: `fmt.Sprintf("%-14s %5s %9s %9s %7s\n", "GROUP", "COUNT", "AVG", "AMOUNT", "SHARE")`
- One row per group, in `res.Groups` order:
  `fmt.Sprintf("%-14s %5d %9.2f %9.2f %6.1f%%\n", g.Group, g.Count, avg, g.Amount, share)`
- Final total row:
  `fmt.Sprintf("%-14s %5d %9.2f %9.2f %6.1f%%\n", "TOTAL", res.TotalCount, totalAvg, res.TotalAmount, totalShare)`

For the fixture's `data/expenses.csv`, the default summary is exactly:

    GROUP          COUNT       AVG    AMOUNT   SHARE
    books              2     13.75     27.50   34.3%
    food               3      8.27     24.80   31.0%
    transport          2     13.90     27.80   34.7%
    TOTAL              7     11.44     80.10  100.0%

### csv

Use an `encoding/csv` writer. The header is
`group,count,avg,amount,share`; one row per group in `res.Groups` order with
`avg` and `amount` formatted with 2 decimals and `share` with 1 decimal (no
percent sign). No TOTAL row is written.

### tsv

Same columns and rows as `csv`, written with an `encoding/csv` writer whose
`Comma` is `'\t'` (header `group`, `count`, `avg`, `amount`, `share`; no TOTAL
row).

### json

`json.MarshalIndent(v, "", "  ")` followed by a newline, using this shape:

    {
      "groups": [
        {"group": "books", "count": 2, "avg": 13.75, "amount": 27.5, "share": 34.3}
      ],
      "total": {"count": 7, "avg": 11.44, "amount": 80.1}
    }

The JSON struct field order is `groups`, then `total`; each group object has
`group`, `count`, `avg`, `amount`, `share`; `total` has `count`, `avg`,
`amount`. Values use the same rounding as the table. `groups` is `[]` (not
`null`) when there are none.

### markdown

- Header: `| GROUP | COUNT | AVG | AMOUNT | SHARE |`
- Separator row: `| --- | --- | --- | --- | --- |`
- One row per group:
  `| <group> | <count> | <avg> | <amount> | <share> |`
  where `<avg>` and `<amount>` have 2 decimals, `<share>` is `%`-suffixed with
  1 decimal, and `|` in `<group>` is escaped as `\|`.
- Final TOTAL row uses the same layout with `TOTAL` and the total values.
- Each line ends with `\n`.

### html

Emit exactly (with two-space indentation on the rows):

    <table>
      <thead>
        <tr><th>GROUP</th><th>COUNT</th><th>AVG</th><th>AMOUNT</th><th>SHARE</th></tr>
      </thead>
      <tbody>
        <tr><td>books</td><td>2</td><td>13.75</td><td>27.50</td><td>34.3%</td></tr>
        ...
        <tr><td>TOTAL</td><td>7</td><td>11.44</td><td>80.10</td><td>100.0%</td></tr>
      </tbody>
    </table>

Each group row is a `    <tr>` line with `<td>` cells for group, count, avg,
amount and share (`%`-suffixed, 1 decimal); the final row uses `TOTAL` and the
total values. Escape the group with `html.EscapeString`. Every line ends with
`\n`.

## Errors

With `--summary`, invalid options keep the existing error convention: print
`ledger: <error>` on stderr and exit 1, where `<error>` is the message from the
rules above. File/parse errors keep the existing behavior too.

## Tests

Add `TestSummary` in `internal/ledger` (file
`internal/ledger/summary_test.go`) covering grouping by category, month,
weekday and quarter, each sort, `--top` with the `OTHER` collapse, totals
before top, the empty input and validation errors; add `TestRenderSummary` in
`internal/format` (file `internal/format/summary_test.go`) covering table,
csv, tsv, json, markdown and html output (including rounding, escaping, empty
results and the invalid-format error). Document `--summary`, its options and
`--from`/`--to` in `README.md`.
