package codemode

// The local backend: read/search/ls over one rooted directory, answering a
// DispatchFunc so the engine can run a program with no policy layer wired.
//
// It is deliberately read-only and deliberately dumb about authority: it
// resolves a path inside the root, refuses anything outside it, and mirrors
// internal/tools/read.go's limits and rendering (1-based offset, default 2000
// lines for the guest, at most 2000, a 50 KiB row budget, the same
// `[lines A-B of TOTAL]` footer) plus exact `content` bytes. A serialized
// record also stops at a row boundary below the host reply frame. It is the
// reference backend for the engine slice; the coordinator slice rebinds the
// same frame names to the live tool policy instead of using this type.

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// read's limits, mirrored from internal/tools/read.go so a script and the
// direct tool page the same way.
const (
	readMaxLines     = 2000
	readDefaultLines = 2000
	readMaxBytes     = 50_000
	readMaxLineLen   = 2000
	readMaxFileSize  = 256 << 20
	// readReplyBudget caps the serialized ReadRecord (lines + content after
	// JSON escaping) below TheABI.Limits.ResponseBytes (327680), leaving
	// reply-envelope headroom: encoding/json can escape one input byte to six.
	// A page that would exceed it stops at a row boundary, complete:false.
	readReplyBudget = 300 << 10
)

// search's limits, mirrored from internal/tools/search.go.
const (
	searchCap         = 100
	searchSpillCap    = 5000
	searchMaxFileSize = 4 << 20
	searchMaxLineLen  = 300
)

// lsCap is the direct tool's display ceiling.
const lsCap = 1000

// openReadFile is the safe-open seam: production uses openRegularFile, and a
// test injects a replacement to prove the descriptor check is what decides.
var openReadFile = openRegularFile

// ReadStamp is one successful disk read's whole-file identity, taken from the
// descriptor the rows came from. A coordinator that records it can prove a
// later stage's preimage is the version this program read; the engine itself
// attaches no meaning to it (§4.1 #1).
type ReadStamp struct {
	Abs  string
	Size int64
	Sum  [32]byte
	Mod  time.Time
}

// Local is a read-only backend rooted at one directory. Reads, when set,
// receives one stamp per successful disk read — never for an overlay read.
type Local struct {
	root  string
	Reads func(ReadStamp)
	// ExtraRoots are canonical absolute paths the guest may also read and
	// list: the session's read-only roots (global/builtin skills, the prompts
	// dir, this session's overflow dir, the config file). They are never
	// write targets — stageWrite/stageEdit resolve through the workdir policy
	// alone — so a programmed read of a listed skill path answers instead of
	// refusing a path the prompt told the model to open.
	ExtraRoots []string
}

// NewLocal roots a backend at dir. The directory must exist; the root is
// canonical (symlinks resolved) so containment is a string prefix test.
func NewLocal(dir string) (*Local, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("codemode: local root: %w", err)
	}
	real, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return nil, fmt.Errorf("codemode: local root: %w", err)
	}
	fi, err := os.Stat(real)
	if err != nil {
		return nil, fmt.Errorf("codemode: local root: %w", err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("codemode: local root %s is not a directory", real)
	}
	return &Local{root: real}, nil
}

// Root is the canonical root the backend resolves inside.
func (l *Local) Root() string { return l.root }

// Dispatch answers read, search and ls. Every other frame name is a typed
// refusal: an unknown tool is never a panic and never a silent null.
func (l *Local) Dispatch(ctx context.Context, call Call) (json.RawMessage, *CallError) {
	switch call.Name {
	case "read":
		return l.read(call.Args)
	case "search":
		return l.search(ctx, call.Args)
	case "ls":
		return l.ls(call.Args)
	}
	return nil, &CallError{Class: "invalid_args", Message: fmt.Sprintf(
		"the local backend does not serve %q; it serves read, search and ls", call.Name)}
}

// ReadRow is one numbered row of a read record: the direct tool's `N|content`
// line as data, with the truncation flag instead of the inline marker.
type ReadRow struct {
	N       int    `json:"n"`
	Text    string `json:"text"`
	Clipped bool   `json:"clipped"`
}

