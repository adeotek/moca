package tools

// Direct-tool journaling (P6b): write/edit record a one-target manifest
// exactly like the singleton staged apply and verify the postimage before the
// record; a required-but-unavailable journal refuses before the effect; and a
// read-only tool never reaches the journal at all.

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeAndRead creates a file at root/name with content and reads it through
// the read tool, so a later edit is allowed and the tracker holds its stamp.
func writeAndRead(t *testing.T, env *Env, root, name, content string) string {
	t.Helper()
	p := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, readTool{}, env, map[string]any{"path": name}); r.IsError {
		t.Fatalf("read %s: %s", name, r.Content)
	}
	return p
}

// recordingJournal is a structural tools.Journal that records the phases and
// the manifest, and can fail one phase on demand.
type recordingJournal struct {
	batches []JournalBatch
	intents []JournalTarget
	landed  []JournalTarget
	aborts  []string
	live    int
	effects []string
	failAt  string
}

func (r *recordingJournal) fail(step string) error {
	if r.failAt == step {
		return errors.New("injected journal failure")
	}
	return nil
}

func (r *recordingJournal) Begin(b JournalBatch) error {
	if err := r.fail("begin"); err != nil {
		return err
	}
	r.batches = append(r.batches, b)
	return nil
}

func (r *recordingJournal) Intent(t JournalTarget) error {
	if err := r.fail("intent"); err != nil {
		return err
	}
	r.intents = append(r.intents, t)
	return nil
}

func (r *recordingJournal) Landed(t JournalTarget) error {
	if err := r.fail("landed"); err != nil {
		return err
	}
	r.landed = append(r.landed, t)
	return nil
}

func (r *recordingJournal) Abort(reason string) error {
	r.aborts = append(r.aborts, reason)
	return nil
}

func (r *recordingJournal) BeginLive() error {
	if err := r.fail("live"); err != nil {
		return err
	}
	r.live++
	return nil
}

func (r *recordingJournal) EffectIntent(e JournalEffect) error {
	if err := r.fail("effect-intent"); err != nil {
		return err
	}
	r.effects = append(r.effects, fmt.Sprintf("intent:%d:%s", e.Seq, e.Op))
	return nil
}

func (r *recordingJournal) EffectOutcome(e JournalEffect, outcome, cause string) error {
	if err := r.fail("effect-outcome"); err != nil {
		return err
	}
	r.effects = append(r.effects, fmt.Sprintf("outcome:%d:%s:%s:%s", e.Seq, e.Op, outcome, cause))
	return nil
}

func digestOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func oneBatch(t *testing.T, r *recordingJournal) JournalTarget {
	t.Helper()
	if len(r.batches) != 1 || len(r.batches[0].Targets) != 1 {
		t.Fatalf("batches = %+v, want one one-target manifest", r.batches)
	}
	return r.batches[0].Targets[0]
}

// A write journals the whole proposed image and the explicit absence marker
// before the commit, and only records it after the postimage verifies.
func TestDirectWriteJournalsTheOneTargetManifest(t *testing.T) {
	env, root := testEnv(t)
	j := &recordingJournal{}
	env.Journal = j
	r := run(t, writeTool{}, env, map[string]any{"path": "new.txt", "content": "new\n"})
	if r.IsError {
		t.Fatalf("write: %s", r.Content)
	}
	tg := oneBatch(t, j)
	if tg.Op != "create" || tg.Path != "new.txt" || !tg.Absent || tg.Bytes != 4 || tg.SHA256 != digestOf("new\n") || tg.Pre != "" {
		t.Fatalf("manifest = %+v", tg)
	}
	if len(j.intents) != 1 || j.intents[0].Op != "create" || j.intents[0].Path != "new.txt" || !j.intents[0].Absent {
		t.Fatalf("intents = %+v", j.intents)
	}
	if len(j.landed) != 1 || j.landed[0].SHA256 != digestOf("new\n") || j.landed[0].Bytes != 4 {
		t.Fatalf("records = %+v", j.landed)
	}
	if b, err := os.ReadFile(filepath.Join(root, "new.txt")); err != nil || string(b) != "new\n" {
		t.Fatalf("landed = %q / %v", b, err)
	}
}

// An edit's manifest carries the preimage digest too: it replaces an existing
// file, and the journal must say which image it started from.
func TestDirectEditJournalsThePreimageAndPostimage(t *testing.T) {
	env, root := testEnv(t)
	p := writeAndRead(t, env, root, "a.txt", "old line\n")
	j := &recordingJournal{}
	env.Journal = j
	r := run(t, editTool{}, env, map[string]any{"path": "a.txt", "old_string": "old line", "new_string": "new line"})
	if r.IsError {
		t.Fatalf("edit: %s", r.Content)
	}
	tg := oneBatch(t, j)
	if tg.Op != "edit" || tg.Path != "a.txt" || tg.Absent || tg.Pre != digestOf("old line\n") || tg.SHA256 != digestOf("new line\n") {
		t.Fatalf("manifest = %+v", tg)
	}
	if len(j.intents) != 1 || j.intents[0].Path != "a.txt" || j.intents[0].Absent {
		t.Fatalf("intents = %+v", j.intents)
	}
	if len(j.landed) != 1 || j.landed[0].SHA256 != digestOf("new line\n") {
		t.Fatalf("records = %+v", j.landed)
	}
	if b, _ := os.ReadFile(p); string(b) != "new line\n" {
		t.Fatalf("landed = %q", b)
	}
}

// A required journal that could not be opened refuses before the effect: no
// file is written, never an unjournaled write.
func TestDirectFileRefusesWithoutARequiredJournal(t *testing.T) {
	env, root := testEnv(t)
	env.JournalRequired = true
	r := run(t, writeTool{}, env, map[string]any{"path": "new.txt", "content": "new\n"})
	if !r.IsError || !strings.Contains(r.Content, "crash journal could not be opened") {
		t.Fatalf("result = %q, want the fail-closed journal refusal", r.Content)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a refused write left a file: %v", err)
	}
}

// A journal that cannot record the intent stops the write before its commit.
func TestDirectFileJournalIntentFailureWritesNothing(t *testing.T) {
	env, root := testEnv(t)
	j := &recordingJournal{failAt: "intent"}
	env.Journal = j
	r := run(t, writeTool{}, env, map[string]any{"path": "new.txt", "content": "new\n"})
	if !r.IsError || !strings.Contains(r.Content, "intent") {
		t.Fatalf("result = %q, want the journal-intent refusal", r.Content)
	}
	if _, err := os.Stat(filepath.Join(root, "new.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the write ran after a failed intent: %v", err)
	}
}

// Read-only tools never consult the journal, even when one is installed.
func TestReadOnlyToolsNeverJournal(t *testing.T) {
	env, root := testEnv(t)
	writeAndRead(t, env, root, "a.txt", "one\ntwo\n")
	j := &recordingJournal{}
	env.Journal = j
	env.JournalRequired = true
	for _, c := range []struct {
		name string
		args any
	}{
		{"read", map[string]any{"path": "a.txt"}},
		{"search", map[string]any{"pattern": "one"}},
		{"ls", map[string]any{}},
	} {
		if r := run(t, NewRegistry(Builtins()...).tools[c.name], env, c.args); r.IsError && c.name != "search" {
			t.Fatalf("%s: %s", c.name, r.Content)
		}
	}
	if len(j.batches)+len(j.intents)+len(j.landed)+j.live+len(j.effects)+len(j.aborts) != 0 {
		t.Fatalf("a read-only tool touched the journal: %+v", j)
	}
}
