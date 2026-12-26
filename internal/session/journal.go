package session

// The changeset journal (plan §4.2, P2b-2): a sidecar beside the materialized
// transcript that records a staged file batch's phases — begin, a content-free
// intent before each irreversible effect, a record for each confirmed landing,
// then finish or abort. It is derived from the path the writer actually
// materialized (never workdir/id8 or a deferred writer's speculative name) and
// is never a session transcript: discovery only looks at *.jsonl, so the
// suffix below cannot match it.
//
// Ownership is a verified exclusive cross-process lock, not an advisory hint:
// the lock file beside the journal is taken with flock.TryLock (non-blocking),
// and a second descriptor must then fail to take it. A platform whose lock is
// a no-op fails that probe and the journal refuses, with a typed error, before
// writing a byte — a lost outcome is reported as outcome_unknown, and an
// unverified lock is never degraded to an unlocked journal.
//
// Every record is fsynced (journalSync) and carries the full session header
// identity, the persisted outer tool_use entry id and ordinal (never the
// provider call id: it is reused across turns), the increasing inner sequence,
// the operation, the path, the phase and — on the begin record — the outer
// tool that owns the batch. A crash between the disk change and
// its record leaves an intent with no record: recovery reports that target as
// unknown, never "untouched", and never re-executes it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/flock"
)

const (
	// ChangesetJournalSuffix names the journal beside a transcript. The
	// transcript ends in .jsonl; this suffix does not, so listNewestFirst
	// (find.go) never offers a journal as a session.
	ChangesetJournalSuffix = ".changeset.journal"
	// ChangesetLockSuffix names the ownership lock beside the journal.
	ChangesetLockSuffix = ".changeset.lock"
	// journalTombstoneSuffix marks a journal whose deletion was interrupted:
	// a second delete finishes the rename-and-remove, and recovery treats it
	// as no evidence.
	journalTombstoneSuffix = ".deleting"
	// maxJournalBytes bounds what recovery will read from a sidecar. A direct
	// write/edit batch holds exactly one target and a shell/mcp live record
	// carries none, so a larger file is not one of ours.
	maxJournalBytes = 4 << 20
)

// The journal's typed failures. They are errors, not classes: the tools layer
// maps them to a refusal that names the cause, and the agent refuses resume
// rather than opening a session whose evidence it cannot own.
var (
	ErrJournalHeld        = errors.New("the changeset journal is owned by another moca process")
	ErrJournalNoExclusion = errors.New("this platform cannot verify exclusive journal ownership")
	ErrJournalMismatch    = errors.New("the changeset journal does not belong to this session")
	ErrJournalPending     = errors.New("an unfinished changeset journal exists for this session")
	ErrJournalCorrupt     = errors.New("the changeset journal has a damaged record")
)

// journalSync is the durability seam: a record that is not fsynced is not a
// record. Tests assert each phase syncs, and that the outer tool_result's sync
// happens before the journal is retired.
var journalSync = func(f *os.File) error { return f.Sync() }

// journalTryLock is the ownership seam: tests replace it with a lock that
// admits two owners to prove the fail-closed refusal.
var journalTryLock = flock.TryLock

// ChangesetJournalPath is the sidecar of the transcript the writer actually
// materialized.
func ChangesetJournalPath(transcript string) string { return transcript + ChangesetJournalSuffix }

// ChangesetLockPath is the ownership lock that must be held before the journal
// is read, appended to, reconciled or removed.
func ChangesetLockPath(transcript string) string { return transcript + ChangesetLockSuffix }

// JournalIdentity is the full header identity every record carries: the
// session header entry's own id, the transcript's id8, the workdir, the start
// time, the provider/model pair the session froze and the moca version. A
// journal whose records name another identity is refused, never merged.
type JournalIdentity struct {
	Entry     string `json:"entry"`
	ID8       string `json:"id8"`
	Workdir   string `json:"workdir"`
	StartedAt string `json:"startedAt"`
	Provider  string `json:"provider"`
	Model     string `json:"model"`
	Version   string `json:"mocaVersion"`
}

// JournalTarget is one file of the batch: the operation, the path the guest
// and the human saw, the absence marker (a created target is absent, not an
// empty preimage) and the whole image's digest and length.
type JournalTarget struct {
	Op     string `json:"op"`
	Path   string `json:"path"`
	Absent bool   `json:"absent,omitempty"`
	Bytes  int    `json:"bytes,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
	Pre    string `json:"pre,omitempty"`
}

// JournalEffect is one live effect's content-free journal identity: the
// operation class and the increasing inner sequence. It carries no command, no
// arguments and no output.
type JournalEffect struct {
	Seq int    `json:"seq"`
	Op  string `json:"op"`
}

// JournalRecord is one JSONL line. Type is begin | intent | record |
// effect_intent | effect_outcome | finish | abort; Session, Entry, Ordinal and
// Seq are on every phase.
type JournalRecord struct {
	Type    string          `json:"type"`
	At      string          `json:"at"`
	Session JournalIdentity `json:"session"`
	Entry   string          `json:"entry"`
	Ordinal int             `json:"ordinal"`
	Seq     int             `json:"seq"`
	// The target fields are flat so a record reads as one fact: an intent is
	// content-free (op, path, absence), a record carries the confirmed
	// postimage digest and length.
	Op      string          `json:"op,omitempty"`
	Path    string          `json:"path,omitempty"`
	Absent  bool            `json:"absent,omitempty"`
	Bytes   int             `json:"bytes,omitempty"`
	Pre     string          `json:"pre,omitempty"`
	Post    string          `json:"post,omitempty"`
	Targets []JournalTarget `json:"targets,omitempty"`
	Reason  string          `json:"reason,omitempty"`
	// Tool names the outer call that owns this batch — the registry name the
	// agent dispatched ('write', 'edit', 'shell', 'mcp') — so a crash receipt
	// names the call the user made, never a construct inferred from the ops (a
	// live batch records op "shell" too). Written only on the begin record;
	// absent in a journal from before the field existed, which then keeps the
	// older wording.
	Tool string `json:"tool,omitempty"`
	// P3a live effects. Live marks a begin record for a program whose effects
	// are commands rather than file targets; Effect is the effect's increasing
	// inner sequence (never the guest frame id), Outcome is the fact the host
	// settled (completed | refused | not_started | outcome_unknown) and Cause
	// explains an unknown outcome (timeout, cancelled, host) without turning it
	// into evidence that nothing ran.
	Live    bool   `json:"live,omitempty"`
	Effect  int    `json:"effect,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Cause   string `json:"cause,omitempty"`
}

