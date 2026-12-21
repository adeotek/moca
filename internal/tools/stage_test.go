package tools

// The stage lane's hermetic pins (§4.1, P2a): overlay composition, identity,
// the budgets and their restage re-audit, the latch, the single-target apply
// through the ordinary guarded path, the multi-target refusal and the
// completion object's typed failure.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/codemode"
)

// stageRun runs one codemode program through the real reactor; extra merges
// into the tool input (e.g. an explicit timeout_ms).
func stageRun(t *testing.T, env *Env, program string, extra ...map[string]any) Result {
	t.Helper()
	return run(t, codemodeTool{}, env, runArgs(map[string]any{"program": program}, extra...))
}

// stageRunLane is the same with an explicit lane.
func stageRunLane(t *testing.T, env *Env, lane, program string) Result {
	t.Helper()
	return run(t, codemodeTool{}, env, map[string]any{"program": program, "lane": lane})
}

// stageResult is the tool result envelope, decoded.
type stageResult struct {
	Version   int             `json:"version"`
	Value     json.RawMessage `json:"value"`
	Status    string          `json:"status"`
	Class     string          `json:"class"`
	Message   string          `json:"message"`
	Calls     int             `json:"calls"`
	Applied   []stageOutcome  `json:"applied"`
	Batch     *stageBatch     `json:"batch"`
	Discarded int             `json:"discarded"`
	Unknown   int             `json:"unknown"`
	Landed    []string        `json:"landed"`
	Text      []string        `json:"text"`
	Log       []string        `json:"log"`
}

func decodeStageResult(t *testing.T, r Result) stageResult {
	t.Helper()
	var out stageResult
	if err := json.Unmarshal([]byte(r.Content), &out); err != nil {
		t.Fatalf("result is not the documented JSON: %v (%s)", err, r.Content)
	}
	return out
}

// laneArgs encodes one stage frame's arguments.
func laneArgs(t *testing.T, m map[string]any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// stageLaneFor builds a lane over a real env.
func stageLaneFor(env *Env) *stageLane { return newStageLane(env, "stage") }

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

// Two edits on one path compose on the overlay in declaration order, never by
// reopening disk: the second edit's old_string exists only in the first edit's
// output, and a read inside the program sees the overlay.
func TestStageOverlayComposesInDeclarationOrder(t *testing.T) {
	env, root := testEnv(t)
	p := writeAndRead(t, env, root, "a.txt", "alpha\nbeta\n")
	snap := &fakeSnap{}
	env.Snap = snap
	r := stageRun(t, env,
		`await tools.stageEdit({path:"a.txt", old_string:"alpha", new_string:"ALPHA"});`+
			` const r = await tools.read({path:"a.txt"});`+
			` if (!r.lines.map(l => l.text).join("\n").includes("ALPHA")) { throw new Error("the overlay is not what read sees"); }`+
			` if (!r.staged) { throw new Error("a staged read must say so"); }`+
			` await tools.stageEdit({path:"a.txt", old_string:"ALPHA\nbeta", new_string:"ALPHA\nBETA"});`+
			` return 1;`)
	if r.IsError {
		t.Fatalf("stage: %s", r.Content)
	}
	if b, _ := os.ReadFile(p); string(b) != "ALPHA\nBETA\n" {
		t.Fatalf("disk = %q, want the composed image", b)
	}
	out := decodeStageResult(t, r)
	if out.Version != 1 || len(out.Applied) != 1 || out.Applied[0].Path != "a.txt" || out.Applied[0].Created {
		t.Fatalf("result = %+v", out)
	}
	if len(snap.paths) != 1 || snap.paths[0] != p {
		t.Fatalf("snapshot paths = %v, want [%s]", snap.paths, p)
	}
	if !env.Edited {
		t.Fatal("a landed stage must set Edited")
	}
}

// A second spelling of the same filesystem object must not become a second
// target; a symbolic link is refused rather than followed.
func TestStageAliasAndSymlinkRefused(t *testing.T) {
	env, root := testEnv(t)
	p := writeAndRead(t, env, root, "f.txt", "same\n")
	if err := os.Link(p, filepath.Join(root, "hard.txt")); err != nil {
		t.Skipf("hard links unavailable: %v", err)
	}
	if r := run(t, readTool{}, env, map[string]any{"path": "hard.txt"}); r.IsError {
		t.Fatal(r.Content)
	}
	lane := stageLaneFor(env)
	if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "f.txt", "content": "one\n"})); cerr != nil {
		t.Fatalf("first stage: %v", cerr)
	}
	_, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "hard.txt", "content": "two\n"}))
	if cerr == nil || cerr.Class != "refused" || !strings.Contains(cerr.Message, "same file") {
		t.Fatalf("hard-link alias = %v, want refused", cerr)
	}
	// The refusal latched the batch: nothing may apply.
	if _, _, aerr := lane.apply(t.Context()); aerr == nil || aerr.Class != "refused" {
		t.Fatalf("apply after a latched alias = %v", aerr)
	}
	if b, _ := os.ReadFile(p); string(b) != "same\n" {
		t.Fatalf("disk changed: %q", b)
	}

	env2, root2 := testEnv(t)
	writeAndRead(t, env2, root2, "target.txt", "ok\n")
	if err := os.Symlink(filepath.Join(root2, "target.txt"), filepath.Join(root2, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	lane2 := stageLaneFor(env2)
	_, cerr = lane2.stageWrite(laneArgs(t, map[string]any{"path": "link.txt", "content": "via link\n"}))
	if cerr == nil || cerr.Class != "not_regular" || !strings.Contains(cerr.Message, "symbolic link") {
		t.Fatalf("symlink alias = %v, want not_regular", cerr)
	}
}

// A restage REPLACES its entry and re-audits the budgets: the donor's two
// defects (budget() counted before the replacement, growth() re-added the
// retained images) would refuse here.
func TestStageRestageReauditsBudgets(t *testing.T) {
	env, root := testEnv(t)
	// maxStageTargets distinct targets: the last must be restageable.
	lane := stageLaneFor(env)
	for i := 0; i < maxStageTargets; i++ {
		name := fmt.Sprintf("f%02d.txt", i)
		writeAndRead(t, env, root, name, "v0\n")
		if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": name, "content": "v1\n"})); cerr != nil {
			t.Fatalf("stage %s: %v", name, cerr)
		}
	}
	last := fmt.Sprintf("f%02d.txt", maxStageTargets-1)
	if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": last, "content": "v2\n"})); cerr != nil {
		t.Fatalf("restaging the last target refused: %v", cerr)
	}
	if len(lane.targets) != maxStageTargets {
		t.Fatalf("targets = %d, want %d", len(lane.targets), maxStageTargets)
	}

	// Retained images: one 200 KiB image re-staged six times is 400 KiB, not
	// 2.4 MiB. The donor's growth() accumulated every version.
	env2, root2 := testEnv(t)
	body := strings.Repeat("x", 200<<10)
	writeAndRead(t, env2, root2, "big.txt", body)
	lane2 := stageLaneFor(env2)
	for i := 0; i < 6; i++ {
		content := strings.Repeat("y", 200<<10) + fmt.Sprint(i)
		if _, cerr := lane2.stageWrite(laneArgs(t, map[string]any{"path": "big.txt", "content": content})); cerr != nil {
			t.Fatalf("restage %d refused: %v", i, cerr)
		}
	}

	// Edit text: ten ~30 KiB restages of one target are 30 KiB of pending edit
	// text, not 300 KiB. The donor never refunded a superseded entry.
	env3, root3 := testEnv(t)
	block := strings.Repeat("m", 15<<10)
	writeAndRead(t, env3, root3, "edit.txt", strings.Repeat("x", 15<<10)+"\n"+block+"\n"+strings.Repeat("y", 15<<10)+"\n")
	lane3 := stageLaneFor(env3)
	for i := 0; i < 10; i++ {
		old, fresh := block, strings.Repeat("n", 15<<10)
		if i%2 == 1 {
			old, fresh = strings.Repeat("n", 15<<10), block
		}
		if _, cerr := lane3.stageEdit(laneArgs(t, map[string]any{
			"path": "edit.txt", "old_string": old, "new_string": fresh,
		})); cerr != nil {
			t.Fatalf("edit restage %d refused: %v", i, cerr)
		}
	}
}

// Every per-program bound refuses with its own class and latches.
func TestStageBounds(t *testing.T) {
	t.Run("128 targets", func(t *testing.T) {
		env, root := testEnv(t)
		lane := stageLaneFor(env)
		for i := 0; i < maxStageTargets; i++ {
			name := fmt.Sprintf("t%02d.txt", i)
			writeAndRead(t, env, root, name, "x\n")
			if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": name, "content": "y\n"})); cerr != nil {
				t.Fatalf("stage %d: %v", i, cerr)
			}
		}
		_, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "one-too-many.txt", "content": "z\n"}))
		if cerr == nil || cerr.Class != "budget" || !strings.Contains(cerr.Message, "at most 128") {
			t.Fatalf("129th target = %v, want budget", cerr)
		}
	})
	t.Run("97 small files fit one program", func(t *testing.T) {
		env, root := testEnv(t)
		lane := stageLaneFor(env)
		for i := 0; i < 97; i++ {
			name := fmt.Sprintf("b%03d.txt", i)
			writeAndRead(t, env, root, name, "v0\n")
			if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": name, "content": "v1\n"})); cerr != nil {
				t.Fatalf("97-file batch target %s: %v", name, cerr)
			}
		}
		if len(lane.targets) != 97 {
			t.Fatalf("targets = %d, want 97", len(lane.targets))
		}
	})
	t.Run("512 KiB desired", func(t *testing.T) {
		env, _ := testEnv(t)
		lane := stageLaneFor(env)
		_, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "n.txt", "content": strings.Repeat("x", maxStageFile+1)}))
		if cerr == nil || cerr.Class != "budget" {
			t.Fatalf("oversized content = %v", cerr)
		}
	})
	t.Run("512 KiB preimage", func(t *testing.T) {
		env, root := testEnv(t)
		if err := os.WriteFile(filepath.Join(root, "big.txt"), []byte(strings.Repeat("x", maxStageFile+1)), 0o644); err != nil {
			t.Fatal(err)
		}
		lane := stageLaneFor(env)
		_, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "big.txt", "content": "small\n"}))
		if cerr == nil || cerr.Class != "budget" || !strings.Contains(cerr.Message, "512") {
			t.Fatalf("oversized preimage = %v", cerr)
		}
	})
	t.Run("32 KiB edit text", func(t *testing.T) {
		env, root := testEnv(t)
		writeAndRead(t, env, root, "e.txt", "x\n")
		lane := stageLaneFor(env)
		_, cerr := lane.stageEdit(laneArgs(t, map[string]any{
			"path": "e.txt", "old_string": strings.Repeat("a", 20<<10), "new_string": strings.Repeat("b", 20<<10),
		}))
		if cerr == nil || cerr.Class != "budget" || !strings.Contains(cerr.Message, "32 KiB") {
			t.Fatalf("oversized edit = %v", cerr)
		}
	})
	t.Run("1 MiB edit text total", func(t *testing.T) {
		env, root := testEnv(t)
		lane := stageLaneFor(env)
		block := strings.Repeat("a", 16<<10)
		for i := 0; i < 32; i++ {
			name := fmt.Sprintf("m%02d.txt", i)
			writeAndRead(t, env, root, name, block+"\n")
			if _, cerr := lane.stageEdit(laneArgs(t, map[string]any{
				"path": name, "old_string": block, "new_string": strings.Repeat("b", 16<<10),
			})); cerr != nil {
				t.Fatalf("edit %d: %v", i, cerr)
			}
		}
		writeAndRead(t, env, root, "m32.txt", "x\n")
		_, cerr := lane.stageEdit(laneArgs(t, map[string]any{"path": "m32.txt", "old_string": "x", "new_string": "y"}))
		if cerr == nil || cerr.Class != "budget" || !strings.Contains(cerr.Message, "1024 KiB") {
			t.Fatalf("33rd target's edit = %v, want the total budget (1024 KiB)", cerr)
		}
	})
	t.Run("8 MiB retained", func(t *testing.T) {
		env, root := testEnv(t)
		lane := stageLaneFor(env)
		body := strings.Repeat("x", maxStageFile)
		for i := 0; i < 8; i++ {
			name := fmt.Sprintf("r%02d.txt", i)
			writeAndRead(t, env, root, name, body)
			if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": name, "content": body})); cerr != nil {
				t.Fatalf("retained %d: %v", i, cerr)
			}
		}
		writeAndRead(t, env, root, "r08.txt", body)
		_, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "r08.txt", "content": body}))
		if cerr == nil || cerr.Class != "budget" || !strings.Contains(cerr.Message, "8 MiB") {
			t.Fatalf("ninth image = %v, want the retained budget", cerr)
		}
	})
}

