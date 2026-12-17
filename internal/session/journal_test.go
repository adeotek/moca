package session

// The changeset journal's hermetic pins (plan §4.2, P2b-2): the sidecar is
// derived from the materialized transcript, every phase is fsynced in order,
// ownership is verified and refuses fail-closed, records are bound to the
// session and the outer tool_use entry, recovery distinguishes confirmed from
// unknown and not-started, resume/retire/delete are idempotent, and the
// sidecar is invisible to session discovery.

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/llm"
)

// journalSession creates one materialized session and returns its writer.
func journalSession(t *testing.T) *Writer {
	t.Helper()
	w, err := Create(t.TempDir(), Header{Workdir: "/w", Provider: "p", Model: "m", MocaVersion: "v9"}, "j")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { w.Close() })
	return w
}

// journalTargets is a three-target manifest in declaration order.
func journalTargets() []JournalTarget {
	return []JournalTarget{
		{Op: "create", Path: "a.txt", Absent: true, Bytes: 4, SHA256: strings.Repeat("a", 64)},
		{Op: "replace", Path: "b.txt", Bytes: 4, SHA256: strings.Repeat("b", 64), Pre: strings.Repeat("0", 64)},
		{Op: "create", Path: "c.txt", Absent: true, Bytes: 4, SHA256: strings.Repeat("c", 64)},
	}
}

// crashJournal leaves the journal exactly as a crash would: records on disk,
// no terminal record, ownership released.
func crashJournal(t *testing.T, path string, steps func(*Journal)) {
	t.Helper()
	j, err := OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	steps(j)
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
}

func openJournal(t *testing.T, path string) *Journal {
	t.Helper()
	j, err := OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func TestJournalPathFollowsTheMaterializedTranscript(t *testing.T) {
	dir := t.TempDir()
	w, err := CreateLazy(dir, Header{Workdir: "/w"}, "lazy")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := w.ExistingPath(); ok {
		t.Fatal("a deferred writer must report no materialized path")
	}
	// Force a name collision so the writer reids: the journal must follow the
	// path it actually created, never the cached speculative one.
	stale := w.Path()
	if err := os.WriteFile(stale, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	msg := llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "hi"}}}
	if _, err := w.Append(Entry{Type: TypeMessage, Message: &msg}); err != nil {
		t.Fatal(err)
	}
	path, ok := w.ExistingPath()
	if !ok || path == stale {
		t.Fatalf("materialized path = %q (ok=%v), want a fresh path after the collision", path, ok)
	}
	if ChangesetJournalPath(path) == ChangesetJournalPath(stale) {
		t.Fatal("the journal must derive from the materialized name, not the cached one")
	}
	if _, err := os.Stat(ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("opening the path must not create the sidecar: %v", err)
	}
}

// Every phase is fsynced, and the record is on disk before its sync returns:
// a record that is not durable is not evidence.
func TestJournalPhasesSyncInOrder(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	var mu sync.Mutex
	var seen []string
	oldSync := journalSync
	journalSync = func(f *os.File) error {
		b, err := os.ReadFile(ChangesetJournalPath(path))
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(b)), "\n")
			var r JournalRecord
			if len(lines) > 0 && json.Unmarshal([]byte(lines[len(lines)-1]), &r) == nil {
				mu.Lock()
				seen = append(seen, r.Type)
				mu.Unlock()
			}
		}
		return oldSync(f)
	}
	defer func() { journalSync = oldSync }()

	j := openJournal(t, path)
	defer j.Close()
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	if err := j.Intent(JournalTarget{Op: "create", Path: "a.txt", Absent: true}); err != nil {
		t.Fatal(err)
	}
	if err := j.Landed(journalTargets()[0]); err != nil {
		t.Fatal(err)
	}
	if err := j.Finish(); err != nil {
		t.Fatal(err)
	}
	want := []string{"begin", "intent", "record", "finish"}
	if strings.Join(seen, ",") != strings.Join(want, ",") {
		t.Fatalf("synced phases = %v, want %v", seen, want)
	}
}

// A second opener is refused by the verified lock and writes nothing.
func TestJournalOwnershipIsExclusive(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j1 := openJournal(t, path)
	if err := j1.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(ChangesetJournalPath(path))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := OpenChangesetJournal(path); !errors.Is(err, ErrJournalHeld) {
		t.Fatalf("second opener = %v, want ErrJournalHeld", err)
	}
	after, err := os.Stat(ChangesetJournalPath(path))
	if err != nil {
		t.Fatal(err)
	}
	if before.Size() != after.Size() {
		t.Fatalf("a refused opener wrote bytes: %d → %d", before.Size(), after.Size())
	}
	j1.Close()
	// Once released, a second process can own it.
	j2 := openJournal(t, path)
	defer j2.Close()
	if got := len(j2.Records()); got != 1 {
		t.Fatalf("records = %d, want the begin", got)
	}
}