// ReadRecord is the typed read window: the rows plus the direct tool's footer
// metadata, so a program can page without parsing prose and without a cursor.
// Staged marks a record rendered from a staged overlay image rather than from
// disk (§4.1: a read of a staged path sees the overlay, and says so).
type ReadRecord struct {
	Content  string    `json:"content"`
	Lines    []ReadRow `json:"lines"`
	Offset   int       `json:"offset"`
	Limit    int       `json:"limit"`
	Total    int       `json:"total"`
	Complete bool      `json:"complete"`
	Reasons  []string  `json:"reasons,omitempty"`
	Footer   string    `json:"footer"`
	Staged   bool      `json:"staged,omitempty"`
}

// SearchHit is one match: the path relative to the root, the 1-based line and
// the line's text (clipped to 300 bytes).
type SearchHit struct {
	Path string `json:"path"`
	Line int    `json:"line,omitempty"`
	Text string `json:"text,omitempty"`
}

// SearchRecord is a search's typed answer with its coverage.
type SearchRecord struct {
	Hits     []SearchHit `json:"hits"`
	Total    int         `json:"total"`
	Shown    int         `json:"shown"`
	Complete bool        `json:"complete"`
	Reasons  []string    `json:"reasons,omitempty"`
}

// LSEntry is one directory entry: the plain name, its kind, and the direct
// tool's display form (`dir/`, `link@`, plain name).
type LSEntry struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Display string `json:"display"`
}

// LSRecord is one directory level.
type LSRecord struct {
	Path     string    `json:"path"`
	Entries  []LSEntry `json:"entries"`
	Total    int       `json:"total"`
	Shown    int       `json:"shown"`
	Complete bool      `json:"complete"`
	Reasons  []string  `json:"reasons,omitempty"`
}

type readArgs struct {
	Path   string `json:"path"`
	Offset *int   `json:"offset"`
	Limit  *int   `json:"limit"`
}

// read mirrors internal/tools/read.go: offset defaults to 1, limit to 2000 and
// is capped at 2000, a line longer than 2000 bytes is clipped (on a UTF-8
// boundary rather than mid-rune, because this record is JSON the program will
// parse), and the footer names the window and the total exactly as the direct
// tool does. Content is the returned window's exact bytes (line endings and a
// missing trailing newline included). An out-of-range offset or a missing file
// is a typed error — in a batch that error occupies its element slot and the
// next element still runs.
func (l *Local) read(raw json.RawMessage) (json.RawMessage, *CallError) {
	var a readArgs
	if cerr := decodeStrict(raw, &a, "tools.read"); cerr != nil {
		return nil, cerr
	}
	if a.Path == "" {
		return nil, &CallError{Class: "invalid_args", Message: "tools.read requires a path"}
	}
	offset, limit := 1, readDefaultLines
	if a.Offset != nil {
		offset = *a.Offset
	}
	if a.Limit != nil {
		limit = min(*a.Limit, readMaxLines)
	}
	if offset < 1 || limit < 1 {
		return nil, &CallError{Class: "invalid_args", Message: "offset and limit must be >= 1"}
	}
	abs, cerr := l.resolve(a.Path)
	if cerr != nil {
		return nil, cerr
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, statError(a.Path, err)
	}
	if fi.IsDir() {
		return nil, &CallError{Class: "invalid_args", Message: a.Path + " is a directory; use tools.ls"}
	}
	if !fi.Mode().IsRegular() {
		return nil, &CallError{Class: "not_regular", Message: fmt.Sprintf("%s is not a regular file (%s); not read", a.Path, fi.Mode().Type())}
	}
	if fi.Size() > readMaxFileSize {
		return nil, &CallError{Class: "limit", Message: fmt.Sprintf(
			"%s is %d bytes; too large to read in one call (limit %d MB)", a.Path, fi.Size(), readMaxFileSize>>20)}
	}
	f, err := openReadFile(abs)
	if err != nil {
		return nil, statError(a.Path, err)
	}
	defer f.Close()
	// The descriptor is the truth: the path's stat is only an early refusal, so
	// a target swapped between the two calls is `changed` and a non-regular one
	// never reaches the reader.
	dfi, err := f.Stat()
	if err != nil {
		return nil, &CallError{Class: "host", Message: a.Path + ": " + err.Error()}
	}
	if !dfi.Mode().IsRegular() {
		return nil, &CallError{Class: "not_regular", Message: fmt.Sprintf("%s is not a regular file (%s); not read", a.Path, dfi.Mode().Type())}
	}
	if !os.SameFile(fi, dfi) {
		return nil, &CallError{Class: "changed", Message: a.Path + " changed between the check and the open; not read"}
	}
	head := make([]byte, 8192)
	n, rerr := io.ReadFull(f, head)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return nil, &CallError{Class: "host", Message: rerr.Error()}
	}
	if bytes.IndexByte(head[:n], 0) >= 0 {
		return nil, &CallError{Class: "refused", Message: fmt.Sprintf("%s is a binary file (%d bytes); not shown", a.Path, fi.Size())}
	}
	// The whole-file identity comes from the SAME descriptor the rows come
	// from — never a second open, so a file swapped after the safe-open check
	// cannot be stamped (V8-05). A failed or unstable stream grants nothing.
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, &CallError{Class: "host", Message: err.Error()}
	}
	h := sha256.New()
	n64, herr := io.Copy(h, f)
	if herr != nil {
		return nil, &CallError{Class: "host", Message: a.Path + ": " + herr.Error()}
	}
	after, serr := f.Stat()
	if serr != nil {
		return nil, &CallError{Class: "host", Message: a.Path + ": " + serr.Error()}
	}
	if !os.SameFile(dfi, after) || after.Size() != n64 {
		return nil, &CallError{Class: "changed", Message: a.Path + " changed while it was being read; not read"}
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return nil, &CallError{Class: "host", Message: err.Error()}
	}

	rec, cerr := readWindow(bufio.NewReaderSize(f, 64<<10), offset, limit)
	if cerr != nil {
		// A read that produced no rows — a bad offset included — grants no
		// freshness: the stamp is published only with a successful record.
		cerr.Message = strings.Replace(cerr.Message, "%s", a.Path, 1)
		return nil, cerr
	}
	if l.Reads != nil {
		l.Reads(ReadStamp{Abs: abs, Size: n64, Sum: sum, Mod: after.ModTime()})
	}
	return mustJSON(rec)
}

