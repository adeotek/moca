package release

import (
	"strings"
	"testing"
)

// The two historical series are frozen forever: their final patch releases
// and dates can never move, so these expectations are permanent.
func TestLatestPatchForFrozenSeries(t *testing.T) {
	for _, tc := range []struct{ minor, want string }{
		{"go1.21", "go1.21.13 2024-08-06"},
		{"go1.22", "go1.22.12 2025-02-04"},
	} {
		got, err := LatestPatchFor(tc.minor)
		if err != nil {
			t.Fatalf("%s: %v", tc.minor, err)
		}
		if got != tc.want {
			t.Fatalf("LatestPatchFor(%q) = %q, want %q", tc.minor, got, tc.want)
		}
	}
}

// Patch numbers compare numerically: go1.21.13 is newer than go1.21.9 even
// though "9" sorts after "1" as text.
func TestPatchOrderIsNumeric(t *testing.T) {
	if comparePatch("go1.21.9", "go1.21.13") >= 0 {
		t.Fatal("go1.21.9 must sort before go1.21.13: patch numbers compare numerically, not lexically")
	}
	if comparePatch("go1.22.12", "go1.22.2") <= 0 {
		t.Fatal("go1.22.12 must sort after go1.22.2")
	}
	if comparePatch("go1.21.13", "go1.21.13") != 0 {
		t.Fatal("equal versions must compare equal")
	}
}

func TestLatestPatchForUnknownSeries(t *testing.T) {
	if _, err := LatestPatchFor("go1.99"); err == nil || !strings.Contains(err.Error(), "go1.99") {
		t.Fatalf("want an unknown-series error naming the input, got %v", err)
	}
}