// A platform lock that admits two owners is not ownership: the journal
// refuses before writing, instead of degrading to an unlocked sidecar.
func TestJournalRefusesUnverifiedExclusion(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	old := journalTryLock
	journalTryLock = func(string) (func(), error) { return func() {}, nil }
	defer func() { journalTryLock = old }()
	j := openJournal(t, path)
	err := j.Begin("entry-1", 0, journalTargets(), "")
	if !errors.Is(err, ErrJournalNoExclusion) {
		t.Fatalf("Begin = %v, want ErrJournalNoExclusion", err)
	}
	if _, err := os.Stat(ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused begin must write nothing: %v", err)
	}
}

// Records that name another session (another header entry id, workdir or start
// time) are never merged into this transcript.
func TestJournalRejectsAnotherSessionsRecords(t *testing.T) {
	a := journalSession(t)
	j := openJournal(t, a.Path())
	if err := j.Begin("entry-a", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	j.Close()
	// A different session, in the same directory, with the same slug.
	b, err := Create(filepath.Dir(a.Path()), Header{Workdir: "/w", Provider: "p", Model: "m", MocaVersion: "v9"}, "j")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	data, err := os.ReadFile(ChangesetJournalPath(a.Path()))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ChangesetJournalPath(b.Path()), data, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenChangesetJournal(b.Path()); !errors.Is(err, ErrJournalMismatch) {
		t.Fatalf("open = %v, want ErrJournalMismatch", err)
	}
}

// A crash mid-append leaves a torn final line: the complete prefix is the
// evidence, and the tail is dropped before the next append.
func TestJournalTornTailIsTolerated(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	crashJournal(t, path, func(j *Journal) {
		if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
			t.Fatal(err)
		}
		if err := j.Intent(JournalTarget{Op: "create", Path: "a.txt", Absent: true}); err != nil {
			t.Fatal(err)
		}
	})
	jp := ChangesetJournalPath(path)
	b, err := os.ReadFile(jp)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(jp, b[:len(b)-7], 0o600); err != nil { // cut inside the intent line
		t.Fatal(err)
	}
	j := openJournal(t, path)
	recs := j.Records()
	if len(recs) != 1 || recs[0].Type != "begin" {
		t.Fatalf("complete prefix = %+v, want only the begin", recs)
	}
	after, err := os.ReadFile(jp)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(after), "\n") || !json.Valid([]byte(strings.Split(strings.TrimSuffix(string(after), "\n"), "\n")[0])) {
		t.Fatalf("the torn tail was not repaired: %q", after)
	}
	j.Close() // unfinished evidence: a resume would reconcile it
}

// A newline-terminated record that does not parse is damage, not a torn tail:
// valid records may follow it, so recovery refuses and preserves every byte
// rather than truncating the file at the damaged line.
func TestJournalInteriorCorruptionIsRefusedAndPreserved(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	crashJournal(t, path, func(j *Journal) {
		if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
			t.Fatal(err)
		}
		if err := j.Intent(JournalTarget{Op: "create", Path: "a.txt", Absent: true}); err != nil {
			t.Fatal(err)
		}
		if err := j.Landed(journalTargets()[0]); err != nil {
			t.Fatal(err)
		}
	})
	jp := ChangesetJournalPath(path)
	good, err := os.ReadFile(jp)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(string(good), "\n"), "\n")
	if len(lines) != 3 {
		t.Fatalf("journal lines = %d, want begin, intent, record", len(lines))
	}
	lines[1] = `{"type":"intent",` // a newline-terminated, damaged middle record
	damaged := []byte(strings.Join(lines, "\n") + "\n")
	if err := os.WriteFile(jp, damaged, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenChangesetJournal(path); !errors.Is(err, ErrJournalCorrupt) {
		t.Fatalf("OpenChangesetJournal = %v, want ErrJournalCorrupt", err)
	}
	after, err := os.ReadFile(jp)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, damaged) {
		t.Fatalf("the damaged journal was rewritten: got %q, want the original bytes", after)
	}
}

