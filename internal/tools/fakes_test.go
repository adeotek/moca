package tools

import (
	"errors"
	"fmt"
)

// fakeCmds is the CommandChecker test double (untagged: plan_test.go uses
// it on every OS, the shell suites on Unix).
type fakeCmds struct {
	need, every []string
	unsure      []string
	err         error
	allowed     []string
}

func (f *fakeCmds) Check(string) ([]string, []string, []string, error) {
	return f.need, f.every, f.unsure, f.err
}
func (f *fakeCmds) Allow(n string) { f.allowed = append(f.allowed, n) }

// liveJournal is the tools.Journal double for a live program: it records the
// phases and can run a probe at the pre-dispatch intent and after the outcome,
// so ordering is checked against disk, not just against call order.
type liveJournal struct {
	calls     []string
	ops       []string
	fail      string
	onIntent  func()
	onOutcome func()
	// intents is the sequences whose intent was written; an outcome for any
	// other sequence is the mismatch a real journal refuses on resume.
	intents    map[int]bool
	violations []string
}

func (j *liveJournal) err(step string) error {
	if j.fail == step {
		return errors.New("injected journal failure")
	}
	return nil
}

func (j *liveJournal) Begin(JournalBatch) error {
	j.calls = append(j.calls, "batch-begin")
	return j.err("begin")
}
func (j *liveJournal) Intent(JournalTarget) error {
	j.calls = append(j.calls, "target-intent")
	return j.err("intent")
}
func (j *liveJournal) Landed(JournalTarget) error {
	j.calls = append(j.calls, "target-landed")
	return j.err("landed")
}
func (j *liveJournal) Abort(string) error {
	j.calls = append(j.calls, "abort")
	return nil
}
func (j *liveJournal) BeginLive() error {
	j.calls = append(j.calls, "live-begin")
	return j.err("live-begin")
}
func (j *liveJournal) EffectIntent(e JournalEffect) error {
	j.ops = append(j.ops, e.Op)
	j.calls = append(j.calls, fmt.Sprintf("intent:%d", e.Seq))
	if err := j.err("intent"); err != nil {
		return err
	}
	if j.intents == nil {
		j.intents = map[int]bool{}
	}
	j.intents[e.Seq] = true
	if j.onIntent != nil {
		j.onIntent()
	}
	return nil
}
func (j *liveJournal) EffectOutcome(e JournalEffect, outcome, cause string) error {
	j.ops = append(j.ops, e.Op)
	j.calls = append(j.calls, fmt.Sprintf("outcome:%d:%s:%s", e.Seq, outcome, cause))
	if !j.intents[e.Seq] {
		// The real journal refuses a session whose outcome names no intent;
		// record it so a test can assert the fake's own contract held.
		j.violations = append(j.violations, fmt.Sprintf("outcome for effect %d has no intent", e.Seq))
	}
	if err := j.err("outcome"); err != nil {
		return err
	}
	if j.onOutcome != nil {
		j.onOutcome()
	}
	return nil
}