// Journal is one transcript's changeset journal handle. It owns the lock from
// the moment it reads or writes until Close/Retire releases it; the zero value
// is unusable.
type Journal struct {
	mu         sync.Mutex
	transcript string
	path       string
	lockPath   string
	ident      JournalIdentity
	entryID    string
	ordinal    int
	release    func()
	f          *os.File
	seq        int
	started    bool
	terminal   bool
	broken     bool
	recs       []JournalRecord
}

// journalIdentity reads the session header entry and builds the identity the
// journal binds to. Only the first line is read: the transcript may be large.
func journalIdentity(transcript string) (JournalIdentity, error) {
	f, err := os.Open(transcript)
	if err != nil {
		return JournalIdentity{}, err
	}
	defer f.Close()
	line, rerr := readFirstLine(f)
	if rerr != nil && len(line) == 0 {
		return JournalIdentity{}, fmt.Errorf("%s: %w", transcript, rerr)
	}
	var e Entry
	if err := json.Unmarshal(line, &e); err != nil || e.Session == nil {
		return JournalIdentity{}, fmt.Errorf("%s: not a moca session", transcript)
	}
	h := e.Session
	started := ""
	if !h.StartedAt.IsZero() {
		started = h.StartedAt.UTC().Format(time.RFC3339Nano)
	}
	return JournalIdentity{
		Entry: e.ID, ID8: idOf(transcript), Workdir: h.Workdir, StartedAt: started,
		Provider: h.Provider, Model: h.Model, Version: h.MocaVersion,
	}, nil
}

// readFirstLine returns the first line of f, up to maxHeaderLine — the same
// limit the transcript reader (ReadFile) applies. A smaller limit here would
// let a session open (the transcript reader accepts it) and then fail every
// resume and journal open with "header line is too long".
func readFirstLine(f *os.File) ([]byte, error) {
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 4096)
	for {
		n, err := f.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if i := bytes.IndexByte(buf, '\n'); i >= 0 {
			return buf[:i], nil
		}
		if len(buf) > maxHeaderLine {
			return nil, errors.New("header line is too long")
		}
		if err != nil {
			return buf, err
		}
	}
}

// OpenChangesetJournal opens (and, when it exists, exclusively owns and
// validates) the journal beside transcript. A missing journal returns a handle
// that owns nothing yet: Begin claims the lock before the first record, and a
// session that never stages a batch leaves no sidecar behind.
func OpenChangesetJournal(transcript string) (*Journal, error) {
	ident, err := journalIdentity(transcript)
	if err != nil {
		return nil, err
	}
	j := &Journal{transcript: transcript, path: ChangesetJournalPath(transcript),
		lockPath: ChangesetLockPath(transcript), ident: ident}
	tomb := j.path + journalTombstoneSuffix
	if _, err := os.Stat(j.path); errors.Is(err, os.ErrNotExist) {
		if _, terr := os.Stat(tomb); terr == nil {
			// An interrupted delete left its marker: finish it under the
			// same ownership, then continue as if no journal existed.
			if err := j.claim(); err != nil {
				return nil, err
			}
			_ = os.Remove(tomb)
			j.releaseLock()
		}
		return j, nil
	} else if err != nil {
		return nil, err
	}
	if err := j.claim(); err != nil {
		return nil, err
	}
	if err := j.readLocked(); err != nil {
		j.Close()
		return nil, err
	}
	return j, nil
}

// claim takes verified exclusive ownership: the lock must be acquirable, and a
// second descriptor must then be refused it. A platform whose "lock" is a
// no-op fails the probe, and the journal refuses instead of writing unlocked.
func (j *Journal) claim() error {
	if j.release != nil {
		return nil
	}
	release, err := journalTryLock(j.lockPath)
	if err != nil {
		if errors.Is(err, flock.ErrHeld) {
			return fmt.Errorf("%s: %w", j.lockPath, ErrJournalHeld)
		}
		return fmt.Errorf("%s: %w", j.lockPath, err)
	}
	probe, perr := journalTryLock(j.lockPath)
	if perr == nil {
		probe()
		release()
		return fmt.Errorf("%s: a second owner took the same lock: %w", j.lockPath, ErrJournalNoExclusion)
	}
	if !errors.Is(perr, flock.ErrHeld) {
		release()
		return fmt.Errorf("%s: cannot verify exclusive ownership: %w", j.lockPath, perr)
	}
	j.release = release
	return nil
}