// ReadImage renders the same record from an in-memory image: the view a read of
// a staged path gets. It never touches the disk or the read tracker — the
// overlay is the program's own proposed bytes, not a new disk stamp.
func ReadImage(name string, data []byte, offset, limit int) (json.RawMessage, *CallError) {
	if offset < 1 || limit < 1 {
		return nil, &CallError{Class: "invalid_args", Message: "offset and limit must be >= 1"}
	}
	if limit > readMaxLines {
		limit = readMaxLines
	}
	if bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0 {
		return nil, &CallError{Class: "refused", Message: fmt.Sprintf(
			"%s is a staged binary image (%d bytes); not shown", name, len(data))}
	}
	rec, cerr := readWindow(bytes.NewReader(data), offset, limit)
	if cerr != nil {
		cerr.Message = strings.Replace(cerr.Message, "%s", name, 1)
		return nil, cerr
	}
	rec.Staged = true
	return mustJSON(rec)
}

// readWindow builds one read record from a stream: the shared implementation
// of a disk read and an overlay read, so the two cannot page differently.
// A message with %s names the file the caller substitutes.
func readWindow(r io.Reader, offset, limit int) (ReadRecord, *CallError) {
	rows := make([]ReadRow, 0, min(limit, 64))
	segments := make([]string, 0, min(limit, 64))
	br := bufio.NewReaderSize(r, 64<<10)
	lineNo, total, chars := 0, 0, 0
	stoppedChars := false
	clippedLine, clippedAt := false, 0
	for {
		line, ending, more, rerr := readLine(br, readMaxLineLen)
		if rerr != nil {
			if rerr != io.EOF {
				return ReadRecord{}, &CallError{Class: "host", Message: rerr.Error()}
			}
			break
		}
		lineNo++
		total = lineNo
		if lineNo < offset || lineNo >= offset+limit {
			continue
		}
		if more {
			line = clipUTF8(line, readMaxLineLen) + " [… line truncated]"
			if !clippedLine {
				clippedLine, clippedAt = true, lineNo
			}
		}
		if stoppedChars {
			continue // keep scanning only to report the real total
		}
		entryBytes := len(line) + len(strconv.Itoa(lineNo)) + 2 // "N|" + "\n"
		if chars+entryBytes > readMaxBytes && lineNo > offset {
			// The page ends at the first row that cannot fit. Accepting a
			// later, shorter row would leave an interior gap while the last
			// row reached EOF, and a reader trusting complete:true would
			// never ask for the skipped line.
			stoppedChars = true
			continue
		}
		chars += entryBytes
		rows = append(rows, ReadRow{N: lineNo, Text: line, Clipped: more})
		segments = append(segments, line+ending)
	}
	if total == 0 {
		return ReadRecord{Content: "", Lines: []ReadRow{}, Offset: offset, Limit: limit, Total: 0, Complete: true, Footer: "[empty file]"}, nil
	}
	if offset > total {
		return ReadRecord{}, &CallError{Class: "invalid_args", Message: fmt.Sprintf("offset %d is past the end (%d lines)", offset, total)}
	}
	// The serialized record must fit one host reply frame. Escaping can grow
	// a row (and its content twin) up to sixfold, so the page budget alone is
	// not a reply-size bound: drop trailing rows until json.Marshal fits under
	// readReplyBudget, then report the short window honestly.
	trimmed := false
	var rec ReadRecord
	for {
		rec = composeReadRecord(rows, segments, offset, limit, total, clippedLine, clippedAt, stoppedChars, trimmed)
		raw, err := json.Marshal(rec)
		if err != nil {
			return ReadRecord{}, &CallError{Class: "host", Message: err.Error()}
		}
		if len(raw) <= readReplyBudget || len(rows) <= 1 {
			break
		}
		rows = rows[:len(rows)-1]
		segments = segments[:len(segments)-1]
		trimmed = true
	}
	return rec, nil
}

