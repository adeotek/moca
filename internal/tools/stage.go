package tools

// The stage lane (§4.1, P2a/P2b-1): a program proposes file images through
// tools.stageWrite and tools.stageEdit. The host resolves every target under
// the live file policy before it opens anything, bounds the batch, and applies
// the batch once the program returns successfully. A single target keeps the
// ordinary guarded write path. A batch of more than one target needs a trusted
// workspace and one aggregate question (ask/auto, interactive only), then
// revalidates the whole set after consent and again at each effect boundary and
// publishes each target in declaration order, verifying its postimage. It never
// claims cross-file atomicity or an automatic rollback. The crash journal
// (§4.2, P2b-2) is written through Env.Journal: begin is synced before the
// first change, a content-free intent precedes each effect, a record follows
// each verified landing, and a journal failure halts the batch instead of
// letting it write unrecorded effects. An outcome that cannot be verified is
// still reported as outcome_unknown rather than guessed.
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
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/codemode"
)

// The per-program bounds of §4.1 #2.
const (
	maxStageTargets  = 128
	maxStageFile     = 512 << 10 // per existing preimage and per desired image
	maxStageEdit     = 32 << 10  // edit text per target (this stage's old+new)
	maxStageEditSum  = 1 << 20   // edit text across the program
	maxStageRetained = 8 << 20   // combined pre+post images held for the batch
	maxStageContent  = 64 << 10  // proposed content returned per stage reply
)

// The batch's typed outcome and per-target row statuses (§4.1 #6). A result
// never invents a status it cannot prove: a target whose effect is ambiguous
// is outcome_unknown, never "not landed".
const (
	batchApplied   = "applied"
	batchPartial   = "partial"
	batchDiscarded = "discarded"
	batchUnknown   = "outcome_unknown"

	rowConfirmed  = "confirmed"
	rowNotStarted = "not_started"
	rowUnknown    = "unknown"
)

// stageIneligible is the class for a batch refused before any question: the
// workspace is untrusted, plan mode, an outside-root target, a protected path,
// a -p run with nobody to ask, or a manifest that cannot be represented
// faithfully. The message always names the singleton path.
const stageIneligible = "ineligible"

// stageSingletonHint closes every eligibility refusal: the same program shape
// is available one file at a time, through the ordinary single-target path.
const stageSingletonHint = "; stage one file per program — a single target keeps the ordinary write path and its own approval"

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
	needAsk  bool
	op       string // "create" | "replace" | "edit" — the last operation staged
	edits    int    // edits since the last whole-file stage
}

