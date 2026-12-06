package codemode

// The admission barrier (§4.2, P3b-2): the run's queue is consulted before each
// capability frame and each batch element, the first cause latches, and a stop
// is the program's reported cause even when the guest catches the refusal or
// returns a value. Hermetic: the real embedded reactor, a dispatcher that
// answers without touching the disk.

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// admitAfter admits the first n consultations and then reports cause. It counts
// the way the engine does: one consultation per capability frame and one per
// batch element.
func admitAfter(n int32, cause string) func() string {
	var calls int32
	return func() string {
		if atomic.AddInt32(&calls, 1) > n {
			return cause
		}
		return ""
	}
}

// echoDispatch answers every call with {"ok":true} and counts what actually
// reached the capability table — the evidence that a refused frame did not.
type echoDispatch struct {
	mu  sync.Mutex
	got int
}

func (d *echoDispatch) dispatch(context.Context, Call) (json.RawMessage, *CallError) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.got++
	return json.RawMessage(`{"ok":true}`), nil
}

func (d *echoDispatch) count() int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.got
}

// The third nested call is never dispatched: the barrier closes after two
// admissions, the guest's catch keeps the refusal's class, and the program's
// cause is the stop — not a guest-named class.
func TestAdmitStopsTheNextNestedCallAndLatches(t *testing.T) {
	d := &echoDispatch{}
	p := `const a = await tools.read({path:"a"}); const b = await tools.read({path:"b"});` +
		` let cls = "", msg = "";` +
		` try { await tools.read({path:"c"}); } catch (e) { cls = e.class; msg = e.message; }` +
		` return {cls: cls, msg: msg, a: a.ok, b: b.ok};`
	res, cerr := DefaultEngine().Execute(context.Background(), p, d.dispatch, Options{Admit: admitAfter(2, "steer")})
	if cerr == nil || cerr.Class != "cancelled" {
		t.Fatalf("a stopped program must report class cancelled: %+v (%s)", cerr, res.Value)
	}
	if res.Stop != "steer" {
		t.Fatalf("res.Stop = %q, want steer", res.Stop)
	}
	if !strings.Contains(string(res.Value), `"cls":"cancelled"`) {
		t.Fatalf("the guest did not see the refusal's class: %s", res.Value)
	}
	if d.count() != 2 {
		t.Fatalf("dispatched %d calls, want exactly the 2 admitted before the barrier", d.count())
	}
	if res.Calls != 3 {
		t.Fatalf("calls = %d, want 3 attempted (the refused one is charged)", res.Calls)
	}
}

// A guest that catches the refusal and asks again gets the same latched cause
// every time: the barrier is not a poll, and catching the error cannot re-open
// admission or clear the stop.
func TestAdmitLatchSurvivesCaughtRefusals(t *testing.T) {
	d := &echoDispatch{}
	p := `let n = 0, first = "", last = "";` +
		` for (let i = 0; i < 3; i++) { try { await tools.read({path:"x"}); } catch (e) { if (i === 0) { first = e.class; } last = e.class; n++; } }` +
		` return {n: n, first: first, last: last};`
	res, cerr := DefaultEngine().Execute(context.Background(), p, d.dispatch, Options{Admit: admitAfter(0, "cancel")})
	if cerr == nil || cerr.Class != "cancelled" || res.Stop != "cancel" {
		t.Fatalf("a caught stop must still be the program's cause: %+v stop=%q", cerr, res.Stop)
	}
	got := string(res.Value)
	if !strings.Contains(got, `"n":3`) || !strings.Contains(got, `"first":"cancelled"`) || !strings.Contains(got, `"last":"cancelled"`) {
		t.Fatalf("each attempt must be refused with the same class: %s", got)
	}
	if d.count() != 0 {
		t.Fatalf("a stopped run dispatched %d calls, want 0", d.count())
	}
}

// Each batch element is its own admission: a cause that arrives part-way
// through the batch marks the suffix not_started with a reason instead of
// inventing outcomes, and the program's result is the stop.
func TestAdmitStopsTheRestOfABatch(t *testing.T) {
	d := &echoDispatch{}
	p := `const b = await tools.batchRead([{tool:"read",args:{path:"a"}},{tool:"read",args:{path:"b"}},{tool:"read",args:{path:"c"}}]);` +
		` return {done: b.complete, notStarted: b.not_started, second: b.results[1].ok};`
	// 1 = the batch frame, then element a, then element b; element c is refused.
	res, cerr := DefaultEngine().Execute(context.Background(), p, d.dispatch, Options{Admit: admitAfter(3, "steer")})
	if cerr == nil || cerr.Class != "cancelled" || res.Stop != "steer" {
		t.Fatalf("the batch must stop with the barrier's cause: %+v stop=%q", cerr, res.Stop)
	}
	got := string(res.Value)
	if !strings.Contains(got, `"done":false`) || !strings.Contains(got, `"notStarted":1`) || !strings.Contains(got, `"second":true`) {
		t.Fatalf("the batch reply must keep its real prefix and mark the suffix not_started: %s", got)
	}
	if d.count() != 2 {
		t.Fatalf("dispatched %d elements, want the 2 admitted", d.count())
	}
}

// text/log are output records, not admissions: what the program already printed
// survives a stop, so a steered program does not lose its progress notes.
func TestAdmitKeepsOutputEmittedBeforeTheStop(t *testing.T) {
	d := &echoDispatch{}
	p := `text("first note"); try { await tools.read({path:"a"}); } catch (e) {} text("second note"); return 1;`
	res, cerr := DefaultEngine().Execute(context.Background(), p, d.dispatch, Options{Admit: admitAfter(0, "steer")})
	if cerr == nil || res.Stop != "steer" {
		t.Fatalf("want a steer stop: %+v", cerr)
	}
	if len(res.Texts) != 2 || res.Texts[0] != "first note" || res.Texts[1] != "second note" {
		t.Fatalf("texts = %v, want both notes kept", res.Texts)
	}
	if strings.Contains(string(res.Value), "second note") {
		t.Fatalf("a text record must not become the return value: %s", res.Value)
	}
}

// A guest that catches the stop and returns an unserializable value was
// stopped, not failed: the stop is the host fact that ended the run, and it
// outranks the completion's status.
func TestAdmitStopOutranksAnUnserializableReturn(t *testing.T) {
	d := &echoDispatch{}
	p := `try { await tools.read({path:"x"}); } catch (e) {} return 10n;`
	res, cerr := DefaultEngine().Execute(context.Background(), p, d.dispatch, Options{Admit: admitAfter(0, "steer")})
	if cerr == nil || cerr.Class != "cancelled" || res.Stop != "steer" {
		t.Fatalf("stopped unserializable return = %+v / %v, want cancelled with stop=steer", res, cerr)
	}
}

// A nil barrier admits everything: engine uses outside an agent run (and every
// off-mode path) keep their scheduling.
func TestNilAdmitAdmitsEverything(t *testing.T) {
	d := &echoDispatch{}
	res, cerr := DefaultEngine().Execute(context.Background(), `await tools.read({path:"x"}); return "ok";`, d.dispatch, Options{})
	if cerr != nil || res.Stop != "" {
		t.Fatalf("nil Admit must not stop a program: %+v", cerr)
	}
	if string(res.Value) != `"ok"` {
		t.Fatalf("value = %s", res.Value)
	}
}
