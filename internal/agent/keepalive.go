package agent

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/adeotek/moca/internal/provider"
)

const minCacheablePrefix = 1024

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

func (a *Agent) keepaliveWait(d time.Duration) <-chan time.Time {
	if a.keepaliveAfter != nil {
		return a.keepaliveAfter(d)
	}
	return time.After(d)
}

// startKeepalive refreshes the provider's prompt cache every interval while a
// blocking shell/codemode call runs. The returned stop aborts the refresher
// and waits for it; it is always safe to call.
func (a *Agent) startKeepalive(ctx context.Context) func() {
	noop := func() {}
	interval := a.opts.Config.Context.CacheKeepalive()
	if interval <= 0 {
		return noop
	}
	ka, ok := a.adapter.(provider.KeepaliveAdapter)
	if !ok {
		return noop
	}
	a.mu.Lock()
	if a.keepaliveOff || a.lastReq.Model == "" || a.lastCacheTokens <= 0 {
		a.mu.Unlock()
		return noop
	}
	req := a.lastReq
	cached, uncached := a.lastCacheTokens, a.lastUncachedTokens
	lastTurn := a.lastTurnAt
	a.mu.Unlock()
	if lastTurn.IsZero() {
		lastTurn = a.clock()()
	}
	done := make(chan struct{})
	var once sync.Once
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		spent, observedWarm := 0.0, 0.0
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
			case <-ctx.Done():
				return
			case <-ch:
			}
			if !shouldWarmCache(a.model, cached, uncached, spent, observedWarm) {
				return
			}
			u, err := ka.Keepalive(ctx, req)
			if err != nil {
				var he *provider.HTTPError
				if errors.As(err, &he) && (he.Status == 400 || he.Status == 404 || he.Status == 422) {
					a.mu.Lock()
					a.keepaliveOff = true
					a.mu.Unlock()
				}
				return
			}
			cost := a.model.CostOf(u)
			a.mu.Lock()
			a.usage, a.cost = a.usage.Add(u), a.cost+cost
			a.mu.Unlock()
			slog.Debug("cache_keepalive", "cache_read", u.CacheRead, "cache_write", u.CacheWrite,
				"input", u.Input, "output", u.Output, "cost", cost)
			if u.CacheRead < cached || u.CacheWrite > 0 {
				return // missed cache: stop further refreshes for this command
			}
			spent += cost
			if cost > observedWarm {
				observedWarm = cost
			}
			next = a.clock()().Add(interval)
		}
	}()
	return func() {
		once.Do(func() { close(done) })
		wg.Wait()
	}
}