// stageLane is one program's staged batch.
type stageLane struct {
	env     *Env
	lane    string
	targets []*stagedTarget
	failure string // latched; non-empty means the batch cannot commit
	batch   *stageBatch
	landed  []stageOutcome // confirmed files, in the order they landed
	// singleStatus is the one target's outcome after applySingle ran:
	// rowConfirmed, rowNotStarted or rowUnknown. A singleton receipt derives
	// its prose and counts from it, exactly as a batch derives them from its
	// rows — "not applied" must never describe an unknown or a landed write.
	singleStatus string
	// journalIntent records that a target intent reached the crash journal:
	// Abort is only for a batch that never wrote an intent (its rows are all
	// not-started in the journal), so a discarded batch whose intent was
	// written keeps the evidence instead of retiring it.
	journalIntent bool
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

func relWithin(base, abs string) (string, bool) {
	if base == "" || abs == "" {
		return "", false
	}
	check := func(b, p string) (string, bool) {
		b = filepath.Clean(b)
		p = filepath.Clean(p)
		if rel, err := filepath.Rel(b, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return rel, true
		}
		if caseInsensitiveFS {
			lb, lp := strings.ToLower(b), strings.ToLower(p)
			if lp == lb {
				return ".", true
			}
			sep := string(filepath.Separator)
			if strings.HasSuffix(lb, sep) {
				if suffix, ok := foldPrefixSuffix(p, lb); ok {
					return suffix, true
				}
			} else if suffix, ok := foldPrefixSuffix(p, lb+sep); ok {
				return suffix, true
			}
		}
		return "", false
	}
	if rel, ok := check(base, abs); ok {
		return rel, true
	}
	if realBase, err := filepath.EvalSymlinks(base); err == nil && realBase != base {
		return check(realBase, abs)
	}
	return "", false
}

// foldPrefixSuffix reports p's suffix after prefixLower, matching the prefix
// case-insensitively while slicing the ORIGINAL p. Lowercasing can change byte
// length (U+0130 İ is 2 bytes and lowers to 1-byte i; U+1E9E ẞ is 3 → 2), so
// using len(b) on p would mis-slice or panic on Unicode paths.
func foldPrefixSuffix(p, prefixLower string) (string, bool) {
	matched := 0
	for i := 0; i < len(p) && matched < len(prefixLower); {
		r, size := utf8.DecodeRuneInString(p[i:])
		ls := strings.ToLower(string(r))
		if matched+len(ls) > len(prefixLower) || prefixLower[matched:matched+len(ls)] != ls {
			return "", false
		}
		matched += len(ls)
		i += size
		if matched == len(prefixLower) {
			return p[i:], true
		}
	}
	return "", false
}

func (s *stageLane) withinRoot(abs string) bool {
	_, ok := relWithin(s.env.Root, abs)
	return ok
}

// resolve maps a guest path to its canonical target under the write policy
// before anything is opened: plan confinement first, then the jail, then the
// ask-write roots (an approvable new file is staged but still asks on apply).
// A symlink is refused rather than followed, so an alias cannot address a
// second identity.
func (s *stageLane) resolve(guestPath string) (abs string, outside, needAsk bool, cerr *codemode.CallError) {
	if guestPath == "" {
		return "", false, false, s.refuse("invalid_args", "stage: path is required")
	}
	if s.env.Paths == nil {
		// An Env built without a file policy (a test, an embedder) has no
		// authority to resolve a write against: refuse instead of panicking
		// inside the guest import.
		return "", false, false, s.refuse("refused", "this session has no file policy; file staging is unavailable")
	}
	raw := guestPath
	if raw == "~" || strings.HasPrefix(raw, "~/") {
		if home, herr := os.UserHomeDir(); herr == nil {
			raw = filepath.Join(home, strings.TrimPrefix(raw, "~"))
		}
	}
	if !filepath.IsAbs(raw) {
		raw = filepath.Join(s.env.Root, raw)
	}
	if fi, err := os.Lstat(filepath.Clean(raw)); err == nil && fi.Mode()&fs.ModeSymlink != 0 {
		return "", false, false, s.refuse("not_regular", "%s is a symbolic link; a stage target must be an ordinary file", guestPath)
	}
	abs, err := s.env.Paths.Resolve(guestPath, true)
	if s.env.Plan && (err != nil || !planAllows(s.env, abs)) {
		s.env.internalRefusal = true
		return "", false, false, s.refuse("refused", "%s", planWriteRefusal)
	}
	if err != nil {
		if ap, ok := s.env.Paths.(ApprovablePaths); ok {
			if a, ok := ap.Approvable(guestPath); ok {
				if fi, serr := os.Stat(a); serr == nil && fi.IsDir() {
					return "", false, false, s.refuse("invalid_args", "%s is a directory", guestPath)
				}
				return a, true, true, nil
			}
		}
		return "", false, false, s.refuse("outside", "%v", err)
	}
	if fi, serr := os.Stat(abs); serr == nil && fi.IsDir() {
		return "", false, false, s.refuse("invalid_args", "%s is a directory", guestPath)
	}
	return abs, !s.withinRoot(abs), false, nil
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
	abs, outside, needAsk, cerr := s.resolve(guestPath)
	if cerr != nil {
		return nil, -1, nil, cerr
	}
	for i, t := range s.targets {
		if samePath(t.path, abs) {
			// A restage composes on the overlay, in declaration order.
			cp := *t
			return &cp, i, t.post, nil
		}
	}
	t := &stagedTarget{path: abs, display: s.display(abs), absent: true, mode: 0o644, outside: outside, needAsk: needAsk}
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
		// An existing ask-write target (the global prompt templates) keeps the
		// direct edit tool's authority: a successful tracked read of exactly
		// these bytes, then the write path's own outside-root question at
		// apply. The read guard below is the gate; the batch still refuses
		// every outside target before any question.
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
	t.edits = 0
	if t.absent {
		t.op = "create"
	} else {
		t.op = "replace"
	}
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
	t.op = "edit"
	t.edits++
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
		if !samePath(t.path, abs) {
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

// stageManifestEntry is one line of the immutable file manifest: the operation,
// the path the guest sees, and the whole proposed image's length and digest.
// The aggregate question, the result and the ACP permission detail are all
// rendered from this one slice.
type stageManifestEntry struct {
	Op     string `json:"op"`
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
	Absent bool   `json:"absent"`
	Edits  int    `json:"edits,omitempty"`
}

// stageTargetRow is what happened to one manifest entry. confirmed means the
// postimage was verified on disk; not_started means no effect was attempted for
// it; unknown means the effect may or may not have landed.
type stageTargetRow struct {
	Op      string `json:"op"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Bytes   int    `json:"bytes"`
	SHA256  string `json:"sha256"`
	Created bool   `json:"created,omitempty"`
}

// stageBatch is the outer result's aggregate: the outcome class, the counts and
// the same manifest the human was asked about. Atomic is always false — a
// multi-file stage is ordered per-target publication, never a transaction.
type stageBatch struct {
	Outcome   string               `json:"outcome"`
	Staged    int                  `json:"staged"`
	Applied   int                  `json:"applied"`
	Discarded int                  `json:"discarded"`
	Unknown   int                  `json:"unknown,omitempty"`
	Atomic    bool                 `json:"atomic"`
	Manifest  []stageManifestEntry `json:"manifest"`
	Targets   []stageTargetRow     `json:"targets"`
}

// stageOutcome is what actually landed, for the outer tool result.
type stageOutcome struct {
	Path    string `json:"path"`
	Bytes   int    `json:"bytes"`
	SHA256  string `json:"sha256"`
	Created bool   `json:"created"`
}

// manifest builds the immutable view of the batch in declaration order.
func (s *stageLane) manifest() []stageManifestEntry {
	out := make([]stageManifestEntry, 0, len(s.targets))
	for _, t := range s.targets {
		op := t.op
		if op == "" {
			op = "replace"
			if t.absent {
				op = "create"
			}
		}
		sum := sha256.Sum256(t.post)
		out = append(out, stageManifestEntry{
			Op: op, Path: t.display, Bytes: len(t.post), SHA256: hex.EncodeToString(sum[:]),
			Absent: t.absent, Edits: t.edits,
		})
	}
	return out
}

// batchDetail is the human manifest: every operation and every path, one line
// each, with the whole image's byte count and digest. A diff is deliberately
// omitted (it would be clipped, and clipping is what must never hide a target);
// the manifest itself is complete. No cross-file atomicity is claimed.
func (s *stageLane) batchDetail() string {
	m := s.manifest()
	var b strings.Builder
	fmt.Fprintf(&b, "multi-file stage: %d files change one at a time, in this order. Each file is re-checked after this approval and again immediately before it is written, and its postimage is verified on disk.\n", len(m))
	b.WriteString("No cross-file atomicity and no automatic rollback: if a later target fails, files already applied stay in place. No write is retried.\n")
	for _, e := range m {
		switch e.Op {
		case "create":
			fmt.Fprintf(&b, "- create %s (%d bytes, sha256:%s)\n", e.Path, e.Bytes, e.SHA256)
		case "edit":
			fmt.Fprintf(&b, "- edit %s (%d edits, %d bytes, sha256:%s)\n", e.Path, e.Edits, e.Bytes, e.SHA256)
		default:
			fmt.Fprintf(&b, "- replace %s (%d bytes, sha256:%s)\n", e.Path, e.Bytes, e.SHA256)
		}
	}
	fmt.Fprintf(&b, "Allow once to apply all %d files; deny applies none.", len(m))
	return b.String()
}

// newBatch starts every row at not_started: until a postimage is verified on
// disk, nothing is claimed to have landed.
func (s *stageLane) newBatch() *stageBatch {
	m := s.manifest()
	b := &stageBatch{Outcome: batchDiscarded, Staged: len(m), Atomic: false, Manifest: m,
		Targets: make([]stageTargetRow, len(m))}
	for i, e := range m {
		b.Targets[i] = stageTargetRow{Op: e.Op, Path: e.Path, Status: rowNotStarted, Bytes: e.Bytes, SHA256: e.SHA256}
	}
	b.sync()
	return b
}

// sync recomputes the aggregate from the rows: confirmed / not_started / unknown
// are the only inputs, so the counts can never disagree with the rows.
func (b *stageBatch) sync() {
	applied, discarded, unknown := 0, 0, 0
	for _, r := range b.Targets {
		switch r.Status {
		case rowConfirmed:
			applied++
		case rowNotStarted:
			discarded++
		case rowUnknown:
			unknown++
		}
	}
	b.Applied, b.Discarded, b.Unknown = applied, discarded, unknown
	switch {
	case applied == b.Staged:
		b.Outcome = batchApplied
	case unknown > 0:
		b.Outcome = batchUnknown
	case applied > 0:
		b.Outcome = batchPartial
	default:
		b.Outcome = batchDiscarded
	}
}

// syncMode is the live permission mode the batch reads. An Env built by hand
// without a mode is treated as ask: the safest reading, never yolo.
func (s *stageLane) syncMode() string {
	if s.env.Mode == "" {
		return "ask"
	}
	return s.env.Mode
}

// ineligible refuses a multi-file batch before any question and names the
// singleton path in the same message.
func (s *stageLane) ineligible(format string, args ...any) *codemode.CallError {
	return s.latch(&codemode.CallError{Class: stageIneligible,
		Message: fmt.Sprintf(format, args...) + stageSingletonHint})
}

// batchEligible applies §4.1 #4 before anything is asked: a trusted workspace,
// plan off, only admitted relative targets inside the workdir, protected paths
// refused by the donor's narrower rules on top of the direct tools' checks, an
// existing parent that is an ordinary directory, a manifest a human can read,
// and someone able to answer a question (ask/auto). Trusted yolo needs no
// question but runs every other check.
func (s *stageLane) batchEligible() *codemode.CallError {
	if s.env.Plan {
		s.env.internalRefusal = true
		return s.ineligible("plan mode does not apply a multi-file stage")
	}
	// A required-but-unavailable journal is checked before the question: asking
	// a human to approve a batch that could never be journaled spends their
	// attention on a refusal, not a decision.
	if s.env.Journal == nil && s.env.JournalRequired {
		return s.latch(&codemode.CallError{Class: "refused",
			Message: "the crash journal could not be opened with verified exclusive ownership, so a multi-file stage cannot commit; nothing was asked and nothing was written (" + JournalRemedy + ")"})
	}
	// A -p run is reported first when it cannot ask: "-p is untrusted by
	// construction" in ask/auto, and that is the actionable fact, not the trust
	// state it implies.
	if s.syncMode() != "yolo" && s.env.Headless {
		return s.ineligible("this is a -p run: a multi-file stage needs one approval question and there is no one to ask; run without -p")
	}
	if !s.env.Trusted {
		return s.ineligible("a multi-file stage needs a trusted workspace")
	}
	for _, t := range s.targets {
		if t.outside {
			return s.ineligible("%s is outside the workdir; a multi-file stage may only change files inside it", t.display)
		}
		if why := s.protected(t); why != "" {
			return s.ineligible("%s is a protected path (%s); a multi-file stage may not change it", t.display, why)
		}
		if !manifestSafe(t.display) {
			return s.ineligible("%s cannot be shown faithfully in a batch manifest (a control character in the path); split the batch", t.display)
		}
		if err := s.checkParents(t.path); err != nil {
			return s.ineligible("%s: %v", t.display, err)
		}
	}
	if s.syncMode() == "yolo" {
		return nil
	}
	if s.env.Ask == nil {
		return s.ineligible("this session has no approval channel for a multi-file stage")
	}
	return nil
}

// protected applies the donor's narrower protected-path rules to one target:
// no dot path component (bar a final .env example), never .git or .moca, no
// credential name and no repository instruction file. On top of them sit the
// session's private skill directory and moca's own config file. These rules are
// batch-only on purpose: a singleton keeps the direct tools' authority, so
// staging AGENTS.md alone is still an ordinary write.
func (s *stageLane) protected(t *stagedTarget) string {
	if s.env.SkillDir != "" {
		if _, ok := skillRel(s.env, t.path); ok {
			return "the project's private skill directory"
		}
	}
	if s.env.ConfigFile != "" {
		if cfg, err := s.env.Paths.Resolve(s.env.ConfigFile, false); err == nil && samePath(cfg, t.path) {
			return "moca's own config file"
		}
	}
	rel := t.display
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		if part == "" || part == "." || part == ".." {
			return "a non-canonical path"
		}
		if strings.HasPrefix(part, ".") {
			if i == len(parts)-1 && stageEnvExample(part) {
				continue
			}
			return "a dot path component"
		}
		lower := strings.ToLower(part)
		if lower == ".git" || lower == ".moca" {
			return lower + " is not editable"
		}
		if stageCredentialName(lower) {
			return "a credential file name"
		}
		if stageRepoInstruction(lower) {
			return "a repository instruction file"
		}
	}
	return ""
}

// stageEnvExample is the one dot-component exemption: a final component that
// starts with ".env" and ends in an admitted example suffix.
func stageEnvExample(base string) bool {
	b := strings.ToLower(base)
	if !strings.HasPrefix(b, ".env") {
		return false
	}
	for _, suf := range []string{".example", ".sample", ".template"} {
		if strings.HasSuffix(b, suf) {
			return true
		}
	}
	return false
}

func stageCredentialName(lower string) bool {
	if strings.HasPrefix(lower, ".env") {
		return !stageEnvExample(lower)
	}
	switch lower {
	case "auth.json", "credentials.json", "id_rsa", "id_ed25519":
		return true
	}
	return strings.HasSuffix(lower, ".key") || strings.HasSuffix(lower, ".pem") ||
		strings.HasSuffix(lower, ".p12") || strings.HasSuffix(lower, ".pfx")
}

func stageRepoInstruction(lower string) bool {
	switch lower {
	case "agents.md", "claude.md", ".cursorrules", "skill.md", ".windsurfrules":
		return true
	}
	return false
}

// manifestSafe reports whether the path can be put on one manifest line without
// ambiguity. A control byte (a newline above all) would break the human view, so
// that batch refuses and asks the caller to split it.
func manifestSafe(p string) bool {
	if p == "" || !utf8.ValidString(p) {
		return false
	}
	for _, r := range p {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// checkParents refuses a target outside the workdir or whose existing parent is
// not an ordinary directory (a symlink or a file). Used for multi-file batches.
func (s *stageLane) checkParents(abs string) error {
	return s.checkParentsFor(abs, false)
}

// checkParentsFor validates existing parent components for abs. When
// allowOutside is false, abs must lie inside s.env.Root; when true (an allowed
// outside-root singleton such as auto temp roots, yolo, or ask-write), parents
// are validated under the deepest matching root or at the deepest existing
// ancestor.
func (s *stageLane) checkParentsFor(abs string, allowOutside bool) error {
	if s.withinRoot(abs) {
		return checkParentsWithin(s.env.Root, abs)
	}
	if !allowOutside {
		return errors.New("is outside the workdir")
	}
	if rr, ok := s.env.Paths.(ReadRoots); ok {
		best := ""
		for _, r := range rr.ReadRoots() {
			if r == "" {
				continue
			}
			rel, ok := relWithin(r, abs)
			if !ok || rel == "." {
				continue
			}
			if len(r) > len(best) {
				best = r
			}
		}
		if best != "" {
			return checkParentsWithin(best, abs)
		}
	}
	// No matching declared root (e.g. yolo mode or a minimal PathChecker):
	// verify the deepest existing parent directory is an ordinary directory
	// and has no symbolic link in its ancestor chain.
	cur := filepath.Dir(abs)
	for {
		fi, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			parent := filepath.Dir(cur)
			if parent == cur {
				return nil
			}
			cur = parent
			continue
		}
		if err != nil {
			return err
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("parent %s is a symbolic link", filepath.Base(cur))
		}
		if !fi.IsDir() {
			return fmt.Errorf("parent %s is not a directory", filepath.Base(cur))
		}
		if real, rerr := filepath.EvalSymlinks(cur); rerr == nil && !samePath(real, cur) {
			return fmt.Errorf("parent %s traverses a symbolic link", filepath.Base(cur))
		}
		return nil
	}
}

func checkParentsWithin(base, abs string) error {
	rel, ok := relWithin(base, abs)
	if !ok {
		return errors.New("is outside the workdir")
	}
	dir := filepath.Dir(rel)
	if dir == "." {
		return nil
	}
	cur := base
	if realBase, err := filepath.EvalSymlinks(base); err == nil && realBase != base {
		if _, ok := relWithin(realBase, abs); ok {
			cur = realBase
		}
	}
	for _, part := range strings.Split(dir, string(filepath.Separator)) {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if fi.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("parent %s is a symbolic link", part)
		}
		if !fi.IsDir() {
			return fmt.Errorf("parent %s is not a directory", part)
		}
	}
	return nil
}

// revalidate checks one target against the live policy and the disk: identity,
// version or absence, parents, the read guard. It runs before the question, again
// over the whole set after consent, and again immediately before each effect.
func (s *stageLane) revalidate(t *stagedTarget) error {
	if s.env.Paths == nil || s.env.Reads == nil {
		return errors.New("this session has no file policy")
	}
	var abs string
	if t.needAsk {
		ap, ok := s.env.Paths.(ApprovablePaths)
		if !ok {
			return errors.New("is no longer approvable under the file policy")
		}
		var aok bool
		abs, aok = ap.Approvable(t.display)
		if !aok {
			return errors.New("is no longer approvable under the file policy")
		}
	} else {
		var err error
		abs, err = s.env.Paths.Resolve(t.display, true)
		if err != nil {
			return fmt.Errorf("is no longer resolvable under the workdir policy: %v", err)
		}
	}
	if !samePath(abs, t.path) {
		return errors.New("resolves to a different file now")
	}
	if err := s.checkParentsFor(t.path, t.outside); err != nil {
		return err
	}
	fi, err := os.Lstat(t.path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if !t.absent {
			return errors.New("disappeared from disk after it was staged")
		}
		return nil
	case err != nil:
		return err
	}
	if t.absent {
		return errors.New("appeared on disk while the batch waited; nothing there was overwritten")
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return fmt.Errorf("is no longer an ordinary file (%s)", fi.Mode().Type())
	}
	if t.ident != nil && !os.SameFile(t.ident, fi) {
		return errors.New("was replaced by another file after it was staged")
	}
	data, _, err := readAdmittedStage(t.path, maxStageFile)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, t.pre) {
		return errors.New("changed on disk after it was staged")
	}
	if err := s.env.Reads.CheckBytes(t.path, data); err != nil {
		return err
	}
	return nil
}

// readAdmittedStage reads through the lane's safe-open seam and proves the
// descriptor is the regular file the Lstat admitted before reading a byte.
func readAdmittedStage(abs string, limit int) ([]byte, os.FileInfo, error) {
	fi, err := os.Lstat(abs)
	if err != nil {
		return nil, nil, err
	}
	if fi.Mode()&fs.ModeSymlink != 0 || !fi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("is not an ordinary file (%s)", fi.Mode().Type())
	}
	f, err := openStageRead(abs)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	dfi, err := f.Stat()
	if err != nil {
		return nil, nil, err
	}
	if !dfi.Mode().IsRegular() {
		return nil, nil, fmt.Errorf("is not a regular file (%s)", dfi.Mode().Type())
	}
	if !os.SameFile(fi, dfi) {
		return nil, nil, errors.New("changed between the check and the open")
	}
	data, err := io.ReadAll(io.LimitReader(f, int64(limit)+1))
	if err != nil {
		return nil, nil, err
	}
	if len(data) > limit {
		return nil, nil, fmt.Errorf("grew past %d bytes", limit)
	}
	return data, dfi, nil
}

// verifyPost is the postimage check: the file on disk is exactly the staged
// bytes, read through the same admitted descriptor. Hashing the staged buffer is
// not verification.
func verifyPost(t *stagedTarget) error {
	data, _, err := readAdmittedStage(t.path, maxStageFile)
	if err != nil {
		return err
	}
	if !bytes.Equal(data, t.post) {
		return errors.New("the file on disk is not the staged image")
	}
	return nil
}

// validateAll re-checks the whole set before the question and again after
// consent. A stale target refuses the batch before a single effect; the guard
// rules of the direct edit tool apply to edit targets.
func (s *stageLane) validateAll() *codemode.CallError {
	for _, t := range s.targets {
		if err := s.revalidate(t); err != nil {
			return s.latch(&codemode.CallError{Class: "changed",
				Message: fmt.Sprintf("%s: %v; the batch was not applied and nothing was written", t.display, err)})
		}
	}
	if s.hasEdit() {
		if msg := investigationRefusal(s.env); msg != "" {
			s.env.internalRefusal = true
			return s.latch(&codemode.CallError{Class: "refused",
				Message: msg + " — a multi-file stage is refused while this applies; stage one file per program"})
		}
	}
	return nil
}

func (s *stageLane) hasEdit() bool {
	for _, t := range s.targets {
		if t.op == "edit" {
			return true
		}
	}
	return false
}

// confirm books one verified landing immediately: the row, the landed image and
// the run's change counters. A later failure never rewrites this row.
func (s *stageLane) confirm(i int, t *stagedTarget) {
	s.batch.Targets[i].Status = rowConfirmed
	if t.absent {
		s.batch.Targets[i].Created = true
	}
	sum := sha256.Sum256(t.post)
	s.landed = append(s.landed, stageOutcome{Path: t.display, Bytes: len(t.post),
		SHA256: hex.EncodeToString(sum[:]), Created: t.absent})
	if s.env.Plan {
		s.env.PlanWrote = true
	} else if _, ok := skillRel(s.env, t.path); !ok {
		noteChange(s.env, t.path)
	}
}

// stageOp is the manifest's operation word for one target.
func stageOp(t *stagedTarget) string {
	if t.op != "" {
		return t.op
	}
	if t.absent {
		return "create"
	}
	return "replace"
}

// sumHex is a whole image's digest for the journal.
func sumHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// journalTarget is the journal's description of one target: the operation, the
// display path, the absence marker, the whole proposed image's length/digest
// and the preimage's digest ("" when absent).
func journalTarget(t *stagedTarget) JournalTarget {
	tg := JournalTarget{Op: stageOp(t), Path: t.display, Absent: t.absent, Bytes: len(t.post), SHA256: sumHex(t.post)}
	if !t.absent {
		tg.Pre = sumHex(t.pre)
	}
	return tg
}

// journalTargets is the begin record's immutable manifest, in declaration
// order.
func (s *stageLane) journalTargets() []JournalTarget {
	out := make([]JournalTarget, 0, len(s.targets))
	for _, t := range s.targets {
		out = append(out, journalTarget(t))
	}
	return out
}

// beginJournal syncs the batch's begin record before the first change. A
// journal that is required by the session but could not be opened refuses the
// batch here: nothing has been written, and an unlocked journal is never a
// fallback (P2b-2's fail-closed rule).
func (s *stageLane) beginJournal() *codemode.CallError {
	if s.env.Journal == nil {
		if s.env.JournalRequired {
			return s.latch(&codemode.CallError{Class: "refused",
				Message: "the crash journal could not be opened (verified exclusive ownership was not available); nothing was written (" + JournalRemedy + ")"})
		}
		return nil
	}
	if err := s.env.Journal.Begin(JournalBatch{Targets: s.journalTargets()}); err != nil {
		return s.latch(&codemode.CallError{Class: "refused",
			Message: "the crash journal could not record this batch before its first change (" + err.Error() + "); nothing was written (" + journalRefusalRemedy(err) + ")"})
	}
	return nil
}

// intentJournal syncs a content-free intent before this target's effect: a
// crash after the disk change and before the matching record is then an
// unknown outcome, never "untouched".
func (s *stageLane) intentJournal(t *stagedTarget) *codemode.CallError {
	if s.env.Journal == nil {
		return nil
	}
	if err := s.env.Journal.Intent(journalTarget(t)); err != nil {
		return &codemode.CallError{Class: "host",
			Message: fmt.Sprintf("%s was not started (its journal intent could not be recorded: %v)", t.display, err)}
	}
	s.journalIntent = true
	return nil
}

// landedJournal records a target whose postimage verified on disk. It is
// called after the row is confirmed: a failure here never rewrites the row.
func (s *stageLane) landedJournal(t *stagedTarget) error {
	if s.env.Journal == nil {
		return nil
	}
	return s.env.Journal.Landed(journalTarget(t))
}

// noteLanded records that a target's bytes are on disk and verified, so any
// receipt rendered after a later failure reports the file as landed instead of
// discarded. The disk is the fact: it is noted even when the journal record
// cannot be written.
func (s *stageLane) noteLanded(t *stagedTarget) {
	for _, o := range s.landed {
		if o.Path == t.display {
			return
		}
	}
	sum := sha256.Sum256(t.post)
	s.landed = append(s.landed, stageOutcome{Path: t.display, Bytes: len(t.post),
		SHA256: hex.EncodeToString(sum[:]), Created: t.absent})
}

// classifyAfterError decides what a failed commit actually did: the postimage
// verifies (the write landed and a later step failed), the preimage/absence is
// still there (nothing was written), or it is ambiguous. Ambiguity is
// outcome_unknown, never "untouched".
func (s *stageLane) classifyAfterError(t *stagedTarget, commitErr error) string {
	// An exclusive create (O_CREATE|O_EXCL) that failed with ErrExist never
	// created or modified the file.
	if t.absent && errors.Is(commitErr, fs.ErrExist) {
		return rowNotStarted
	}
	if err := verifyPost(t); err == nil {
		return rowConfirmed
	}
	cur, _, err := readAdmittedStage(t.path, maxStageFile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) && t.absent {
			return rowNotStarted
		}
		return rowUnknown
	}
	if t.absent {
		// The target was absent before commitCreate and now exists on disk
		// (even if 0 bytes): disk was mutated, so the outcome is unknown.
		return rowUnknown
	}
	if bytes.Equal(cur, t.pre) {
		return rowNotStarted
	}
	return rowUnknown
}

// stop turns the current rows into the typed failure the outer result carries.
// The message is factual: how many landed, which target stopped the batch, that
// there is no rollback and no retry.
func (s *stageLane) stop(class, why string) *codemode.CallError {
	s.batch.sync()
	if s.env.Journal != nil && s.batch.Outcome == batchDiscarded && !s.journalIntent {
		// Nothing landed, no target's outcome is unknown, and no target intent
		// was ever recorded: the journal's terminal record says so, so a crash
		// before the result is appended leaves no ambiguous evidence. A batch
		// that did record an intent keeps its evidence (the derived row is
		// unknown, never silently untouched).
		_ = s.env.Journal.Abort(why)
	}
	var msg string
	switch s.batch.Outcome {
	case batchApplied:
		// Every postimage verified: a later step of the last target (its
		// snapshot record, for example) failed, but the bytes are on disk.
		// That is a failed receipt, not a failed write — and never a rollback.
		msg = fmt.Sprintf("all %d staged files landed, but %s failed after the bytes were written; no rollback was attempted and no write will be retried", s.batch.Staged, why)
	case batchPartial:
		msg = fmt.Sprintf("%d of %d staged files landed; the batch stopped at %s. The remaining files were not started. No rollback was attempted and no write will be retried", s.batch.Applied, s.batch.Staged, why)
	case batchUnknown:
		class = batchUnknown
		msg = fmt.Sprintf("%s: the outcome is unknown, so check the disk before anything else. %d of %d staged files are confirmed landed; no rollback was attempted and no write will be retried", why, s.batch.Applied, s.batch.Staged)
	default:
		msg = fmt.Sprintf("nothing was applied: %s", why)
	}
	return s.latch(&codemode.CallError{Class: class, Message: msg})
}

// stageCause names an admission-barrier cause for a stage refusal (§4.2): the
// batch stops where it is, and the message says which fact stopped it.
func stageCause(cause string) string {
	if cause == InterruptSteer {
		return "the user sent a message, so no new work was started"
	}
	return "the run was cancelled, so no new work was started"
}

// applyBatch is §4.1 #5's commit boundary: preflight the complete set, one
// aggregate question for the immutable manifest, the same preflight again after
// consent, then ordered per-target publication with a revalidation and a
// verified postimage at every effect boundary. A failure stops the batch where
// it is and reports the confirmed prefix; nothing is rolled back or retried.
func (s *stageLane) applyBatch(ctx context.Context) ([]stageOutcome, *stageBatch, *codemode.CallError) {
	s.batch = s.newBatch()
	if cerr := s.batchEligible(); cerr != nil {
		return nil, s.batch, cerr
	}
	if cerr := s.validateAll(); cerr != nil {
		return nil, s.batch, cerr
	}
	// Before consent: a steered or cancelled run asks nobody and writes
	// nothing (§4.2).
	if cause := Interrupted(ctx, s.env); cause != "" {
		return nil, s.batch, s.latch(&codemode.CallError{Class: "cancelled",
			Message: stageCause(cause) + " before the batch's approval was requested; nothing was written"})
	}
	if s.syncMode() != "yolo" {
		// Exactly one question for the whole immutable manifest: no session or
		// always answer, so an approval covers this batch only. Eligibility has
		// already proved there is an interactive asker.
		q := Question{Kind: "changeset", Subject: fmt.Sprintf("%d files", len(s.targets)),
			Detail: s.batchDetail(), CanAlways: false, NoSession: true}
		if !s.env.Ask(ctx, q).Allows() {
			return nil, s.batch, s.latch(&codemode.CallError{Class: "refused",
				Message: fmt.Sprintf("the multi-file stage was denied; none of the %d files was applied", len(s.targets))})
		}
	}
	// After the answer and before the first effect: an approval does not
	// outlive the run it was asked for. A message that arrived while the
	// question was open stops the batch here.
	if cause := Interrupted(ctx, s.env); cause != "" {
		return nil, s.batch, s.latch(&codemode.CallError{Class: "cancelled",
			Message: stageCause(cause) + " after the approval; nothing was written"})
	}
	// The approval covered the images the human saw, so the whole set is
	// revalidated after the answer before the first effect.
	if cerr := s.validateAll(); cerr != nil {
		return nil, s.batch, cerr
	}
	// The journal's begin must be durable before the first change; a refusal
	// here means no file was touched.
	if cerr := s.beginJournal(); cerr != nil {
		return nil, s.batch, cerr
	}
	for i, t := range s.targets {
		// Before each file commit: the barrier again at the effect boundary,
		// so a message queued after the last confirmed target stops the
		// suffix instead of landing one more file.
		if cause := Interrupted(ctx, s.env); cause != "" {
			return s.landed, s.batch, s.stop("cancelled", fmt.Sprintf("%s before %s was written", stageCause(cause), t.display))
		}
		// The effect boundary: identity, version/absence, parents and the read
		// guard again, immediately before this target's publication.
		if err := s.revalidate(t); err != nil {
			return s.landed, s.batch, s.stop("changed", fmt.Sprintf("%s was not started (%v)", t.display, err))
		}
		w, err := prepareWrite(s.env, t.path, t.post)
		if err != nil {
			return s.landed, s.batch, s.stop("refused", fmt.Sprintf("%s was not started (%v)", t.display, err))
		}
		if cerr := s.intentJournal(t); cerr != nil {
			return s.landed, s.batch, s.stop("host", cerr.Message)
		}
		if t.absent {
			err = w.commitCreate(s.env) // O_EXCL: a file that appeared is not replaced
		} else {
			err = w.commit(s.env)
		}
		if err != nil {
			status := s.classifyAfterError(t, err)
			s.batch.Targets[i].Status = status
			if status == rowConfirmed {
				s.confirm(i, t)
			}
			return s.landed, s.batch, s.stop("host", fmt.Sprintf("%s failed to commit: %v", t.display, err))
		}
		if err := verifyPost(t); err != nil {
			s.batch.Targets[i].Status = rowUnknown
			return s.landed, s.batch, s.stop("host", fmt.Sprintf("%s was written but its postimage could not be verified (%v)", t.display, err))
		}
		s.confirm(i, t)
		if err := s.landedJournal(t); err != nil {
			s.batch.sync()
			return s.landed, s.batch, s.stop("host", fmt.Sprintf("%s landed but its journal record could not be written (%v)", t.display, err))
		}
		s.batch.sync()
	}
	s.batch.sync()
	return s.landed, s.batch, nil
}

// applySingle is the single-target path: the ordinary guarded write with its
// snapshot, mode preservation and plan/skill authority — plus the same commit
// boundary the batch gets. A singleton is not an escape hatch: an edit target
// passes the failing-test investigation guard the direct edit tool enforces,
// the captured identity/absence and the parents are revalidated before the
// effect, an absent target is created exclusively, and the postimage is
// verified before the journal records `landed` or the receipt reports the
// staged digest.
func (s *stageLane) applySingle(ctx context.Context) (*stageOutcome, *codemode.CallError) {
	t := s.targets[0]
	s.singleStatus = rowNotStarted
	abs := t.path
	if !t.needAsk && s.env.Plan && !planAllows(s.env, abs) {
		s.env.internalRefusal = true
		return nil, &codemode.CallError{Class: "refused", Message: planWriteRefusal}
	}
	// Preflight checks run BEFORE any interactive consent prompt so a steered,
	// cancelled, uninvestigated, stale, or unjournalable write asks nobody.
	if cause := Interrupted(ctx, s.env); cause != "" {
		return nil, &codemode.CallError{Class: "cancelled", Message: stageCause(cause) + " before the staged target could be applied; nothing was written"}
	}
	if t.op == "edit" {
		if msg := investigationRefusal(s.env); msg != "" {
			s.env.internalRefusal = true
			return nil, &codemode.CallError{Class: "refused", Message: msg}
		}
	}
	if err := s.revalidate(t); err != nil {
		return nil, &codemode.CallError{Class: "changed",
			Message: fmt.Sprintf("%s was not applied (%v); nothing was written", t.display, err)}
	}
	if s.env.Journal == nil && s.env.JournalRequired {
		return nil, &codemode.CallError{Class: "refused",
			Message: fmt.Sprintf("the crash journal is unavailable before applying %s; nothing was written (%s)", t.display, JournalRemedy)}
	}
	if t.needAsk {
		var err error
		abs, err = askOutsideWrite(ctx, s.env, t.display, fmt.Errorf(
			"%s is outside the workdir %s; writes are confined to the workdir", t.display, s.env.Root))
		if err != nil {
			return nil, &codemode.CallError{Class: "refused", Message: err.Error()}
		}
		if !samePath(abs, t.path) {
			return nil, &codemode.CallError{Class: "changed",
				Message: fmt.Sprintf("%s was not applied (resolves to a different file now); nothing was written", t.display)}
		}
	}
	// Re-check barrier and revalidate after any consent wait: a target
	// changed while the prompt was open must not be overwritten.
	if cause := Interrupted(ctx, s.env); cause != "" {
		return nil, &codemode.CallError{Class: "cancelled", Message: stageCause(cause) + " before the staged target could be applied; nothing was written"}
	}
	if err := s.revalidate(t); err != nil {
		return nil, &codemode.CallError{Class: "changed",
			Message: fmt.Sprintf("%s was not applied (%v); nothing was written", t.display, err)}
	}
	w, err := prepareWrite(s.env, abs, t.post)
	if err != nil {
		return nil, &codemode.CallError{Class: "refused", Message: err.Error()}
	}
	if cause := Interrupted(ctx, s.env); cause != "" {
		return nil, &codemode.CallError{Class: "cancelled", Message: stageCause(cause) + " before the staged target was written; nothing was applied"}
	}
	// The last check before the bytes: the same boundary the batch enforces
	// immediately before each commit.
	if err := s.revalidate(t); err != nil {
		return nil, &codemode.CallError{Class: "changed",
			Message: fmt.Sprintf("%s was not applied (%v); nothing was written", t.display, err)}
	}
	// A singleton is journaled too: preserving the ordinary permission and
	// undo semantics does not remove the need to explain a crash after
	// publication. Begin and the content-free intent return before the write.
	if cerr := s.beginJournal(); cerr != nil {
		return nil, cerr
	}
	if cerr := s.intentJournal(t); cerr != nil {
		if s.env.Journal != nil {
			_ = s.env.Journal.Abort("intent failed")
		}
		return nil, cerr
	}
	if t.absent {
		err = w.commitCreate(s.env) // O_EXCL: a file that appeared is not replaced
	} else {
		err = w.commit(s.env)
	}
	if err != nil {
		switch s.classifyAfterError(t, err) {
		case rowConfirmed:
			s.singleStatus = rowConfirmed
			// The bytes are on disk and verified: record the fact even
			// though a later step of the write failed.
			if jerr := s.landedJournal(t); jerr != nil {
				slog.Debug("stage: landed file could not be journaled", "path", t.display, "err", jerr)
			}
			s.noteLanded(t)
			return nil, &codemode.CallError{Class: "host",
				Message: fmt.Sprintf("%s landed (its postimage verifies) but the write reported an error after the bytes were written (%v); no rollback was attempted and no write will be retried", t.display, err)}
		case rowNotStarted:
			return nil, &codemode.CallError{Class: "host",
				Message: fmt.Sprintf("%s was not started (%v); nothing was written", t.display, err)}
		default:
			s.singleStatus = rowUnknown
			return nil, &codemode.CallError{Class: "outcome_unknown",
				Message: fmt.Sprintf("%s may have been written (%v): the outcome is unknown, so check the disk before anything else; no retry", t.display, err)}
		}
	}
	if err := verifyPost(t); err != nil {
		s.singleStatus = rowUnknown
		// The intent stays in the journal: a resume reports the target as
		// unknown rather than claiming it untouched.
		return nil, &codemode.CallError{Class: "outcome_unknown",
			Message: fmt.Sprintf("%s was written but its postimage could not be verified (%v): the outcome is unknown, so check the disk before anything else; no retry", t.display, err)}
	}
	if err := s.landedJournal(t); err != nil {
		// The bytes landed and this result must still say so; the journal keeps
		// the intent, so a resume that finds no committed result reports the
		// outcome as unknown instead of replaying the write.
		slog.Debug("stage: landed file could not be journaled", "path", t.display, "err", err)
	}
	s.noteLanded(t)
	s.singleStatus = rowConfirmed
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

// apply runs on successful program completion: one target through the ordinary
// path, or the batch's eligibility / consent / ordered commit boundary.
func (s *stageLane) apply(ctx context.Context) ([]stageOutcome, *stageBatch, *codemode.CallError) {
	// A refusal latches the batch even when the program caught it and even
	// when it staged nothing afterwards: a program must not read as a success
	// after a target was refused.
	if s.failure != "" {
		return nil, s.batch, &codemode.CallError{Class: "refused", Message: "nothing was applied: the program's file batch cannot commit — " + s.failure}
	}
	if len(s.targets) == 0 {
		return nil, nil, nil
	}
	if len(s.targets) == 1 {
		one, cerr := s.applySingle(ctx)
		if cerr != nil {
			return nil, nil, cerr
		}
		return []stageOutcome{*one}, nil, nil
	}
	return s.applyBatch(ctx)
}

// stageHunks builds one hunk per contiguous run of differing lines between the
// retained preimage and postimage, for the display diff. A hunk is a 1-based
// start line in the original plus the old/new line slices; adjacent changes
// merge (a replaced line is one hunk, not a delete plus an insert), and the
// hunks stay ordered and never overlap. A whole-file replacement has no shared
// line to resync on, so it is one hunk — exactly the case formatDiff cannot
// produce from an edit's hunks (V3-7).
//
// The alignment is a display heuristic, not an edit algorithm: at each
// difference it resyncs on the nearest line both sides agree on, which yields a
// readable diff at linear cost. It never decides what was written. That cost is
// why the resync index is built once for the whole pass: rebuilding a
// line→positions map per hunk is O(hunks × lines) and this runs inside the tool
// call, on the path that appends the item, before any display cap applies.
func stageHunks(orig, upd []string) []hunk {
	idx := newStageIndex(upd)
	var out []hunk
	i, j := 0, 0
	for i < len(orig) || j < len(upd) {
		if i < len(orig) && j < len(upd) && orig[i] == upd[j] {
			i++
			j++
			continue
		}
		oi, oj := i, j
		di, dj := idx.resync(orig[i:], upd, j)
		i, j = i+di, j+dj
		out = append(out, hunk{
			Line: oi + 1,
			Old:  append([]string(nil), orig[oi:i]...),
			New:  append([]string(nil), upd[oj:j]...),
		})
	}
	return out
}

// stageIndex is each postimage line's ascending positions, built once per
// stageHunks call (empty lines repeat, so the lists are slices, not one int).
type stageIndex map[string][]int

func newStageIndex(upd []string) stageIndex {
	pos := make(stageIndex, len(upd))
	for b, line := range upd {
		pos[line] = append(pos[line], b)
	}
	return pos
}

// resync returns the smallest (di, dj) that lands on a line both slices share,
// considering only postimage positions from the hunk's own offset on; when they
// share none, the whole remaining slices are one changed run.
func (ix stageIndex) resync(orig, upd []string, from int) (di, dj int) {
	if len(orig) == 0 || from >= len(upd) {
		return len(orig), len(upd) - from
	}
	bestA, bestB, best := len(orig), len(upd)-from, len(orig)+len(upd)+1
	for a, line := range orig {
		if a >= best {
			break
		}
		bs := ix[line]
		// Positions are ascending: the first one at or after the offset is the
		// nearest shared line this preimage line can pair with.
		if k := sort.SearchInts(bs, from); k < len(bs) && a+(bs[k]-from) < best {
			bestA, bestB, best = a, bs[k]-from, a+(bs[k]-from)
		}
	}
	return bestA, bestB
}

// stageDiff renders one applied target's final before→after diff from the
// retained images. A byte change with no line-level difference (line endings, a
// trailing newline) and a non-text change say so instead of faking a diff.
func stageDiff(path string, pre, post []byte) string {
	if bytes.Equal(pre, post) {
		return ""
	}
	if !utf8.Valid(pre) || !utf8.Valid(post) {
		return fmt.Sprintf("(binary change: %d → %d bytes; no text diff)", len(pre), len(post))
	}
	orig, upd := splitLines(string(pre)), splitLines(string(post))
	hunks := stageHunks(orig, upd)
	if len(hunks) == 0 {
		return "(no line-level change: the bytes differ without a changed line — line endings or a trailing newline)"
	}
	return formatDiff(path, orig, upd, hunks)
}

// displayFiles is the finalize-time view of the staged batch: one row per
// target in declaration (and therefore landing) order, the confirmed outcome
// from the lane's own rows, and one final diff per applied path built from the
// retained pre/post images. The diff is a display copy of file content, so it
// goes through the same redaction choke point as every other string, and it is
// capped at 64 KiB per file and 256 KiB for the program.
func (s *stageLane) displayFiles() []DisplayFile {
	if s == nil || len(s.targets) == 0 {
		return nil
	}
	out := make([]DisplayFile, 0, len(s.targets))
	for i, t := range s.targets {
		status := rowNotStarted
		switch {
		case s.batch != nil:
			row := s.batchRow(i, t.display)
			if row != nil {
				status = row.Status
			}
		case len(s.targets) == 1:
			status = s.singleStatus // "" == not_started
		}
		// The path is guest-supplied text like every other field of the record
		// (the diff below carries the same string through displayText), so it
		// goes through the redactor too rather than sitting beside a redacted
		// copy of itself in the diff header.
		f := DisplayFile{Op: stageOp(t), Path: displayText(t.display), Status: displayFileStatus(status),
			Created: t.absent, Bytes: len(t.post)}
		if f.Status == "applied" {
			f.Diff = stageDiff(t.display, t.pre, t.post)
		}
		out = append(out, f)
	}
	// The whole-program budget is spent in declaration order, and a diff it can
	// no longer hold is replaced by the omission marker alone: a stub shorter
	// than the marker is a fragment of a hunk that says nothing, and an empty
	// row reads exactly like a file with no diff to show. Room for every later
	// diff's marker is reserved up front, in the markers' own length (a byte
	// count, not the per-file cap), so the markers can never starve a diff of
	// its budget or let the total run past the cap.
	markerLen := 0
	for _, f := range out {
		markerLen = max(markerLen, len(diffOmitted(len(f.Diff))))
	}
	remaining := maxDisplayDiffTotal
	for i := range out {
		if out[i].Diff == "" {
			continue
		}
		later := 0
		for j := i + 1; j < len(out); j++ {
			if out[j].Diff != "" {
				later++
			}
		}
		budget := remaining - later*markerLen
		if budget <= markerLen {
			out[i].Diff = diffOmitted(len(out[i].Diff))
			remaining -= len(out[i].Diff)
			continue
		}
		out[i].Diff = capDisplay(displayText(out[i].Diff), min(maxDisplayDiff, budget))
		remaining -= len(out[i].Diff)
	}
	return out
}

// diffOmitted is what a file's diff section reads when the program's display
// budget cannot hold it: the row keeps both facts — a diff exists, and why it
// is not shown — instead of sharing the shape of a file with no change.
func diffOmitted(n int) string {
	return fmt.Sprintf("(diff omitted: %d bytes; the %d KiB program budget is spent)", n, maxDisplayDiffTotal>>10)
}

// batchRow finds the apply-time row for a target: rows are built from the same
// manifest order, but a lookup by path cannot silently pair two targets if that
// ever changes.
func (s *stageLane) batchRow(i int, path string) *stageTargetRow {
	if i < len(s.batch.Targets) && s.batch.Targets[i].Path == path {
		return &s.batch.Targets[i]
	}
	for k := range s.batch.Targets {
		if s.batch.Targets[k].Path == path {
			return &s.batch.Targets[k]
		}
	}
	return nil
}