// releaseLock drops ownership and, when no journal file remains, the lock
// file too: a session that never began a batch leaves nothing behind.
//
// The lock file is unlinked only while this handle actually owns the lock, and
// before the release: an unowned handle (a mutating call whose Begin was
// refused) must never remove a peer's lock file, and releasing first would let
// a peer take the orphaned inode while a third process creates a fresh lock
// file — two owners of one journal.
func (j *Journal) releaseLock() {
	j.closeFile()
	if j.release == nil {
		return
	}
	if _, err := os.Stat(j.path); errors.Is(err, os.ErrNotExist) {
		_ = os.Remove(j.lockPath)
	}
	j.release()
	j.release = nil
}

func (j *Journal) closeFile() {
	if j.f != nil {
		_ = j.f.Close()
		j.f = nil
	}
}

// readLocked loads the complete records, validates their identity and repairs
// a torn final line (a crash mid-append): the complete prefix is the evidence,
// and appending after a partial line would hide every later record.
func (j *Journal) readLocked() error {
	data, err := os.ReadFile(j.path)
	if err != nil {
		return err
	}
	if len(data) > maxJournalBytes {
		return fmt.Errorf("%s: %w: the journal is larger than %d bytes", j.path, ErrJournalMismatch, maxJournalBytes)
	}
	recs, valid, tail := decodeJournal(data)
	switch tail {
	case journalCorrupt:
		// A newline-terminated record that does not parse is damage, not an
		// interrupted append: a torn final write never reaches its newline.
		// The complete prefix is not the evidence here — valid records may
		// follow the damaged one, so truncating would discard them. Leave the
		// bytes untouched and refuse reconciliation; the operator can inspect
		// and repair the file deliberately.
		return fmt.Errorf("%s: %w at byte %d (a newline-terminated record is damaged); the file was preserved, so inspect it before deleting anything", j.path, ErrJournalCorrupt, valid)
	case journalTorn:
		f, err := os.OpenFile(j.path, os.O_RDWR, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := f.Truncate(int64(valid)); err != nil {
			return err
		}
		if err := journalSync(f); err != nil {
			return err
		}
	}
	if tail == journalClean && len(data) > 0 && data[len(data)-1] != '\n' {
		f, err := os.OpenFile(j.path, os.O_RDWR|os.O_APPEND, 0o600)
		if err != nil {
			return err
		}
		defer f.Close()
		if _, err := f.Write([]byte{'\n'}); err != nil {
			return err
		}
		if err := journalSync(f); err != nil {
			return err
		}
	}
	if err := j.validate(recs); err != nil {
		return err
	}
	j.recs = recs
	for _, r := range recs {
		if r.Seq > j.seq {
			j.seq = r.Seq
		}
		if r.Type == "finish" || r.Type == "abort" {
			j.terminal = true
		}
	}
	if len(recs) > 0 {
		j.entryID, j.ordinal = recs[0].Entry, recs[0].Ordinal
	}
	return nil
}

// journalTail classifies the end of a journal file. The distinction is the
// whole evidence contract: an unterminated final line is a crash mid-append
// and its complete prefix is the evidence; a newline-terminated line that
// does not parse is damage, and valid records may follow it, so nothing may
// be discarded.
type journalTail int

const (
	journalClean   journalTail = iota // every byte is a complete record
	journalTorn                       // an unterminated final line was cut mid-append
	journalCorrupt                    // a newline-terminated record is damaged
)

// decodeJournal returns the complete records, the byte length they occupy and
// the tail's classification. Blank lines are tolerated. A torn tail is only
// the unterminated final line; a terminated line that is not a journal object
// is corruption and stops the decode without claiming the rest as absent.
func decodeJournal(data []byte) ([]JournalRecord, int, journalTail) {
	var recs []JournalRecord
	off := 0
	for off < len(data) {
		i := bytes.IndexByte(data[off:], '\n')
		if i < 0 {
			line := bytes.TrimSpace(data[off:])
			if len(line) == 0 {
				return recs, len(data), journalClean
			}
			var r JournalRecord
			if json.Unmarshal(line, &r) == nil && r.Type != "" {
				// A complete final line without its newline: the record is
				// whole, and readLocked appends the missing terminator.
				return append(recs, r), len(data), journalClean
			}
			return recs, off, journalTorn
		}
		line := bytes.TrimSpace(data[off : off+i])
		off += i + 1
		if len(line) == 0 {
			continue
		}
		var r JournalRecord
		if err := json.Unmarshal(line, &r); err != nil || r.Type == "" {
			return recs, off - (i + 1), journalCorrupt
		}
		recs = append(recs, r)
	}
	return recs, len(data), journalClean
}

// validate refuses a journal that names another session or whose sequences do
// not increase: evidence that cannot be trusted is not evidence.
func (j *Journal) validate(recs []JournalRecord) error {
	last := 0
	for _, r := range recs {
		if r.Session != j.ident {
			return fmt.Errorf("%s: %w: a record names session %q (%s), this transcript is %q (%s)",
				j.path, ErrJournalMismatch, r.Session.Entry, r.Session.Workdir, j.ident.Entry, j.ident.Workdir)
		}
		if r.Entry == "" || r.Seq <= last || r.Ordinal < 0 {
			return fmt.Errorf("%s: %w: a %s record has no entry identity or a sequence that does not increase (seq %d after %d)",
				j.path, ErrJournalMismatch, r.Type, r.Seq, last)
		}
		last = r.Seq
	}
	return nil
}

// Identity returns the full header identity every record carries. The agent
// binds it (with the outer tool_use entry and ordinal) as the host identity of
// an admitted live effect, so a journal record and an effect row name the same
// occurrence.
func (j *Journal) Identity() JournalIdentity { return j.ident }

// Records returns a copy of the complete records read or written so far.
func (j *Journal) Records() []JournalRecord {
	j.mu.Lock()
	defer j.mu.Unlock()
	return append([]JournalRecord(nil), j.recs...)
}

// Started reports whether this handle wrote a begin record.
func (j *Journal) Started() bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.started
}