// A complete final line without its newline is a whole record, not a torn one.
func TestJournalMissingFinalNewlineIsComplete(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	crashJournal(t, path, func(j *Journal) {
		if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
			t.Fatal(err)
		}
	})
	jp := ChangesetJournalPath(path)
	b, _ := os.ReadFile(jp)
	if err := os.WriteFile(jp, []byte(strings.TrimSuffix(string(b), "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
	j := openJournal(t, path)
	defer j.Close()
	if len(j.Records()) != 1 {
		t.Fatalf("records = %d, want the begin", len(j.Records()))
	}
}

// The derived rows are host facts: a begin with no intent is not started, an
// intent with no record is unknown (never untouched), and a record is
// confirmed. The receipt names all three and says nothing was re-executed.
func TestJournalRowsDistinguishUnknownFromNotStarted(t *testing.T) {
	cases := []struct {
		name  string
		steps func(*Journal)
		want  []string
	}{
		{"begin-only", func(j *Journal) {}, []string{"not_started", "not_started", "not_started"}},
		{"intent-without-record", func(j *Journal) {
			_ = j.Intent(JournalTarget{Op: "create", Path: "a.txt", Absent: true})
		}, []string{"unknown", "not_started", "not_started"}},
		{"confirmed-prefix", func(j *Journal) {
			_ = j.Intent(JournalTarget{Op: "create", Path: "a.txt", Absent: true})
			_ = j.Landed(journalTargets()[0])
		}, []string{"confirmed", "not_started", "not_started"}},
		{"lost-record-after-a-confirmed", func(j *Journal) {
			_ = j.Intent(JournalTarget{Op: "create", Path: "a.txt", Absent: true})
			_ = j.Landed(journalTargets()[0])
			_ = j.Intent(JournalTarget{Op: "replace", Path: "b.txt"})
		}, []string{"confirmed", "unknown", "not_started"}},
		{"aborted-before-any-intent", func(j *Journal) {
			_ = j.Abort("cancelled")
		}, []string{"not_started", "not_started", "not_started"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := journalSession(t)
			path := w.Path()
			crashJournal(t, path, func(j *Journal) {
				if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
					t.Fatal(err)
				}
				tc.steps(j)
			})
			j := openJournal(t, path)
			defer j.Close()
			uses, err := JournalUses(j.Records())
			if err != nil {
				t.Fatal(err)
			}
			if len(uses) != 1 {
				t.Fatalf("uses = %d", len(uses))
			}
			var got []string
			for _, r := range uses[0].Rows() {
				got = append(got, r.Status)
			}
			if strings.Join(got, ",") != strings.Join(tc.want, ",") {
				t.Fatalf("rows = %v, want %v", got, tc.want)
			}
			rc := uses[0].Receipt()
			for _, want := range []string{"confirmed", "unknown", "not started", "No file was re-executed"} {
				if !strings.Contains(rc, want) {
					t.Fatalf("receipt lacks %q: %s", want, rc)
				}
			}
		})
	}
}

// A live program's journal carries no file targets: a live begin, a
// content-free intent per effect and its outcome. An intent with no outcome is
// unknown, never "did not run", and the receipt says nothing was re-executed.
func TestJournalLiveEffectsAndTheirOutcomes(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	crashJournal(t, path, func(j *Journal) {
		if err := j.BeginLive("entry-1", 3, ""); err != nil {
			t.Fatal(err)
		}
		if err := j.EffectIntent(JournalEffect{Seq: 1, Op: "shell"}); err != nil {
			t.Fatal(err)
		}
		if err := j.EffectOutcome(JournalEffect{Seq: 1, Op: "shell"}, "completed", ""); err != nil {
			t.Fatal(err)
		}
		if err := j.EffectIntent(JournalEffect{Seq: 2, Op: "shell"}); err != nil {
			t.Fatal(err)
		}
	})
	j := openJournal(t, path)
	defer j.Close()
	uses, err := JournalUses(j.Records())
	if err != nil {
		t.Fatal(err)
	}
	if len(uses) != 1 || !uses[0].Live || uses[0].Ordinal != 3 {
		t.Fatalf("uses = %+v", uses)
	}
	if len(uses[0].Rows()) != 0 {
		t.Fatalf("a live use has no file rows: %+v", uses[0].Rows())
	}
	eff := uses[0].Effects()
	want := []JournalEffectRow{
		{Seq: 1, Op: "shell", Status: "completed"},
		{Seq: 2, Op: "shell", Status: "outcome_unknown", Cause: "no outcome was recorded before the process stopped"},
	}
	if len(eff) != len(want) {
		t.Fatalf("effects = %+v", eff)
	}
	for i := range want {
		if eff[i] != want[i] {
			t.Fatalf("effect %d = %+v, want %+v", i, eff[i], want[i])
		}
	}
	rc := uses[0].Receipt()
	for _, phrase := range []string{"1 completed", "1 outcome unknown", "may have run", "No command was re-executed", "not evidence that a command did not run"} {
		if !strings.Contains(rc, phrase) {
			t.Fatalf("live receipt lacks %q: %s", phrase, rc)
		}
	}
	// Content-free: the records carry the operation class and sequence, never
	// a command, arguments or output.
	for _, rec := range j.Records() {
		if rec.Type == "effect_intent" || rec.Type == "effect_outcome" {
			if rec.Op != "shell" || rec.Effect <= 0 || rec.Path != "" || rec.Bytes != 0 || rec.Reason != "" {
				t.Fatalf("an effect record carries more than its class and sequence: %+v", rec)
			}
		}
	}
}

// The crash receipt names the call from the begin record's outer tool — never
// from the ops (a live program records op "shell" too) — and a journal written
// before the field existed still produces today's text byte for byte.
func TestJournalReceiptNamesTheInterruptedCall(t *testing.T) {
	create := []JournalTarget{{Op: "create", Path: "a.txt", Absent: true, Bytes: 4, SHA256: strings.Repeat("a", 64)}}
	replace := []JournalTarget{{Op: "replace", Path: "a.txt", Bytes: 4, SHA256: strings.Repeat("b", 64), Pre: strings.Repeat("0", 64)}}
	effect := func(j *Journal, op string) { _ = j.EffectIntent(JournalEffect{Seq: 1, Op: op}) }
	cases := []struct {
		name    string
		tool    string
		live    bool
		targets []JournalTarget
		steps   func(*Journal)
		want    []string
		exact   string
	}{
		{"shell", "shell", true, nil, func(j *Journal) { effect(j, "shell") },
			[]string{"Its shell call left a journal: 0 completed, 0 refused, 0 not started, 1 outcome unknown",
				"- outcome unknown: shell (effect 1"}, ""},
		{"mcp", "mcp", true, nil, func(j *Journal) { effect(j, "mcp") },
			[]string{"Its MCP call left a journal: 0 completed, 0 refused, 0 not started, 1 outcome unknown",
				"- outcome unknown: mcp (effect 1"}, ""},
		{"write", "write", false, create, nil,
			[]string{"Its write left a journal: 0 of 1 targets confirmed landed, 0 unknown, 1 not started",
				"- not started: create a.txt"}, ""},
		{"edit", "edit", false, replace, nil,
			[]string{"Its edit left a journal: 0 of 1 targets confirmed landed, 0 unknown, 1 not started",
				"- not started: replace a.txt"}, ""},
		{"codemode", "codemode", true, nil, func(j *Journal) { effect(j, "shell") },
			[]string{"Its live program left a journal: 0 completed, 0 refused, 0 not started, 1 outcome unknown",
				"- outcome unknown: shell (effect 1"}, ""},
		{"legacy-live-no-effect-intent", "", true, nil, nil,
			[]string{"Its live program left a journal with no effect intent"}, "moca restarted before this call's result was recorded. Its live program left a journal with no effect intent, so no command or MCP call was dispatched and nothing ran.\nNo command was re-executed or retried."},
		{"legacy-live-effect", "", true, nil, func(j *Journal) { effect(j, "shell") },
			[]string{"Its live program left a journal: 0 completed"}, "moca restarted before this call's result was recorded. Its live program left a journal: 0 completed, 0 refused, 0 not started, 1 outcome unknown.\n- outcome unknown: shell (effect 1, cause no outcome was recorded before the proce…) — it may have run; check its effects before continuing\nNo command was re-executed or retried: an unknown outcome is not evidence that a command did not run."},
		{"legacy-file-batch", "", false, create, nil,
			[]string{"Its file batch left a journal:"}, "moca restarted before this call's result was recorded. Its file batch left a journal: 0 of 1 targets confirmed landed, 0 unknown, 1 not started.\n- not started: create a.txt\nNo file was re-executed, no write was retried and no state was reconstructed. Read the named files before continuing."},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			w := journalSession(t)
			path := w.Path()
			crashJournal(t, path, func(j *Journal) {
				var err error
				if tc.live {
					err = j.BeginLive("entry-1", 0, tc.tool)
				} else {
					err = j.Begin("entry-1", 0, tc.targets, tc.tool)
				}
				if err != nil {
					t.Fatal(err)
				}
				if tc.steps != nil {
					tc.steps(j)
				}
			})
			j := openJournal(t, path)
			defer j.Close()
			recs := j.Records()
			if len(recs) == 0 || recs[0].Type != "begin" || recs[0].Tool != tc.tool {
				t.Fatalf("begin record = %+v, want tool %q", recs, tc.tool)
			}
			// The field is additive: present when known, omitted when not.
			b, err := json.Marshal(recs[0])
			if err != nil {
				t.Fatal(err)
			}
			if tc.tool == "" && strings.Contains(string(b), `"tool"`) {
				t.Fatalf("a begin without a tool must omit the field: %s", b)
			}
			if tc.tool != "" && !strings.Contains(string(b), `"tool":"`+tc.tool+`"`) {
				t.Fatalf("the begin record does not carry its tool: %s", b)
			}
			uses, err := JournalUses(recs)
			if err != nil {
				t.Fatal(err)
			}
			if len(uses) != 1 {
				t.Fatalf("uses = %d", len(uses))
			}
			rc := uses[0].Receipt()
			if tc.exact != "" {
				if rc != tc.exact {
					t.Fatalf("a legacy journal's receipt changed:\n got %q\nwant %q", rc, tc.exact)
				}
				return
			}
			for _, want := range tc.want {
				if !strings.Contains(rc, want) {
					t.Fatalf("receipt lacks %q: %s", want, rc)
				}
			}
		})
	}
}

