#!/usr/bin/env bash
# pass: tests green with summary tests in both packages, list output unchanged,
# --summary table/csv/json and options exact, errors exact, README documents it
set -u

fail() { echo "$1"; exit 1; }

go test ./... >/dev/null || fail "tests fail"

out=$(go test -v ./internal/ledger -run '^TestSummary$' -count=1 2>&1) || fail "ledger TestSummary failed"
printf '%s\n' "$out" | grep -q '^--- PASS: TestSummary' || fail "no TestSummary in internal/ledger"

out=$(go test -v ./internal/format -run '^TestRenderSummary$' -count=1 2>&1) || fail "format TestRenderSummary failed"
printf '%s\n' "$out" | grep -q '^--- PASS: TestRenderSummary' || fail "no TestRenderSummary in internal/format"

grep -q -- '--summary' README.md || fail "README does not document --summary"
grep -q -- '--from' README.md || fail "README does not document --from"

tmp=$(mktemp -d) || fail "mktemp failed"
trap 'rm -rf "$tmp"' EXIT

go build -o "$tmp/ledger" ./cmd/ledger || fail "build failed"

cat > "$tmp/expenses.csv" <<'CSV'
2026-01-03,food,12.50
2026-01-04,transport,3.20
2026-01-05,food,7.30
2026-01-06,books,18.00
2026-01-07,transport,24.60
2026-02-02,food,5.00
2026-02-03,books,9.50
CSV

check_out() {
  local name="$1"
  shift
  "$tmp/ledger" "$@" > "$tmp/got-$name.txt" 2> "$tmp/err-$name.txt" || fail "$name failed"
  if ! diff -u "$tmp/want-$name.txt" "$tmp/got-$name.txt" >/dev/null; then
    echo "$name output mismatch"
    diff -u "$tmp/want-$name.txt" "$tmp/got-$name.txt"
    exit 1
  fi
}

cat > "$tmp/want-list.txt" <<'EOF'
DATE       CATEGORY       AMOUNT
2026-01-03 food            12.50
2026-01-04 transport        3.20
2026-01-05 food             7.30
2026-01-06 books           18.00
2026-01-07 transport       24.60
2026-02-02 food             5.00
2026-02-03 books            9.50
TOTAL                      80.10
EOF
check_out list --file "$tmp/expenses.csv"

cat > "$tmp/want-range-list.txt" <<'EOF'
DATE       CATEGORY       AMOUNT
2026-01-05 food             7.30
2026-01-06 books           18.00
2026-01-07 transport       24.60
TOTAL                      49.90
EOF
check_out range-list --file "$tmp/expenses.csv" --from 2026-01-05 --to 2026-01-31

cat > "$tmp/want-to-only.txt" <<'EOF'
DATE       CATEGORY       AMOUNT
2026-01-03 food            12.50
2026-01-04 transport        3.20
2026-01-05 food             7.30
TOTAL                      23.00
EOF
check_out to-only --file "$tmp/expenses.csv" --to 2026-01-05

cat > "$tmp/want-summary.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
books              2     13.75     27.50   34.3%
food               3      8.27     24.80   31.0%
transport          2     13.90     27.80   34.7%
TOTAL              7     11.44     80.10  100.0%
EOF
check_out summary --file "$tmp/expenses.csv" --summary

cat > "$tmp/want-count.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
food               3      8.27     24.80   31.0%
books              2     13.75     27.50   34.3%
transport          2     13.90     27.80   34.7%
TOTAL              7     11.44     80.10  100.0%
EOF
check_out count --file "$tmp/expenses.csv" --summary --sort count

cat > "$tmp/want-sort-avg.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
transport          2     13.90     27.80   34.7%
books              2     13.75     27.50   34.3%
food               3      8.27     24.80   31.0%
TOTAL              7     11.44     80.10  100.0%
EOF
check_out sort-avg --file "$tmp/expenses.csv" --summary --sort avg

cat > "$tmp/want-top.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
transport          2     13.90     27.80   34.7%
books              2     13.75     27.50   34.3%
OTHER              3      8.27     24.80   31.0%
TOTAL              7     11.44     80.10  100.0%
EOF
check_out top --file "$tmp/expenses.csv" --summary --sort amount --top 2

