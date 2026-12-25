package compact

import "testing"

func TestResolvePolicyAuto(t *testing.T) {
	for _, tc := range []struct {
		name      string
		window    int
		cacheRead float64
		want      string
	}{
		{"16K local ollama", 16_384, 0, "compact"},
		{"32K local ollama", 32_768, 0, "compact"},
		{"64K local ollama", 65_536, 0, "compact"},
		{"128K uncached local", 128_000, 0, "compact"},
		{"200K cloud", 200_000, 0.26, "balanced"},
		{"1M cloud", 1_000_000, 0.03, "balanced"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := ResolvePolicy("", tc.window, tc.cacheRead, 20_000, 120_000, tc.window*75/100)
			if p.Name != tc.want {
				t.Fatalf("profile = %q, want %q", p.Name, tc.want)
			}
			// "auto" and "" resolve identically.
			if q := ResolvePolicy("auto", tc.window, tc.cacheRead, 20_000, 120_000, tc.window*75/100); q != p {
				t.Fatalf("auto resolved differently from empty: %+v vs %+v", q, p)
			}
		})
	}
}

func TestResolvePolicySoftTarget(t *testing.T) {
	if p := ResolvePolicy("", 1_000_000, 0.03, 20_000, 120_000, 750_000); p.SoftTarget != 120_000 {
		t.Fatalf("1M balanced SoftTarget = %d, want 120000", p.SoftTarget)
	}
	if p := ResolvePolicy("", 200_000, 0.26, 20_000, 120_000, 150_000); p.SoftTarget != 120_000 {
		t.Fatalf("200K balanced SoftTarget = %d, want 120000", p.SoftTarget)
	}
	// 128K cloud with a priced cache: trigger 96K < 120K, so the target is
	// ignored (compaction already fires first).
	if p := ResolvePolicy("", 128_000, 0.1, 20_000, 120_000, 96_000); p.Name != "balanced" || p.SoftTarget != 0 {
		t.Fatalf("128K priced cloud: %+v, want balanced with SoftTarget 0", p)
	}
	if p := ResolvePolicy("full", 1_000_000, 0.03, 20_000, 120_000, 750_000); p.SoftTarget != 0 || p.Name != "full" {
		t.Fatalf("explicit full: %+v", p)
	}
	if p := ResolvePolicy("balanced", 1_000_000, 0.03, 20_000, 0, 750_000); p.SoftTarget != 0 {
		t.Fatalf("targetTokens 0 must disable the soft target: %+v", p)
	}
	if p := ResolvePolicy("balanced", 1_000_000, 0.03, 20_000, 160_000, 750_000); p.SoftTarget != 160_000 {
		t.Fatalf("custom target: %+v", p)
	}
}

func TestResolvePolicyCompactAt32K(t *testing.T) {
	p := ResolvePolicy("compact", 32_000, 0, 20_000, 120_000, 24_000)
	if p.ProtectTokens != 6_400 || p.ElideMinTokens != 2_000 || p.AgedGateWarm != 5_333 ||
		p.MaxToolResultBytes != 16_000 || p.ReadDefaultLines != 150 {
		t.Fatalf("compact @32K = %+v", p)
	}
	if p.AgedGateCold != 1 || p.WarmCooldownBatches != 2 || p.WarmHorizonTurns != 0 || p.LatestPathLRU != 3 ||
		p.ShortHalfLifeBatches != 1 || p.MedHalfLifeBatches != 2 || p.FoldOldTurnsMode != FoldOlderThanOne {
		t.Fatalf("compact policy fields = %+v", p)
	}
	// Above 32K the read window returns to 200 lines.
	if q := ResolvePolicy("compact", 64_000, 0, 20_000, 120_000, 48_000); q.ReadDefaultLines != 200 {
		t.Fatalf("compact @64K ReadDefaultLines = %d, want 200", q.ReadDefaultLines)
	}
}

