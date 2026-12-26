package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/session"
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
	if keepaliveFresh(now, now.Add(-anthropicCacheTTL)) {
		t.Fatal("a request at the TTL boundary is cold")
	}
	if !keepaliveFresh(now, now.Add(-anthropicCacheTTL+time.Second)) {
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
	a.keepaliveSpent = 0.02
	if err := a.SetModel("fake/m", ""); err != nil {
		t.Fatal(err)
	}
	if a.keepaliveOff || a.lastReq.Model != "" || a.lastCacheTokens != 0 || a.lastUncachedTokens != 0 || a.keepaliveSpent != 0 {
		t.Fatalf("model switch kept stale keepalive state: off=%v req=%+v cached=%d uncached=%d spent=%v",
			a.keepaliveOff, a.lastReq, a.lastCacheTokens, a.lastUncachedTokens, a.keepaliveSpent)
	}
}

// keepaliveTimers is a test timer seam that records every requested wait and
// hands the test the channel to tick, so scheduling is observable without a
// real clock.
type keepaliveTimers struct {
	mu      sync.Mutex
	waits   []time.Duration
	chans   []chan time.Time
	started chan struct{}
}

func newKeepaliveTimers() *keepaliveTimers {
	return &keepaliveTimers{started: make(chan struct{}, 16)}
}

func (k *keepaliveTimers) after(d time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	k.mu.Lock()
	k.waits = append(k.waits, d)
	k.chans = append(k.chans, ch)
	k.mu.Unlock()
	k.started <- struct{}{}
	return ch
}

// next blocks until the refresher schedules a timer and returns it.
func (k *keepaliveTimers) next(t *testing.T) (time.Duration, chan time.Time) {
	t.Helper()
	select {
	case <-k.started:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not schedule a timer")
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.waits[len(k.waits)-1], k.chans[len(k.chans)-1]
}

// reset drains the registrations a stopped refresher left behind.
func (k *keepaliveTimers) reset() {
	for {
		select {
		case <-k.started:
		default:
			return
		}
	}
}

// H-1: a warm keepalive refresh renewed the provider's TTL, so the next
// blocking call schedules from the refresh (not the last turn): no immediate
// duplicate ping after a 4m30s call, and no premature abandonment after 5m10s.
func TestKeepaliveWarmRefreshRefreshesLastTurn(t *testing.T) {
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	now := t0
	fake := &fakeKeepaliveAdapter{usages: []llm.Usage{{CacheRead: 10_000, Output: 1}}, called: make(chan struct{}, 1)}
	a, _ := setupKeepalive(t, fake)
	a.now = func() time.Time { return now }
	a.lastTurnAt = t0
	tm := newKeepaliveTimers()
	a.keepaliveAfter = tm.after

	stop := a.startKeepalive(context.Background())
	wait, ch := tm.next(t)
	if wait != 4*time.Minute {
		t.Fatalf("first wait = %v, want 4m", wait)
	}
	now = t0.Add(4 * time.Minute)
	ch <- now
	select {
	case <-fake.called:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not fire")
	}
	stop()
	a.mu.Lock()
	gotLast, gotSpent := a.lastTurnAt, a.keepaliveSpent
	a.mu.Unlock()
	if !gotLast.Equal(t0.Add(4 * time.Minute)) {
		t.Fatalf("lastTurnAt after a warm refresh = %v, want the refresh time", gotLast)
	}
	if gotSpent <= 0 {
		t.Fatalf("keepaliveSpent after a warm refresh = %v, want > 0", gotSpent)
	}

	// Call 2 starts 4m30s after the turn: the refresh at 4m00s keeps the cache
	// warm until 9m00s, so the next tick is 3m30s away — never 0.
	tm.reset()
	now = t0.Add(4*time.Minute + 30*time.Second)
	stop = a.startKeepalive(context.Background())
	wait, _ = tm.next(t)
	if wait != 3*time.Minute+30*time.Second {
		t.Fatalf("second call wait = %v, want 3m30s anchored to the 4m refresh", wait)
	}
	stop()

	// Call 3 starts 5m10s after the turn (1m10s after the refresh): the cache
	// is still fresh, so keepalive must start — not return noop.
	tm.reset()
	now = t0.Add(5*time.Minute + 10*time.Second)
	stop = a.startKeepalive(context.Background())
	wait, _ = tm.next(t)
	if wait != 2*time.Minute+50*time.Second {
		t.Fatalf("third call wait = %v, want 2m50s (still inside the 5m TTL)", wait)
	}
	stop()
}

// H-1 (3): after a 5m20s call whose keepalive refreshed at 4m00s, the cache is
// still warm, so elide(false) must keep the normal 25K aged gate instead of
// dropping to the 16K cold-cache gate and rewiring a warm prefix.
func TestKeepaliveWarmRefreshKeepsElideGate(t *testing.T) {
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	now := t0
	a, _, _ := startTestWith(t, newScript(t), "", minWindowModel)
	a.model.Cost = config.CostConfig{Input: 3, Output: 15, CacheRead: 0.3, CacheWrite: 3.75}
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText("go")}); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 14; i++ {
		id := fmt.Sprintf("c%d", i)
		if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{
			MessageID: "m", Call: llm.ToolCall{ID: id, Name: "shell", Input: json.RawMessage(fmt.Sprintf(`{"command":"cmd %d"}`, i))},
		}}); err != nil {
			t.Fatal(err)
		}
		if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
			CallID: id, Content: strings.Repeat(string(rune('a'+i%26)), 12_000),
		}}); err != nil {
			t.Fatal(err)
		}
	}
	fake := &fakeKeepaliveAdapter{usages: []llm.Usage{{CacheRead: 10_000, Output: 1}}, called: make(chan struct{}, 1)}
	a.adapter = fake
	a.now = func() time.Time { return now }
	a.lastTurnAt = t0
	a.lastReq = llm.Request{Model: "fake/m"}
	a.lastCacheTokens = 10_000
	a.lastUncachedTokens = 1_000
	tm := newKeepaliveTimers()
	a.keepaliveAfter = tm.after
	stop := a.startKeepalive(context.Background())
	_, ch := tm.next(t)
	now = t0.Add(4 * time.Minute)
	ch <- now
	select {
	case <-fake.called:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not fire")
	}
	stop()
	hasElision := func() bool {
		for _, e := range a.entries {
			if e.Type == session.TypeElision {
				return true
			}
		}
		return false
	}
	now = t0.Add(5*time.Minute + 20*time.Second)
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if hasElision() {
		t.Fatal("a warm cache refreshed at 4m must keep the 25K gate at 5m20s")
	}
	now = t0.Add(4*time.Minute + anthropicCacheTTL)
	if err := a.elide(false); err != nil {
		t.Fatal(err)
	}
	if !hasElision() {
		t.Fatal("a cache cold since the 4m refresh (5m later) must prune at the 16K gate")
	}
}