// The proposed-content window is 64 KiB of encoded JSON, clipped on a UTF-8
// boundary; the digest and byte count still describe the whole image, and the
// reply never claims a clipped image was fully checked.
func TestStageReplyClipsOnAUTF8Boundary(t *testing.T) {
	env, _ := testEnv(t)
	lane := stageLaneFor(env)
	content := strings.Repeat("€", (100<<10)/3) // 3 bytes each, well past the window
	v, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "wide.txt", "content": content}))
	if cerr != nil {
		t.Fatalf("stage: %v", cerr)
	}
	var reply struct {
		Staged    bool   `json:"staged"`
		Path      string `json:"path"`
		Bytes     int    `json:"bytes"`
		SHA256    string `json:"sha256"`
		Content   string `json:"content"`
		Truncated bool   `json:"truncated"`
	}
	if err := json.Unmarshal(v, &reply); err != nil {
		t.Fatalf("reply %s: %v", v, err)
	}
	sum := sha256.Sum256([]byte(content))
	if !reply.Staged || !reply.Truncated || reply.Bytes != len(content) || reply.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("reply = %+v (want the whole image's bytes and digest, truncated)", reply)
	}
	if len(v) > maxStageContent {
		t.Fatalf("encoded reply is %d bytes; the window is %d", len(v), maxStageContent)
	}
	if !utf8.ValidString(reply.Content) || len(reply.Content) == 0 || len(reply.Content) >= len(content) {
		t.Fatalf("content window: valid=%v len=%d of %d", utf8.ValidString(reply.Content), len(reply.Content), len(content))
	}
	// Escape-heavy content must still fit: a quote doubles, a control byte
	// six-folds, so the window shrinks rather than overflowing the reply.
	quoted := strings.Repeat("\"\n", 40<<10)
	v, cerr = lane.stageWrite(laneArgs(t, map[string]any{"path": "quotes.txt", "content": quoted}))
	if cerr != nil {
		t.Fatalf("quote-heavy stage: %v", cerr)
	}
	if len(v) > maxStageContent {
		t.Fatalf("quote-heavy reply is %d bytes", len(v))
	}
	if !strings.Contains(string(v), `"truncated":true`) {
		t.Fatalf("quote-heavy reply lost the truncated flag: %.200s", v)
	}
}