func TestResolvePolicyBalancedAndFull(t *testing.T) {
	b := ResolvePolicy("balanced", 1_000_000, 0.03, 20_000, 120_000, 750_000)
	if b.ProtectTokens != 20_000 || b.ElideMinTokens != 6_000 || b.AgedGateWarm != 16_000 ||
		b.AgedGateCold != 6_000 || b.WarmCooldownBatches != 8 || b.WarmHorizonTurns != 8 || b.LatestPathLRU != 8 ||
		b.ShortHalfLifeBatches != 2 || b.MedHalfLifeBatches != 3 ||
		b.FoldOldTurnsMode != FoldColdAndGoal || b.MaxToolResultBytes != 0 || b.ReadDefaultLines != 0 {
		t.Fatalf("balanced = %+v", b)
	}
	if got := b.AgedGateWarmAt(100_000); got != 25_000 {
		t.Fatalf("balanced AgedGateWarmAt(100K) = %d, want 25000", got)
	}
	if got := b.AgedGateWarmAt(20_000); got != 16_000 {
		t.Fatalf("balanced AgedGateWarmAt(20K) = %d, want 16000", got)
	}
	f := ResolvePolicy("full", 1_000_000, 0.03, 20_000, 120_000, 750_000)
	if f.ProtectTokens != 20_000 || f.ElideMinTokens != 8000 || f.AgedGateWarm != 25_000 ||
		f.AgedGateCold != 16_000 || f.WarmCooldownBatches != 0 || f.WarmHorizonTurns != 10 || f.LatestPathLRU != 0 ||
		f.ShortHalfLifeBatches != 3 || f.MedHalfLifeBatches != 3 || f.FoldOldTurnsMode != FoldManual {
		t.Fatalf("full = %+v", f)
	}
	if got := f.AgedGateWarmAt(120_000); got != 30_000 {
		t.Fatalf("full AgedGateWarmAt(120K) = %d, want 30000", got)
	}
	// Full keeps high protect even with a small keepRecent floor.
	if f2 := ResolvePolicy("full", 1_000_000, 0.03, 4096, 120_000, 750_000); f2.ProtectTokens != 20_000 {
		t.Fatalf("full protect floor = %d, want 20000", f2.ProtectTokens)
	}
	if b2 := ResolvePolicy("balanced", 1_000_000, 0.03, 4096, 120_000, 750_000); b2.ProtectTokens != 4096 {
		t.Fatalf("balanced protect = %d, want 4096", b2.ProtectTokens)
	}
}

// M-7: the soft target's active window follows the resolved trigger (which
// honors context.compactAtPercent), not a nominal 75% of the window.
func TestResolvePolicySoftTargetUsesTrigger(t *testing.T) {
	// 150K window at 85% compactAtPercent: trigger 127500, so a 120K soft
	// target is active although 75% of the window is only 112500.
	p := ResolvePolicy("balanced", 150_000, 0.03, 20_000, 120_000, 127_500)
	if p.SoftTarget != 120_000 {
		t.Fatalf("SoftTarget = %d, want 120000 below the 127500 trigger", p.SoftTarget)
	}
	if q := ResolvePolicy("balanced", 150_000, 0.03, 20_000, 120_000, 120_000); q.SoftTarget != 0 {
		t.Fatalf("SoftTarget = %d, want 0 at or above the trigger", q.SoftTarget)
	}
	// A custom lower trigger deactivates the same target.
	if r := ResolvePolicy("balanced", 150_000, 0.03, 20_000, 120_000, 90_000); r.SoftTarget != 0 {
		t.Fatalf("SoftTarget = %d, want 0 above a 90000 trigger", r.SoftTarget)
	}
}

// Reasoning-pressure caps (§14.2): compact 12 000, full 48 000, balanced
// max(32 000, ctx/2) once the context reaches 48 000 (below it the sweep is
// disabled).
func TestPolicyReasoningCap(t *testing.T) {
	cases := []struct {
		pol  Policy
		ctx  int
		want int
	}{
		{ResolvePolicy("compact", 32_000, 0, 8192, 0, 24_000), 20_000, 12_000},
		{ResolvePolicy("full", 1_000_000, 0.03, 20_000, 120_000, 750_000), 80_000, 48_000},
		{ResolvePolicy("balanced", 1_000_000, 0.03, 20_000, 120_000, 750_000), 47_999, 0},
		{ResolvePolicy("balanced", 1_000_000, 0.03, 20_000, 120_000, 750_000), 48_000, 32_000},
		{ResolvePolicy("balanced", 1_000_000, 0.03, 20_000, 120_000, 750_000), 90_000, 45_000},
	}
	for _, tc := range cases {
		if got := tc.pol.ReasoningCapAt(tc.ctx); got != tc.want {
			t.Errorf("%s ReasoningCapAt(%d) = %d, want %d", tc.pol.Name, tc.ctx, got, tc.want)
		}
	}
	if (Policy{Name: "balanced", ReasoningCapTokens: 0}).ReasoningCapAt(100_000) != 0 {
		t.Fatal("ReasoningCapTokens 0 must disable the sweep")
	}
}