// composeReadRecord renders one window from the retained rows; the caller may
// have dropped trailing rows to fit the serialized reply budget.
func composeReadRecord(rows []ReadRow, segments []string, offset, limit, total int, clippedLine bool, clippedAt int, stoppedChars, trimmed bool) ReadRecord {
	last := offset - 1
	if len(rows) > 0 {
		last = rows[len(rows)-1].N
	}
	rec := ReadRecord{
		Content: strings.Join(segments, ""), Lines: rows, Offset: offset, Limit: limit, Total: total,
		Complete: last == total && !clippedLine,
	}
	rec.Footer = fmt.Sprintf("[lines %d-%d of %d]", offset, last, total)
	if last < total {
		rec.Footer = fmt.Sprintf("[lines %d-%d of %d — use offset=%d to continue, or search for what you need]",
			offset, last, total, last+1)
		rec.Reasons = append(rec.Reasons, fmt.Sprintf("the window is %d of %d lines", last-offset+1, total))
		if stoppedChars {
			rec.Reasons = append(rec.Reasons, fmt.Sprintf("the %d-byte record budget clipped the window at line %d; use offset=%d to continue", readMaxBytes, last+1, last+1))
		}
		if trimmed {
			rec.Reasons = append(rec.Reasons, fmt.Sprintf("the JSON-escaped reply budget clipped the window at line %d; use offset=%d to continue", last+1, last+1))
		}
	}
	if clippedLine {
		// A returned row whose text was cut is not complete content coverage:
		// the reader must not read complete:true as "these bytes are the file".
		rec.Reasons = append(rec.Reasons, fmt.Sprintf("line %d was clipped at %d bytes", clippedAt, readMaxLineLen))
	}
	return rec
}