// A file batch's begin still needs targets; a live begin does not, and the
// first record says it is live.
func TestJournalLiveBeginNeedsNoTargets(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j := openJournal(t, path)
	defer j.Close()
	if err := j.Begin("entry-1", 0, nil, ""); err == nil {
		t.Fatal("a file batch begin without targets must refuse")
	}
	if err := j.BeginLive("entry-1", 2, ""); err != nil {
		t.Fatal(err)
	}
	recs := j.Records()
	if len(recs) != 1 || recs[0].Type != "begin" || !recs[0].Live || len(recs[0].Targets) != 0 {
		t.Fatalf("records = %+v", recs)
	}
	if err := j.EffectOutcome(JournalEffect{Seq: 1, Op: "shell"}, "made_up", ""); err == nil {
		t.Fatal("an unknown effect outcome must be refused")
	}
}

// A live use never mixes file targets or an outcome with no intent: recovery
// refuses rather than inventing rows.
func TestJournalLiveUseRejectsMixedEvidence(t *testing.T) {
	cases := map[string][]JournalRecord{
		"target-intent-after-live-begin": {
			{Type: "begin", Entry: "e", Live: true},
			{Type: "intent", Entry: "e", Op: "create", Path: "a.txt"},
		},
		"outcome-without-intent": {
			{Type: "begin", Entry: "e", Live: true},
			{Type: "effect_outcome", Entry: "e", Effect: 1, Op: "shell", Outcome: "completed"},
		},
		"target-outcome-after-live-begin": {
			{Type: "begin", Entry: "e", Live: true},
			{Type: "record", Entry: "e", Op: "create", Path: "a.txt"},
		},
	}
	for name, recs := range cases {
		if _, err := JournalUses(recs); !errors.Is(err, ErrJournalMismatch) {
			t.Errorf("%s: err = %v, want ErrJournalMismatch", name, err)
		}
	}
}

