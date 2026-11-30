package tools

// The stage lane (§4.1, P2a): a program proposes file images through
// tools.stageWrite and tools.stageEdit. The host resolves every target under
// the live file policy before it opens anything, bounds the batch, and applies
// a single target through the ordinary guarded write path once the program
// returns successfully. Multi-target apply, its consent question, the journal
// and recovery are P2b: a batch of more than one target is refused by name and
// nothing is applied.
//
// The lane is the host's, not the guest's. A refusal latches the whole batch
// even when the program catches the exception, and no error path writes.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/codemode"
)

// The per-program bounds of §4.1 #2.
const (
	maxStageTargets  = 32
	maxStageFile     = 512 << 10 // per existing preimage and per desired image
	maxStageEdit     = 32 << 10  // edit text per target (this stage's old+new)
	maxStageEditSum  = 256 << 10 // edit text across the program
	maxStageRetained = 2 << 20   // combined pre+post images held for the batch
	maxStageContent  = 64 << 10  // proposed content returned per stage reply
)

// multiTargetRefusal is this build's one refusal for a multi-target batch:
// P2b owns consent, the aggregate question, the journal and recovery.
const multiTargetRefusal = "multi-target apply is not available in this build"

// openStageRead is the preimage read's safe-open seam: production uses the
// platform's non-blocking regular-file open, and a test injects a failure to
// prove an unreadable preimage refuses before anything is disclosed.
var openStageRead = codemode.OpenRegularFile

// stagedTarget is one file's pending image. Pre is the disk preimage captured
// at the first stage (nil, absent=true for a create); Post is what will land.
// Later stages compose on Post, never by reopening disk.
type stagedTarget struct {
	path     string // canonically resolved absolute path
	display  string // slash path the guest named, canonical when inside the root
	pre      []byte
	post     []byte
	absent   bool
	mode     fs.FileMode
	editText int
	ident    os.FileInfo
	outside  bool
}

// stageLane is one program's staged batch.
type stageLane struct {
	env     *Env
	lane    string
	targets []*stagedTarget
	failure string // latched; non-empty means the batch cannot commit
}

func newStageLane(env *Env, lane string) *stageLane {
	if lane == "" {
		lane = "stage"
	}
	return &stageLane{env: env, lane: lane}
}

// stageable enforces the lane before dispatch (§4): a live program never
// stages, and a program has one lane for its whole life.
func (s *stageLane) stageable() *codemode.CallError {
	if s.lane != "stage" {
		// A lane refusal is not a refused target: nothing was staged, and a
		// program that catches it and keeps reading is not a failed batch.
		return &codemode.CallError{Class: "refused", Message: fmt.Sprintf(
			"%s lane: file staging is available only in the stage lane; run the write in a separate stage program", s.lane)}
	}
	return nil
}

// latch records why the batch is non-committable and returns the refusal the
// guest sees. Only the first cause is kept: it is the program's own first
// mistake that explains the batch.
func (s *stageLane) latch(cerr *codemode.CallError) *codemode.CallError {
	if s.failure == "" {
		s.failure = cerr.Message
	}
	return cerr
}

// refuse latches and builds one refusal.
func (s *stageLane) refuse(class, format string, args ...any) *codemode.CallError {
	return s.latch(&codemode.CallError{Class: class, Message: fmt.Sprintf(format, args...)})
}

