# Round 3 — what does the always-on journal cost?

Predeclared before the first billed session (2026-12-03). One question, one arm, one scenario.

**Question.** P6b made the changeset journal cover `write`/`edit`/`shell`/`mcp` in every mode. What does
that cost an ordinary session?

**Design.** `--arm off --scenario v4-bulk --runs 70` on `opencode-go/deepseek-v4.1-flash`, the same
fixture, checkers and config as rounds 1–2. The off arm now journals every mutating call; the recorded
off/bulk cells from rounds 1–2 are the without-journal baseline, measured on the same fixture with the
same binary lineage.

**Comparison.** Per-run wall time, `$`, tokens and steps against the recorded off/bulk baseline
(≈348 s, $0.0436, the round-1/2 medians in `records/`). Read the *difference*, not the level: provider
latency drift affects both, so a cost that lands within the day-to-day spread is the answer "noise".

**Rule, fixed now.** This is a report, not a gate: it does not change the ship rule and its pass rates are
not re-analysed. A wall-time regression of ≥10% that survives the per-run spread is a documented finding
for the release notes — it does not silently become a reason to weaken the journal, and a flat result
does not become a claim that fsync is free.

**Exclusions.** `smoke` rows are excluded (none are planned). No retries; a failed session is data.

## Results (2026-12-03, 70/70 cells, $3.0116)

**Record and tag.** The invocation was `bash run.sh --arm off --scenario v4-bulk --runs 70` with the
default tag (`campaign`), run before the ledger carried tags. The round-3 rows are therefore not
separable from the round-1/2 off/bulk cells in `campaign-ledger.jsonl` and are not archived under
`records/`; this journal's summary is the record of that round. The runner now writes a `tag` on every
reservation and result and refuses to treat another tag's cells as its own — use a fresh `--tag` for a
new measurement (`bash run.sh --arm off --scenario v4-bulk --runs 70 --tag round4`).

Baseline is the 70 recorded off/bulk cells (deduplicated; the earlier "140" was the same cells counted
twice across `records/` files). Both sides 70/70 passes, zero non-zero exits, zero runner failures.

| | baseline (no journal) | journal always-on | delta |
|---|---|---|---|
| median wall time | 347.5 s (IQR 309–391) | 269.9 s (IQR 233–320) | **−22.3 %** |
| median cost | $0.0433 (mean 0.0436) | $0.0438 (mean 0.0430) | +1.1 % (mean −1.4 %) |
| median steps | 25 | 25 | 0 |
| median input tokens | 103.6 k | 109.3 k | +5.5 % |
| median output tokens | 40.3 k | 39.3 k | −2.3 % |

**Read: the journal's cost is below this instrument's resolution, and there is no regression.**

The wall-clock *fell* 22 %, which cannot be the journal — fsync does not make a session faster. Steps and
output tokens are flat, so the same work was done; the difference is provider latency on the two days,
and it is larger than any effect 2–3 fsyncs per mutating call could produce. That same drift also means
the instrument cannot detect a cost smaller than roughly 10 %: a 70-run median wall-clock comparison
against a 22 %-drift day is a coarse net.

What the data does support: cost per run is flat (median +1.1 %, mean −1.4 %), tokens are flat, and 70/70
tasks solved on both sides. Nothing here argues for weakening the journal, and nothing here licenses the
claim that fsync is free — it says the price is smaller than the noise we measure in.

Total spend on this line: **$9.6721 of $30** ($6.6604 campaign + $3.0116 measurement).