// H-1: sequential blocking calls in one batch share the turn's warming spend
// cap instead of each getting a fresh one.
func TestKeepaliveSpendCapSharedAcrossCalls(t *testing.T) {
	t0 := time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)
	fake := &fakeKeepaliveAdapter{usages: []llm.Usage{{CacheRead: 10_000, Output: 1}}, called: make(chan struct{}, 1)}
	a, _ := setupKeepalive(t, fake)
	a.now = func() time.Time { return t0 }
	a.lastTurnAt = t0
	a.keepaliveSpent = 1.0 // already past the model's missSavings
	tm := newKeepaliveTimers()
	a.keepaliveAfter = tm.after
	stop := a.startKeepalive(context.Background())
	_, ch := tm.next(t)
	ch <- t0
	stop()
	if n := fake.count(); n != 0 {
		t.Fatalf("keepalive fired with the turn's spend cap exhausted: %d calls", n)
	}
}

// H-1: the warming spend cap is per turn, not per session.
func TestKeepaliveSpendResetsEachTurn(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startTestWith(t, s, "", "")
	a.keepaliveSpent = 0.05
	if _, err := a.Run(context.Background(), "hi"); err != nil {
		t.Fatal(err)
	}
	a.mu.Lock()
	spent := a.keepaliveSpent
	a.mu.Unlock()
	if spent != 0 {
		t.Fatalf("keepaliveSpent after a turn = %v, want 0", spent)
	}
}

// M-2: a refused keepalive logs its status/flags for diagnosis — and never
// the provider's error body.
func TestKeepaliveLogsFailureWithoutBody(t *testing.T) {
	log := captureLog(t, slog.LevelDebug)
	fake := &fakeKeepaliveAdapter{
		errs:   []error{&provider.HTTPError{Status: 400, Body: "SECRET-BODY-TEXT"}},
		called: make(chan struct{}, 1),
	}
	a, timer := setupKeepalive(t, fake)
	stop := a.startKeepalive(context.Background())
	timer <- time.Now()
	select {
	case <-fake.called:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not fire")
	}
	stop()
	out := log.String()
	for _, want := range []string{"msg=cache_keepalive_failed", "status=400", "disabled=true"} {
		if !strings.Contains(out, want) {
			t.Fatalf("missing %q in log:\n%s", want, out)
		}
	}
	if strings.Contains(out, "SECRET-BODY-TEXT") {
		t.Fatalf("keepalive failure log leaked the error body:\n%s", out)
	}
}

// L-3: a cancelled keepalive that already received message_start was billed;
// its partial usage must be booked.
func TestKeepaliveBooksPartialUsageOnError(t *testing.T) {
	fake := &fakeKeepaliveAdapter{
		usages: []llm.Usage{{CacheRead: 5_000, Output: 1}},
		errs:   []error{context.DeadlineExceeded},
		called: make(chan struct{}, 1),
	}
	a, timer := setupKeepalive(t, fake)
	stop := a.startKeepalive(context.Background())
	timer <- time.Now()
	select {
	case <-fake.called:
	case <-time.After(time.Second):
		t.Fatal("keepalive did not fire")
	}
	stop()
	if a.usage.CacheRead != 5_000 {
		t.Fatalf("partial keepalive usage dropped: %+v", a.usage)
	}
	if a.cost <= 0 {
		t.Fatal("partial keepalive cost not booked")
	}
}