// An existing target needs a successful tracked read of the same version; the
// staging preimage read never grants freshness by itself.
func TestStageExistingTargetNeedsATrackedRead(t *testing.T) {
	env, root := testEnv(t)
	p := filepath.Join(root, "f.txt")
	if err := os.WriteFile(p, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	lane := stageLaneFor(env)
	_, cerr := lane.stageEdit(laneArgs(t, map[string]any{"path": "f.txt", "old_string": "old", "new_string": "new"}))
	if cerr == nil || cerr.Class != "refused" || !strings.Contains(cerr.Message, "read it first") {
		t.Fatalf("unread existing target = %v", cerr)
	}
	if _, _, aerr := lane.apply(t.Context()); aerr == nil {
		t.Fatal("a latched batch must not apply")
	}
	// A read of the same version unlocks the stage; a changed disk re-locks it.
	if r := run(t, readTool{}, env, map[string]any{"path": "f.txt"}); r.IsError {
		t.Fatal(r.Content)
	}
	if err := os.WriteFile(p, []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, cerr = lane.stageEdit(laneArgs(t, map[string]any{"path": "f.txt", "old_string": "changed", "new_string": "new"}))
	if cerr == nil || !strings.Contains(cerr.Message, "changed on disk") {
		t.Fatalf("stale preimage = %v", cerr)
	}
}

// An unreadable preimage refuses at stage time, before any question could
// disclose it, and latches the batch.
func TestStageUnreadablePreimageRefusesFirst(t *testing.T) {
	env, root := testEnv(t)
	writeAndRead(t, env, root, "f.txt", "old\n")
	saved := openStageRead
	t.Cleanup(func() { openStageRead = saved })
	openStageRead = func(string) (*os.File, error) { return nil, fs.ErrPermission }
	asked := false
	env.Ask = func(context.Context, Question) Answer { asked = true; return AllowOnce }
	lane := stageLaneFor(env)
	_, cerr := lane.stageEdit(laneArgs(t, map[string]any{"path": "f.txt", "old_string": "old", "new_string": "new"}))
	if cerr == nil || cerr.Class != "refused" || !strings.Contains(cerr.Message, "cannot be read") {
		t.Fatalf("unreadable preimage = %v", cerr)
	}
	if asked {
		t.Fatal("an unreadable preimage must refuse before any question")
	}
	if _, _, aerr := lane.apply(t.Context()); aerr == nil {
		t.Fatal("a latched batch must not apply")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "f.txt")); string(b) != "old\n" {
		t.Fatalf("disk = %q", b)
	}
}

// A throw after a successful stage discards the batch: the tree stays
// byte-identical and the outer result says how many images were discarded.
func TestStageThrowAfterStageWritesNothing(t *testing.T) {
	env, root := testEnv(t)
	p := writeAndRead(t, env, root, "a.txt", "alpha\n")
	r := stageRun(t, env,
		`await tools.stageEdit({path:"a.txt", old_string:"alpha", new_string:"beta"});`+
			` throw new Error("boom");`)
	if !r.IsError {
		t.Fatalf("a throwing program must fail: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != "script" || out.Discarded != 1 || out.Status != "failed" {
		t.Fatalf("result = %+v", out)
	}
	if b, _ := os.ReadFile(p); string(b) != "alpha\n" {
		t.Fatalf("disk = %q, want it untouched", b)
	}
}

// A quota error the program catches still latches the batch: a failed target
// is not downgraded to the remaining singleton.
func TestStageCaughtQuotaStillLatches(t *testing.T) {
	env, root := testEnv(t)
	p := writeAndRead(t, env, root, "a.txt", "alpha\n")
	r := stageRun(t, env,
		`await tools.stageEdit({path:"a.txt", old_string:"alpha", new_string:"beta"});`+
			` let caught = "";`+
			` try { await tools.stageEdit({path:"b.txt", old_string:"x".repeat(20000), new_string:"y".repeat(20000)}); } catch (e) { caught = e.class; }`+
			` return caught;`)
	if !r.IsError {
		t.Fatalf("a caught quota must still refuse the apply: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != "refused" || !strings.Contains(out.Message, "cannot commit") {
		t.Fatalf("result = %+v", out)
	}
	if b, _ := os.ReadFile(p); string(b) != "alpha\n" {
		t.Fatalf("disk = %q, want it untouched", b)
	}
}

// A single target lands through the ordinary guarded write path: parent
// creation, a snapshot record, the counters and the created/absent marker.
func TestStageSingleTargetApplies(t *testing.T) {
	env, root := testEnv(t)
	snap := &fakeSnap{}
	env.Snap = snap
	r := stageRun(t, env, `return await tools.stageWrite({path:"pkg/deep/x.txt", content:"hello\n"});`)
	if r.IsError {
		t.Fatalf("create: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Version != 1 || len(out.Applied) != 1 {
		t.Fatalf("result = %+v", out)
	}
	if a := out.Applied[0]; a.Path != "pkg/deep/x.txt" || !a.Created || a.Bytes != 6 {
		t.Fatalf("applied = %+v", a)
	}
	p := filepath.Join(root, "pkg", "deep", "x.txt")
	if b, err := os.ReadFile(p); err != nil || string(b) != "hello\n" {
		t.Fatalf("landed = %q / %v", b, err)
	}
	if len(snap.paths) != 1 || snap.paths[0] != p {
		t.Fatalf("snapshot paths = %v, want [%s]", snap.paths, p)
	}
	if !env.Edited {
		t.Fatal("a landed stage must set Edited")
	}
	// A stage reply is the value: the whole image's metadata came back.
	var reply struct {
		Bytes     int    `json:"bytes"`
		SHA256    string `json:"sha256"`
		Truncated bool   `json:"truncated"`
	}
	if err := json.Unmarshal(out.Value, &reply); err != nil || reply.Bytes != 6 || reply.Truncated || reply.SHA256 == "" {
		t.Fatalf("value = %s / %v", out.Value, err)
	}

	// An existing file keeps its mode; a staged edit needs the tracked read
	// and lands it.
	env2, root2 := testEnv(t)
	q := writeAndRead(t, env2, root2, "run.sh", "#!/bin/sh\necho old\n")
	if err := os.Chmod(q, 0o755); err != nil {
		t.Fatal(err)
	}
	if r := stageRun(t, env2, `return await tools.stageEdit({path:"run.sh", old_string:"echo old", new_string:"echo new"});`); r.IsError {
		t.Fatalf("edit: %s", r.Content)
	}
	if fi, err := os.Stat(q); err != nil || fi.Mode().Perm() != 0o755 {
		t.Fatalf("mode = %v / %v, want 0755", fi.Mode().Perm(), err)
	}
	if b, _ := os.ReadFile(q); string(b) != "#!/bin/sh\necho new\n" {
		t.Fatalf("content = %q", b)
	}
}

// An untrusted workspace refuses a multi-file batch before any question and
// lands nothing: trust is a live session fact, never inferred from Env.Ask.
func TestStageMultiTargetUntrustedRefused(t *testing.T) {
	env, root := testEnv(t)
	snap := &fakeSnap{}
	env.Snap = snap
	env.Mode = "auto"
	asked := 0
	env.Ask = func(context.Context, Question) Answer { asked++; return AllowOnce }
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"a\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"b\n"}); return 2;`)
	if !r.IsError {
		t.Fatalf("multi-target must refuse: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != stageIneligible || !strings.Contains(out.Message, "trusted workspace") ||
		!strings.Contains(out.Message, "stage one file per program") {
		t.Fatalf("result = %+v", out)
	}
	if asked != 0 {
		t.Fatalf("a non-eligible batch asked %d questions", asked)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s landed: %v", name, err)
		}
	}
	if len(snap.paths) != 0 {
		t.Fatalf("snapshots recorded: %v", snap.paths)
	}
}

// The lane is stage-only: a live program refuses file staging before anything
// is opened.
func TestStageLiveLaneRefuses(t *testing.T) {
	env, root := testEnv(t)
	r := stageRunLane(t, env, "live", `return await tools.stageWrite({path:"x.txt", content:"x"});`)
	if !r.IsError {
		t.Fatalf("live lane staged a file: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != "refused" || !strings.Contains(out.Message, "stage lane") {
		t.Fatalf("result = %+v", out)
	}
	if _, err := os.Stat(filepath.Join(root, "x.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("live lane wrote x.txt: %v", err)
	}
}

// Plan mode survives the stage lane: docs/plans/*.md may land (and set
// PlanWrote); anything else refuses.
func TestStagePlanZone(t *testing.T) {
	env, root := testEnv(t)
	env.Plan = true
	if r := stageRun(t, env, `return await tools.stageWrite({path:"docs/plans/p.md", content:"# plan\n"});`); r.IsError {
		t.Fatalf("plan file: %s", r.Content)
	}
	if !env.PlanWrote {
		t.Fatal("a landed plan file must set PlanWrote")
	}
	r := stageRun(t, env, `return await tools.stageWrite({path:"src/x.go", content:"package x\n"});`)
	if !r.IsError || !strings.Contains(r.Content, "plan mode only writes") {
		t.Fatalf("non-plan target = %s", r.Content)
	}
	if _, err := os.Stat(filepath.Join(root, "src", "x.go")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a plan refusal wrote src/x.go: %v", err)
	}
}

// The self-managed skill contract judges the staged post image: a refusing
// guard lands nothing, a validating one counts the creation after it lands.
func TestStageSkillGuard(t *testing.T) {
	env, root := testEnv(t)
	env.SkillDir = filepath.Join(root, ".moca", "skills")
	env.SkillCold = true
	env.SkillGuard = func(abs, rel string, data []byte) error {
		return errors.New("refused: the skill body needs a `when` rule")
	}
	r := stageRun(t, env, `return await tools.stageWrite({path:".moca/skills/x/SKILL.md", content:"---\n"});`)
	if !r.IsError || !strings.Contains(r.Content, "when` rule") {
		t.Fatalf("refusing guard = %s", r.Content)
	}
	if _, err := os.Stat(filepath.Join(root, ".moca", "skills", "x", "SKILL.md")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a refused skill write landed: %v", err)
	}
	env.SkillGuard = func(abs, rel string, data []byte) error { return nil }
	if r := stageRun(t, env, `return await tools.stageWrite({path:".moca/skills/x/SKILL.md", content:"---\nauto: true\n---\n"});`); r.IsError {
		t.Fatalf("validating guard: %s", r.Content)
	}
	if env.SkillCreations != 1 || !env.skillWrote || env.SkillCold {
		t.Fatalf("skill counters = creations %d wrote %v cold %v", env.SkillCreations, env.skillWrote, env.SkillCold)
	}
}

// A new file under an ask-write root is staged without a question and asks
// exactly once on apply; a denial lands nothing.
func TestStageOutsideRootAsksOnApply(t *testing.T) {
	root := t.TempDir()
	prompts := filepath.Join(t.TempDir(), "prompts")
	if err := os.MkdirAll(prompts, 0o755); err != nil {
		t.Fatal(err)
	}
	env := &Env{Root: root, Paths: askRootChecker{root, prompts}, Reads: NewReadTracker()}
	dst := filepath.Join(prompts, "deploy.md")
	var asked int
	env.Ask = func(_ context.Context, q Question) Answer {
		asked++
		if q.Kind != "write" || q.Subject != dst {
			t.Fatalf("question = %+v", q)
		}
		return AllowOnce
	}
	r := stageRun(t, env, `return await tools.stageWrite({path:`+fmt.Sprintf("%q", dst)+`, content:"ship\n"});`)
	if r.IsError {
		t.Fatalf("outside-root stage: %s", r.Content)
	}
	if asked != 1 {
		t.Fatalf("questions = %d, want exactly one at apply", asked)
	}
	if b, _ := os.ReadFile(dst); string(b) != "ship\n" {
		t.Fatalf("landed = %q", b)
	}

	// Denied: nothing lands and no singleton is applied.
	env.Ask = func(context.Context, Question) Answer { return Deny }
	dst2 := filepath.Join(prompts, "other.md")
	r = stageRun(t, env, `return await tools.stageWrite({path:`+fmt.Sprintf("%q", dst2)+`, content:"no\n"});`)
	if !r.IsError {
		t.Fatalf("denied outside write = %s", r.Content)
	}
	if _, err := os.Stat(dst2); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("a denied write landed: %v", err)
	}

	// An existing ask-write target is the same ordinary edit the direct tool
	// allows: one tracked read of these bytes, then one approval. The old
	// preimage refused every existing outside file before the read guard, so
	// stageEdit could not reach a prompt template that edit could.
	existing := filepath.Join(prompts, "existing.md")
	if err := os.WriteFile(existing, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rr := (readTool{}).Run(context.Background(), env, json.RawMessage(fmt.Sprintf(`{"path":%q}`, existing)))
	if rr.IsError {
		t.Fatalf("the direct read must reach the ask-write root: %s", rr.Content)
	}
	asked = 0
	env.Ask = func(_ context.Context, q Question) Answer {
		asked++
		if q.Kind != "write" || q.Subject != existing {
			t.Fatalf("question = %+v", q)
		}
		return AllowOnce
	}
	r = stageRun(t, env, `return await tools.stageEdit({path:`+fmt.Sprintf("%q", existing)+`, old_string:"one", new_string:"two"});`)
	if r.IsError {
		t.Fatalf("existing outside-root stage edit: %s", r.Content)
	}
	if asked != 1 {
		t.Fatalf("questions = %d, want exactly one at apply", asked)
	}
	if b, _ := os.ReadFile(existing); string(b) != "two\n" {
		t.Fatalf("landed = %q", b)
	}
	// Without the tracked read the same stage refuses before asking.
	unread := filepath.Join(prompts, "unread.md")
	if err := os.WriteFile(unread, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	asked = 0
	r = stageRun(t, env, `return await tools.stageEdit({path:`+fmt.Sprintf("%q", unread)+`, old_string:"one", new_string:"two"});`)
	if !r.IsError {
		t.Fatalf("an unread existing outside target must refuse: %s", r.Content)
	}
	if asked != 0 {
		t.Fatalf("an unread target prompted %d times, want 0", asked)
	}
	if b, _ := os.ReadFile(unread); string(b) != "one\n" {
		t.Fatalf("an unread target changed: %q", b)
	}
}

// A return JSON cannot carry is the envelope's typed unserializable status,
// never a null value — and it is a status, not a class: the receipt carries no
// `class` for it (§4).
func TestStageUnserializableIsTyped(t *testing.T) {
	env, _ := testEnv(t)
	r := stageRun(t, env, `const o = {a: 1}; o.self = o; return o;`)
	if !r.IsError {
		t.Fatalf("a cycle must fail: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Status != codemode.StatusUnserializable || out.Class != "" || out.Message == "" {
		t.Fatalf("result = %+v", out)
	}
	if strings.Contains(r.Content, `"class"`) {
		t.Fatalf("an unserializable receipt carries a class: %s", r.Content)
	}
	if len(out.Value) != 0 {
		t.Fatalf("an unserializable run carried a value: %s", out.Value)
	}
}

// The advertised 512 KiB whole-file bound is reachable through the documented
// API, but not in one stageWrite: the guest request frame is 64 KiB, so a large
// image is built as a first stage plus ≤32 KiB stageEdit chunks. This pins both
// sides — one oversize call is a typed `limit`, and the chained build lands.
// The chained build copies a near-bound overlay sixteen times, which runs close
// to the 10 s default under -race in the full parallel suite, so it asks for
// the schema's 30 s ceiling; the assertions are unchanged.
func TestStageWholeFileImageIsBuiltInFrameSizedChunks(t *testing.T) {
	env, root := testEnv(t)
	r := stageRun(t, env, `
		try { await tools.stageWrite({path:"too-big.txt", content:"x".repeat(70000)}); return "staged"; }
		catch (e) { return {class: e.class, message: e.message}; }`)
	if r.IsError {
		t.Fatalf("the guest caught the frame refusal; the program must succeed: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if !strings.Contains(string(out.Value), `"class":"limit"`) {
		t.Fatalf("a 70,000-byte frame did not report limit: %s", out.Value)
	}
	if _, err := os.Stat(filepath.Join(root, "too-big.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an over-frame stageWrite staged a target: %v", err)
	}

	env2, root2 := testEnv(t)
	r = stageRun(t, env2, `
		const marker = "\n<<END>>\n";
		await tools.stageWrite({path:"big.txt", content:"a".repeat(40000) + marker});
		for (let i = 0; i < 15; i++) {
			await tools.stageEdit({path:"big.txt", old_string:marker,
				new_string:String.fromCharCode(98 + (i % 3)).repeat(30000) + marker});
		}
		return "ok";`, map[string]any{"timeout_ms": 30000})
	if r.IsError {
		t.Fatalf("the chained build failed: %s", r.Content)
	}
	// Each edit replaces the marker with chunk+marker, so the marker is not
	// duplicated: the final image is the first chunk plus the marker's last
	// placement plus the fifteen edit chunks.
	want := 40000 + 15*30000 + len("\n<<END>>\n")
	b, err := os.ReadFile(filepath.Join(root2, "big.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if len(b) != want {
		t.Fatalf("chained image = %d bytes, want %d", len(b), want)
	}
	if want <= 64<<10 || want > maxStageFile {
		t.Fatalf("the test image (%d) is outside the frame/whole-file bounds", want)
	}
}

// A non-finite number is not a JSON value, and a successful-looking null must
// not commit a staged batch: the completion is unserializable, so nothing
// lands.
func TestStageNonFiniteReturnCommitsNothing(t *testing.T) {
	for _, expr := range []string{"0/0", "1/0", "-1/0", "NaN", "Infinity"} {
		t.Run(expr, func(t *testing.T) {
			env, root := testEnv(t)
			r := stageRun(t, env, `await tools.stageWrite({path:"nan.txt", content:"x\n"}); return `+expr+`;`)
			if !r.IsError {
				t.Fatalf("%s must fail the program: %s", expr, r.Content)
			}
			out := decodeStageResult(t, r)
			if out.Status != codemode.StatusUnserializable {
				t.Fatalf("%s: status = %q, want %s", expr, out.Status, codemode.StatusUnserializable)
			}
			if _, err := os.Stat(filepath.Join(root, "nan.txt")); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("%s: a non-finite return committed the staged batch: %v", expr, err)
			}
		})
	}
}

// search and ls never see an uncommitted staged path; a read of the same path
// does, and says it is staged.
func TestStageEnumerationDoesNotSeeTheOverlay(t *testing.T) {
	env, root := testEnv(t)
	writeAndRead(t, env, root, "keep.txt", "plain\n")
	r := stageRun(t, env,
		`await tools.stageWrite({path:"new.txt", content:"needle\n"});`+
			` const s = await tools.search({pattern:"needle"});`+
			` const l = await tools.ls({path:"."});`+
			` const names = l.entries.map(e => e.name);`+
			` return {hits: s.hits.length, listed: names.indexOf("new.txt") >= 0};`)
	if r.IsError {
		t.Fatalf("program: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if got := strings.TrimSpace(string(out.Value)); got != `{"hits":0,"listed":false}` {
		t.Fatalf("search/ls saw the staged file: %s", got)
	}
	if b, err := os.ReadFile(filepath.Join(root, "new.txt")); err != nil || string(b) != "needle\n" {
		t.Fatalf("the applied file = %q / %v", b, err)
	}
}

// A nested tools.read is a real read: it records the version from the same
// admitted descriptor, so a program can read a file and then stage an edit to
// it in one call. A staged overlay read is NOT a disk read and records
// nothing — the apply below would fail its freshness check if it had.
func TestStageNestedReadGrantsFreshness(t *testing.T) {
	env, root := testEnv(t)
	p := filepath.Join(root, "n.txt")
	if err := os.WriteFile(p, []byte("one\n"), 0o640); err != nil {
		t.Fatal(err)
	}
	r := stageRun(t, env,
		`const before = await tools.read({path:"n.txt"});`+
			` await tools.stageEdit({path:"n.txt", old_string:"one", new_string:"two"});`+
			` const after = await tools.read({path:"n.txt"});`+
			` if (!after.staged || after.lines[0].text !== "two") { throw new Error("overlay read"); }`+
			` return before.total;`)
	if r.IsError {
		t.Fatalf("read-then-stage: %s", r.Content)
	}
	if b, _ := os.ReadFile(p); string(b) != "two\n" {
		t.Fatalf("disk = %q", b)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
		t.Fatalf("mode = %v", fi.Mode().Perm())
	}
}

// --- P2b-1: the aggregate consent and the multi-target commit boundary ---

// askRecorder is an interactive asker that records every question.
type askRecorder struct {
	answer Answer
	n      int
	qs     []Question
	onAsk  func()
}

// stageHunks builds one hunk per contiguous run of differing lines: adjacent
// changes merge, hunk order follows the original and no two hunks overlap.
func TestStageHunksMergesAdjacentChangesAndKeepsOrder(t *testing.T) {
	orig := []string{"a", "b", "c", "d", "e", "f", "g", "h"}
	upd := []string{"a", "B", "C", "d", "e", "f", "g", "H"}
	got := stageHunks(orig, upd)
	want := []hunk{
		{Line: 2, Old: []string{"b", "c"}, New: []string{"B", "C"}},
		{Line: 8, Old: []string{"h"}, New: []string{"H"}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("hunks = %+v, want %+v", got, want)
	}
	// Ordered, non-overlapping ranges: the next hunk starts after every line the
	// previous one consumed.
	last := 0
	for _, h := range got {
		if h.Line <= last {
			t.Fatalf("hunks are not ordered/non-overlapping: %+v", got)
		}
		last = h.Line + max(len(h.Old), 1) - 1
	}
}

// Insertions, deletions, a whole-file replacement and a no-op are each one
// hunk (or none), at the position the change occupies in the original.
func TestStageHunksInsertDeleteAndReplace(t *testing.T) {
	cases := []struct {
		name     string
		orig     []string
		upd      []string
		want     []hunk
		wantNone bool
	}{
		{"insert", []string{"a", "c"}, []string{"a", "b", "c"}, []hunk{{Line: 2, New: []string{"b"}}}, false},
		{"delete", []string{"a", "b", "c"}, []string{"a", "c"}, []hunk{{Line: 2, Old: []string{"b"}}}, false},
		{"append", []string{"a"}, []string{"a", "b"}, []hunk{{Line: 2, New: []string{"b"}}}, false},
		{"whole replace", []string{"a", "b"}, []string{"x", "y"}, []hunk{{Line: 1, Old: []string{"a", "b"}, New: []string{"x", "y"}}}, false},
		{"create", nil, []string{"x"}, []hunk{{Line: 1, New: []string{"x"}}}, false},
		{"unchanged", []string{"a", "b"}, []string{"a", "b"}, nil, true},
	}
	for _, c := range cases {
		got := stageHunks(c.orig, c.upd)
		if c.wantNone {
			if len(got) != 0 {
				t.Errorf("%s: hunks = %+v, want none", c.name, got)
			}
			continue
		}
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: hunks = %+v, want %+v", c.name, got, c.want)
		}
	}
}

// The display diff is built inside the tool call, on the path that appends the
// item and before any display cap applies, so its cost must follow the file's
// size and not the file times its hunks: the resync index is built once per
// pass. The worst realistic shape is every changed line separated by one
// unchanged line — one hunk per pair — which used to rebuild the
// line→positions map per hunk: 4,021,672 allocations for 2000 changed runs
// (1.70 s at 15000 of them, 5.6× the work of 6000), against ~8,030 now.
// Allocations, not wall time, are the pin: the shape is deterministic and the
// count does not depend on the host. The bound is 1.5× the measured value —
// headroom for toolchain drift, but a per-hunk rebuild (500× this) cannot
// pass as "bounded".
func TestStageHunksCostIsBoundedByTheFile(t *testing.T) {
	orig, upd := diffDenseShape(2000)
	allocs := testing.AllocsPerRun(3, func() { stageHunks(orig, upd) })
	t.Logf("allocs per stageHunks pass over 2000 changed runs: %.0f", allocs)
	if allocs > 12000 {
		t.Fatalf("stageHunks allocated %.0f times for 2000 changed runs: the resync index is being rebuilt per hunk", allocs)
	}
}

// diffDenseShape is n changed lines each separated by one shared line: the
// densest shape a real edit produces, and the one the display diff's resync
// pays for the most.
func diffDenseShape(n int) (orig, upd []string) {
	orig = make([]string, 0, 2*n)
	upd = make([]string, 0, 2*n)
	for i := 0; i < n; i++ {
		orig = append(orig, fmt.Sprintf("old line %d", i), fmt.Sprintf("shared line %d", i))
		upd = append(upd, fmt.Sprintf("new line %d", i), fmt.Sprintf("shared line %d", i))
	}
	return orig, upd
}

// A restaging section is closed by a confirmed stage: the display rows are the
// lane's own facts, never a second derivation.
func TestStageDisplayFilesReflectTheLaneOutcomes(t *testing.T) {
	env, _ := testEnv(t)
	lane := stageLaneFor(env)
	if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "one.txt", "content": "one\n"})); cerr != nil {
		t.Fatalf("stage: %s", cerr.Message)
	}
	lane.singleStatus = rowConfirmed
	files := lane.displayFiles()
	if len(files) != 1 || files[0].Status != "applied" || !files[0].Created || files[0].Bytes != 4 || !strings.Contains(files[0].Diff, "+one") {
		t.Fatalf("displayFiles = %+v", files)
	}
	lane.singleStatus = rowUnknown
	if files := lane.displayFiles(); len(files) != 1 || files[0].Status != "unknown" || files[0].Diff != "" {
		t.Fatalf("unknown displayFiles = %+v", files)
	}
}

// batchEnv is a trusted, interactive ask/auto session — the state in which a
// multi-file batch is eligible — with a snapshotter and an asker a test owns.
func batchEnv(t *testing.T) (*Env, string, *askRecorder, *fakeSnap) {
	t.Helper()
	env, root := testEnv(t)
	env.Trusted = true
	env.Mode = "auto"
	snap := &fakeSnap{}
	env.Snap = snap
	rec := &askRecorder{answer: AllowOnce}
	env.Ask = func(ctx context.Context, q Question) Answer {
		rec.n++
		rec.qs = append(rec.qs, q)
		if rec.onAsk != nil {
			rec.onAsk()
		}
		return rec.answer
	}
	return env, root, rec, snap
}

func stageDigest(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// treeState hashes every path and byte under root: a denial must leave it equal.
func treeState(t *testing.T, root string) string {
	t.Helper()
	h := sha256.New()
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		if err != nil {
			return err
		}
		if d.IsDir() {
			fmt.Fprintf(h, "d %s\n", rel)
			return nil
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		fmt.Fprintf(h, "f %s %d %x\n", rel, len(b), sha256.Sum256(b))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// A three-target batch asks exactly once, applies in declaration order, and
// verifies every postimage; the result's manifest is the question's manifest.
func TestStageBatchAppliesAfterOneQuestion(t *testing.T) {
	env, root, rec, snap := batchEnv(t)
	writeAndRead(t, env, root, "c.txt", "old line\n")
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageEdit({path:"c.txt", old_string:"old line", new_string:"new line"});`+
			` await tools.stageWrite({path:"b.txt", content:"beta\n"});`+
			` return "ok";`)
	if r.IsError {
		t.Fatalf("batch: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Batch == nil {
		t.Fatalf("a multi-target apply must carry the batch: %s", r.Content)
	}
	b := out.Batch
	if b.Outcome != batchApplied || b.Staged != 3 || b.Applied != 3 || b.Discarded != 0 || b.Atomic {
		t.Fatalf("batch = %+v", b)
	}
	if len(out.Applied) != 3 {
		t.Fatalf("applied rows = %d, want 3", len(out.Applied))
	}
	for name, want := range map[string]string{"a.txt": "alpha\n", "b.txt": "beta\n", "c.txt": "new line\n"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != want {
			t.Fatalf("%s = %q / %v, want %q", name, got, err, want)
		}
	}
	if rec.n != 1 {
		t.Fatalf("questions = %d, want exactly one for the whole batch", rec.n)
	}
	q := rec.qs[0]
	if q.Kind != "changeset" || !q.NoSession || q.CanAlways {
		t.Fatalf("question = %+v, want changeset/NoSession/CanAlways:false", q)
	}
	want := []stageManifestEntry{
		{Op: "create", Path: "a.txt", Bytes: 6, SHA256: stageDigest("alpha\n"), Absent: true},
		{Op: "edit", Path: "c.txt", Bytes: 9, SHA256: stageDigest("new line\n"), Edits: 1},
		{Op: "create", Path: "b.txt", Bytes: 5, SHA256: stageDigest("beta\n"), Absent: true},
	}
	if !reflect.DeepEqual(b.Manifest, want) {
		t.Fatalf("manifest = %+v, want %+v", b.Manifest, want)
	}
	for _, e := range want {
		if !strings.Contains(q.Detail, e.Op+" "+e.Path) || !strings.Contains(q.Detail, e.SHA256) {
			t.Fatalf("the question omits %s %s:\n%s", e.Op, e.Path, q.Detail)
		}
	}
	if got := strings.Count(q.Detail, "\n- "); got != len(want) {
		t.Fatalf("the question lists %d targets, want %d:\n%s", got, len(want), q.Detail)
	}
	// Reconstruct the question's manifest from its lines and compare it with
	// the result's: the human approved exactly the set the result reports.
	var asked, reported []string
	for _, line := range strings.Split(q.Detail, "\n") {
		if !strings.HasPrefix(line, "- ") {
			continue
		}
		op, rest, _ := strings.Cut(strings.TrimPrefix(line, "- "), " ")
		path, _, _ := strings.Cut(rest, " (")
		asked = append(asked, op+" "+path)
	}
	for _, e := range b.Manifest {
		reported = append(reported, e.Op+" "+e.Path)
	}
	if !reflect.DeepEqual(asked, reported) {
		t.Fatalf("the question's manifest = %v, the result's = %v", asked, reported)
	}
	for _, row := range b.Targets {
		if row.Status != rowConfirmed {
			t.Fatalf("row %s = %s, want confirmed", row.Path, row.Status)
		}
	}
	wantSnaps := []string{filepath.Join(root, "a.txt"), filepath.Join(root, "c.txt"), filepath.Join(root, "b.txt")}
	if !reflect.DeepEqual(snap.paths, wantSnaps) {
		t.Fatalf("snapshots = %v, want declaration order %v", snap.paths, wantSnaps)
	}
	if !env.Edited {
		t.Fatal("a landed batch must set Edited")
	}
}

// A denial leaves the tree byte-identical: the manifest was shown, one answer
// covered all of it, and no target was started.
func TestStageBatchDenyLandsNothing(t *testing.T) {
	env, root, rec, snap := batchEnv(t)
	rec.answer = Deny
	before := treeState(t, root)
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"alpha\n"});`+
			` await tools.stageWrite({path:"dir/b.txt", content:"beta\n"});`+
			` await tools.stageWrite({path:"c.txt", content:"gamma\n"}); return 3;`)
	if !r.IsError {
		t.Fatalf("a denied batch must fail: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != "refused" || !strings.Contains(out.Message, "denied") {
		t.Fatalf("result = %+v", out)
	}
	if rec.n != 1 {
		t.Fatalf("questions = %d, want exactly one", rec.n)
	}
	b := out.Batch
	if b == nil || b.Outcome != batchDiscarded || b.Applied != 0 || b.Discarded != 3 || b.Staged != 3 {
		t.Fatalf("batch = %+v", b)
	}
	if out.Discarded != 3 {
		t.Fatalf("discarded = %d, want 3", out.Discarded)
	}
	for _, row := range b.Targets {
		if row.Status != rowNotStarted {
			t.Fatalf("row %s = %s, want not_started", row.Path, row.Status)
		}
	}
	for _, e := range b.Manifest {
		if !strings.Contains(rec.qs[0].Detail, e.Op+" "+e.Path) {
			t.Fatalf("the denied batch's manifest lost %s %s", e.Op, e.Path)
		}
	}
	if after := treeState(t, root); after != before {
		t.Fatal("a denied batch changed the tree")
	}
	if len(snap.paths) != 0 {
		t.Fatalf("snapshots recorded: %v", snap.paths)
	}
}

// A -p run has nobody to ask: the batch refuses with its typed class before the
// asker is called, and the message offers the singleton path instead of a hidden
// direct tool.
func TestStageBatchHeadlessRefusesBeforeAsking(t *testing.T) {
	env, root, rec, snap := batchEnv(t)
	env.Headless = true
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"a\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"b\n"});`+
			` await tools.stageWrite({path:"c.txt", content:"c\n"}); return 3;`)
	if !r.IsError {
		t.Fatalf("headless batch must refuse: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != stageIneligible || !strings.Contains(out.Message, "-p") ||
		!strings.Contains(out.Message, "stage one file per program") {
		t.Fatalf("result = %+v", out)
	}
	if strings.Contains(out.Message, "write tool") || strings.Contains(out.Message, "edit tool") {
		t.Fatalf("a headless refusal must not suggest a hidden direct tool: %s", out.Message)
	}
	if rec.n != 0 {
		t.Fatalf("a headless batch asked %d questions, want 0", rec.n)
	}
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s landed in a headless run: %v", name, err)
		}
	}
	if len(snap.paths) != 0 {
		t.Fatalf("snapshots recorded: %v", snap.paths)
	}
	if out.Batch == nil || out.Batch.Outcome != batchDiscarded || out.Batch.Discarded != 3 {
		t.Fatalf("batch = %+v", out.Batch)
	}
}

// Plan mode and an outside-root target are ineligible before any question.
func TestStageBatchPlanAndOutsideRefuse(t *testing.T) {
	t.Run("plan", func(t *testing.T) {
		env, root, rec, _ := batchEnv(t)
		env.Plan = true
		r := stageRun(t, env,
			`await tools.stageWrite({path:"docs/plans/a.md", content:"# a\n"});`+
				` await tools.stageWrite({path:"docs/plans/b.md", content:"# b\n"}); return 2;`)
		if !r.IsError {
			t.Fatalf("a plan batch must refuse: %s", r.Content)
		}
		out := decodeStageResult(t, r)
		if out.Class != stageIneligible || !strings.Contains(out.Message, "plan mode") {
			t.Fatalf("result = %+v", out)
		}
		if rec.n != 0 {
			t.Fatalf("a plan batch asked %d questions, want 0", rec.n)
		}
		if !env.internalRefusal {
			t.Fatal("a plan refusal is an internal guard and must set internalRefusal")
		}
		for _, name := range []string{"a.md", "b.md"} {
			if _, err := os.Stat(filepath.Join(root, "docs", "plans", name)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("docs/plans/%s landed: %v", name, err)
			}
		}
	})

	t.Run("outside root", func(t *testing.T) {
		root := t.TempDir()
		prompts := filepath.Join(t.TempDir(), "prompts")
		if err := os.MkdirAll(prompts, 0o755); err != nil {
			t.Fatal(err)
		}
		env := &Env{Root: root, Paths: askRootChecker{root, prompts}, Reads: NewReadTracker(),
			Trusted: true, Mode: "auto", Snap: &fakeSnap{}}
		asked := 0
		env.Ask = func(context.Context, Question) Answer { asked++; return AllowOnce }
		outside := filepath.Join(prompts, "deploy.md")
		r := stageRun(t, env,
			`await tools.stageWrite({path:"a.txt", content:"a\n"});`+
				` await tools.stageWrite({path:`+fmt.Sprintf("%q", outside)+`, content:"ship\n"}); return 2;`)
		if !r.IsError {
			t.Fatalf("an outside-root batch must refuse: %s", r.Content)
		}
		out := decodeStageResult(t, r)
		if out.Class != stageIneligible || !strings.Contains(out.Message, "outside the workdir") {
			t.Fatalf("result = %+v", out)
		}
		if asked != 0 {
			t.Fatalf("an outside-root batch asked %d questions, want 0", asked)
		}
		for _, p := range []string{filepath.Join(root, "a.txt"), outside} {
			if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("%s landed: %v", p, err)
			}
		}
	})
}

// Trusted yolo pre-authorises the batch: no question, but every path, size,
// snapshot and outcome rule still runs.
func TestStageBatchYoloAppliesWithoutQuestion(t *testing.T) {
	env, root, rec, snap := batchEnv(t)
	env.Mode = "yolo"
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"a\n"});`+
			` await tools.stageWrite({path:"pkg/b.txt", content:"b\n"}); return 2;`)
	if r.IsError {
		t.Fatalf("yolo batch: %s", r.Content)
	}
	if rec.n != 0 {
		t.Fatalf("trusted yolo asked %d questions, want 0", rec.n)
	}
	out := decodeStageResult(t, r)
	if out.Batch == nil || out.Batch.Outcome != batchApplied || out.Batch.Applied != 2 {
		t.Fatalf("batch = %+v", out.Batch)
	}
	for name, want := range map[string]string{"a.txt": "a\n", "pkg/b.txt": "b\n"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != want {
			t.Fatalf("%s = %q / %v", name, got, err)
		}
	}
	if len(snap.paths) != 2 {
		t.Fatalf("snapshots = %v, want two", snap.paths)
	}
}

// The donor's narrower protected-path rules, an unrepresentable manifest, an
// ineligible parent and a missing asker each refuse the batch before a question.
func TestStageBatchEligibilityRefusals(t *testing.T) {
	cases := []struct {
		name    string
		setup   func(t *testing.T, env *Env, root string)
		program string
		want    string
	}{
		{
			name:    "repository instruction",
			program: `await tools.stageWrite({path:"a.txt", content:"a\n"}); await tools.stageWrite({path:"AGENTS.md", content:"# x\n"}); return 2;`,
			want:    "protected path",
		},
		{
			name:    "dot moca path",
			program: `await tools.stageWrite({path:"a.txt", content:"a\n"}); await tools.stageWrite({path:".moca/prompts/x.md", content:"x\n"}); return 2;`,
			want:    "protected path",
		},
		{
			name:    "credential",
			program: `await tools.stageWrite({path:"a.txt", content:"a\n"}); await tools.stageWrite({path:"sub/id_rsa", content:"k\n"}); return 2;`,
			want:    "protected path",
		},
		{
			name:    "control character in a path",
			program: `await tools.stageWrite({path:"a.txt", content:"a\n"}); await tools.stageWrite({path:"line\nbreak.txt", content:"x\n"}); return 2;`,
			want:    "batch manifest",
		},
		{
			name: "symlinked parent",
			setup: func(t *testing.T, env *Env, root string) {
				if err := os.MkdirAll(filepath.Join(root, "real"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(root, "real"), filepath.Join(root, "link")); err != nil {
					t.Skipf("symlinks unavailable: %v", err)
				}
			},
			program: `await tools.stageWrite({path:"a.txt", content:"a\n"}); await tools.stageWrite({path:"link/x.txt", content:"x\n"}); return 2;`,
			want:    "symbolic link",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, root, rec, snap := batchEnv(t)
			if tc.setup != nil {
				tc.setup(t, env, root)
			}
			r := stageRun(t, env, tc.program)
			if !r.IsError {
				t.Fatalf("the batch must refuse: %s", r.Content)
			}
			out := decodeStageResult(t, r)
			if out.Class != stageIneligible || !strings.Contains(out.Message, tc.want) ||
				!strings.Contains(out.Message, "stage one file per program") {
				t.Fatalf("result = %+v, want %q plus the singleton path", out, tc.want)
			}
			if rec.n != 0 {
				t.Fatalf("questions = %d, want 0", rec.n)
			}
			if len(snap.paths) != 0 {
				t.Fatalf("snapshots = %v, want none", snap.paths)
			}
			if b := out.Batch; b == nil || b.Outcome != batchDiscarded || b.Discarded != 2 {
				t.Fatalf("batch = %+v", out.Batch)
			}
		})
	}

	t.Run("no asker", func(t *testing.T) {
		env, root, _, _ := batchEnv(t)
		env.Ask = nil
		r := stageRun(t, env,
			`await tools.stageWrite({path:"a.txt", content:"a\n"});`+
				` await tools.stageWrite({path:"b.txt", content:"b\n"}); return 2;`)
		out := decodeStageResult(t, r)
		if out.Class != stageIneligible || !strings.Contains(out.Message, "no approval channel") {
			t.Fatalf("result = %+v", out)
		}
		for _, name := range []string{"a.txt", "b.txt"} {
			if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("%s landed: %v", name, err)
			}
		}
	})
}

// hookSnap runs onGuard before the real write: a test can make something happen
// between the compile-time manifest and an effect boundary.
type hookSnap struct {
	fakeSnap
	onGuard func(string)
}

func (h *hookSnap) Guard(p string, w func() error) error {
	if h.onGuard != nil {
		h.onGuard(p)
	}
	return h.fakeSnap.Guard(p, w)
}

// failSnap refuses one target's snapshot guard before any write.
type failSnap struct{ failOn string }

func (f *failSnap) Guard(p string, w func() error) error {
	if p == f.failOn {
		return errors.New("snapshot refused")
	}
	return w()
}

// afterSnap writes, then runs after and returns its error: a failure after the
// bytes landed is not a failed write.
type afterSnap struct{ after func(string) error }

func (a *afterSnap) Guard(p string, w func() error) error {
	if err := w(); err != nil {
		return err
	}
	return a.after(p)
}

// A file that appears after consent is not overwritten at the effect boundary:
// the earlier target still lands and is reported confirmed, the raced target is
// not_started, and the batch is partial — never atomic, never rolled back.
func TestStageBatchAppearingTargetIsNotOverwritten(t *testing.T) {
	env, root, rec, _ := batchEnv(t)
	writeAndRead(t, env, root, "a.txt", "old a\n")
	bPath := filepath.Join(root, "b.txt")
	snap := &hookSnap{onGuard: func(p string) {
		if p == filepath.Join(root, "a.txt") {
			if err := os.WriteFile(bPath, []byte("planted\n"), 0o644); err != nil {
				t.Error(err)
			}
		}
	}}
	env.Snap = snap
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"new a\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"ours\n"}); return 2;`)
	if !r.IsError {
		t.Fatalf("a raced batch must report a failure: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	b := out.Batch
	if b == nil || b.Outcome != batchPartial || b.Applied != 1 || b.Discarded != 1 {
		t.Fatalf("batch = %+v", b)
	}
	if b.Targets[0].Status != rowConfirmed || b.Targets[1].Status != rowNotStarted {
		t.Fatalf("rows = %+v, want [confirmed not_started]", b.Targets)
	}
	if got, _ := os.ReadFile(bPath); string(got) != "planted\n" {
		t.Fatalf("the appeared file = %q, want it untouched", got)
	}
	if got, _ := os.ReadFile(filepath.Join(root, "a.txt")); string(got) != "new a\n" {
		t.Fatalf("the confirmed prefix = %q", got)
	}
	if !strings.Contains(out.Message, "1 of 2") || !strings.Contains(out.Message, "not started") ||
		!strings.Contains(out.Message, "no write will be retried") {
		t.Fatalf("message = %q", out.Message)
	}
	if rec.n != 1 {
		t.Fatalf("questions = %d, want 1", rec.n)
	}
}

// A mid-batch failure reports partial with the confirmed prefix and the rest
// not_started — the failure is typed, nothing is retried, nothing is rolled back.
func TestStageBatchMidFailureIsPartial(t *testing.T) {
	env, root, rec, _ := batchEnv(t)
	env.Snap = &failSnap{failOn: filepath.Join(root, "b.txt")}
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"a\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"b\n"});`+
			` await tools.stageWrite({path:"c.txt", content:"c\n"}); return 3;`)
	if !r.IsError {
		t.Fatalf("a mid-batch failure must fail: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	b := out.Batch
	if b == nil || b.Outcome != batchPartial || b.Staged != 3 || b.Applied != 1 || b.Discarded != 2 {
		t.Fatalf("batch = %+v", b)
	}
	if out.Class != "host" {
		t.Fatalf("class = %q, want host", out.Class)
	}
	if b.Targets[0].Status != rowConfirmed || b.Targets[1].Status != rowNotStarted || b.Targets[2].Status != rowNotStarted {
		t.Fatalf("rows = %+v", b.Targets)
	}
	if out.Discarded != 2 {
		t.Fatalf("discarded = %d, want 2", out.Discarded)
	}
	if _, err := os.Stat(filepath.Join(root, "a.txt")); err != nil {
		t.Fatalf("the confirmed prefix did not land: %v", err)
	}
	for _, name := range []string{"b.txt", "c.txt"} {
		if _, err := os.Stat(filepath.Join(root, name)); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("%s landed after the failure: %v", name, err)
		}
	}
	if !strings.Contains(out.Message, "1 of 3") {
		t.Fatalf("message = %q", out.Message)
	}
	if rec.n != 1 {
		t.Fatalf("questions = %d, want 1", rec.n)
	}
}

// An ambiguous effect is outcome_unknown, never "untouched": the write returned
// an error but the postimage no longer matches either image.
func TestStageBatchUnknownIsNotUntouched(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	writeAndRead(t, env, root, "a.txt", "keep\n")
	env.Snap = &afterSnap{after: func(p string) error {
		if p == filepath.Join(root, "a.txt") {
			if err := os.WriteFile(p, []byte("tampered\n"), 0o644); err != nil {
				return err
			}
		}
		return errors.New("record failed")
	}}
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"ours\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"b\n"}); return 2;`)
	if !r.IsError {
		t.Fatalf("an ambiguous batch must fail: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	b := out.Batch
	if b == nil || b.Outcome != batchUnknown || b.Applied != 0 || b.Discarded != 1 {
		t.Fatalf("batch = %+v", b)
	}
	if out.Class != batchUnknown {
		t.Fatalf("class = %q, want %s", out.Class, batchUnknown)
	}
	if b.Targets[0].Status != rowUnknown || b.Targets[1].Status != rowNotStarted {
		t.Fatalf("rows = %+v, want [unknown not_started]", b.Targets)
	}
	if !strings.Contains(out.Message, "outcome is unknown") {
		t.Fatalf("message = %q", out.Message)
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the later target ran after an ambiguous effect: %v", err)
	}
}

// A failure after the last target's bytes landed is a failed receipt, not a
// failed write: every row is confirmed and the outcome is applied, but the
// result still surfaces the error and claims no rollback.
func TestStageBatchLandedButRecordFailed(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	env.Snap = &afterSnap{after: func(p string) error {
		if p == filepath.Join(root, "b.txt") {
			return errors.New("snapshot record failed")
		}
		return nil
	}}
	r := stageRun(t, env,
		`await tools.stageWrite({path:"a.txt", content:"a\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"b\n"}); return 2;`)
	if !r.IsError {
		t.Fatalf("a failed snapshot record must surface: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	b := out.Batch
	if b == nil || b.Outcome != batchApplied || b.Applied != 2 || b.Discarded != 0 {
		t.Fatalf("batch = %+v", b)
	}
	if b.Targets[0].Status != rowConfirmed || b.Targets[1].Status != rowConfirmed {
		t.Fatalf("rows = %+v, want both confirmed", b.Targets)
	}
	if !strings.Contains(out.Message, "all 2 staged files landed") || !strings.Contains(out.Message, "no rollback") {
		t.Fatalf("message = %q", out.Message)
	}
	for name, want := range map[string]string{"a.txt": "a\n", "b.txt": "b\n"} {
		if got, err := os.ReadFile(filepath.Join(root, name)); err != nil || string(got) != want {
			t.Fatalf("%s = %q / %v", name, got, err)
		}
	}
}

// tamperSnap runs the ordinary commit and then replaces the file on disk: the
// bytes that reached the write are not the bytes that stayed, exactly what a
// postimage check exists to catch.
type tamperSnap struct{ content []byte }

func (s tamperSnap) Guard(p string, w func() error) error {
	if err := w(); err != nil {
		return err
	}
	return os.WriteFile(p, s.content, 0o644)
}

// A singleton's commit boundary is the batch's: a target another process
// deleted, or one that appeared where a create was staged, is refused instead
// of being resurrected or overwritten, and nothing is written.
func TestStageSingletonRefusesAStaleTarget(t *testing.T) {
	t.Run("deleted edit target", func(t *testing.T) {
		env, root := testEnv(t)
		p := writeAndRead(t, env, root, "a.txt", "old\n")
		lane := stageLaneFor(env)
		if _, cerr := lane.stageEdit(laneArgs(t, map[string]any{"path": "a.txt", "old_string": "old", "new_string": "new"})); cerr != nil {
			t.Fatalf("stage: %+v", cerr)
		}
		if err := os.Remove(p); err != nil {
			t.Fatal(err)
		}
		if _, _, cerr := lane.apply(context.Background()); cerr == nil || cerr.Class != "changed" {
			t.Fatalf("apply = %+v, want a changed refusal", cerr)
		}
		if _, err := os.Stat(p); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("the deleted target was resurrected: %v", err)
		}
	})
	t.Run("appeared create target", func(t *testing.T) {
		env, root := testEnv(t)
		lane := stageLaneFor(env)
		if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "b.txt", "content": "staged\n"})); cerr != nil {
			t.Fatalf("stage: %+v", cerr)
		}
		p := filepath.Join(root, "b.txt")
		if err := os.WriteFile(p, []byte("intruder\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, _, cerr := lane.apply(context.Background()); cerr == nil || cerr.Class != "changed" {
			t.Fatalf("apply = %+v, want a changed refusal", cerr)
		}
		if b, _ := os.ReadFile(p); string(b) != "intruder\n" {
			t.Fatalf("the appeared target was overwritten: %q", b)
		}
	})
}

// A singleton whose commit returns success but whose bytes did not stay is
// outcome_unknown: the receipt never reports the staged digest as applied, and
// the journal records no landing.
func TestStageSingletonVerifiesItsPostimage(t *testing.T) {
	env, root := testEnv(t)
	j := journalProbe(t, root)
	env.Journal = j
	env.Snap = tamperSnap{content: []byte("tampered\n")}
	p := writeAndRead(t, env, root, "a.txt", "old\n")
	lane := stageLaneFor(env)
	if _, cerr := lane.stageEdit(laneArgs(t, map[string]any{"path": "a.txt", "old_string": "old", "new_string": "new"})); cerr != nil {
		t.Fatalf("stage: %+v", cerr)
	}
	_, _, cerr := lane.apply(context.Background())
	if cerr == nil || cerr.Class != "outcome_unknown" {
		t.Fatalf("apply = %+v, want outcome_unknown", cerr)
	}
	if b, _ := os.ReadFile(p); string(b) != "tampered\n" {
		t.Fatalf("disk = %q", b)
	}
	for _, c := range j.calls {
		if strings.HasPrefix(c, "target-landed") {
			t.Fatalf("a tampered target was journaled as landed: %v", j.calls)
		}
	}
}

// A staged edit passes the failing-test investigation guard exactly as the
// direct edit tool does: "stage one file per program" is not an escape hatch.
func TestStageSingletonEditHonoursTheInvestigationGuard(t *testing.T) {
	env, root := testEnv(t)
	p := writeAndRead(t, env, root, "a.txt", "old\n")
	env.TestFailed = true // read and searched, but never looked for the cause
	env.TestSeen = true
	env.Searched = false
	lane := stageLaneFor(env)
	if _, cerr := lane.stageEdit(laneArgs(t, map[string]any{"path": "a.txt", "old_string": "old", "new_string": "new"})); cerr != nil {
		t.Fatalf("stage: %+v", cerr)
	}
	if _, _, cerr := lane.apply(context.Background()); cerr == nil || cerr.Class != "refused" {
		t.Fatalf("apply = %+v, want the investigation refusal", cerr)
	}
	if b, _ := os.ReadFile(p); string(b) != "old\n" {
		t.Fatalf("the refused edit landed: %q", b)
	}
	if !env.internalRefusal {
		t.Fatal("moca's own protocol refusal must be marked internal")
	}
}

// Diagnostics survive the failure they exist to explain: a program that emits
// text and log and then throws returns both in the outer receipt.
func TestStageFailureKeepsTextAndLog(t *testing.T) {
	env, _ := testEnv(t)
	r := stageRun(t, env, `await text("before"); await log("diagnostic"); throw new Error("later");`)
	if !r.IsError {
		t.Fatalf("the program did not fail: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != "script" || !strings.Contains(out.Message, "later") {
		t.Fatalf("failure = %+v", out)
	}
	if len(out.Text) != 1 || out.Text[0] != "before" {
		t.Fatalf("text = %v, want the emitted line", out.Text)
	}
	if len(out.Log) != 1 || out.Log[0] != "diagnostic" {
		t.Fatalf("log = %v, want the diagnostic", out.Log)
	}
}

// A failing verification arms the investigation protocol, and the steps the
// model takes inside its program count: a nested read of the failing test and
// a nested search satisfy the gate the batch enforces, so the repair can land.
func TestStageNestedInvestigationSatisfiesTheGate(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	if err := os.WriteFile(filepath.Join(root, "x_test.go"), []byte("func TestX(t *testing.T) {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	env.TestFailed = true
	env.FailingTest = "x_test.go"
	r := stageRun(t, env,
		`await tools.read({path:"x_test.go"});`+
			` await tools.search({pattern:"TestX"});`+
			` await tools.stageWrite({path:"a.txt", content:"a\n"});`+
			` await tools.stageWrite({path:"b.txt", content:"b\n"});`+
			` return "ok";`)
	if r.IsError {
		t.Fatalf("the investigated batch was refused: %s", r.Content)
	}
	if !env.TestSeen || !env.Searched {
		t.Fatalf("nested steps did not advance the investigation state: seen=%v searched=%v", env.TestSeen, env.Searched)
	}
	for _, n := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(root, n)); err != nil {
			t.Fatalf("%s did not land: %v", n, err)
		}
	}
}

// A failed nested lookup proves nothing: it must not satisfy the gate.
func TestStageFailedNestedSearchDoesNotCount(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	writeAndRead(t, env, root, "x.txt", "old\n")
	env.TestFailed = true
	env.TestSeen = true
	r := stageRun(t, env,
		`try { await tools.search({pattern:"(", path: "."}); } catch (e) {}`+
			` try { await tools.read({path:"nope.txt"}); } catch (e) {}`+
			` await tools.stageEdit({path:"x.txt", old_string:"old", new_string:"new"});`+
			` await tools.stageWrite({path:"b.txt", content:"b\n"});`+
			` return "ok";`)
	if !r.IsError || !strings.Contains(r.Content, "locate the cause") {
		t.Fatalf("an uninvestigated batch landed: %s", r.Content)
	}
	if env.Searched {
		t.Fatal("a failed nested search set Searched")
	}
	if b, _ := os.ReadFile(filepath.Join(root, "x.txt")); string(b) != "old\n" {
		t.Fatalf("the refused edit landed: %q", b)
	}
}

// midBatchSnap changes a sibling target while another target's commit runs:
// the per-target revalidation immediately before publication must catch it.
type midBatchSnap struct{ other string }

func (s midBatchSnap) Guard(p string, w func() error) error {
	if filepath.Base(p) == "a.txt" {
		if err := os.WriteFile(s.other, []byte("changed\n"), 0o644); err != nil {
			return err
		}
	}
	return w()
}

// Every batch target's postimage is read back: a commit that reports success
// while the bytes on disk are not the staged image is unknown, and the batch
// stops instead of booking the target as applied (M6).
func TestStageBatchVerifiesEachPostimage(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	env.Journal = journalProbe(t, root)
	env.Snap = tamperSnap{content: []byte("tampered\n")}
	r := stageRun(t, env, `await tools.stageWrite({path:"a.txt", content:"a\n"});`+
		` await tools.stageWrite({path:"b.txt", content:"b\n"}); return "ok";`)
	if !r.IsError {
		t.Fatalf("a tampered batch reported success: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != "outcome_unknown" || out.Batch == nil || out.Batch.Outcome != batchUnknown {
		t.Fatalf("result = %+v, want outcome_unknown", out)
	}
	if out.Batch.Applied != 0 {
		t.Fatalf("a tampered target was counted as applied: %+v", out.Batch)
	}
	if _, err := os.Stat(filepath.Join(root, "b.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the batch continued past the failed postimage: %v", err)
	}
}

// The effect boundary is re-checked for every target: a sibling target edited
// between the preflight and its own publication refuses the rest of the batch
// instead of overwriting the change (M7).
func TestStageBatchRevalidatesAtEveryEffectBoundary(t *testing.T) {
	env, root, _, _ := batchEnv(t)
	writeAndRead(t, env, root, "b.txt", "old\n")
	env.Snap = midBatchSnap{other: filepath.Join(root, "b.txt")}
	r := stageRun(t, env, `await tools.stageWrite({path:"a.txt", content:"a\n"});`+
		` await tools.stageEdit({path:"b.txt", old_string:"old", new_string:"new"}); return "ok";`)
	if !r.IsError {
		t.Fatalf("a stale second target was overwritten: %s", r.Content)
	}
	out := decodeStageResult(t, r)
	if out.Class != "changed" || out.Batch == nil || out.Batch.Outcome != batchPartial || out.Batch.Applied != 1 {
		t.Fatalf("result = %+v, want a changed partial batch", out)
	}
	if b, _ := os.ReadFile(filepath.Join(root, "b.txt")); string(b) != "changed\n" {
		t.Fatalf("the intervening edit was overwritten: %q", b)
	}
}

// The real apply path backs the receipt pins above: a snapshot that fails
// after the bytes landed reports the file as landed (discarded 0), and one
// that changes the postimage is outcome_unknown — never "not applied".
func TestStageSingletonPostWriteOutcomeDrivesTheReceipt(t *testing.T) {
	t.Run("landed", func(t *testing.T) {
		env, root := testEnv(t)
		env.Snap = &afterSnap{after: func(string) error { return errors.New("record failed") }}
		r := stageRun(t, env, `return await tools.stageWrite({path:"notes.txt", content:"hello\n"});`)
		if !r.IsError {
			t.Fatalf("a post-write failure must fail the run: %s", r.Content)
		}
		out := decodeStageResult(t, r)
		if out.Class != "host" || out.Discarded != 0 || len(out.Landed) != 1 || out.Landed[0] != "notes.txt" {
			t.Fatalf("receipt = %+v", out)
		}
		if !strings.Contains(out.Message, "landed") {
			t.Fatalf("message = %q", out.Message)
		}
		if b, err := os.ReadFile(filepath.Join(root, "notes.txt")); err != nil || string(b) != "hello\n" {
			t.Fatalf("the landed file = %q / %v", b, err)
		}
	})
	t.Run("unknown", func(t *testing.T) {
		env, root := testEnv(t)
		env.Snap = &afterSnap{after: func(p string) error {
			if err := os.WriteFile(p, []byte("tampered\n"), 0o644); err != nil {
				return err
			}
			return errors.New("record failed")
		}}
		r := stageRun(t, env, `return await tools.stageWrite({path:"notes.txt", content:"hello\n"});`)
		if !r.IsError {
			t.Fatalf("an ambiguous post-write failure must fail the run: %s", r.Content)
		}
		out := decodeStageResult(t, r)
		if out.Class != "outcome_unknown" || out.Unknown != 1 || out.Discarded != 0 {
			t.Fatalf("receipt = %+v, want unknown=1 discarded=0", out)
		}
		if _, err := os.Stat(filepath.Join(root, "notes.txt")); err != nil {
			t.Fatalf("the possibly-written file is absent: %v", err)
		}
	})
}

// A singleton that landed and then failed a later step must not be counted
// discarded: the file, the journal and the structured receipt have to agree.
// This pinned the books-keeping error that once reported "notes.txt landed"
// and `"discarded":1` in the same receipt.
func TestALandedSingletonIsNeverCountedDiscarded(t *testing.T) {
	tgt := &stagedTarget{path: "/w/notes.txt", display: "notes.txt", post: []byte("hello")}
	lane := &stageLane{targets: []*stagedTarget{tgt}}
	lane.noteLanded(tgt)
	res := codemodeFailed(&codemode.CallError{Class: "host",
		Message: "notes.txt landed (its postimage verifies) but the write reported an error after the bytes were written"}, codemode.Result{}, lane, &liveLane{}, 3)
	var got struct {
		Status    string   `json:"status"`
		Discarded int      `json:"discarded"`
		Landed    []string `json:"landed"`
	}
	if err := json.Unmarshal([]byte(res.Content), &got); err != nil {
		t.Fatalf("receipt: %v: %s", err, res.Content)
	}
	if got.Discarded != 0 {
		t.Fatalf("discarded = %d, want 0: the file landed: %s", got.Discarded, res.Content)
	}
	if len(got.Landed) != 1 || got.Landed[0] != "notes.txt" {
		t.Fatalf("landed = %v, want [notes.txt]: %s", got.Landed, res.Content)
	}
}

// A singleton and a stopped batch both owe one per-target fact, and the
// receipt's prose and counters must be derived from it: a confirmed write may
// not read as "not applied", and an ambiguous one is unknown, never discarded.
func TestReceiptsDeriveFromPerTargetOutcomes(t *testing.T) {
	type receipt struct {
		Unknown   int      `json:"unknown"`
		Discarded int      `json:"discarded"`
		Landed    []string `json:"landed"`
		Message   string   `json:"message"`
		Batch     *struct {
			Outcome   string `json:"outcome"`
			Discarded int    `json:"discarded"`
			Unknown   int    `json:"unknown"`
		} `json:"batch"`
	}
	decode := func(t *testing.T, r Result) receipt {
		t.Helper()
		var got receipt
		if err := json.Unmarshal([]byte(r.Content), &got); err != nil {
			t.Fatalf("receipt: %v: %s", err, r.Content)
		}
		return got
	}
	tgt := &stagedTarget{path: "/w/notes.txt", display: "notes.txt", post: []byte("hello")}

	t.Run("unknown singleton is not discarded", func(t *testing.T) {
		lane := &stageLane{targets: []*stagedTarget{tgt}, singleStatus: rowUnknown}
		res := codemodeFailed(&codemode.CallError{Class: "outcome_unknown",
			Message: "notes.txt may have been written: the outcome is unknown"}, codemode.Result{}, lane, &liveLane{}, 3)
		got := decode(t, res)
		if got.Discarded != 0 || got.Unknown != 1 {
			t.Fatalf("discarded=%d unknown=%d, want 0/1: %s", got.Discarded, got.Unknown, res.Content)
		}
	})

	t.Run("stopped singleton that landed says so", func(t *testing.T) {
		lane := &stageLane{targets: []*stagedTarget{tgt}, singleStatus: rowConfirmed}
		lane.noteLanded(tgt)
		res := codemodeStopped(InterruptSteer, codemode.Result{}, lane, &liveLane{}, 3)
		got := decode(t, res)
		if strings.Contains(got.Message, "was not applied") {
			t.Fatalf("a landed singleton was reported not applied: %q", got.Message)
		}
		if len(got.Landed) != 1 || got.Discarded != 0 || got.Unknown != 0 {
			t.Fatalf("landed=%v discarded=%d unknown=%d: %s", got.Landed, got.Discarded, got.Unknown, res.Content)
		}
	})

	t.Run("stopped unknown singleton is unknown", func(t *testing.T) {
		lane := &stageLane{targets: []*stagedTarget{tgt}, singleStatus: rowUnknown}
		res := codemodeStopped(InterruptCancel, codemode.Result{}, lane, &liveLane{}, 3)
		got := decode(t, res)
		if !strings.Contains(got.Message, "outcome is unknown") || got.Unknown != 1 || got.Discarded != 0 {
			t.Fatalf("discarded=%d unknown=%d message=%q", got.Discarded, got.Unknown, got.Message)
		}
	})

	t.Run("stopped unknown batch is not discarded wholesale", func(t *testing.T) {
		second := &stagedTarget{path: "/w/other.txt", display: "other.txt", post: []byte("x")}
		lane := &stageLane{targets: []*stagedTarget{tgt, second}}
		b := lane.newBatch()
		b.Targets[0].Status = rowUnknown
		b.Targets[1].Status = rowNotStarted
		b.sync()
		lane.batch = b
		res := codemodeStopped(InterruptCancel, codemode.Result{}, lane, &liveLane{}, 3)
		got := decode(t, res)
		if strings.Contains(got.Message, "no staged file was applied") {
			t.Fatalf("an ambiguous batch was summarized as nothing applied: %q", got.Message)
		}
		if got.Unknown != 1 || got.Discarded != 1 {
			t.Fatalf("discarded=%d unknown=%d, want 1/1: %s", got.Discarded, got.Unknown, res.Content)
		}
	})
}

// allowedOutsideChecker mirrors auto temp-dir / yolo PathChecker: Resolve
// permits writes under extra (outside root) without Approvable.
type allowedOutsideChecker struct {
	root  string
	extra string
}

func (c allowedOutsideChecker) Resolve(p string, _ bool) (string, error) {
	if !filepath.IsAbs(p) {
		p = filepath.Join(c.root, p)
	}
	p = filepath.Clean(p)
	inRoot := p == c.root || strings.HasPrefix(p, c.root+string(filepath.Separator))
	inExtra := p == c.extra || strings.HasPrefix(p, c.extra+string(filepath.Separator))
	if !inRoot && !inExtra {
		return "", fmt.Errorf("%s is outside allowed roots", p)
	}
	return p, nil
}

func (c allowedOutsideChecker) ReadRoots() []string { return []string{c.root, c.extra} }

// Allowed outside-root edits keep the investigation guard: the singleton path
// promises the same failing-test rule as the direct edit tool regardless of
// which writable root the target lives under.
func TestStageOutsideEditHonoursTheInvestigationGuard(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	env := &Env{Root: root, Paths: allowedOutsideChecker{root: root, extra: extra}, Reads: NewReadTracker(), Trusted: true, Mode: "auto"}
	p := filepath.Join(extra, "note.txt")
	if err := os.WriteFile(p, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rr := (readTool{}).Run(context.Background(), env, json.RawMessage(fmt.Sprintf(`{"path":%q}`, p))); rr.IsError {
		t.Fatalf("read: %s", rr.Content)
	}
	env.TestFailed, env.TestSeen, env.Searched = true, true, false
	lane := stageLaneFor(env)
	if _, cerr := lane.stageEdit(laneArgs(t, map[string]any{"path": p, "old_string": "old", "new_string": "new"})); cerr != nil {
		t.Fatalf("stage: %+v", cerr)
	}
	if _, _, cerr := lane.apply(context.Background()); cerr == nil || cerr.Class != "refused" || !strings.Contains(cerr.Message, "tests are failing") {
		t.Fatalf("apply = %+v, want the investigation refusal", cerr)
	}
	if b, _ := os.ReadFile(p); string(b) != "old\n" {
		t.Fatalf("the refused outside edit landed: %q", b)
	}
}

// Regression test for M-9: allowed outside-root singletons (auto temp dir,
// yolo) succeed without asking while multi-file batches still refuse them, and
// ask-write singletons are revalidated after askOutsideWrite.
func TestStageSingleOutsideAllowedRootSucceeds(t *testing.T) {
	root := t.TempDir()
	extra := t.TempDir()
	env := &Env{Root: root, Paths: allowedOutsideChecker{root: root, extra: extra}, Reads: NewReadTracker(), Trusted: true, Mode: "auto"}
	env.Ask = func(context.Context, Question) Answer {
		t.Fatal("an allowed outside root must not prompt on a singleton")
		return Deny
	}
	dst := filepath.Join(extra, "sub", "note.txt")
	r := stageRun(t, env, `return await tools.stageWrite({path:`+fmt.Sprintf("%q", dst)+`, content:"temp\n"});`)
	if r.IsError {
		t.Fatalf("allowed outside singleton failed: %s", r.Content)
	}
	if b, err := os.ReadFile(dst); err != nil || string(b) != "temp\n" {
		t.Fatalf("landed = %q / %v", b, err)
	}
	// A multi-file batch touching the outside root is still ineligible.
	r2 := stageRun(t, env,
		`await tools.stageWrite({path:"inside.txt", content:"in\n"});`+
			` await tools.stageWrite({path:`+fmt.Sprintf("%q", filepath.Join(extra, "b.txt"))+`, content:"out\n"}); return 2;`)
	if !r2.IsError || !strings.Contains(r2.Content, "outside the workdir") {
		t.Fatalf("batch touching outside root must stay ineligible: %s", r2.Content)
	}
}

func TestStageSingleAskWriteRevalidatesAfterApproval(t *testing.T) {
	root := t.TempDir()
	prompts := filepath.Join(t.TempDir(), "prompts")
	if err := os.MkdirAll(prompts, 0o755); err != nil {
		t.Fatal(err)
	}
	env := &Env{Root: root, Paths: askRootChecker{root, prompts}, Reads: NewReadTracker()}
	existing := filepath.Join(prompts, "existing.md")
	if err := os.WriteFile(existing, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rr := (readTool{}).Run(context.Background(), env, json.RawMessage(fmt.Sprintf(`{"path":%q}`, existing))); rr.IsError {
		t.Fatalf("read: %s", rr.Content)
	}
	// Delete the file while the approval prompt is open: revalidate after
	// askOutsideWrite must catch it and refuse to resurrect the deleted file.
	env.Ask = func(_ context.Context, _ Question) Answer {
		_ = os.Remove(existing)
		return AllowOnce
	}
	r := stageRun(t, env, `return await tools.stageEdit({path:`+fmt.Sprintf("%q", existing)+`, old_string:"one", new_string:"two"});`)
	if !r.IsError || !strings.Contains(r.Content, "disappeared") {
		t.Fatalf("deleted ask-write target must refuse instead of resurrecting: %s", r.Content)
	}
	if _, err := os.Stat(existing); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("deleted ask-write target was resurrected: %v", err)
	}
}

// Regression test for L-6: lookup, overlayRead, withinRoot, and revalidate use samePath.
func TestStageLookupAndOverlayUseSamePath(t *testing.T) {
	old := caseInsensitiveFS
	caseInsensitiveFS = true
	t.Cleanup(func() { caseInsensitiveFS = old })

	env, root := testEnv(t)
	lane := newStageLane(env, "stage")
	if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "Note.txt", "content": "v1\n"})); cerr != nil {
		t.Fatalf("stage 1: %v", cerr)
	}
	// On case-insensitive filesystems (macOS/Windows), a case variant must
	// deduplicate into the same target and hit overlayRead.
	if _, cerr := lane.stageWrite(laneArgs(t, map[string]any{"path": "note.txt", "content": "v2\n"})); cerr != nil {
		t.Fatalf("stage 2: %v", cerr)
	}
	if len(lane.targets) != 1 {
		t.Fatalf("targets = %d, want 1 deduplicated target", len(lane.targets))
	}
	rec, ok, cerr := lane.overlayRead(laneArgs(t, map[string]any{"path": "NOTE.TXT"}))
	if !ok || cerr != nil || !strings.Contains(string(rec), "v2") {
		t.Fatalf("overlayRead = ok:%v cerr:%v rec:%s", ok, cerr, rec)
	}
	// withinRoot must accept case-folded root prefixes too.
	if !lane.withinRoot(filepath.Join(strings.ToUpper(root), "Note.txt")) {
		t.Fatalf("withinRoot must match case-variant root on case-insensitive FS")
	}
	// revalidate must accept a target whose canonical path matches case-insensitively.
	lane.targets[0].path = filepath.Join(strings.ToUpper(root), "Note.txt")
	if err := lane.revalidate(lane.targets[0]); err != nil {
		t.Fatalf("revalidate rejected case-variant path on case-insensitive FS: %v", err)
	}
}

// relWithin's case-insensitive fallback must slice the original path by encoded
// prefix length, not by len(base): Unicode simple case folding changes byte
// length (İ 2→1, ẞ 3→2) and the old indexing could return garbage or panic.
func TestRelWithinCaseInsensitiveUnicodeFold(t *testing.T) {
	old := caseInsensitiveFS
	caseInsensitiveFS = true
	t.Cleanup(func() { caseInsensitiveFS = old })

	sep := string(filepath.Separator)
	base := sep + "İİİ"
	abs := sep + "iii" + sep + "x"
	rel, ok := relWithin(base, abs)
	if !ok || rel != "x" {
		t.Fatalf("relWithin(%q, %q) = %q/%v, want x/true", base, abs, rel, ok)
	}
}
