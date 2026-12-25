package compact

// Policy is the resolved context-hygiene strategy for one model and config
// pair (§14.2). It is pure and provider-free: the agent resolves it from the
// active model's window and cache pricing plus context.profile/targetTokens.
type Policy struct {
	Name string
	// ProtectTokens is the recent tool-output token volume aged pruning never
	// touches.
	ProtectTokens int
	// ElideMinTokens is the stale volume that justifies an elision between
	// compactions.
	ElideMinTokens int
	// AgedGateWarm is the aged-pruning gate while the prompt cache is warm
	// (AgedGateWarmAt adds the ctx/4 term for balanced/full).
	AgedGateWarm int
	// AgedGateCold is the lowered gate once the cache is cold.
	AgedGateCold int
	// WarmCooldownBatches is the minimum completed tool batches between
	// planned warm-cache elision sweeps (0 = no cooldown).
	WarmCooldownBatches int
	// WarmHorizonTurns is the expected remaining-turn horizon H a warm sweep
	// must amortize its cache rebuild over (S·H > K·(R−1)); 0 disables the
	// cache-amortization ROI gate (compact: small-window headroom dominates).
	WarmHorizonTurns int
	// ReasoningCapTokens is the live wire-replayed thinking volume at which a
	// standalone mid-loop reasoning-strip sweep is considered on a route that
	// replays thinking and tolerates mid-loop strips (ReasoningCapAt scales it
	// for balanced); 0 disables the sweep.
	ReasoningCapTokens int
	// LatestPathLRU bounds how many read paths stay pinned as "latest"
	// (0 = unbounded, the legacy behavior).
	LatestPathLRU int
	// ShortHalfLifeBatches / MedHalfLifeBatches protect recent tool results by
	// class before aged pruning may touch them.
	ShortHalfLifeBatches int
	MedHalfLifeBatches   int
	// FoldOldTurnsMode selects when completed turns fold: FoldOlderThanOne
	// (compact), FoldColdAndGoal (balanced), or FoldManual (full).
	FoldOldTurnsMode string
	// SoftTarget is the balanced profile's soft working-set ceiling; 0 means
	// no soft target.
	SoftTarget int
	// MaxToolResultBytes caps a tool result's bytes at capture time (0 = the
	// tool's built-in default cap).
	MaxToolResultBytes int
	// ReadDefaultLines overrides read's default line window (0 = the tool's
	// built-in 400).
	ReadDefaultLines int
}

// FoldOldTurnsMode values.
const (
	FoldOlderThanOne = "older-than-1"
	FoldColdAndGoal  = "cold-and-goal"
	FoldManual       = "manual"
)

// toolResultCap is the largest built-in model-facing cap any tool applies
// (read's 50 000 bytes): the compact profile scales down from it, never up.
const toolResultCap = 50_000

// ResolvePolicy resolves the context-hygiene policy for one model/config
// pair (§14.2). configuredProfile is context.profile ("" or "auto" resolves
// from the window: compact for a <=64K window or an unpriced <=128K one,
// balanced otherwise). keepRecent and targetTokens are the resolved config
// values and trigger is the actual operating trigger (from compact.Budget):
// the soft target is active only while below it.
func ResolvePolicy(configuredProfile string, effectiveWindow int, cacheReadCost float64, keepRecent, targetTokens, trigger int) Policy {
	profile := configuredProfile
	if profile == "" || profile == "auto" {
		if effectiveWindow <= 64_000 || (cacheReadCost <= 0 && effectiveWindow <= 128_000) {
			profile = "compact"
		} else {
			profile = "balanced"
		}
	}
	if effectiveWindow < 0 {
		effectiveWindow = 0
	}
	switch profile {
	case "compact":
		readLines := 200
		if effectiveWindow <= 32_000 {
			readLines = 150
		}
		return Policy{
			Name:                 "compact",
			ProtectTokens:        max(1024, min(keepRecent, effectiveWindow/5)),
			ElideMinTokens:       min(2000, max(512, effectiveWindow/16)),
			AgedGateWarm:         min(6000, max(1024, effectiveWindow/6)),
			AgedGateCold:         1,
			WarmCooldownBatches:  2,
			WarmHorizonTurns:     0,
			ReasoningCapTokens:   12_000,
			LatestPathLRU:        3,
			ShortHalfLifeBatches: 1,
			MedHalfLifeBatches:   2,
			FoldOldTurnsMode:     FoldOlderThanOne,
			SoftTarget:           0,
			MaxToolResultBytes:   min(toolResultCap, max(4096, effectiveWindow*4/8)),
			ReadDefaultLines:     readLines,
		}
	case "full":
		return Policy{
			Name:                 "full",
			ProtectTokens:        max(20_000, min(keepRecent, 40_000)),
			ElideMinTokens:       8000,
			AgedGateWarm:         25_000,
			AgedGateCold:         16_000,
			WarmCooldownBatches:  0,
			WarmHorizonTurns:     10,
			ReasoningCapTokens:   48_000,
			LatestPathLRU:        0,
			ShortHalfLifeBatches: 3,
			MedHalfLifeBatches:   3,
			FoldOldTurnsMode:     FoldManual,
			SoftTarget:           0,
			MaxToolResultBytes:   0,
			ReadDefaultLines:     0,
		}
	default: // balanced
		soft := 0
		if targetTokens > 0 && targetTokens < trigger {
			soft = targetTokens
		}
		return Policy{
			Name:                 "balanced",
			ProtectTokens:        min(keepRecent, 20_000),
			ElideMinTokens:       6000,
			AgedGateWarm:         16_000,
			AgedGateCold:         6000,
			WarmCooldownBatches:  8,
			WarmHorizonTurns:     8,
			ReasoningCapTokens:   32_000,
			LatestPathLRU:        8,
			ShortHalfLifeBatches: 2,
			MedHalfLifeBatches:   3,
			FoldOldTurnsMode:     FoldColdAndGoal,
			SoftTarget:           soft,
			MaxToolResultBytes:   0,
			ReadDefaultLines:     0,
		}
	}
}

// AgedGateWarmAt is the warm-cache aged gate for a current context estimate:
// the compact profile's gate is fixed for a small window, while balanced/full
// add the quarter-context term.
func (p Policy) AgedGateWarmAt(ctxTokens int) int {
	if p.Name == "compact" {
		return p.AgedGateWarm
	}
	return max(p.AgedGateWarm, ctxTokens/4)
}

// ReasoningCapAt is the wire-replayed thinking volume that triggers a
// standalone mid-loop reasoning-strip sweep at a current context estimate:
// compact 12 000; full 48 000; balanced max(32 000, ctx/2) once ctx reaches
// 48 000 (below that window there is too little reasoning to be worth a
// mid-loop rewrite). 0 disables the sweep.
func (p Policy) ReasoningCapAt(ctxTokens int) int {
	if p.ReasoningCapTokens <= 0 {
		return 0
	}
	if p.Name == "balanced" {
		if ctxTokens < 48_000 {
			return 0
		}
		return max(p.ReasoningCapTokens, ctxTokens/2)
	}
	return p.ReasoningCapTokens
}