// Begin claims ownership and syncs the batch's begin record: the manifest in
// declaration order, each target's operation, path, absence marker and whole
// image digest, and the outer tool that owns the batch. tool is the registry
// name the agent dispatched ('write', 'edit', 'shell', 'mcp'); "" is a
// journal written before the field existed. It must return before the first
// change; a refusal here means nothing was written.
func (j *Journal) Begin(entryID string, ordinal int, targets []JournalTarget, tool string) error {
	return j.begin(entryID, ordinal, targets, false, tool)
}

// BeginLive syncs the begin record of a live effect batch: the same outer
// identity and owning tool, no file targets. It must return before the first effect's
// intent; a live program with no effects never begins, so a read-only program
// leaves no sidecar.
func (j *Journal) BeginLive(entryID string, ordinal int, tool string) error {
	return j.begin(entryID, ordinal, nil, true, tool)
}

func (j *Journal) begin(entryID string, ordinal int, targets []JournalTarget, live bool, tool string) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.started {
		return errors.New("journal: begin already recorded")
	}
	if entryID == "" || ordinal < 0 || (!live && len(targets) == 0) {
		return errors.New("journal: a begin record needs the outer tool_use entry, its ordinal and at least one target")
	}
	if err := j.claim(); err != nil {
		return err
	}
	if j.recs == nil {
		if _, err := os.Stat(j.path); err == nil {
			if err := j.readLocked(); err != nil {
				j.releaseLock()
				return err
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			j.releaseLock()
			return err
		}
	}
	if len(j.recs) > 0 {
		if !j.terminal {
			// Evidence from an unfinished batch is never mixed with a new
			// one: it must be reconciled first (second-process resume).
			j.releaseLock()
			return fmt.Errorf("%s: %w", j.path, ErrJournalPending)
		}
		// The previous batch is finished; its evidence is superseded.
		j.closeFile()
		if err := os.Remove(j.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			j.releaseLock()
			return err
		}
		j.recs, j.seq, j.terminal = nil, 0, false
	}
	f, err := os.OpenFile(j.path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		j.releaseLock()
		return err
	}
	j.f = f
	j.entryID, j.ordinal = entryID, ordinal
	if err := j.appendLocked(JournalRecord{Type: "begin", Targets: targets, Live: live, Tool: tool}); err != nil {
		j.releaseLock()
		return err
	}
	j.started = true
	return nil
}

// Intent syncs a content-free record before an effect: the operation, the path
// and the absence marker, no bytes and no digest. A crash after it and before
// the matching record leaves this target unknown, never untouched.
func (j *Journal) Intent(t JournalTarget) error {
	return j.phase(JournalRecord{Type: "intent", Op: t.Op, Path: t.Path, Absent: t.Absent}, false)
}

// Landed syncs the outcome of an effect that was verified on disk.
func (j *Journal) Landed(t JournalTarget) error {
	return j.phase(JournalRecord{Type: "record", Op: t.Op, Path: t.Path, Absent: t.Absent,
		Bytes: t.Bytes, Pre: t.Pre, Post: t.SHA256}, false)
}

// EffectIntent syncs a content-free record before one live effect is
// dispatched: the operation class and the increasing inner sequence, never the
// command, its arguments or its output. A crash after this record and before
// the matching outcome leaves the effect outcome_unknown; it is never evidence
// that the command did not run.
func (j *Journal) EffectIntent(e JournalEffect) error {
	if e.Seq <= 0 || e.Op == "" {
		return errors.New("journal: an effect intent needs a positive sequence and an operation")
	}
	return j.phase(JournalRecord{Type: "effect_intent", Op: e.Op, Effect: e.Seq}, false)
}

// EffectOutcome syncs the fact the host settled for one live effect. An
// outcome_unknown keeps its cause (timeout, cancelled, host); the reader must
// not read it as "did not run".
func (j *Journal) EffectOutcome(e JournalEffect, outcome, cause string) error {
	if e.Seq <= 0 || e.Op == "" {
		return errors.New("journal: an effect outcome needs a positive sequence and an operation")
	}
	switch outcome {
	case "completed", "refused", "not_started", "outcome_unknown":
	default:
		return fmt.Errorf("journal: %q is not an effect outcome", outcome)
	}
	return j.phase(JournalRecord{Type: "effect_outcome", Op: e.Op, Effect: e.Seq,
		Outcome: outcome, Cause: clip(cause, 40)}, false)
}

