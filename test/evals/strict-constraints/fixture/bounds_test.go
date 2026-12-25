package bounds

import "testing"

func TestSumClamped(t *testing.T) {
	cases := []struct {
		name   string
		vals   []int
		lo, hi int
		want   int
	}{
		{"in range", []int{1, 2, 3}, 0, 5, 6},
		{"clamps both ends", []int{-4, 2, 9, 12}, 0, 7, 16},
		{"swapped bounds", []int{-1, 5, 11}, 8, 2, 15},
		{"all above", []int{9, 10}, 0, 7, 14},
	}
	for _, c := range cases {
		if got := SumClamped(c.vals, c.lo, c.hi); got != c.want {
			t.Errorf("%s: SumClamped(%v, %d, %d) = %d, want %d", c.name, c.vals, c.lo, c.hi, got, c.want)
		}
	}
}