// The sidecar and its lock are not sessions: discovery only looks at *.jsonl,
// so the journal neither appears in a picker nor resolves as an id.
func TestJournalSidecarIsNotASession(t *testing.T) {
	dir := t.TempDir()
	w, err := Create(dir, Header{Workdir: "/w"}, "j")
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	j := openJournal(t, w.Path())
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	found := listNewestFirst(dir)
	if len(found) != 1 || found[0].path != w.Path() {
		t.Fatalf("discovery saw %+v, want only the transcript %s", found, w.Path())
	}
	if got, err := Find(dir, w.ID8(), "/w"); err != nil || got != w.Path() {
		t.Fatalf("Find = %q / %v", got, err)
	}
	if got := List(dir, "/w", "", 10); len(got) != 0 {
		t.Fatalf("List listed a session without a user message or a sidecar: %+v", got)
	}
}

// session.Delete removes the journal under ownership and is idempotent; a
// live batch's journal is refused, and an interrupted delete is finished by
// repeating it.
func TestDeleteRemovesTheJournalIdempotently(t *testing.T) {
	dir := t.TempDir()
	w, err := Create(dir, Header{Workdir: "/w"}, "j")
	if err != nil {
		t.Fatal(err)
	}
	path := w.Path()
	w.Close()
	j := openJournal(t, path)
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	j.Close()
	if err := Delete(path); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, ChangesetJournalPath(path), ChangesetLockPath(path)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s survives the delete: %v", p, err)
		}
	}
	if err := Delete(path); err != nil {
		t.Fatalf("a repeated delete must be a no-op: %v", err)
	}
}