// resolve maps a guest path to its canonical target under the write policy
// before anything is opened: plan confinement first, then the jail, then the
// ask-write roots (an approvable new file is staged but still asks on apply).
// A symlink is refused rather than followed, so an alias cannot address a
// second identity.
func (s *stageLane) resolve(guestPath string) (abs string, outside bool, cerr *codemode.CallError) {
	if guestPath == "" {
		return "", false, s.refuse("invalid_args", "stage: path is required")
	}
	if s.env.Paths == nil {
		// An Env built without a file policy (a test, an embedder) has no
		// authority to resolve a write against: refuse instead of panicking
		// inside the guest import.
		return "", false, s.refuse("refused", "this session has no file policy; file staging is unavailable")
	}
	raw := guestPath
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(s.env.Root, raw)
	}
	if fi, err := os.Lstat(filepath.Clean(raw)); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return "", false, s.refuse("not_regular", "%s is a symbolic link; a stage target must be an ordinary file", guestPath)
	}
	abs, err := s.env.Paths.Resolve(guestPath, true)
	if s.env.Plan && (err != nil || !planAllows(s.env, abs)) {
		s.env.internalRefusal = true
		return "", false, s.refuse("refused", "%s", planWriteRefusal)
	}
	if err != nil {
		if ap, ok := s.env.Paths.(ApprovablePaths); ok {
			if a, ok := ap.Approvable(guestPath); ok {
				return a, true, nil
			}
		}
		return "", false, s.refuse("outside", "%v", err)
	}
	if fi, serr := os.Stat(abs); serr == nil && fi.IsDir() {
		return "", false, s.refuse("invalid_args", "%s is a directory", guestPath)
	}
	return abs, false, nil
}

// display renders the target's name the way the guest sees the workdir.
func (s *stageLane) display(abs string) string {
	if rel, err := filepath.Rel(s.env.Root, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return filepath.ToSlash(abs)
}

// lookup resolves guestPath and returns the entry it names: the existing
// staged entry when there is one (idx >= 0), or a freshly captured one (idx <
// 0). base is what a change composes on — an earlier staged image, or the disk
// preimage. needExisting refuses an absent target (an edit cannot create).
func (s *stageLane) lookup(guestPath string, needExisting bool) (*stagedTarget, int, []byte, *codemode.CallError) {
	abs, outside, cerr := s.resolve(guestPath)
	if cerr != nil {
		return nil, -1, nil, cerr
	}
	for i, t := range s.targets {
		if t.path == abs {
			// A restage composes on the overlay, in declaration order.
			cp := *t
			return &cp, i, t.post, nil
		}
	}
	t := &stagedTarget{path: abs, display: s.display(abs), absent: true, mode: 0o644, outside: outside}
	pre, mode, ident, hasPre, cerr := s.preimage(abs, outside, guestPath)
	if cerr != nil {
		return nil, -1, nil, cerr
	}
	t.pre, t.mode, t.ident, t.absent = pre, mode, ident, !hasPre
	if !hasPre {
		if needExisting {
			return nil, -1, nil, s.refuse("not_found", "%s does not exist (tools.stageEdit changes existing files; use tools.stageWrite to create one)", guestPath)
		}
		return t, -1, nil, nil
	}
	// A second spelling of the same filesystem object must not become a
	// second target: it would be applied twice against a stale preimage.
	for _, other := range s.targets {
		if other.ident != nil && ident != nil && os.SameFile(other.ident, ident) {
			return nil, -1, nil, s.refuse("refused", "%s is the same file as the already staged %s; stage each file once", guestPath, other.display)
		}
	}
	return t, -1, pre, nil
}

// preimage reads one target's disk state. An existing target must have had a
// successful tracked read of exactly these bytes; this read grants nothing. A
// missing file is absent, never an empty file. An unreadable, non-regular or
// binary preimage refuses here — before any consent could disclose it.
func (s *stageLane) preimage(abs string, outside bool, guestPath string) (pre []byte, mode fs.FileMode, ident os.FileInfo, hasPre bool, cerr *codemode.CallError) {
	if s.env.Reads == nil {
		return nil, 0, nil, false, s.refuse("refused", "this session has no read tracker; an existing file's version cannot be proved, so file staging is unavailable")
	}
	fi, err := os.Lstat(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, 0o644, nil, false, nil
	case err != nil:
		return nil, 0, nil, false, s.refuse("host", "%s: %v", guestPath, err)
	}
	if outside {
		return nil, 0, nil, false, s.refuse("refused",
			"%s exists outside the workdir; a stage target there needs a tracked read, which the workdir jail cannot give it", guestPath)
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, 0, nil, false, s.refuse("not_regular", "%s is not an ordinary file (%s); not staged", guestPath, fi.Mode().Type())
	}
	if fi.Size() > maxStageFile {
		return nil, 0, nil, false, s.refuse("budget", "%s is %d bytes; a staged file may hold at most %d KiB", guestPath, fi.Size(), maxStageFile>>10)
	}
	f, err := openStageRead(abs)
	if err != nil {
		return nil, 0, nil, false, s.refuse("refused", "%s cannot be read: %v", guestPath, err)
	}
	defer f.Close()
	dfi, err := f.Stat()
	if err != nil {
		return nil, 0, nil, false, s.refuse("host", "%s: %v", guestPath, err)
	}
	if !dfi.Mode().IsRegular() {
		return nil, 0, nil, false, s.refuse("not_regular", "%s is not a regular file (%s); not staged", guestPath, dfi.Mode().Type())
	}
	if !os.SameFile(fi, dfi) {
		return nil, 0, nil, false, s.refuse("changed", "%s changed between the check and the open; not staged", guestPath)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxStageFile+1))
	if err != nil {
		return nil, 0, nil, false, s.refuse("host", "%s: %v", guestPath, err)
	}
	if len(data) > maxStageFile {
		return nil, 0, nil, false, s.refuse("budget", "%s is larger than %d KiB; not staged", guestPath, maxStageFile>>10)
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return nil, 0, nil, false, s.refuse("refused", "%s is a binary file (NUL byte); not staged", guestPath)
	}
	if !utf8.Valid(data) {
		return nil, 0, nil, false, s.refuse("refused", "%s is not valid UTF-8; not staged", guestPath)
	}
	// The preimage this batch is based on must be the version the session
	// read: checked against the admitted bytes, never by reopening the path.
	if err := s.env.Reads.CheckBytes(abs, data); err != nil {
		return nil, 0, nil, false, s.refuse("refused", "%v", err)
	}
	return data, dfi.Mode().Perm(), dfi, true, nil
}