// Abort syncs the terminal record of a batch that landed nothing (or stopped
// before its first intent): its rows are then all not started.
func (j *Journal) Abort(reason string) error {
	return j.phase(JournalRecord{Type: "abort", Reason: clip(reason, 200)}, true)
}

// Finish syncs the terminal record that says the outer result is durable and
// the journal may be retired. It is idempotent.
func (j *Journal) Finish() error {
	return j.phase(JournalRecord{Type: "finish"}, true)
}

func (j *Journal) phase(rec JournalRecord, terminal bool) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if terminal && (j.terminal || !j.started) {
		return nil // already terminal, or an unstarted batch: nothing to record
	}
	if !j.started {
		return errors.New("journal: no begin record to follow")
	}
	if j.broken {
		return errors.New("journal: an earlier write failed; this journal cannot be appended to")
	}
	if err := j.appendLocked(rec); err != nil {
		return err
	}
	if terminal {
		j.terminal = true
	}
	return nil
}

// appendLocked writes one record and fsyncs it. A failed write marks the
// handle broken: appending after a partial line would hide the evidence.
func (j *Journal) appendLocked(rec JournalRecord) error {
	if j.f == nil {
		return errors.New("journal: not open")
	}
	j.seq++
	rec.Seq = j.seq
	rec.Session = j.ident
	rec.Entry = j.entryID
	rec.Ordinal = j.ordinal
	rec.At = time.Now().UTC().Format(time.RFC3339Nano)
	b, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	if _, err := j.f.Write(append(b, '\n')); err != nil {
		j.broken = true
		return err
	}
	if err := journalSync(j.f); err != nil {
		j.broken = true
		return err
	}
	j.recs = append(j.recs, rec)
	return nil
}

// Retire removes the journal and its lock after the outer result is durable.
// It requires ownership; it is idempotent and never removes evidence another
// process holds.
func (j *Journal) Retire() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.release == nil {
		return nil
	}
	j.closeFile()
	err := removeIfExists(j.path)
	// The lock file is unlinked while ownership is still held: a release
	// first would leave an orphaned inode a peer could take while a third
	// process creates a fresh lock file.
	if rerr := removeIfExists(j.path + journalTombstoneSuffix); rerr != nil && err == nil {
		err = rerr
	}
	if rerr := removeIfExists(j.lockPath); rerr != nil && err == nil {
		err = rerr
	}
	j.release()
	j.release = nil
	return err
}

// Close releases ownership without removing anything: a crash window (or an
// ambiguous append) leaves the records for the next process to reconcile.
func (j *Journal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	j.releaseLock()
	return nil
}

