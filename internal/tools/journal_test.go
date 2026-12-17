package tools

// The stage lane's journal contract (plan §4.1 #6, §4.2, P2b-2): begin is
// synced before the first change, a content-free intent precedes each target's
// effect, a record follows each verified landing, and a journal failure stops
// the batch instead of letting it write unrecorded effects. The probe checks
// the disk at each phase — not just the call order.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type probeJournal struct {
	t      *testing.T
	calls  []string
	failAt string
}

func (p *probeJournal) fail(step string) error {
	if p.failAt == step {
		return errors.New("injected journal failure")
	}
	return nil
}

func (p *probeJournal) checkPre(tg JournalTarget) {
	p.t.Helper()
	pth := tg.Path
	if tg.Absent {
		if _, err := os.Stat(pth); !errors.Is(err, os.ErrNotExist) {
			p.t.Fatalf("journal %q: %s exists before its effect: %v", p.calls, pth, err)
		}
		return
	}
	b, err := os.ReadFile(pth)
	if err != nil {
		p.t.Fatalf("journal %q: read %s: %v", p.calls, pth, err)
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != tg.Pre {
		p.t.Fatalf("journal %q: %s already changed before its intent", p.calls, pth)
	}
}

func (p *probeJournal) checkPost(tg JournalTarget) {
	p.t.Helper()
	b, err := os.ReadFile(tg.Path)
	if err != nil {
		p.t.Fatalf("journal %q: read %s: %v", p.calls, tg.Path, err)
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != tg.SHA256 {
		p.t.Fatalf("journal %q: %s does not hold the recorded image", p.calls, tg.Path)
	}
}

func absTargets(p *probeJournal, batch JournalBatch) []JournalTarget {
	return batch.Targets
}

func (p *probeJournal) Begin(b JournalBatch) error {
	if err := p.fail("begin"); err != nil {
		return err
	}
	for _, tg := range absTargets(p, b) {
		p.checkPre(tg)
	}
	p.calls = append(p.calls, "begin")
	return nil
}

func (p *probeJournal) Intent(tg JournalTarget) error {
	if err := p.fail("intent:" + tg.Path); err != nil {
		return err
	}
	p.checkPre(tg)
	p.calls = append(p.calls, "intent:"+tg.Path)
	return nil
}

func (p *probeJournal) Landed(tg JournalTarget) error {
	if err := p.fail("landed:" + tg.Path); err != nil {
		return err
	}
	p.checkPost(tg)
	p.calls = append(p.calls, "landed:"+tg.Path)
	return nil
}

func (p *probeJournal) Abort(string) error {
	p.calls = append(p.calls, "abort")
	return nil
}

// Live effects (P3a): the probe records the phases and can fail one on demand.
func (p *probeJournal) BeginLive() error {
	if err := p.fail("live-begin"); err != nil {
		return err
	}
	p.calls = append(p.calls, "live-begin")
	return nil
}

func (p *probeJournal) EffectIntent(e JournalEffect) error {
	if err := p.fail("effect-intent"); err != nil {
		return err
	}
	p.calls = append(p.calls, fmt.Sprintf("effect-intent:%d:%s", e.Seq, e.Op))
	return nil
}

func (p *probeJournal) EffectOutcome(e JournalEffect, outcome, cause string) error {
	if err := p.fail("effect-outcome"); err != nil {
		return err
	}
	p.calls = append(p.calls, fmt.Sprintf("effect-outcome:%d:%s:%s", e.Seq, outcome, cause))
	return nil
}

// The probe needs absolute paths; the lane journals display paths. A thin
// wrapper resolves them against the workdir for the disk checks.
type absJournal struct {
	probeJournal
	root string
}

func (a *absJournal) Begin(b JournalBatch) error {
	return a.probeJournal.Begin(JournalBatch{Targets: a.resolve(b.Targets)})
}
func (a *absJournal) Intent(tg JournalTarget) error { return a.probeJournal.Intent(a.resolveOne(tg)) }
func (a *absJournal) Landed(tg JournalTarget) error { return a.probeJournal.Landed(a.resolveOne(tg)) }
func (a *absJournal) Abort(reason string) error     { return a.probeJournal.Abort(reason) }
func (a *absJournal) resolveOne(tg JournalTarget) JournalTarget {
	tg.Path = filepath.Join(a.root, filepath.FromSlash(tg.Path))
	return tg
}
func (a *absJournal) resolve(ts []JournalTarget) []JournalTarget {
	out := make([]JournalTarget, 0, len(ts))
	for _, t := range ts {
		out = append(out, a.resolveOne(t))
	}
	return out
}

func journalProbe(t *testing.T, root string) *absJournal {
	return &absJournal{probeJournal: probeJournal{t: t}, root: root}
}

func TestStageBatchJournalsBeforeEachChange(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	writeAndRead(t, env, root, "c.txt", "old line\n")
	p := journalProbe(t, root)
	env.Journal = p
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"beta\n"});`+
			` await tools.stageEdit({path:"c.txt", old_string:"old line", new_string:"new line"});`+
			` return "ok";`)
	if r.IsError {
		t.Fatalf("batch: %s", r.Content)
	}
	want := strings.Join([]string{"begin",
		"intent:" + filepath.Join(root, "a.txt"), "landed:" + filepath.Join(root, "a.txt"),
		"intent:" + filepath.Join(root, "b.txt"), "landed:" + filepath.Join(root, "b.txt"),
		"intent:" + filepath.Join(root, "c.txt"), "landed:" + filepath.Join(root, "c.txt")}, ",")
	if got := strings.Join(p.calls, ","); got != want {
		t.Fatalf("journal phases = %s, want %s", got, want)
	}
}

func TestStageSingleTargetIsJournaledToo(t *testing.T) {
	env, root := testEnv(t)
	p := journalProbe(t, root)
	env.Journal = p
	if r := stageRun(t, env, `return await tools.stageWrite({path:"s.txt", content:"one\n"});`); r.IsError {
		t.Fatalf("single: %s", r.Content)
	}
	if got, want := strings.Join(p.calls, ","), "begin,intent:"+filepath.Join(root, "s.txt")+",landed:"+filepath.Join(root, "s.txt"); got != want {
		t.Fatalf("journal phases = %s", got)
	}
}

// Required but unavailable is a refusal before any write — never an unlocked
// journal.
func TestStageRefusesWithoutARequiredJournal(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	env.JournalRequired = true
	env.Journal = nil
	before := treeState(t, root)
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"beta\n"});`+
			` return "ok";`)
	if !r.IsError || !strings.Contains(r.Content, "crash journal could not be opened") {
		t.Fatalf("result = %q, want the fail-closed journal refusal", r.Content)
	}
	if after := treeState(t, root); after != before {
		t.Fatal("a refused batch changed the tree")
	}
}