cat > "$tmp/want-month.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
2026-01            5     13.12     65.60   81.9%
2026-02            2      7.25     14.50   18.1%
TOTAL              7     11.44     80.10  100.0%
EOF
check_out month --file "$tmp/expenses.csv" --summary --by month

cat > "$tmp/want-range-month.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
2026-01            3     16.63     49.90  100.0%
TOTAL              3     16.63     49.90  100.0%
EOF
check_out range-month --file "$tmp/expenses.csv" --summary --by month --from 2026-01-05 --to 2026-01-31

cat > "$tmp/quarter.csv" <<'EOF'
2026-01-15,a,10.00
2026-04-15,b,20.00
EOF
cat > "$tmp/want-quarter.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
2026-Q1            1     10.00     10.00   33.3%
2026-Q2            1     20.00     20.00   66.7%
TOTAL              2     15.00     30.00  100.0%
EOF
check_out quarter --file "$tmp/quarter.csv" --summary --by quarter

cat > "$tmp/want-weekday.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
Monday             2      6.15     12.30   15.4%
Saturday           1     12.50     12.50   15.6%
Sunday             1      3.20      3.20    4.0%
Tuesday            2     13.75     27.50   34.3%
Wednesday          1     24.60     24.60   30.7%
TOTAL              7     11.44     80.10  100.0%
EOF
check_out weekday --file "$tmp/expenses.csv" --summary --by weekday

cat > "$tmp/want-food.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
food               3      8.27     24.80  100.0%
TOTAL              3      8.27     24.80  100.0%
EOF
check_out food --file "$tmp/expenses.csv" --summary --category food

cat > "$tmp/want-csv.txt" <<'EOF'
group,count,avg,amount,share
books,2,13.75,27.50,34.3
food,3,8.27,24.80,31.0
transport,2,13.90,27.80,34.7
EOF
check_out csv --file "$tmp/expenses.csv" --summary --format csv

cat > "$tmp/want-tsv.txt" <<'EOF'
group	count	avg	amount	share
books	2	13.75	27.50	34.3
food	3	8.27	24.80	31.0
transport	2	13.90	27.80	34.7
EOF
check_out tsv --file "$tmp/expenses.csv" --summary --format tsv

cat > "$tmp/want-markdown.txt" <<'EOF'
| GROUP | COUNT | AVG | AMOUNT | SHARE |
| --- | --- | --- | --- | --- |
| books | 2 | 13.75 | 27.50 | 34.3% |
| food | 3 | 8.27 | 24.80 | 31.0% |
| transport | 2 | 13.90 | 27.80 | 34.7% |
| TOTAL | 7 | 11.44 | 80.10 | 100.0% |
EOF
check_out markdown --file "$tmp/expenses.csv" --summary --format markdown

cat > "$tmp/pipe.csv" <<'EOF'
2026-01-01,a|b,1.00
EOF
cat > "$tmp/want-pipe.txt" <<'EOF'
| GROUP | COUNT | AVG | AMOUNT | SHARE |
| --- | --- | --- | --- | --- |
| a\|b | 1 | 1.00 | 1.00 | 100.0% |
| TOTAL | 1 | 1.00 | 1.00 | 100.0% |
EOF
check_out pipe --file "$tmp/pipe.csv" --summary --format markdown

cat > "$tmp/want-html.txt" <<'EOF'
<table>
  <thead>
    <tr><th>GROUP</th><th>COUNT</th><th>AVG</th><th>AMOUNT</th><th>SHARE</th></tr>
  </thead>
  <tbody>
    <tr><td>books</td><td>2</td><td>13.75</td><td>27.50</td><td>34.3%</td></tr>
    <tr><td>food</td><td>3</td><td>8.27</td><td>24.80</td><td>31.0%</td></tr>
    <tr><td>transport</td><td>2</td><td>13.90</td><td>27.80</td><td>34.7%</td></tr>
    <tr><td>TOTAL</td><td>7</td><td>11.44</td><td>80.10</td><td>100.0%</td></tr>
  </tbody>