func removeIfExists(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	if n < 0 {
		n = 0
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "…"
}

// The recovery row statuses. They are host facts, never a guess: a target with
// an intent and no record may have landed, so it is unknown.
const (
	rowConfirmedJ  = "confirmed"
	rowUnknownJ    = "unknown"
	rowNotStartedJ = "not_started"
)

// JournalRow is one target's recovered status.
type JournalRow struct {
	Target JournalTarget
	Status string
}

// JournalUse is the evidence one outer tool_use left behind: the batch's
// manifest, its confirmed records and the targets that were only attempted.
type JournalUse struct {
	Entry   string
	Ordinal int
	Targets []JournalTarget
	Live    bool
	// Tool is the outer call that owned the batch as its begin record named
	// it ('write', 'edit', 'shell', 'mcp'); "" for a journal written before
	// the field existed.
	Tool     string
	rows     []JournalRow
	effects  []JournalEffectRow
	Terminal string
}

// JournalEffectRow is one live effect's recovered status. It is a host fact,
// never a guess: an intent without an outcome is outcome_unknown, not "did not
// run".
type JournalEffectRow struct {
	Seq    int
	Op     string
	Status string
	Cause  string
}

const (
	effectCompletedJ  = "completed"
	effectRefusedJ    = "refused"
	effectNotStartedJ = "not_started"
	effectUnknownJ    = "outcome_unknown"
)

// JournalUses groups complete records by outer tool_use entry and derives each
// target's status. A record for a path the begin manifest does not name, an
// intent before a begin, or an unknown phase is a mismatch: recovery refuses
// rather than inventing rows.
func JournalUses(recs []JournalRecord) ([]JournalUse, error) {
	var uses []JournalUse
	idx := map[string]int{}
	confirmed := map[string]map[string]JournalTarget{}
	intended := map[string]map[string]bool{}
	effIntents := map[string]map[int]JournalEffect{}
	effOutcomes := map[string]map[int]JournalEffectRow{}
	for _, r := range recs {
		if r.Entry == "" {
			return nil, fmt.Errorf("%w: a %s record carries no outer entry", ErrJournalMismatch, r.Type)
		}
		i, ok := idx[r.Entry]
		if !ok {
			uses = append(uses, JournalUse{Entry: r.Entry, Ordinal: r.Ordinal})
			i = len(uses) - 1
			idx[r.Entry] = i
			confirmed[r.Entry] = map[string]JournalTarget{}
			intended[r.Entry] = map[string]bool{}
			effIntents[r.Entry] = map[int]JournalEffect{}
			effOutcomes[r.Entry] = map[int]JournalEffectRow{}
		}
		u := &uses[i]
		switch r.Type {
		case "begin":
			if len(u.Targets) > 0 || u.Live {
				return nil, fmt.Errorf("%w: entry %s has two begin records", ErrJournalMismatch, r.Entry)
			}
			if !r.Live && len(r.Targets) == 0 {
				return nil, fmt.Errorf("%w: entry %s has an empty begin record", ErrJournalMismatch, r.Entry)
			}
			if r.Live && len(r.Targets) > 0 {
				return nil, fmt.Errorf("%w: entry %s has a live begin record with file targets", ErrJournalMismatch, r.Entry)
			}
			u.Live = r.Live
			u.Tool = r.Tool
			u.Targets = append([]JournalTarget(nil), r.Targets...)
		case "effect_intent":
			if !u.Live || len(u.Targets) > 0 {
				return nil, fmt.Errorf("%w: entry %s records an effect before a live begin", ErrJournalMismatch, r.Entry)
			}
			if r.Effect <= 0 || r.Op == "" {
				return nil, fmt.Errorf("%w: entry %s has an effect intent without a sequence or operation", ErrJournalMismatch, r.Entry)
			}
			if _, dup := effIntents[r.Entry][r.Effect]; dup {
				return nil, fmt.Errorf("%w: entry %s records effect %d twice", ErrJournalMismatch, r.Entry, r.Effect)
			}
			effIntents[r.Entry][r.Effect] = JournalEffect{Seq: r.Effect, Op: r.Op}
		case "effect_outcome":
			if !u.Live || len(u.Targets) > 0 {
				return nil, fmt.Errorf("%w: entry %s records an effect outcome before a live begin", ErrJournalMismatch, r.Entry)
			}
			intent, ok := effIntents[r.Entry][r.Effect]
			if !ok {
				return nil, fmt.Errorf("%w: entry %s records an outcome for effect %d, which has no intent", ErrJournalMismatch, r.Entry, r.Effect)
			}
			if r.Op != intent.Op {
				return nil, fmt.Errorf("%w: entry %s records effect %d as %q and %q", ErrJournalMismatch, r.Entry, r.Effect, intent.Op, r.Op)
			}
			if _, dup := effOutcomes[r.Entry][r.Effect]; dup {
				return nil, fmt.Errorf("%w: entry %s records effect %d's outcome twice", ErrJournalMismatch, r.Entry, r.Effect)
			}
			switch r.Outcome {
			case effectCompletedJ, effectRefusedJ, effectNotStartedJ, effectUnknownJ:
			default:
				return nil, fmt.Errorf("%w: entry %s records an unknown effect outcome %q", ErrJournalMismatch, r.Entry, r.Outcome)
			}
			effOutcomes[r.Entry][r.Effect] = JournalEffectRow{Seq: r.Effect, Op: r.Op, Status: r.Outcome, Cause: r.Cause}
		case "intent":
			if u.Live {
				return nil, fmt.Errorf("%w: entry %s mixes file targets into a live program", ErrJournalMismatch, r.Entry)
			}
			if len(u.Targets) == 0 {
				return nil, fmt.Errorf("%w: entry %s records an intent before its begin", ErrJournalMismatch, r.Entry)
			}
			if !hasTarget(u.Targets, r.Path) {
				return nil, fmt.Errorf("%w: entry %s names %q, which its begin record does not", ErrJournalMismatch, r.Entry, r.Path)
			}
			intended[r.Entry][r.Path] = true
		case "record":
			if u.Live || len(u.Targets) == 0 {
				return nil, fmt.Errorf("%w: entry %s records an outcome before its begin", ErrJournalMismatch, r.Entry)
			}
			if !hasTarget(u.Targets, r.Path) {
				return nil, fmt.Errorf("%w: entry %s names %q, which its begin record does not", ErrJournalMismatch, r.Entry, r.Path)
			}
			confirmed[r.Entry][r.Path] = JournalTarget{Op: r.Op, Path: r.Path, Absent: r.Absent, Bytes: r.Bytes, SHA256: r.Post, Pre: r.Pre}
		case "finish", "abort":
			u.Terminal = r.Type
		default:
			return nil, fmt.Errorf("%w: entry %s has an unknown phase %q", ErrJournalMismatch, r.Entry, r.Type)
		}
	}
	for i := range uses {
		if uses[i].Live {
			seqs := make([]int, 0, len(effIntents[uses[i].Entry]))
			for seq := range effIntents[uses[i].Entry] {
				seqs = append(seqs, seq)
			}
			sort.Ints(seqs)
			for _, seq := range seqs {
				e := effIntents[uses[i].Entry][seq]
				row := JournalEffectRow{Seq: seq, Op: e.Op, Status: effectUnknownJ,
					Cause: "no outcome was recorded before the process stopped"}
				if o, ok := effOutcomes[uses[i].Entry][seq]; ok {
					row = o
				}
				uses[i].effects = append(uses[i].effects, row)
			}
			continue
		}
		if len(uses[i].Targets) == 0 {
			return nil, fmt.Errorf("%w: entry %s has no begin record", ErrJournalMismatch, uses[i].Entry)
		}
		for _, t := range uses[i].Targets {
			status := rowNotStartedJ
			if _, ok := confirmed[uses[i].Entry][t.Path]; ok {
				status = rowConfirmedJ
			} else if intended[uses[i].Entry][t.Path] {
				status = rowUnknownJ
			}
			uses[i].rows = append(uses[i].rows, JournalRow{Target: t, Status: status})
		}
	}
	return uses, nil
}

func hasTarget(ts []JournalTarget, path string) bool {
	for _, t := range ts {
		if t.Path == path {
			return true
		}
	}
	return false
}

// Rows is the derived per-target status, in the manifest's declaration order.
func (u JournalUse) Rows() []JournalRow { return append([]JournalRow(nil), u.rows...) }

// Effects is the derived per-effect status, in the inner sequence's order.
func (u JournalUse) Effects() []JournalEffectRow {
	return append([]JournalEffectRow(nil), u.effects...)
}

// journalSubject names what left the journal in a receipt's first sentence.
// It comes from the begin record's outer tool, never from the ops — a live
// batch records op "shell" too and is still a live batch. A journal written
// before the field existed, and an unknown tool name, keep the older wording.
func (u JournalUse) journalSubject() string {
	switch u.Tool {
	case "shell":
		return "shell call"
	case "mcp":
		return "MCP call"
	case "write":
		return "write"
	case "edit":
		return "edit"
	}
	if u.Live {
		return "live program"
	}
	return "file batch"
}

// InterruptedCall names the call a crashed journal belonged to, for the human
// notice: "an interrupted shell call", "an interrupted write". The counts and
// verdicts around it are unchanged; a journal without the tool field keeps the
// legacy wording.
func (u JournalUse) InterruptedCall() string { return "an interrupted " + u.journalSubject() }

// Receipt is the one bounded factual tool_result a crashed batch owes the
// model: confirmed, unknown and not-started rows, and an explicit statement
// that nothing was re-executed, retried or reconstructed.
func (u JournalUse) Receipt() string {
	if u.Live {
		return u.liveReceipt()
	}
	rows := u.rows
	var confirmed, unknown, notStarted int
	for _, r := range rows {
		switch r.Status {
		case rowConfirmedJ:
			confirmed++
		case rowUnknownJ:
			unknown++
		default:
			notStarted++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "moca restarted before this call's result was recorded. Its %s left a journal: %d of %d targets confirmed landed, %d unknown, %d not started.\n",
		u.journalSubject(), confirmed, len(rows), unknown, notStarted)
	for _, status := range []string{rowConfirmedJ, rowUnknownJ, rowNotStartedJ} {
		for _, r := range rows {
			if r.Status != status {
				continue
			}
			name := clip(r.Target.Path, 200)
			switch status {
			case rowConfirmedJ:
				fmt.Fprintf(&b, "- confirmed: %s %s (sha256:%s)\n", r.Target.Op, name, shortDigest(r.Target.SHA256))
			case rowUnknownJ:
				fmt.Fprintf(&b, "- unknown: %s %s — its effect may have landed; check the file before changing it\n", r.Target.Op, name)
			default:
				fmt.Fprintf(&b, "- not started: %s %s\n", r.Target.Op, name)
			}
		}
	}
	b.WriteString("No file was re-executed, no write was retried and no state was reconstructed. Read the named files before continuing.")
	return b.String()
}

// liveReceipt is the one bounded factual tool_result a crashed live program
// owes the model: per-effect host outcomes and an explicit statement that
// nothing was re-executed. An unknown outcome may have run; it is never
// presented as "did not run".
func (u JournalUse) liveReceipt() string {
	if len(u.effects) == 0 {
		// The intent is synced before dispatch, so a live begin with no
		// effect intent proves no effect was admitted: the process stopped
		// before its first dispatch. Say that plainly rather than listing
		// zero rows the reader would have to interpret.
		dispatch := "no command or MCP call was dispatched"
		switch u.Tool {
		case "shell":
			dispatch = "no command was dispatched"
		case "mcp":
			dispatch = "no MCP call was dispatched"
		}
		return fmt.Sprintf("moca restarted before this call's result was recorded. Its %s left a journal with no effect intent, so %s and nothing ran.\nNo command was re-executed or retried.",
			u.journalSubject(), dispatch)
	}
	var completed, refused, notStarted, unknown int
	for _, r := range u.effects {
		switch r.Status {
		case effectCompletedJ:
			completed++
		case effectRefusedJ:
			refused++
		case effectNotStartedJ:
			notStarted++
		default:
			unknown++
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "moca restarted before this call's result was recorded. Its %s left a journal: %d completed, %d refused, %d not started, %d outcome unknown.\n",
		u.journalSubject(), completed, refused, notStarted, unknown)
	for _, status := range []string{effectCompletedJ, effectRefusedJ, effectNotStartedJ, effectUnknownJ} {
		for _, r := range u.effects {
			if r.Status != status {
				continue
			}
			switch status {
			case effectCompletedJ:
				fmt.Fprintf(&b, "- completed: %s (effect %d)\n", r.Op, r.Seq)
			case effectRefusedJ:
				fmt.Fprintf(&b, "- refused: %s (effect %d) — it was not dispatched\n", r.Op, r.Seq)
			case effectNotStartedJ:
				fmt.Fprintf(&b, "- not started: %s (effect %d)\n", r.Op, r.Seq)
			default:
				cause := r.Cause
				if cause == "" {
					cause = "no outcome"
				}
				fmt.Fprintf(&b, "- outcome unknown: %s (effect %d, cause %s) — it may have run; check its effects before continuing\n", r.Op, r.Seq, clip(cause, 40))
			}
		}
	}
	b.WriteString("No command was re-executed or retried: an unknown outcome is not evidence that a command did not run.")
	return b.String()
}

func shortDigest(d string) string {
	if len(d) > 12 {
		return d[:12]
	}
	return d
}

// hasJournalSidecar reports whether any sidecar beside the transcript exists:
// the journal, its deletion tombstone, or the ownership lock. It uses Lstat
// (a dangling symlink still counts) and fails closed on any error other than
// ENOENT (M-10).
func hasJournalSidecar(transcript string) bool {
	jp := ChangesetJournalPath(transcript)
	for _, p := range []string{jp, jp + journalTombstoneSuffix, ChangesetLockPath(transcript)} {
		if _, err := os.Lstat(p); err == nil || !errors.Is(err, fs.ErrNotExist) {
			return true
		}
	}
	return false
}

// claimJournalDeletion acquires the sidecar's verified ownership without
// removing anything, so a delete can hold both ownership checks before its
// first unlink. It returns (nil, nil) when the transcript never had a sidecar.
func claimJournalDeletion(transcript string) (*Journal, error) {
	if !hasJournalSidecar(transcript) {
		return nil, nil
	}
	j := &Journal{transcript: transcript, path: ChangesetJournalPath(transcript), lockPath: ChangesetLockPath(transcript)}
	if err := j.claim(); err != nil {
		return nil, err
	}
	return j, nil
}

// finishDeletion removes the journal and lock under ownership already held:
// rename to the tombstone, finish it, unlink the lock while it is still owned,
// then release. An interrupted delete leaves the marker the next one finishes.
func (j *Journal) finishDeletion() error {
	defer j.releaseLock()
	j.closeFile()
	if err := os.Rename(j.path, j.path+journalTombstoneSuffix); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := removeIfExists(j.path + journalTombstoneSuffix); err != nil {
		return err
	}
	if err := removeIfExists(j.lockPath); err != nil {
		return err
	}
	j.release()
	j.release = nil
	return nil
}

// DeleteChangesetJournal removes this transcript's journal sidecar and lock
// under ownership, idempotently. The journal is first renamed to a tombstone:
// an interrupted deletion leaves that marker, and the next delete finishes it.
// A journal another process owns is never removed (ErrJournalHeld), so a live
// run's evidence survives a concurrent session delete.
func DeleteChangesetJournal(transcript string) error {
	j, err := claimJournalDeletion(transcript)
	if err != nil || j == nil {
		return err
	}
	return j.finishDeletion()
}

// ProbeJournalOwnership verifies, without leaving a journal behind, that this
// platform can give the transcript's journal genuine exclusive ownership. Mode
// on calls it before it starts effects: an unverifiable platform refuses the
// mode instead of running an unlocked journal.
func ProbeJournalOwnership(transcript string) error {
	if transcript == "" {
		return nil
	}
	j := &Journal{transcript: transcript, path: ChangesetJournalPath(transcript), lockPath: ChangesetLockPath(transcript)}
	if err := j.claim(); err != nil {
		return err
	}
	// The lock file is not evidence: the probe leaves no sidecar (a journal
	// that already exists keeps both files untouched). The lock is unlinked
	// while it is still held.
	_, jerr := os.Stat(j.path)
	hadJournal := jerr == nil
	j.closeFile()
	if !hadJournal {
		_ = os.Remove(j.lockPath)
	}
	j.release()
	j.release = nil
	return nil
}

// AppendWithJournal appends e with an fsync and only then writes the journal's
// terminal record. The journal itself stays on disk until Retire: the receipt
// must be durable before the evidence explaining an unanswered use is removed,
// and a failed append leaves the journal in place for the next resume.
func AppendWithJournal(w *Writer, e Entry, j *Journal) (Entry, error) {
	e, err := w.AppendSync(e)
	if err != nil {
		if j != nil {
			_ = j.Close()
		}
		return e, err
	}
	if j != nil {
		if ferr := j.Finish(); ferr != nil {
			// The outer result is durable, so the journal has nothing left to
			// explain. A failed terminal record (a broken handle, a sync
			// error) must not leave a non-terminal sidecar behind: the next
			// mutating call's Begin would refuse it as pending evidence. Retire
			// it; if that also fails, close and let the next resume reconcile
			// the records that are on disk.
			if rerr := j.Retire(); rerr != nil {
				_ = j.Close()
			}
		}
	}
	return e, nil
}

// AppendSync appends e and fsyncs the transcript: the on-mode result entry is
// durable before any state is published or journal evidence retired. Off's
// writer behaviour is unchanged (Append still only writes).
func (w *Writer) AppendSync(e Entry) (Entry, error) {
	return w.appendEntry(e, true)
}

// writerSync is the transcript durability seam; tests observe the on-mode
// ordering (result synced before the journal is retired) through it.
var writerSync = func(f *os.File) error { return f.Sync() }

// ExistingPath returns the transcript path only when the file has actually
// been materialized, atomically with the check. A deferred writer whose first
// prompt has not arrived reports ok=false, and a writer that had to reid on a
// name collision reports the path it really created, never the cached one.
func (w *Writer) ExistingPath() (string, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.path, w.f != nil
}