// A journal that cannot record an intent stops the batch before that target's
// effect: the confirmed prefix stands, the rest is not started.
func TestStageJournalIntentFailureStopsTheBatch(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	p := journalProbe(t, root)
	p.failAt = "intent:" + filepath.Join(root, "b.txt")
	env.Journal = p
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"beta\n"});`+
			` await tools.stageWrite({path:"c.txt", content:"gamma\n"});`+
			` return "ok";`)
	if !r.IsError {
		t.Fatal("a journal intent failure must fail the batch")
	}
	out := decodeStageResult(t, r)
	if out.Batch == nil || out.Batch.Outcome != batchPartial || out.Batch.Applied != 1 || out.Batch.Discarded != 2 {
		t.Fatalf("batch = %+v", out.Batch)
	}
	if b, _ := os.ReadFile(root + "/a.txt"); string(b) != "alpha\n" {
		t.Fatalf("confirmed prefix = %q", b)
	}
	for _, name := range []string{"b.txt", "c.txt"} {
		if _, err := os.Stat(root + "/" + name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s must not exist after the journal stopped the batch", name)
		}
	}
}

// A failed record after a verified landing keeps that target's row confirmed:
// the batch is partial, never "nothing happened".
func TestStageJournalRecordFailureKeepsTheConfirmedRow(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	p := journalProbe(t, root)
	p.failAt = "landed:" + filepath.Join(root, "a.txt")
	env.Journal = p
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"beta\n"});`+
			` return "ok";`)
	if !r.IsError {
		t.Fatal("a journal record failure must fail the batch")
	}
	out := decodeStageResult(t, r)
	if out.Batch == nil || out.Batch.Outcome != batchPartial || out.Batch.Applied != 1 || out.Batch.Discarded != 1 {
		t.Fatalf("batch = %+v", out.Batch)
	}
	if b, _ := os.ReadFile(root + "/a.txt"); string(b) != "alpha\n" {
		t.Fatalf("a landed file must stay recorded: %q", b)
	}
	if _, err := os.Stat(root + "/b.txt"); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("b must not be written after the journal stopped the batch")
	}
}