// search mirrors internal/tools/search.go's matching and clipping; ignore files
// are the coordinator slice's job, not this read-only backend's.
func (l *Local) search(ctx context.Context, raw json.RawMessage) (json.RawMessage, *CallError) {
	var a struct {
		Pattern   string `json:"pattern"`
		Path      string `json:"path"`
		Glob      string `json:"glob"`
		FilesOnly bool   `json:"files_only"`
	}
	if cerr := decodeStrict(raw, &a, "tools.search"); cerr != nil {
		return nil, cerr
	}
	if a.Pattern == "" {
		return nil, &CallError{Class: "invalid_args", Message: "tools.search requires a pattern"}
	}
	re, err := regexp.Compile(a.Pattern)
	if err != nil {
		return nil, &CallError{Class: "invalid_args", Message: "invalid pattern (Go RE2 syntax — no lookaround or backreferences): " + err.Error()}
	}
	if a.Path == "" {
		a.Path = "."
	}
	start, cerr := l.resolve(a.Path)
	if cerr != nil {
		return nil, cerr
	}
	hits := make([]SearchHit, 0, 16)
	capped := false
	skippedLarge := 0
	err = filepath.WalkDir(start, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			if p == start {
				return err
			}
			return nil
		}
		if cerr := ctx.Err(); cerr != nil {
			return cerr
		}
		if p != start && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		disp := l.display(p)
		if a.Glob != "" {
			target := path.Base(disp)
			if strings.Contains(a.Glob, "/") {
				target = disp
			}
			if ok, _ := path.Match(a.Glob, target); !ok {
				return nil
			}
		}
		if fi, ierr := d.Info(); ierr != nil {
			return nil
		} else if fi.Size() > searchMaxFileSize {
			skippedLarge++
			return nil
		}
		f, oerr := openReadFile(p)
		if oerr != nil {
			return nil
		}
		dfi, serr := f.Stat()
		if serr != nil || !dfi.Mode().IsRegular() {
			_ = f.Close()
			return nil
		}
		data, rerr := io.ReadAll(io.LimitReader(f, searchMaxFileSize+1))
		_ = f.Close()
		if rerr != nil {
			return nil
		}
		if len(data) > searchMaxFileSize {
			skippedLarge++
			return nil
		}
		if bytes.IndexByte(data[:min(len(data), 8192)], 0) >= 0 {
			return nil
		}
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(make([]byte, 64<<10), 4<<20)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if !re.MatchString(line) {
				continue
			}
			if len(hits) == searchSpillCap {
				capped = true
				return fs.SkipAll
			}
			if a.FilesOnly {
				hits = append(hits, SearchHit{Path: disp})
				break
			}
			if len(line) > searchMaxLineLen {
				line = clipUTF8(line, searchMaxLineLen) + "…"
			}
			hits = append(hits, SearchHit{Path: disp, Line: n, Text: line})
		}
		return nil
	})
	if err != nil {
		if ctx.Err() != nil {
			// A cancelled run is not a deadline: the class tells the caller
			// which fact ended the work (active-clock expiry is a timeout).
			if cause := context.Cause(ctx); errors.Is(cause, errBudgetExhausted) ||
				errors.Is(cause, context.DeadlineExceeded) {
				return nil, &CallError{Class: "timeout", Message: "the program exceeded its deadline"}
			}
			return nil, &CallError{Class: "cancelled", Message: "the program was cancelled"}
		}
		return nil, statError(a.Path, err)
	}
	rec := SearchRecord{Total: len(hits), Complete: !capped && len(hits) <= searchCap && skippedLarge == 0}
	if len(hits) > searchCap {
		rec.Hits = hits[:searchCap]
		rec.Reasons = append(rec.Reasons, fmt.Sprintf("%d of %d hits shown; narrow the pattern or path", searchCap, len(hits)))
	} else {
		rec.Hits = hits
	}
	rec.Shown = len(rec.Hits)
	if capped {
		rec.Reasons = append(rec.Reasons, fmt.Sprintf("the search stopped at %d hits", searchSpillCap))
	}
	if skippedLarge > 0 {
		rec.Reasons = append(rec.Reasons, fmt.Sprintf("%d files larger than %d MB skipped", skippedLarge, searchMaxFileSize>>20))
	}
	return mustJSON(rec)
}

// ls mirrors internal/tools/ls.go's rendering: sorted, directories with `/`,
// symlinks with `@`, hidden entries only on request, a 1000-entry ceiling.
func (l *Local) ls(raw json.RawMessage) (json.RawMessage, *CallError) {
	var a struct {
		Path   string `json:"path"`
		Hidden bool   `json:"hidden"`
	}
	if cerr := decodeStrict(raw, &a, "tools.ls"); cerr != nil {
		return nil, cerr
	}
	if a.Path == "" {
		a.Path = "."
	}
	abs, cerr := l.resolve(a.Path)
	if cerr != nil {
		return nil, cerr
	}
	ents, err := os.ReadDir(abs)
	if err != nil {
		return nil, statError(a.Path, err)
	}
	entries := make([]LSEntry, 0, len(ents))
	for _, e := range ents {
		name := e.Name()
		if !a.Hidden && strings.HasPrefix(name, ".") {
			continue
		}
		entry := LSEntry{Name: name, Type: "file", Display: name}
		switch {
		case e.Type()&os.ModeSymlink != 0:
			entry.Type, entry.Display = "link", name+"@"
		case e.IsDir():
			entry.Type, entry.Display = "dir", name+"/"
		}
		entries = append(entries, entry)
	}
	rec := LSRecord{Path: a.Path, Entries: entries, Total: len(entries), Shown: len(entries), Complete: true}
	if len(entries) == 0 {
		rec.Reasons = append(rec.Reasons, "[empty directory]")
	}
	if len(entries) > lsCap {
		rec.Entries = entries[:lsCap]
		rec.Shown = lsCap
		rec.Complete = false
		rec.Reasons = append(rec.Reasons, fmt.Sprintf("[… %d more]", len(entries)-lsCap))
	}
	return mustJSON(rec)
}