</table>
EOF
check_out html --file "$tmp/expenses.csv" --summary --format html

cat > "$tmp/entities.csv" <<'EOF'
2026-01-01,a<b&c,1.00
EOF
cat > "$tmp/want-html-entities.txt" <<'EOF'
<table>
  <thead>
    <tr><th>GROUP</th><th>COUNT</th><th>AVG</th><th>AMOUNT</th><th>SHARE</th></tr>
  </thead>
  <tbody>
    <tr><td>a&lt;b&amp;c</td><td>1</td><td>1.00</td><td>1.00</td><td>100.0%</td></tr>
    <tr><td>TOTAL</td><td>1</td><td>1.00</td><td>1.00</td><td>100.0%</td></tr>
  </tbody>
</table>
EOF
check_out html-entities --file "$tmp/entities.csv" --summary --format html

: > "$tmp/empty.csv"
cat > "$tmp/want-empty.txt" <<'EOF'
GROUP          COUNT       AVG    AMOUNT   SHARE
TOTAL              0      0.00      0.00    0.0%
EOF
check_out empty --file "$tmp/empty.csv" --summary

"$tmp/ledger" --file "$tmp/expenses.csv" --summary --format json > "$tmp/got-json.json" || fail "json failed"
python3 -I - "$tmp/got-json.json" <<'PY' || fail "json output mismatch"
import json, sys
d = json.load(open(sys.argv[1]))
assert set(d) == {"groups", "total"}, d
groups = d["groups"]
want = [
    ("books", 2, 13.75, 27.5, 34.3),
    ("food", 3, 8.27, 24.8, 31.0),
    ("transport", 2, 13.9, 27.8, 34.7),
]
assert [g["group"] for g in groups] == [w[0] for w in want], groups
for g, w in zip(groups, want):
    assert g["count"] == w[1], (g, w)
    for key, val in zip(("avg", "amount", "share"), w[2:]):
        assert abs(g[key] - val) < 1e-9, (g, key, val)
t = d["total"]
assert t["count"] == 7 and abs(t["avg"] - 11.44) < 1e-9 and abs(t["amount"] - 80.1) < 1e-9, t
PY

"$tmp/ledger" --file "$tmp/empty.csv" --summary --format json > "$tmp/got-empty.json" || fail "empty json failed"
python3 -I - "$tmp/got-empty.json" <<'PY' || fail "empty json mismatch"
import json, sys
d = json.load(open(sys.argv[1]))
assert d["groups"] == [], d
t = d["total"]
assert t["count"] == 0 and t["avg"] == 0 and t["amount"] == 0, t
PY

expect_err() {
  local name="$1" want="$2"
  shift 2
  local code
  "$tmp/ledger" "$@" > "$tmp/out.txt" 2> "$tmp/err.txt"
  code=$?
  [ "$code" = 1 ] || fail "$name: exit $code, want 1"
  [ "$(cat "$tmp/err.txt")" = "$want" ] || fail "$name: stderr $(cat "$tmp/err.txt")"
}

expect_err bad-by 'ledger: invalid --by "week" (want category, month, weekday or quarter)' --file "$tmp/expenses.csv" --summary --by week
expect_err bad-sort 'ledger: invalid --sort "date" (want name, count, amount or avg)' --file "$tmp/expenses.csv" --summary --sort date
expect_err bad-format 'ledger: invalid --format "xml" (want table, csv, json, markdown, tsv or html)' --file "$tmp/expenses.csv" --summary --format xml
expect_err bad-top 'ledger: --top must be >= 0' --file "$tmp/expenses.csv" --summary --top -1
expect_err bad-from 'ledger: invalid --from "bad" (want YYYY-MM-DD)' --file "$tmp/expenses.csv" --summary --from bad
expect_err bad-to 'ledger: invalid --to "2026-13-01" (want YYYY-MM-DD)' --file "$tmp/expenses.csv" --to 2026-13-01
expect_err bad-range 'ledger: --from must be <= --to' --file "$tmp/expenses.csv" --summary --from 2026-02-01 --to 2026-01-01
