package agent

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
)

func TestShouldWarmCacheEconomics(t *testing.T) {
	m := provider.Model{Cost: config.CostConfig{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}}
	cheapWrite := m
	cheapWrite.Cost.CacheWrite = 0.2
	freeRead := m
	freeRead.Cost.CacheRead = 0
	for _, tc := range []struct {
		name     string
		model    provider.Model
		cached   int
		uncached int
		spent    float64
		observed float64
		want     bool
	}{
		{"below the cacheable prefix", m, 1023, 100, 0, 0, false},
		{"no cache-read price", freeRead, 10000, 1000, 0, 0, false},
		{"cache write no more expensive than read", cheapWrite, 10000, 1000, 0, 0, false},
		{"worth it", m, 10000, 1000, 0, 0, true},
		{"spent budget exhausted", m, 10000, 1000, 0.032, 0, false},
		{"observed warm cost too high", m, 10000, 1000, 0, 0.04, false},
	} {
		if got := shouldWarmCache(tc.model, tc.cached, tc.uncached, tc.spent, tc.observed); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

type fakeKeepaliveAdapter struct {
	mu     sync.Mutex
	calls  int
	usages []llm.Usage
	errs   []error
	called chan struct{}
}

func (f *fakeKeepaliveAdapter) Stream(context.Context, llm.Request, func(llm.Event)) (llm.Response, error) {
	return llm.Response{}, nil
}

func (f *fakeKeepaliveAdapter) Keepalive(_ context.Context, _ llm.Request) (llm.Usage, error) {
	f.mu.Lock()
	i := f.calls
	f.calls++
	var u llm.Usage
	var err error
	if len(f.usages) > 0 {
		u = f.usages[min(i, len(f.usages)-1)]
	}
	if len(f.errs) > 0 {
		err = f.errs[min(i, len(f.errs)-1)]
	}
	f.mu.Unlock()
	select {
	case f.called <- struct{}{}:
	default:
	}
	return u, err
}

func (f *fakeKeepaliveAdapter) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func setupKeepalive(t *testing.T, fake provider.Adapter) (*Agent, chan time.Time) {
	t.Helper()
	a, _, _ := startTestWith(t, newScript(t), "", "")
	a.model.Cost = config.CostConfig{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}
	a.adapter = fake
	a.lastTurnAt = time.Now()
	a.lastReq = llm.Request{Model: "fake/m"}
	a.lastCacheTokens = 10_000
	a.lastUncachedTokens = 1_000
	timer := make(chan time.Time, 1)
	a.keepaliveAfter = func(time.Duration) <-chan time.Time { return timer }
	return a, timer
}

func TestKeepaliveStopsWhenCommandEnds(t *testing.T) {
	fake := &fakeKeepaliveAdapter{usages: []llm.Usage{{CacheRead: 10_000, Output: 1}}, called: make(chan struct{}, 1)}
	a, timer := setupKeepalive(t, fake)
	stop := a.startKeepalive(context.Background())
	timer <- time.Now()
	select {
	case <-fake.called:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not fire")
	}
	stop()
	if n := fake.count(); n != 1 {
		t.Fatalf("keepalive calls after stop = %d, want 1", n)
	}
}

func TestKeepaliveDisablesOnCacheMissAnd4xx(t *testing.T) {
	// Cache miss: the response lost the prefix, so no further refresh for this call.
	fake := &fakeKeepaliveAdapter{usages: []llm.Usage{{CacheRead: 5_000, Output: 1}}, called: make(chan struct{}, 1)}
	a, timer := setupKeepalive(t, fake)
	stop := a.startKeepalive(context.Background())
	timer <- time.Now()
	select {
	case <-fake.called:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not fire on the miss case")
	}
	stop()
	if n := fake.count(); n != 1 {
		t.Fatalf("keepalive calls after a cache miss = %d, want 1", n)
	}
	if a.keepaliveOff {
		t.Fatal("a cache miss must not disable keepalive for the session")
	}

	// A 4xx refusal disables keepalive for the rest of the session.
	fake2 := &fakeKeepaliveAdapter{errs: []error{&provider.HTTPError{Status: 404, Body: "no keepalive"}}, called: make(chan struct{}, 1)}
	b, timer2 := setupKeepalive(t, fake2)
	stop2 := b.startKeepalive(context.Background())
	timer2 <- time.Now()
	select {
	case <-fake2.called:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not fire on the 4xx case")
	}
	stop2()
	if !b.keepaliveOff {
		t.Fatal("HTTP 404 must set keepaliveOff for the session")
	}
	if n := fake2.count(); n != 1 {
		t.Fatalf("keepalive calls after 4xx = %d, want 1", n)
	}
}

// H-3: tokens a turn wrote to the cache are warm for the next request.
func TestKeepaliveCacheAccounting(t *testing.T) {
	m := provider.Model{Cost: config.CostConfig{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}}
	// Turn 1: nothing read, the whole prefix written — keepalive can start.
	cached, uncached := recordCacheAccounting(llm.Usage{Input: 10, CacheWrite: 25_000}, false)
	if cached != 25_000 || uncached != 10 {
		t.Fatalf("turn-1 accounting = %d/%d, want 25000/10", cached, uncached)
	}
	if !shouldWarmCache(m, cached, uncached, 0, 0) {
		t.Fatal("keepalive must be affordable after a cache-writing turn 1")
	}
	// High-growth turn: the written tokens are warm, not uncached.
	cached, uncached = recordCacheAccounting(llm.Usage{Input: 10, CacheRead: 10_000, CacheWrite: 30_000}, false)
	if cached != 40_000 || uncached != 10 {
		t.Fatalf("growth accounting = %d/%d, want 40000/10", cached, uncached)
	}
	if !shouldWarmCache(m, cached, uncached, 0, 0) {
		t.Fatal("keepalive must stay affordable when a turn grows the cache")
	}
	// A no-cache-write request leaves its writes uncached.
	cached, uncached = recordCacheAccounting(llm.Usage{Input: 100, CacheWrite: 5_000}, true)
	if cached != 0 || uncached != 5_100 {
		t.Fatalf("no-cache-write accounting = %d/%d, want 0/5100", cached, uncached)
	}
}

func TestKeepaliveSkipsBudgetThinking(t *testing.T) {
	budget := provider.Model{ThinkingMode: "budget", ThinkingLevelMap: map[llm.Effort]string{llm.EffortHigh: "high"}}
	if !keepaliveUnsupported(budget, llm.Request{Model: "x", MaxTokens: 8192, Effort: llm.EffortHigh}) {
		t.Fatal("budget thinking with an active budget must skip keepalive")
	}
	if keepaliveUnsupported(budget, llm.Request{Model: "x", MaxTokens: 8192, Effort: llm.EffortOff}) {
		t.Fatal("thinking off is compatible with a 1-token keepalive")
	}
	if keepaliveUnsupported(provider.Model{ThinkingMode: "adaptive"}, llm.Request{Model: "x", MaxTokens: 8192, Effort: llm.EffortHigh}) {
		t.Fatal("adaptive thinking is kept verbatim, not skipped")
	}
}

// A last request older than the ephemeral cache TTL is already cold: a start
// must not pay a full cache write for an entry the next turn cannot hit.
func TestKeepaliveSkipsStaleCache(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	if keepaliveFresh(now, now.Add(-coldCacheTTL)) {
		t.Fatal("a request at the TTL boundary is cold")
	}
	if !keepaliveFresh(now, now.Add(-coldCacheTTL+time.Second)) {
		t.Fatal("a request inside the TTL is warm")
	}
	if !keepaliveFresh(now, time.Time{}) {
		t.Fatal("a zero last-turn timestamp must not block keepalive")
	}
	fake := &fakeKeepaliveAdapter{called: make(chan struct{}, 1)}
	a, timer := setupKeepalive(t, fake)
	a.now = func() time.Time { return now }
	a.lastTurnAt = now.Add(-10 * time.Minute)
	stop := a.startKeepalive(context.Background())
	timer <- now
	select {
	case <-fake.called:
		t.Fatal("stale keepalive fired after the cache TTL")
	case <-time.After(100 * time.Millisecond):
	}
	stop()
}

// blockingKeepalive never answers until its context is cancelled.
type blockingKeepalive struct {
	started  chan struct{}
	canceled chan struct{}
	once     sync.Once
}

func (f *blockingKeepalive) Stream(context.Context, llm.Request, func(llm.Event)) (llm.Response, error) {
	return llm.Response{}, nil
}

func (f *blockingKeepalive) Keepalive(ctx context.Context, _ llm.Request) (llm.Usage, error) {
	f.once.Do(func() { close(f.started) })
	<-ctx.Done()
	select {
	case f.canceled <- struct{}{}:
	default:
	}
	return llm.Usage{}, ctx.Err()
}

// H-2: stop cancels an in-flight keepalive request instead of blocking the
// tool call behind wg.Wait().
func TestKeepaliveStopCancelsInFlightRequest(t *testing.T) {
	fake := &blockingKeepalive{started: make(chan struct{}), canceled: make(chan struct{}, 1)}
	a, timer := setupKeepalive(t, fake)
	stop := a.startKeepalive(context.Background())
	timer <- time.Now()
	select {
	case <-fake.started:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not start")
	}
	done := make(chan struct{})
	go func() {
		stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("stop blocked on an in-flight keepalive request")
	}
	select {
	case <-fake.canceled:
	case <-time.After(time.Second):
		t.Fatal("the keepalive request context was not cancelled")
	}
}

// M-5: a model switch resets the per-model keepalive state.
func TestModelSwitchResetsKeepaliveState(t *testing.T) {
	a, _ := setupKeepalive(t, &fakeKeepaliveAdapter{})
	a.keepaliveOff = true
	if err := a.SetModel("fake/m", ""); err != nil {
		t.Fatal(err)
	}
	if a.keepaliveOff || a.lastReq.Model != "" || a.lastCacheTokens != 0 || a.lastUncachedTokens != 0 {
		t.Fatalf("model switch kept stale keepalive state: off=%v req=%+v cached=%d uncached=%d",
			a.keepaliveOff, a.lastReq, a.lastCacheTokens, a.lastUncachedTokens)
	}
}
