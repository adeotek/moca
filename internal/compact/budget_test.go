package compact

import "testing"

func TestBudgetEffectiveWindow(t *testing.T) {
	big := NewBudget(1_000_000, 300_000, 75, 16384, 20000)
	if big.Effective != 300_000 || big.Reserve != 16384 || big.KeepRecent != 20_000 ||
		big.Trigger() != 225_000 || big.Ceiling() != 240_000 {
		t.Fatalf("capped 1M: %+v trigger=%d ceiling=%d", big, big.Trigger(), big.Ceiling())
	}
	// The 20K default is preserved through 400K effective and grows only
	// above it; the Effective/4 cap still binds on small windows.
	if got := NewBudget(600_000, 0, 75, 16384, 20_000).KeepRecent; got != 30_000 {
		t.Fatalf("600K keepRecent = %d, want 30000", got)
	}
	if got := NewBudget(1_000_000, 0, 75, 16384, 20_000).KeepRecent; got != 50_000 {
		t.Fatalf("1M keepRecent = %d, want 50000", got)
	}
}

func TestBudgetSmallWindowAndLegacyTrigger(t *testing.T) {
	small := NewBudget(32_768, 0, 75, 16384, 20000)
	if small.Effective != 32_768 || small.Reserve != 8192 || small.KeepRecent != 8192 ||
		small.Trigger() != 24576 || small.Ceiling() != 26214 {
		t.Fatalf("small: %+v trigger=%d ceiling=%d", small, small.Trigger(), small.Ceiling())
	}
	legacy := NewBudget(1_000_000, 0, 0, 16384, 20000)
	if legacy.Trigger() != 1_000_000-16384 {
		t.Fatalf("percent=0 must select the reserve trigger, got %d", legacy.Trigger())
	}
	if legacy.Over(legacy.Trigger()) || !legacy.Over(legacy.Trigger()+1) {
		t.Fatal("strictly greater")
	}
}

// L-4: the 32768 default reserve (config.go:686) clamps to effectiveWindow/4
// on small windows but is kept in full once the window is >= 128K (so 200K
// and 1M routes hold the whole default as compaction-trigger headroom).
func TestBudgetDefaultReserveClamps(t *testing.T) {
	for _, tc := range []struct {
		name               string
		window             int
		wantReserve        int
		wantTriggerPercent int
	}{
		{"64K window clamps to 16384", 65_536, 16384, 75},
		{"128K window keeps 32768", 131_072, 32768, 75},
		{"200K window keeps 32768", 200_000, 32768, 75},
		{"1M window keeps 32768", 1_000_000, 32768, 75},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := NewBudget(tc.window, 0, tc.wantTriggerPercent, 32768, 20000)
			if b.Reserve != tc.wantReserve {
				t.Fatalf("Reserve = %d, want %d (window %d)", b.Reserve, tc.wantReserve, tc.window)
			}
			if want := tc.window * tc.wantTriggerPercent / 100; b.Trigger() != want {
				t.Fatalf("Trigger = %d, want %d", b.Trigger(), want)
			}
		})
	}
	// Percent 0 selects the reserve trigger: 200K - 32768.
	if got := NewBudget(200_000, 0, 0, 32768, 20000).Trigger(); got != 200_000-32768 {
		t.Fatalf("percent=0 trigger = %d, want %d", got, 200_000-32768)
	}
	// A 32K window clamps 32768 to Effective/4 = 8192, so the physical ceiling
	// stays above the trigger even with a 75% percent.
	if got := NewBudget(32_768, 0, 75, 32768, 20000); got.Reserve != 8192 || got.Trigger() != 24576 {
		t.Fatalf("32K default reserve: %+v trigger=%d", got, got.Trigger())
	}
}