// TestJournalRemedyNeverInvitesARetry pins the refusal's wording. It used to
// end in "and retry", which a model reads as an instruction: in the S3 scenario
// of test/windows/win-test.ps1 it retried a journal it could never take, one
// full round trip per attempt (30k-180k prompt tokens for a three-call check).
// A held lock is unbreakable from inside the session, so the remedy must say so.
func TestJournalRemedyNeverInvitesARetry(t *testing.T) {
	lower := strings.ToLower(JournalRemedy)
	if !strings.Contains(lower, "retrying here cannot succeed") {
		t.Fatalf("the remedy must say a retry cannot succeed from this session: %q", JournalRemedy)
	}
	if strings.Contains(lower, "and retry") {
		t.Fatalf("the remedy invites a retry it cannot grant: %q", JournalRemedy)
	}
}

// Regression test for H-19: a batch that ends in batchUnknown (outcome_unknown)
// with 0 landed targets must NOT call Journal.Abort, so unreconciled evidence
// is never discarded on the next mutating call.
func TestStageBatchUnknownDoesNotAbortJournal(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	p := journalProbe(t, root)
	env.Journal = p
	lane := newStageLane(env, "stage")
	t0 := &stagedTarget{path: filepath.Join(root, "a.txt"), display: "a.txt", absent: true, post: []byte("alpha\n")}
	t1 := &stagedTarget{path: filepath.Join(root, "b.txt"), display: "b.txt", absent: true, post: []byte("beta\n")}
	lane.targets = []*stagedTarget{t0, t1}
	lane.batch = lane.newBatch()
	lane.batch.Targets[0].Status = rowUnknown
	lane.batch.Targets[1].Status = rowNotStarted

	cerr := lane.stop("host", "a.txt failed to commit")
	if cerr == nil || cerr.Class != batchUnknown {
		t.Fatalf("stop = %+v, want outcome_unknown", cerr)
	}
	for _, c := range p.calls {
		if c == "abort" {
			t.Fatalf("Journal.Abort must not be called on batchUnknown: calls=%v", p.calls)
		}
	}
}

// Regression test for H-19's remaining case: a discarded batch that already
// recorded an intent must not call Journal.Abort (the intent stays unresolved
// evidence in the journal; abort would retire it).
func TestStageDiscardedAfterIntentDoesNotAbortJournal(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	p := journalProbe(t, root)
	env.Journal = p
	lane := newStageLane(env, "stage")
	t0 := &stagedTarget{path: filepath.Join(root, "a.txt"), display: "a.txt", absent: true, post: []byte("alpha\n")}
	lane.targets = []*stagedTarget{t0}
	lane.batch = lane.newBatch()
	if cerr := lane.intentJournal(t0); cerr != nil {
		t.Fatalf("intent: %+v", cerr)
	}
	cerr := lane.stop("host", "a.txt failed to commit")
	if cerr == nil {
		t.Fatal("stop = nil, want a refusal")
	}
	for _, c := range p.calls {
		if c == "abort" {
			t.Fatalf("Journal.Abort must not be called after a recorded intent: calls=%v", p.calls)
		}
	}
}

// Regression test for M-12: if commitCreate leaves a 0-byte file on disk (e.g.
// O_CREATE|O_EXCL succeeded and f.Write failed), classifyAfterError must report
// rowUnknown rather than rowNotStarted. Only fs.ErrNotExist or O_EXCL ErrExist
// proves nothing was created.
func TestStageClassifyAfterErrorCreateZeroByteIsUnknown(t *testing.T) {
	env, root := testEnv(t)
	lane := newStageLane(env, "stage")
	p := filepath.Join(root, "new.txt")
	tgt := &stagedTarget{path: p, display: "new.txt", absent: true, post: []byte("hello\n")}

	// Missing file -> not_started.
	if got := lane.classifyAfterError(tgt, errors.New("mkdir failed")); got != rowNotStarted {
		t.Fatalf("missing file = %q, want %q", got, rowNotStarted)
	}
	// Create 0-byte file on disk (partial/failed write after O_CREATE|O_EXCL).
	if err := os.WriteFile(p, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := lane.classifyAfterError(tgt, errors.New("write: no space left")); got != rowUnknown {
		t.Fatalf("0-byte leftover file = %q, want %q", got, rowUnknown)
	}
	// If O_EXCL itself failed with fs.ErrExist, our create never touched disk -> not_started.
	if got := lane.classifyAfterError(tgt, fmt.Errorf("open: %w", fs.ErrExist)); got != rowNotStarted {
		t.Fatalf("O_EXCL ErrExist = %q, want %q", got, rowNotStarted)
	}
}