// A journal held by a live batch (or a live resume) is evidence, not garbage:
// the session delete is refused as ErrInUse and nothing is removed.
func TestDeleteRefusesAJournalHeldByALiveBatch(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j := openJournal(t, path)
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	if err := Delete(path); !errors.Is(err, ErrInUse) {
		t.Fatalf("Delete = %v, want ErrInUse", err)
	}
	for _, p := range []string{path, ChangesetJournalPath(path)} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s must survive a refused delete: %v", p, err)
		}
	}
	j.Close()
	w.Close() // the live writer owns the transcript lock, not the delete
	if err := Delete(path); err != nil {
		t.Fatalf("after the holders release, delete succeeds: %v", err)
	}
}

// The transcript lock and the journal lock are two separate decisions. With
// the writer closed but a batch holding the journal, the delete must refuse
// before its first unlink: the earlier order removed the transcript and only
// then discovered ErrInUse, leaving a refused delete that had destroyed the
// session.
func TestDeleteRefusesAHeldJournalBeforeRemovingTheTranscript(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j := openJournal(t, path)
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	w.Close() // the transcript is free; only the journal is held
	if err := Delete(path); !errors.Is(err, ErrInUse) {
		t.Fatalf("Delete = %v, want ErrInUse", err)
	}
	for _, p := range []string{path, ChangesetJournalPath(path)} {
		if _, err := os.Stat(p); err != nil {
			t.Fatalf("%s must survive a refused delete: %v", p, err)
		}
	}
	j.Close()
	if err := Delete(path); err != nil {
		t.Fatalf("after the journal is released, delete succeeds: %v", err)
	}
}

// An interrupted deletion leaves the tombstone; the next delete finishes it.
func TestInterruptedDeleteIsFinishedByTheNextOne(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j := openJournal(t, path)
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	j.Close()
	w.Close()
	tomb := ChangesetJournalPath(path) + journalTombstoneSuffix
	if err := os.Rename(ChangesetJournalPath(path), tomb); err != nil {
		t.Fatal(err)
	}
	if err := Delete(path); err != nil {
		t.Fatalf("the second delete must finish the interrupted one: %v", err)
	}
	for _, p := range []string{path, tomb, ChangesetLockPath(path)} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s survives: %v", p, err)
		}
	}
}

// Two sessions in one workdir have two sidecars, each with its own identity
// and its own batch: no record can cross.
func TestTwoSessionsInOneWorkdirNeverMixJournals(t *testing.T) {
	dir := t.TempDir()
	a, err := Create(dir, Header{Workdir: "/w", Model: "a"}, "one")
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	b, err := Create(dir, Header{Workdir: "/w", Model: "b"}, "two")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if ChangesetJournalPath(a.Path()) == ChangesetJournalPath(b.Path()) {
		t.Fatal("two sessions must not share a journal path")
	}
	ja := openJournal(t, a.Path())
	if err := ja.Begin("entry-a", 0, []JournalTarget{{Op: "create", Path: "only-a.txt", Absent: true}}, ""); err != nil {
		t.Fatal(err)
	}
	ja.Close()
	jb := openJournal(t, b.Path())
	if err := jb.Begin("entry-b", 0, []JournalTarget{{Op: "create", Path: "only-b.txt", Absent: true}}, ""); err != nil {
		t.Fatal(err)
	}
	jb.Close()
	ra := openJournal(t, a.Path())
	defer ra.Close()
	rb := openJournal(t, b.Path())
	defer rb.Close()
	if got := ra.Records(); len(got) == 0 || got[0].Entry != "entry-a" || got[0].Targets[0].Path != "only-a.txt" {
		t.Fatalf("journal a = %+v", got)
	}
	if got := rb.Records(); len(got) == 0 || got[0].Entry != "entry-b" || got[0].Targets[0].Path != "only-b.txt" {
		t.Fatalf("journal b = %+v", got)
	}
}

