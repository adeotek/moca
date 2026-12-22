package agent

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// meterState is the batch runtime snapshot rendered into the last tool result
// of a non-empty batch when meterDue opens (pressure/cadence-gated). It is
// appended before persistence so the notice is replayed byte-identically on
// every later request (append-only).
type meterState struct {
	Batches   int
	MaxSteps  int
	CtxTokens int
	CtxWindow int
	Input     int
	CacheRead int
	Output    int
	Cost      float64
	Elapsed   time.Duration
	MaxInput  int // Task 11 run-budget ceilings; 0 = disabled
	MaxWall   int
}

func fmtK(n int) string {
	if n >= 100_000 {
		return fmt.Sprintf("%dK", int(math.Round(float64(n)/1000)))
	}
	return fmt.Sprintf("%.1fK", float64(n)/1000)
}

func fmtElapsed(d time.Duration) string {
	if d < time.Hour {
		return fmt.Sprintf("%.1f min", d.Minutes())
	}
	return fmtClock(d)
}

// fmtClock renders a duration as h mm for the hour-scale budget pair.
func fmtClock(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	h := int(d / time.Hour)
	m := int((d % time.Hour) / time.Minute)
	return fmt.Sprintf("%dh %02dm", h, m)
}

// fmtBudgetPair renders an elapsed/ceiling pair in one unit system: the
// compact minute form while both are under an hour, the h mm form from an
// hour up (a 2 h ceiling never mixes with a minute-formatted elapsed).
func fmtBudgetPair(elapsed, ceiling time.Duration) string {
	if ceiling < time.Hour && elapsed < time.Hour {
		return fmt.Sprintf("%.1f/%.1f min", elapsed.Minutes(), ceiling.Minutes())
	}
	return fmtClock(elapsed) + " / " + fmtClock(ceiling)
}

// meterLine renders the factual [meter: …] line for a batch. Deterministic
// and table-tested; unknown prices (cost <= 0) never print $0.0000, and a
// zero-usage batch omits the in/out segment.
func meterLine(st meterState) string {
	parts := []string{fmt.Sprintf("batch %d/%d", st.Batches, st.MaxSteps)}
	if st.CtxWindow > 0 {
		pct := int(math.Round(float64(st.CtxTokens) * 100 / float64(st.CtxWindow)))
		parts = append(parts, fmt.Sprintf("ctx %s/%s %d%%", fmtK(st.CtxTokens), fmtK(st.CtxWindow), pct))
	}
	if st.Input != 0 || st.Output != 0 {
		parts = append(parts, fmt.Sprintf("in %s (cache %s) out %s", fmtK(st.Input), fmtK(st.CacheRead), fmtK(st.Output)))
	}
	if st.Cost > 0 {
		parts = append(parts, fmt.Sprintf("$%.4f", st.Cost))
	}
	parts = append(parts, fmtElapsed(st.Elapsed))
	if st.MaxInput > 0 {
		parts = append(parts, fmt.Sprintf("budget in %s/%s", fmtK(st.Input), fmtK(st.MaxInput)))
	}
	if st.MaxWall > 0 {
		parts = append(parts, "budget "+fmtBudgetPair(st.Elapsed, time.Duration(st.MaxWall)*time.Second))
	}
	return "[meter: " + strings.Join(parts, " · ") + "]"
}

// meterDue gates the per-batch [meter: …] notice. Emitting it on every batch
// taxed runs that never approach context, step or budget pressure (BASELINE:
// +4% tokens on short runs). The line is due when the context is at least
// half the effective window, a run budget is active, the batch count has
// reached half of MaxSteps, or every fifth batch as a periodic heartbeat.
func meterDue(st meterState) bool {
	if st.MaxInput > 0 || st.MaxWall > 0 {
		return true
	}
	if st.CtxWindow > 0 && st.CtxTokens*2 >= st.CtxWindow {
		return true
	}
	if st.MaxSteps > 0 && st.Batches*2 >= st.MaxSteps {
		return true
	}
	return st.Batches > 0 && st.Batches%5 == 0
}