// audit re-checks the per-program bounds over the prospective set: a restage
// REPLACES the entry it supersedes, so its old numbers are dropped before the
// new ones are counted (the donor counted before replacement and re-added
// retained images; both are fixed here).
func (s *stageLane) audit(cand *stagedTarget, idx int) *codemode.CallError {
	n := len(s.targets)
	if idx < 0 {
		n++
	}
	if n > maxStageTargets {
		return s.refuse("budget", "a program may stage at most %d files, not %d", maxStageTargets, n)
	}
	if len(cand.post) > maxStageFile {
		return s.refuse("budget", "%s would be %d bytes; a staged file may hold at most %d KiB", cand.display, len(cand.post), maxStageFile>>10)
	}
	retained := len(cand.pre) + len(cand.post)
	editText := cand.editText
	for i, t := range s.targets {
		if i == idx {
			continue
		}
		retained += len(t.pre) + len(t.post)
		editText += t.editText
	}
	if retained > maxStageRetained {
		return s.refuse("budget", "the batch would retain %d bytes of images; the per-program limit is %d MiB", retained, maxStageRetained>>20)
	}
	if editText > maxStageEditSum {
		return s.refuse("budget", "the batch's edit text would be %d bytes; the per-program limit is %d KiB", editText, maxStageEditSum>>10)
	}
	return nil
}

// put stores the candidate: a restage replaces its entry in place, a new target
// appends in declaration order.
func (s *stageLane) put(cand *stagedTarget, idx int) {
	if idx >= 0 {
		s.targets[idx] = cand
		return
	}
	s.targets = append(s.targets, cand)
}

func decodeStageArgs(raw json.RawMessage, v any, name string) *codemode.CallError {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &codemode.CallError{Class: "invalid_args", Message: name + ": " + err.Error()}
	}
	return nil
}