// The on-mode result must be fsynced before its journal is retired: the seam
// sees the sidecar still present at the transcript's sync, and gone after
// Retire.
func TestAppendWithJournalSyncsBeforeRetiring(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j := openJournal(t, path)
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	jp := ChangesetJournalPath(path)
	var mu sync.Mutex
	var order []string
	oldWriter, oldJournal := writerSync, journalSync
	writerSync = func(f *os.File) error {
		_, err := os.Stat(jp)
		mu.Lock()
		if err == nil {
			order = append(order, "result-sync(journal-present)")
		} else {
			order = append(order, "result-sync(journal-absent)")
		}
		mu.Unlock()
		return oldWriter(f)
	}
	journalSync = func(f *os.File) error {
		mu.Lock()
		order = append(order, "journal-sync")
		mu.Unlock()
		return oldJournal(f)
	}
	defer func() { writerSync, journalSync = oldWriter, oldJournal }()

	if _, err := AppendWithJournal(w, Entry{Type: TypeToolResult,
		ToolResult: &llm.ToolResult{CallID: "c1", Content: "receipt"}}, j); err != nil {
		t.Fatal(err)
	}
	if err := j.Retire(); err != nil {
		t.Fatal(err)
	}
	if len(order) < 2 || order[0] != "result-sync(journal-present)" || order[1] != "journal-sync" {
		t.Fatalf("order = %v, want the result sync (sidecar present) then the journal terminal sync", order)
	}
	if _, err := os.Stat(jp); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the journal survives Retire: %v", err)
	}
	// The entry is on disk exactly once.
	entries, err := ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	results := 0
	for _, e := range entries {
		if e.Type == TypeToolResult {
			results++
		}
	}
	if results != 1 {
		t.Fatalf("tool results = %d, want exactly the one receipt", results)
	}
}

// A journal that cannot write its terminal record after the outer result is
// durable must be retired, not left non-terminal: otherwise the next mutating
// call's Begin refuses it as unfinished evidence and names a process that does
// not exist. One failed sync must cost one call, not every later call.
func TestAppendWithJournalRetiresWhenTheTerminalRecordFails(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j := openJournal(t, path)
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	old := journalSync
	journalSync = func(*os.File) error { return errors.New("injected sync failure") }
	defer func() { journalSync = old }()
	if err := j.Landed(journalTargets()[0]); err == nil {
		t.Fatal("the injected sync failure must surface from Landed")
	}
	if _, err := AppendWithJournal(w, Entry{Type: TypeToolResult,
		ToolResult: &llm.ToolResult{CallID: "c1", Content: "receipt"}}, j); err != nil {
		t.Fatalf("the durable result must still be reported as appended: %v", err)
	}
	if _, err := os.Stat(ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a non-terminal journal survived a durable result: %v", err)
	}
	journalSync = old
	next := openJournal(t, path)
	defer next.Close()
	if err := next.Begin("entry-2", 1, journalTargets(), ""); err != nil {
		t.Fatalf("the next mutating call must not be wedged by the failed sync: %v", err)
	}
}

// An ambiguous append is not a clean rollback: the journal stays for the next
// resume, which is what tells the user what may have landed.
func TestAppendWithJournalLeavesEvidenceOnAFailedAppend(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j := openJournal(t, path)
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	old := writerSync
	writerSync = func(*os.File) error { return errors.New("injected sync failure") }
	defer func() { writerSync = old }()
	if _, err := AppendWithJournal(w, Entry{Type: TypeToolResult,
		ToolResult: &llm.ToolResult{CallID: "c1", Content: "receipt"}}, j); err == nil {
		t.Fatal("the injected sync failure must surface")
	}
	if _, err := os.Stat(ChangesetJournalPath(path)); err != nil {
		t.Fatalf("the journal must survive an ambiguous append: %v", err)
	}
}

// A provider may reuse a call id on a later turn. Pairing is by occurrence
// (FIFO): the second use is still unanswered even though a result with the
// same id exists, and a repair answers exactly that use.
func TestRepairPairsByOccurrence(t *testing.T) {
	// Give the two occurrences distinct entry ids while the provider id repeats.
	first := Entry{ID: "use-1", Type: TypeToolUse, ToolUse: &ToolUse{Call: llm.ToolCall{ID: "call_0", Name: "codemode"}}}
	answer := Entry{ID: "res-1", Type: TypeToolResult, ToolResult: &llm.ToolResult{CallID: "call_0", Content: "first"}}
	second := Entry{ID: "use-2", Type: TypeToolUse, ToolUse: &ToolUse{Call: llm.ToolCall{ID: "call_0", Name: "codemode"}}}
	entries := []Entry{first, answer, second}

	if got := Unanswered(entries); len(got) != 1 || got[0].ID != "use-2" {
		t.Fatalf("Unanswered = %+v, want only use-2", got)
	}
	if got := AnsweredUses(entries); !got["use-1"] || got["use-2"] {
		t.Fatalf("AnsweredUses = %v", got)
	}
	pairs := RepairPairs(entries, Interrupted)
	if len(pairs) != 1 || pairs[0].Use.ID != "use-2" || pairs[0].Result.ToolResult.CallID != "call_0" {
		t.Fatalf("pairs = %+v", pairs)
	}
	// Once the second occurrence is answered too, nothing is owed.
	entries = append(entries, Entry{ID: "res-2", Type: TypeToolResult, ToolResult: &llm.ToolResult{CallID: "call_0", Content: "second"}})
	if got := Unanswered(entries); len(got) != 0 {
		t.Fatalf("Unanswered after both results = %+v", got)
	}
}

