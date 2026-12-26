package agent

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
)

const minCacheablePrefix = 1024

// anthropicCacheTTL is Anthropic's ephemeral prompt-cache TTL (5 minutes).
// Keepalive refreshes only this route, so it is the only TTL it models; the
// cold-cache elision gate uses coldCacheTTLFor (elision.go), which gives
// prefix-LRU gateways a longer window.
const anthropicCacheTTL = 5 * time.Minute

// shouldWarmCache is the cost-bounded keepalive economics: refreshing the
// cache is only worth it when one warm-up costs less than the cache rewrite it
// prevents, and the warming spent so far stays inside that saving.
func shouldWarmCache(m provider.Model, cachedTokens, uncachedTokens int, spentUSD, observedWarmUSD float64) bool {
	if cachedTokens < minCacheablePrefix || m.Cost.CacheRead <= 0 || m.Cost.CacheWrite <= m.Cost.CacheRead {
		return false
	}
	hitCost := float64(cachedTokens) * m.Cost.CacheRead / 1e6
	missFull := float64(cachedTokens) * m.Cost.CacheWrite / 1e6
	missSavings := missFull - hitCost
	warmCost := max(hitCost+float64(uncachedTokens)*m.Cost.Input/1e6+m.Cost.Output/1e6, observedWarmUSD)
	return warmCost < missSavings && spentUSD+warmCost <= missSavings
}

// recordCacheAccounting splits a completed turn's prompt usage for the
// keepalive economics: tokens the turn just wrote to the cache are warm for
// the next request; only input read outside the cache stays uncached. A
// no-cache-write request (a compaction summary) leaves its writes cold.
func recordCacheAccounting(u llm.Usage, noCacheWrite bool) (cached, uncached int) {
	cached, uncached = u.CacheRead, u.Input
	if noCacheWrite {
		uncached += u.CacheWrite
	} else {
		cached += u.CacheWrite
	}
	return cached, uncached
}

// keepaliveUnsupported reports whether the request cannot be re-sent with a
// 1-token ceiling without changing its prompt-cache key: budget-mode thinking
// requires max_tokens above budget_tokens, so the refresh is skipped rather
// than sent with thinking stripped.
func keepaliveUnsupported(m provider.Model, req llm.Request) bool {
	return m.ThinkingMode == "budget" && req.Effort != llm.EffortOff && m.BudgetTokens(req.MaxTokens, req.Effort) > 0
}

// keepaliveFresh reports whether the last request still sits inside the
// provider's 5-minute ephemeral cache TTL. A colder last request cannot be
// kept warm: the first refresh would pay a full cache write for an entry the
// next real turn could not read as a hit.
func keepaliveFresh(now, lastTurn time.Time) bool {
	return lastTurn.IsZero() || now.Sub(lastTurn) < anthropicCacheTTL
}

func (a *Agent) keepaliveWait(d time.Duration) <-chan time.Time {
	if a.keepaliveAfter != nil {
		return a.keepaliveAfter(d)
	}
	return time.After(d)
}

// startKeepalive refreshes the provider's prompt cache every interval while a
// blocking shell call runs. The returned stop aborts the refresher
// and waits for it; it is always safe to call.
func (a *Agent) startKeepalive(ctx context.Context) func() {
	noop := func() {}
	interval := a.opts.Config.Context.CacheKeepalive()
	if interval <= 0 {
		return noop
	}
	a.mu.Lock()
	model := a.model
	ka, ok := a.adapter.(provider.KeepaliveAdapter)
	if !ok || a.keepaliveOff || a.lastReq.Model == "" || a.lastCacheTokens <= 0 || keepaliveUnsupported(model, a.lastReq) {
		a.mu.Unlock()
		return noop
	}
	req := a.lastReq
	cached, uncached := a.lastCacheTokens, a.lastUncachedTokens
	lastTurn := a.lastTurnAt
	spent := a.keepaliveSpent
	a.mu.Unlock()
	now := a.clock()()
	if lastTurn.IsZero() {
		lastTurn = now
	}
	if !keepaliveFresh(now, lastTurn) {
		return noop
	}
	kaCtx, kaCancel := context.WithCancel(ctx)
	done := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		observedWarm := 0.0
		next := lastTurn.Add(interval)
		for {
			wait := next.Sub(a.clock()())
			if wait < 0 {
				wait = 0
			}
			ch := a.keepaliveWait(wait)
			select {
			case <-done:
				return
			case <-kaCtx.Done():
				return
			case <-ch:
			}
			if !shouldWarmCache(model, cached, uncached, spent, observedWarm) {
				return
			}
			// Anchor the next tick to the pre-request time so a slow HTTP
			// round-trip cannot push the refresh past the cache TTL.
			started := a.clock()()
			u, err := ka.Keepalive(kaCtx, req)
			if err != nil {
				// A cancelled refresh can still have received message_start:
				// that usage was billed, so book it before giving up (L-3).
				if u != (llm.Usage{}) {
					cost := model.CostOf(u)
					a.mu.Lock()
					a.usage, a.cost = a.usage.Add(u), a.cost+cost
					a.mu.Unlock()
				}
				var he *provider.HTTPError
				status, off := 0, false
				if errors.As(err, &he) {
					status = he.Status
					if status == 400 || status == 404 || status == 422 {
						a.mu.Lock()
						a.keepaliveOff = true
						a.mu.Unlock()
						off = true
					}
				}
				// Status and flags only — never the error body (§13.5).
				slog.Debug("cache_keepalive_failed", "status", status, "disabled", off, "canceled", kaCtx.Err() != nil)
				return
			}
			cost := model.CostOf(u)
			warm := u.CacheRead >= cached && u.CacheWrite == 0
			if warm {
				spent += cost
			}
			a.mu.Lock()
			a.usage, a.cost = a.usage.Add(u), a.cost+cost
			if warm {
				// A warm refresh renewed the provider's TTL: both the next
				// blocking call's schedule and the cold-cache elision gate
				// must measure freshness from this refresh, not the last turn.
				a.lastTurnAt = started
				a.keepaliveSpent = spent
			}
			a.mu.Unlock()
			slog.Debug("cache_keepalive", "cache_read", u.CacheRead, "cache_write", u.CacheWrite,
				"input", u.Input, "output", u.Output, "cost", cost)
			if !warm {
				return // missed cache: stop further refreshes for this command
			}
			if cost > observedWarm {
				observedWarm = cost
			}
			next = started.Add(interval)
		}
	}()
	return func() {
		once.Do(func() {
			close(done)
			kaCancel() // abort an in-flight HTTP request / SSE read
		})
		wg.Wait()
	}
}