// stageWrite stages a whole-file create or replace.
func (s *stageLane) stageWrite(raw json.RawMessage) (json.RawMessage, *codemode.CallError) {
	if cerr := s.stageable(); cerr != nil {
		return nil, cerr
	}
	var a struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if cerr := decodeStageArgs(raw, &a, "tools.stageWrite"); cerr != nil {
		return nil, s.latch(cerr)
	}
	if a.Path == "" {
		return nil, s.refuse("invalid_args", "tools.stageWrite requires a path")
	}
	post := []byte(a.Content)
	if len(post) > maxStageFile {
		return nil, s.refuse("budget", "tools.stageWrite %s: the content is %d bytes; a staged file may hold at most %d KiB", a.Path, len(post), maxStageFile>>10)
	}
	t, idx, _, cerr := s.lookup(a.Path, false)
	if cerr != nil {
		return nil, cerr
	}
	t.post = post
	t.editText = 0
	if cerr := s.audit(t, idx); cerr != nil {
		return nil, cerr
	}
	s.put(t, idx)
	return stageReply(t)
}

// stageEdit stages one exact edit against the disk preimage or an earlier
// staged image, using the ordinary edit matcher and encoding rules.
func (s *stageLane) stageEdit(raw json.RawMessage) (json.RawMessage, *codemode.CallError) {
	if cerr := s.stageable(); cerr != nil {
		return nil, cerr
	}
	var a struct {
		Path       string `json:"path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if cerr := decodeStageArgs(raw, &a, "tools.stageEdit"); cerr != nil {
		return nil, s.latch(cerr)
	}
	if a.Path == "" {
		return nil, s.refuse("invalid_args", "tools.stageEdit requires a path")
	}
	text := len(a.OldString) + len(a.NewString)
	if text > maxStageEdit {
		return nil, s.refuse("budget", "tools.stageEdit %s: the edit text is %d bytes; one target may hold at most %d KiB", a.Path, text, maxStageEdit>>10)
	}
	t, idx, base, cerr := s.lookup(a.Path, true)
	if cerr != nil {
		return nil, cerr
	}
	out, _, err := applyEdit(base, a.OldString, a.NewString, a.ReplaceAll)
	if err != nil {
		return nil, s.refuse("mismatch", "%s: %v", a.Path, err)
	}
	t.post = out
	t.editText = text
	if cerr := s.audit(t, idx); cerr != nil {
		return nil, cerr
	}
	s.put(t, idx)
	return stageReply(t)
}

// stageReply is the guest-facing result: the whole image's length and digest,
// and as much of the image as one encoded reply can carry, clipped on a UTF-8
// boundary. A clipped image is never presented as fully checked: truncated is
// true and the digest still describes every byte of the whole image.
func stageReply(t *stagedTarget) (json.RawMessage, *codemode.CallError) {
	sum := sha256.Sum256(t.post)
	body := t.post
	if len(body) > maxStageContent {
		body = []byte(codemode.ClipUTF8(string(body), maxStageContent))
	}
	truncated := len(body) < len(t.post)
	for {
		enc, err := json.Marshal(struct {
			Staged    bool   `json:"staged"`
			Path      string `json:"path"`
			Bytes     int    `json:"bytes"`
			SHA256    string `json:"sha256"`
			Content   string `json:"content"`
			Truncated bool   `json:"truncated"`
		}{true, t.display, len(t.post), hex.EncodeToString(sum[:]), string(body), truncated})
		if err != nil {
			return nil, &codemode.CallError{Class: "host", Message: "the stage result could not be encoded: " + err.Error()}
		}
		if len(enc) <= maxStageContent || len(body) == 0 {
			return enc, nil
		}
		// JSON escaping can inflate the window (a quote or newline costs two
		// bytes, a control byte six): shrink and try again, never split a rune.
		body = []byte(codemode.ClipUTF8(string(body), len(body)*9/10))
		truncated = true
	}
}

// overlayRead answers a read of a path the lane has staged: the proposed image,
// with the same rows and footer a disk read gives and no new disk stamp.
// ok=false means the request is not for a staged path and the disk read stands.
func (s *stageLane) overlayRead(raw json.RawMessage) (json.RawMessage, bool, *codemode.CallError) {
	var a struct {
		Path   string `json:"path"`
		Offset *int   `json:"offset"`
		Limit  *int   `json:"limit"`
	}
	if s.env.Paths == nil {
		return nil, false, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil || a.Path == "" {
		return nil, false, nil
	}
	abs, err := s.env.Paths.Resolve(a.Path, false)
	if err != nil {
		return nil, false, nil
	}
	for _, t := range s.targets {
		if t.path != abs {
			continue
		}
		offset, limit := 1, 400
		if a.Offset != nil {
			offset = *a.Offset
		}
		if a.Limit != nil {
			limit = *a.Limit
		}
		rec, cerr := codemode.ReadImage(a.Path, t.post, offset, limit)
		return rec, true, cerr
	}
	return nil, false, nil
}

// stageOutcome is what actually landed, for the outer tool result.
type stageOutcome struct {
	Path    string `json:"path"`
	Bytes   int    `json:"bytes"`
	SHA256  string `json:"sha256"`
	Created bool   `json:"created"`
}

// apply runs on successful program completion. This build commits exactly one
// target through the ordinary guarded write path — the same resolve/prepare/
// commit steps as write and edit — and refuses everything else without writing.
func (s *stageLane) apply(ctx context.Context) (*stageOutcome, *codemode.CallError) {
	// A refusal latches the batch even when the program caught it and even
	// when it staged nothing afterwards: a program must not read as a success
	// after a target was refused.
	if s.failure != "" {
		return nil, &codemode.CallError{Class: "refused", Message: "nothing was applied: the program's file batch cannot commit — " + s.failure}
	}
	if len(s.targets) == 0 {
		return nil, nil
	}
	if len(s.targets) > 1 {
		return nil, &codemode.CallError{Class: "refused", Message: fmt.Sprintf(
			"nothing was applied: %s — %d targets were staged (%s); stage one file per program",
			multiTargetRefusal, len(s.targets), s.paths())}
	}
	t := s.targets[0]
	abs := t.path
	if t.outside {
		var err error
		abs, err = askOutsideWrite(ctx, s.env, t.display, fmt.Errorf(
			"%s is outside the workdir %s; writes are confined to the workdir", t.display, s.env.Root))
		if err != nil {
			return nil, &codemode.CallError{Class: "refused", Message: err.Error()}
		}
	} else if s.env.Plan && !planAllows(s.env, abs) {
		s.env.internalRefusal = true
		return nil, &codemode.CallError{Class: "refused", Message: planWriteRefusal}
	}
	// Cancellation is checked before the effect: a program that was cancelled
	// or steered away must not land its target on the way out.
	if err := ctx.Err(); err != nil {
		return nil, &codemode.CallError{Class: "cancelled", Message: "cancelled before the staged target could be applied; nothing was written"}
	}
	w, err := prepareWrite(s.env, abs, t.post)
	if err != nil {
		return nil, &codemode.CallError{Class: "refused", Message: err.Error()}
	}
	if err := ctx.Err(); err != nil {
		return nil, &codemode.CallError{Class: "cancelled", Message: "cancelled before the staged target was written; nothing was applied"}
	}
	if err := w.commit(s.env); err != nil {
		return nil, &codemode.CallError{Class: "host", Message: err.Error()}
	}
	if s.env.Plan {
		s.env.PlanWrote = true
	} else if _, ok := skillRel(s.env, abs); !ok {
		// A skill write is not a code change (F9): it must not disarm the
		// failing-test protocol or the repeat counter.
		noteChange(s.env, abs)
	}
	sum := sha256.Sum256(t.post)
	return &stageOutcome{Path: t.display, Bytes: len(t.post), SHA256: hex.EncodeToString(sum[:]), Created: t.absent}, nil
}

// paths lists the staged targets in declaration order, for a refusal.
func (s *stageLane) paths() string {
	out := make([]string, len(s.targets))
	for i, t := range s.targets {
		out[i] = t.display
	}
	return strings.Join(out, ", ")
}