// Retire is idempotent, and a live process never appends a second batch to
// unfinished evidence: the first one must be reconciled by a resume.
func TestJournalRetireAndPendingRefusals(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	j := openJournal(t, path)
	if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
		t.Fatal(err)
	}
	if err := j.Retire(); err != nil {
		t.Fatal(err)
	}
	if err := j.Retire(); err != nil {
		t.Fatalf("a repeated retire is a no-op: %v", err)
	}
	if _, err := os.Stat(ChangesetJournalPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the journal survives retire: %v", err)
	}

	// An unfinished journal (a simulated crash) refuses a new batch: mixing
	// two manifests would make every row ambiguous.
	crashJournal(t, path, func(j *Journal) {
		if err := j.Begin("entry-1", 0, journalTargets(), ""); err != nil {
			t.Fatal(err)
		}
		if err := j.Intent(JournalTarget{Op: "create", Path: "a.txt", Absent: true}); err != nil {
			t.Fatal(err)
		}
	})
	j2 := openJournal(t, path)
	defer j2.Close()
	if err := j2.Begin("entry-2", 1, journalTargets(), ""); !errors.Is(err, ErrJournalPending) {
		t.Fatalf("Begin over unfinished evidence = %v, want ErrJournalPending", err)
	}
}

// Every read-only codemode call builds a journal handle it never claims, and
// Close on such a handle must not unlink a peer's lock file: that would let a
// second process take a "fresh" lock on a new inode while the first still
// believes it is exclusive.
func TestUnownedCloseNeverUnlinksAPeersLock(t *testing.T) {
	w := journalSession(t)
	path := w.Path()
	// A peer that holds the lock with no journal file yet — the window a
	// Begin or an ownership probe occupies.
	peer := &Journal{transcript: path, path: ChangesetJournalPath(path), lockPath: ChangesetLockPath(path)}
	if err := peer.claim(); err != nil {
		t.Fatal(err)
	}
	// A handle that never claimed, exactly as a read-only call creates one.
	unowned := &Journal{transcript: path, path: ChangesetJournalPath(path), lockPath: ChangesetLockPath(path)}
	if err := unowned.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ChangesetLockPath(path)); err != nil {
		t.Fatalf("an unowned Close removed the peer's lock file: %v", err)
	}
	// The peer's exclusion still holds.
	second := &Journal{transcript: path, path: ChangesetJournalPath(path), lockPath: ChangesetLockPath(path)}
	if err := second.claim(); !errors.Is(err, ErrJournalHeld) {
		t.Fatalf("after an unowned Close a second claim = %v, want ErrJournalHeld", err)
	}
	peer.releaseLock()
	if _, err := os.Stat(ChangesetLockPath(path)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the owning handle's release must remove the lock it held: %v", err)
	}
}

// L-17: clip must never split a multi-byte UTF-8 rune in the middle.
func TestClipUTF8Safe(t *testing.T) {
	// "é" is 2 bytes; "🎉" is 4 bytes.
	s := "aé🎉b"
	for n := -1; n <= len(s)+1; n++ {
		got := clip(s, n)
		if !utf8.ValidString(got) {
			t.Errorf("clip(%q, %d) = %q is invalid UTF-8", s, n, got)
		}
	}
	if got := clip("ééé", 3); got != "é…" {
		t.Fatalf("clip mid-rune = %q, want %q", got, "é…")
	}
}

// L-18: Journal.begin must re-stat and load j.path after claim() when j.recs is
// nil, so an unreconciled journal that appeared between OpenChangesetJournal
// and Begin is refused with ErrJournalPending instead of appended to.
func TestJournalBeginRestatsAfterClaim(t *testing.T) {
	path := journalSession(t).Path()
	// Handle A opens when no journal exists yet (j.recs == nil, no lock held).
	ja, err := OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer ja.Close()

	// Meanwhile Handle B creates an unfinished journal and crashes (Close without Retire/Finish).
	jb, err := OpenChangesetJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := jb.Begin("e1", 0, []JournalTarget{{Op: "write", Path: "a.txt"}}, "write"); err != nil {
		t.Fatal(err)
	}
	jb.Close()

	// Now Handle A tries to Begin a new batch: it must see the pending journal
	// after taking the lock and refuse with ErrJournalPending.
	err = ja.Begin("e2", 0, []JournalTarget{{Op: "write", Path: "b.txt"}}, "write")
	if !errors.Is(err, ErrJournalPending) {
		t.Fatalf("Begin after peer left pending journal = %v, want ErrJournalPending", err)
	}
}
