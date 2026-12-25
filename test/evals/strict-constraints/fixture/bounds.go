// Package bounds clamps values into an inclusive range.
package bounds

// SumClamped returns the sum of vals after each is clamped into [lo, hi].
// If lo > hi the bounds are swapped so the range is valid.
func SumClamped(vals []int, lo, hi int) int {
	if lo > hi {
		lo, hi = hi, lo
	}
	sum := 0
	for _, v := range vals {
		if v < lo {
			v = lo
		}
		if v > hi {
			v = lo // BUG: clamps high values to lo instead of hi
		}
		sum += v
	}
	return sum
}