// resolve maps a guest path into the root and refuses an escape. Symlinks are
// resolved on the deepest existing ancestor, so a link cannot point outside the
// workdir and a not-yet-existing leaf still resolves.
func (l *Local) resolve(p string) (string, *CallError) {
	if p == "" {
		p = "."
	}
	if strings.HasPrefix(p, "~") {
		return "", &CallError{Class: "invalid_args", Message: p + ": only paths inside the workdir are readable; ~ is not expanded"}
	}
	abs := p
	if !filepath.IsAbs(abs) {
		abs = filepath.Join(l.root, p)
	}
	real, err := evalDeep(filepath.Clean(abs))
	if err != nil {
		return "", statError(p, err)
	}
	if real != l.root && !strings.HasPrefix(real, l.root+string(filepath.Separator)) {
		// A read root the session already admits (a builtin skill, the prompt
		// dir, the overflow dir, the config file) is readable too: the prompt
		// names those paths, and a refusal here would make its own roster a
		// dead end. Writes never come through this resolver.
		for _, r := range l.ExtraRoots {
			if r == "" {
				continue
			}
			if real == r || strings.HasPrefix(real, r+string(filepath.Separator)) {
				return real, nil
			}
		}
		return "", &CallError{Class: "refused", Message: fmt.Sprintf("%s is outside the workdir %s (symlinks resolved)", p, l.root)}
	}
	return real, nil
}

// display renders an absolute path relative to the root, slash-separated.
func (l *Local) display(abs string) string {
	if r, err := filepath.Rel(l.root, abs); err == nil && !strings.HasPrefix(r, "..") {
		return filepath.ToSlash(r)
	}
	return abs
}

// evalDeep resolves symlinks on the deepest existing ancestor, then re-joins
// the missing suffix.
func evalDeep(p string) (string, error) {
	var suffix []string
	cur := p
	for {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			for i := len(suffix) - 1; i >= 0; i-- {
				real = filepath.Join(real, suffix[i])
			}
			return real, nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return "", err
		}
		suffix = append(suffix, filepath.Base(cur))
		cur = parent
	}
}

// statError classifies a filesystem error into the v4 vocabulary: a missing
// path is `not_found`, a permission failure `denied`, anything else `host`.
func statError(p string, err error) *CallError {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return &CallError{Class: "not_found", Message: p + " does not exist"}
	case errors.Is(err, fs.ErrPermission):
		return &CallError{Class: "denied", Message: p + ": " + err.Error()}
	default:
		return &CallError{Class: "host", Message: p + ": " + err.Error()}
	}
}

// decodeStrict decodes one argument object, refusing an undeclared field.
func decodeStrict(raw json.RawMessage, v any, name string) *CallError {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &CallError{Class: "invalid_args", Message: name + ": " + err.Error()}
	}
	return nil
}

func mustJSON(v any) (json.RawMessage, *CallError) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, &CallError{Class: "host", Message: err.Error()}
	}
	return b, nil
}

// readLine reads one line (without its newline; a trailing \r is trimmed)
// and returns the original ending ("\r\n", "\n" or "" at EOF without a
// trailing newline) so content can preserve the source bytes. The line is
// capped at max bytes with more=true when it continues past the cap; io.EOF is
// returned only when nothing was read. (Mirrors internal/tools/read.go's
// helper plus the ending.)
func readLine(br *bufio.Reader, max int) (line, ending string, more bool, err error) {
	var sb strings.Builder
	for {
		b, rerr := br.ReadByte()
		if rerr != nil {
			if sb.Len() > 0 {
				return sb.String(), "", more, nil
			}
			return "", "", false, rerr
		}
		if b == '\n' {
			s := sb.String()
			if strings.HasSuffix(s, "\r") {
				return strings.TrimSuffix(s, "\r"), "\r\n", more, nil
			}
			return s, "\n", more, nil
		}
		if sb.Len() < max {
			sb.WriteByte(b)
		} else {
			more = true
		}
	}
}
