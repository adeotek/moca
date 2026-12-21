package codemode

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func newLocal(t *testing.T) (*Local, string) {
	t.Helper()
	dir := t.TempDir()
	loc, err := NewLocal(dir)
	if err != nil {
		t.Fatalf("NewLocal: %v", err)
	}
	return loc, dir
}

func call(t *testing.T, loc *Local, name string, args string) (json.RawMessage, *CallError) {
	t.Helper()
	return loc.Dispatch(context.Background(), Call{Name: name, Args: json.RawMessage(args)})
}

func readRecord(t *testing.T, loc *Local, args string) ReadRecord {
	t.Helper()
	v, cerr := call(t, loc, "read", args)
	if cerr != nil {
		t.Fatalf("read %s: %v", args, cerr)
	}
	var rec ReadRecord
	if err := json.Unmarshal(v, &rec); err != nil {
		t.Fatalf("read %s: %v", args, err)
	}
	return rec
}

// read mirrors internal/tools/read.go: 1-based offset, 2000-line default (the
// guest window), the 2000-line cap, the direct footer text and an out-of-range offset as a typed
// error rather than a program abort.
func TestLocalReadMirrorsTheDirectTool(t *testing.T) {
	loc, dir := newLocal(t)
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("alpha\nbeta\ngamma\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := readRecord(t, loc, `{"path":"f.txt"}`)
	if rec.Offset != 1 || rec.Limit != readDefaultLines || rec.Total != 3 || !rec.Complete {
		t.Fatalf("default window = %+v", rec)
	}
	if len(rec.Lines) != 3 || rec.Lines[0].N != 1 || rec.Lines[0].Text != "alpha" || rec.Lines[2].Text != "gamma" {
		t.Fatalf("rows = %+v", rec.Lines)
	}
	if rec.Footer != "[lines 1-3 of 3]" {
		t.Fatalf("footer = %q, want the direct tool's", rec.Footer)
	}

	rec = readRecord(t, loc, `{"path":"f.txt","offset":2,"limit":1}`)
	if len(rec.Lines) != 1 || rec.Lines[0].N != 2 || rec.Offset != 2 || rec.Total != 3 || rec.Complete {
		t.Fatalf("windowed read = %+v", rec)
	}
	want := "[lines 2-2 of 3 — use offset=3 to continue, or search for what you need]"
	if rec.Footer != want {
		t.Fatalf("footer = %q, want %q", rec.Footer, want)
	}
	if len(rec.Reasons) == 0 {
		t.Fatal("an incomplete window must say why it is incomplete")
	}

	rec = readRecord(t, loc, `{"path":"f.txt","limit":5000}`)
	if rec.Limit != readMaxLines {
		t.Fatalf("limit = %d, want the %d cap", rec.Limit, readMaxLines)
	}

	if _, cerr := call(t, loc, "read", `{"path":"f.txt","offset":4}`); cerr == nil || cerr.Class != "invalid_args" {
		t.Fatalf("offset past the end = %v", cerr)
	}
	if _, cerr := call(t, loc, "read", `{"path":"nope.txt"}`); cerr == nil || cerr.Class != "not_found" {
		t.Fatalf("missing file = %v", cerr)
	}
	if _, cerr := call(t, loc, "read", `{"path":"."}`); cerr == nil || cerr.Class != "invalid_args" {
		t.Fatalf("a directory = %v", cerr)
	}
	if _, cerr := call(t, loc, "read", `{"path":"f.txt","next":"c1"}`); cerr == nil || cerr.Class != "invalid_args" {
		t.Fatalf("a next cursor = %v, want invalid_args", cerr)
	}

	if err := os.WriteFile(filepath.Join(dir, "empty.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rec = readRecord(t, loc, `{"path":"empty.txt"}`)
	if rec.Total != 0 || !rec.Complete || len(rec.Lines) != 0 || rec.Footer != "[empty file]" {
		t.Fatalf("empty file = %+v", rec)
	}
}

// A clipped line is JSON the program will parse, so the clip lands on a UTF-8
// boundary instead of splitting a rune the way a raw byte cap would.
func TestLocalReadClipsOnAUTF8Boundary(t *testing.T) {
	loc, dir := newLocal(t)
	long := strings.Repeat("€", 1000) // 3-byte runes: 2000 is not a boundary
	if err := os.WriteFile(filepath.Join(dir, "long.txt"), []byte("short\n"+long+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := readRecord(t, loc, `{"path":"long.txt"}`)
	if len(rec.Lines) != 2 {
		t.Fatalf("rows = %d", len(rec.Lines))
	}
	row := rec.Lines[1]
	if !row.Clipped {
		t.Fatal("the long line is not marked clipped")
	}
	if !utf8.ValidString(row.Text) || strings.ContainsRune(row.Text, utf8.RuneError) {
		t.Fatalf("the clipped text is not valid UTF-8: %q", row.Text)
	}
	if !strings.HasSuffix(row.Text, "[… line truncated]") {
		t.Fatalf("the direct tool's truncation marker is missing: %q", row.Text)
	}
	body := strings.TrimSuffix(row.Text, " [… line truncated]")
	if len(body) > readMaxLineLen || len(body)%3 != 0 {
		t.Fatalf("the clip is %d bytes, want a 3-byte-aligned prefix of %d", len(body), readMaxLineLen)
	}
}

// The record budget ends the page at the first row that cannot fit. Skipping
// that row and accepting shorter later ones used to leave an interior gap
// while the last row reached EOF: complete:true then claimed a coverage the
// reader never got, and the footer pointed past the missing line.
func TestLocalReadStopsAtTheFirstUnfitRow(t *testing.T) {
	loc, dir := newLocal(t)
	var b strings.Builder
	for i := 1; i <= 26; i++ {
		fmt.Fprintf(&b, "%03d %s\n", i, strings.Repeat("x", 1985)) // ~1,990 bytes each
	}
	b.WriteString("tail\n")
	if err := os.WriteFile(filepath.Join(dir, "wide.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := readRecord(t, loc, `{"path":"wide.txt"}`)
	if rec.Total != 27 {
		t.Fatalf("total = %d, want 27", rec.Total)
	}
	if rec.Complete {
		t.Fatalf("a page with an unreturned interior row claimed complete: footer %q", rec.Footer)
	}
	if len(rec.Lines) == 0 || rec.Lines[len(rec.Lines)-1].N != 25 {
		t.Fatalf("last row = %d, want 25 (the first row that did not fit ends the page)", rec.Lines[len(rec.Lines)-1].N)
	}
	for i, row := range rec.Lines {
		if row.N != i+1 {
			t.Fatalf("row %d = line %d, want a contiguous page from line 1", i, row.N)
		}
	}
	if !strings.Contains(rec.Footer, "use offset=26 to continue") {
		t.Fatalf("footer = %q, want the next offset at the first omitted row", rec.Footer)
	}
	next := readRecord(t, loc, `{"path":"wide.txt","offset":26}`)
	if !next.Complete || len(next.Lines) != 2 || next.Lines[0].N != 26 || next.Lines[1].N != 27 {
		t.Fatalf("next page = %+v, want lines 26-27 complete", next)
	}
}

// A clipped row is not complete content coverage, even when it is the last
// row: complete:true must not be read as "these bytes are the file".
func TestLocalReadClippedRowIsNotComplete(t *testing.T) {
	loc, dir := newLocal(t)
	long := strings.Repeat("x", readMaxLineLen+100)
	if err := os.WriteFile(filepath.Join(dir, "clip.txt"), []byte("a\n"+long+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := readRecord(t, loc, `{"path":"clip.txt"}`)
	if rec.Complete {
		t.Fatalf("a clipped row reported complete: %+v", rec)
	}
	if len(rec.Reasons) == 0 || !strings.Contains(strings.Join(rec.Reasons, " "), "clipped") {
		t.Fatalf("reasons = %v, want the clip named", rec.Reasons)
	}
}

// A cancelled search is cancelled, not a deadline: the class is the fact that
// ended it, and a user stop must not read as a timeout.
func TestLocalSearchReportsCancellation(t *testing.T) {
	loc, _ := newLocal(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, cerr := loc.Dispatch(ctx, Call{Name: "search", Args: json.RawMessage(`{"pattern":"x","path":"missing"}`)})
	if cerr == nil || cerr.Class != "cancelled" {
		t.Fatalf("cancelled search = %v, want class cancelled", cerr)
	}
}

// Nothing outside the root is readable, by relative path, absolute path or a
// symlink that points out.
func TestLocalRefusesOutsideTheRoot(t *testing.T) {
	loc, dir := newLocal(t)
	outside := filepath.Join(filepath.Dir(dir), "outside-secret.txt")
	if err := os.WriteFile(outside, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(outside) })
	if err := os.Symlink(outside, filepath.Join(dir, "link.txt")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	for _, args := range []string{
		`{"path":"../outside-secret.txt"}`,
		`{"path":"` + outside + `"}`,
		`{"path":"link.txt"}`,
	} {
		if _, cerr := call(t, loc, "read", args); cerr == nil || cerr.Class != "refused" {
			t.Fatalf("%s = %v, want refused", args, cerr)
		}
	}
}

// search and ls mirror the direct tools' matching and rendering, as typed data.
func TestLocalSearchAndLS(t *testing.T) {
	loc, dir := newLocal(t)
	files := map[string]string{
		"a.go":     "package a\nfunc One() {}\n",
		"sub/b.go": "package sub\nfunc Two() {}\n",
		"c.md":     "# no code\n",
		".hidden":  "func Hidden() {}\n",
	}
	for name, body := range files {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	v, cerr := call(t, loc, "search", `{"pattern":"func "}`)
	if cerr != nil {
		t.Fatalf("search: %v", cerr)
	}
	var sr SearchRecord
	if err := json.Unmarshal(v, &sr); err != nil {
		t.Fatal(err)
	}
	if sr.Total != 2 || !sr.Complete || sr.Shown != 2 {
		t.Fatalf("search = %+v, want the two non-hidden hits", sr)
	}
	if sr.Hits[0].Path != "a.go" || sr.Hits[0].Line != 2 || sr.Hits[0].Text != "func One() {}" {
		t.Fatalf("hit 0 = %+v", sr.Hits[0])
	}
	if sr.Hits[1].Path != "sub/b.go" || sr.Hits[1].Line != 2 {
		t.Fatalf("hit 1 = %+v", sr.Hits[1])
	}

	v, cerr = call(t, loc, "search", `{"pattern":"func ","glob":"*.go","files_only":true}`)
	if cerr != nil {
		t.Fatalf("search files_only: %v", cerr)
	}
	var fs SearchRecord
	if err := json.Unmarshal(v, &fs); err != nil {
		t.Fatal(err)
	}
	if len(fs.Hits) != 2 || fs.Hits[0].Line != 0 || fs.Hits[0].Text != "" || fs.Hits[0].Path != "a.go" {
		t.Fatalf("files_only = %+v", fs.Hits)
	}

	if _, cerr = call(t, loc, "search", `{"pattern":"(","glob":"*.go"}`); cerr == nil || cerr.Class != "invalid_args" {
		t.Fatalf("an invalid pattern = %v", cerr)
	}

	v, cerr = call(t, loc, "ls", `{"path":"."}`)
	if cerr != nil {
		t.Fatalf("ls: %v", cerr)
	}
	var lr LSRecord
	if err := json.Unmarshal(v, &lr); err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(lr.Entries))
	for _, e := range lr.Entries {
		names = append(names, e.Display)
	}
	if got := strings.Join(names, ","); got != "a.go,c.md,sub/" {
		t.Fatalf("ls = %q, want sorted with a dir suffix and no dotfiles", got)
	}
	if !lr.Complete || lr.Total != 3 {
		t.Fatalf("ls record = %+v", lr)
	}
	v, cerr = call(t, loc, "ls", `{"path":".","hidden":true}`)
	if cerr != nil {
		t.Fatalf("ls hidden: %v", cerr)
	}
	if err := json.Unmarshal(v, &lr); err != nil {
		t.Fatal(err)
	}
	if lr.Total != 4 {
		t.Fatalf("hidden ls total = %d, want 4", lr.Total)
	}
	if empty, cerr := call(t, loc, "ls", `{"path":"sub"}`); cerr != nil || !strings.Contains(string(empty), `"total":1`) {
		t.Fatalf("sub = %s / %v", empty, cerr)
	}
}

// The descriptor decides, not the path: a target that changed between the stat
// and the open is `changed`, and a non-regular one is `not_regular`. The seam is
// injected, so both cases are proved without a race.
func TestLocalReadChecksTheDescriptor(t *testing.T) {
	loc, dir := newLocal(t)
	other := filepath.Join(dir, "b.txt")
	for name, body := range map[string]string{"a.txt": "alpha\n", "b.txt": "beta\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	saved := openReadFile
	t.Cleanup(func() { openReadFile = saved })

	openReadFile = func(string) (*os.File, error) { return os.Open(other) }
	if _, cerr := call(t, loc, "read", `{"path":"a.txt"}`); cerr == nil || cerr.Class != "changed" {
		t.Fatalf("a swapped target = %v, want changed", cerr)
	}

	openReadFile = func(string) (*os.File, error) { return os.Open(dir) }
	if _, cerr := call(t, loc, "read", `{"path":"a.txt"}`); cerr == nil || cerr.Class != "not_regular" {
		t.Fatalf("a directory descriptor = %v, want not_regular", cerr)
	}
}

// An unknown frame name — or a tool this backend does not serve — is a typed
// refusal, not a panic and not a silent null.
func TestLocalUnknownTool(t *testing.T) {
	loc, _ := newLocal(t)
	for _, name := range []string{"write", "shell", "web.fetch", ""} {
		_, cerr := call(t, loc, name, `{}`)
		if cerr == nil || cerr.Class != "invalid_args" {
			t.Fatalf("%q = %v, want invalid_args", name, cerr)
		}
	}
	if _, err := NewLocal(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("NewLocal accepted a directory that does not exist")
	}
}

// Regression tests for M-10: Local.search reports Complete=false when truncated
// to searchCap or when >4 MiB files are skipped, and classifies active-clock
// errBudgetExhausted as "timeout" rather than "cancelled".
func TestLocalSearchCompleteAndBudgetTimeout(t *testing.T) {
	t.Run("over searchCap is incomplete", func(t *testing.T) {
		loc, dir := newLocal(t)
		var sb strings.Builder
		for i := range searchCap + 25 {
			fmt.Fprintf(&sb, "match %d\n", i)
		}
		if err := os.WriteFile(filepath.Join(dir, "many.txt"), []byte(sb.String()), 0o600); err != nil {
			t.Fatal(err)
		}
		v, cerr := call(t, loc, "search", `{"pattern":"match"}`)
		if cerr != nil {
			t.Fatalf("search: %v", cerr)
		}
		var sr SearchRecord
		if err := json.Unmarshal(v, &sr); err != nil {
			t.Fatal(err)
		}
		if sr.Complete || sr.Shown != searchCap || sr.Total != searchCap+25 {
			t.Fatalf("search = %+v, want Complete=false Shown=%d Total=%d", sr, searchCap, searchCap+25)
		}
	})

	t.Run("skipped large file is incomplete", func(t *testing.T) {
		loc, dir := newLocal(t)
		if err := os.WriteFile(filepath.Join(dir, "small.txt"), []byte("hit\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		bigPath := filepath.Join(dir, "big.txt")
		f, err := os.Create(bigPath)
		if err != nil {
			t.Fatal(err)
		}
		if err := f.Truncate(searchMaxFileSize + 1024); err != nil {
			f.Close()
			t.Fatal(err)
		}
		f.Close()
		v, cerr := call(t, loc, "search", `{"pattern":"hit"}`)
		if cerr != nil {
			t.Fatalf("search: %v", cerr)
		}
		var sr SearchRecord
		if err := json.Unmarshal(v, &sr); err != nil {
			t.Fatal(err)
		}
		if sr.Complete || sr.Total != 1 {
			t.Fatalf("search = %+v, want Complete=false when a >4MB file was skipped", sr)
		}
	})

	t.Run("errBudgetExhausted is timeout", func(t *testing.T) {
		loc, dir := newLocal(t)
		if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hello\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithCancelCause(context.Background())
		cancel(errBudgetExhausted)
		_, cerr := loc.Dispatch(ctx, Call{Name: "search", Args: json.RawMessage(`{"pattern":"hello"}`)})
		if cerr == nil || cerr.Class != "timeout" {
			t.Fatalf("budget exhaustion = %+v, want Class timeout", cerr)
		}
	})
}

// TestLocalReadContentPreservesSourceBytes: content is the exact returned
// window — original line endings and a missing trailing newline included —
// while lines[].text keeps the direct tool's stripped text.
func TestLocalReadContentPreservesSourceBytes(t *testing.T) {
	cases := []struct {
		name  string
		body  string
		lines []string
	}{
		{"trailing newline", "alpha\nbeta\n", []string{"alpha", "beta"}},
		{"no trailing newline", "alpha\nbeta", []string{"alpha", "beta"}},
		{"crlf preserved", "a\r\nb\r\n", []string{"a", "b"}},
		{"empty", "", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			loc, dir := newLocal(t)
			if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(tc.body), 0o600); err != nil {
				t.Fatal(err)
			}
			rec := readRecord(t, loc, `{"path":"f.txt"}`)
			if rec.Content != tc.body {
				t.Fatalf("Content = %q, want %q", rec.Content, tc.body)
			}
			if len(rec.Lines) != len(tc.lines) {
				t.Fatalf("lines = %+v, want %d rows", rec.Lines, len(tc.lines))
			}
			for i, want := range tc.lines {
				if rec.Lines[i].Text != want {
					t.Fatalf("line %d = %q, want %q", i+1, rec.Lines[i].Text, want)
				}
			}
		})
	}
}

// TestLocalReadDefaultWindowIs2000Lines: the default limit is 2000 (matching
// readMaxLines) and content matches the file byte for byte.
func TestLocalReadDefaultWindowIs2000Lines(t *testing.T) {
	loc, dir := newLocal(t)
	var b strings.Builder
	for i := 1; i <= 600; i++ {
		fmt.Fprintf(&b, "line %03d\n", i)
	}
	if b.Len() >= readMaxBytes {
		t.Fatalf("fixture is %d bytes; want < %d", b.Len(), readMaxBytes)
	}
	if err := os.WriteFile(filepath.Join(dir, "big.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := readRecord(t, loc, `{"path":"big.txt"}`)
	if rec.Limit != readMaxLines || rec.Total != 600 || len(rec.Lines) != 600 || !rec.Complete {
		t.Fatalf("default window = limit %d total %d rows %d complete %v", rec.Limit, rec.Total, len(rec.Lines), rec.Complete)
	}
	if rec.Content != b.String() {
		t.Fatalf("Content does not match the file byte for byte (%d vs %d bytes)", len(rec.Content), b.Len())
	}
}

// TestLocalReadImageContent: staged overlay reads carry the same content.
func TestLocalReadImageContent(t *testing.T) {
	body := "one\r\ntwo\n"
	v, cerr := ReadImage("staged.txt", []byte(body), 1, readMaxLines)
	if cerr != nil {
		t.Fatalf("ReadImage: %v", cerr)
	}
	var rec ReadRecord
	if err := json.Unmarshal(v, &rec); err != nil {
		t.Fatal(err)
	}
	if !rec.Staged || rec.Content != body || len(rec.Lines) != 2 || rec.Lines[0].Text != "one" {
		t.Fatalf("staged read = %+v", rec)
	}
}

// TestLocalReadContentIsNotLinesJoin reproduces the mixed-r1 failure shape:
// joining lines[].text with "\n" loses the trailing newline; content keeps it.
func TestLocalReadContentIsNotLinesJoin(t *testing.T) {
	loc, dir := newLocal(t)
	body := "alpha\nbeta\n"
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	rec := readRecord(t, loc, `{"path":"f.txt"}`)
	texts := make([]string, 0, len(rec.Lines))
	for _, l := range rec.Lines {
		texts = append(texts, l.Text)
	}
	if joined := strings.Join(texts, "\n"); joined != "alpha\nbeta" {
		t.Fatalf("lines join = %q, want the missing-trailing-newline shape", joined)
	}
	if rec.Content != body {
		t.Fatalf("content = %q, want exact source %q", rec.Content, body)
	}
}

// TestLocalReadFitsTheReplyFrameEvenUnderHeavyJSONEscaping: control bytes
// escape to six bytes each and the record carries both lines and content; the
// page must stop at a row boundary inside the reply budget instead of handing
// the host a value the 320 KiB frame refuses.
func TestLocalReadFitsTheReplyFrameEvenUnderHeavyJSONEscaping(t *testing.T) {
	loc, dir := newLocal(t)
	// 50 lines × 1000 \x01: ~50 KB raw, ~590 KB escaped (lines + content).
	var b strings.Builder
	line := strings.Repeat("\x01", 1000)
	for i := 0; i < 50; i++ {
		b.WriteString(line)
		b.WriteByte('\n')
	}
	if err := os.WriteFile(filepath.Join(dir, "ctl.txt"), []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	raw, cerr := call(t, loc, "read", `{"path":"ctl.txt"}`)
	if cerr != nil {
		t.Fatalf("read = %v, want a value inside the budget", cerr)
	}
	if len(raw) > readReplyBudget {
		t.Fatalf("serialized record = %d bytes; budget is %d", len(raw), readReplyBudget)
	}
	if len(raw) >= TheABI.Limits.ResponseBytes {
		t.Fatalf("serialized record = %d bytes; reply frame is %d", len(raw), TheABI.Limits.ResponseBytes)
	}
	var rec ReadRecord
	if err := json.Unmarshal(raw, &rec); err != nil {
		t.Fatal(err)
	}
	if rec.Complete {
		t.Fatalf("an escaped-budget-shortened page claimed complete: %+v", rec)
	}
	if reasons := strings.Join(rec.Reasons, " "); !strings.Contains(reasons, "JSON-escaped reply budget") {
		t.Fatalf("reasons = %v, want the JSON-escaped budget named", rec.Reasons)
	}
	if len(rec.Lines) == 0 {
		t.Fatal("the shortened page has no rows")
	}
	if rec.Lines[0].N != 1 || rec.Lines[len(rec.Lines)-1].N != len(rec.Lines) {
		t.Fatalf("rows = %d (first %d last %d), want a contiguous page from line 1", len(rec.Lines), rec.Lines[0].N, rec.Lines[len(rec.Lines)-1].N)
	}
	if !strings.Contains(rec.Footer, fmt.Sprintf("use offset=%d to continue", len(rec.Lines)+1)) {
		t.Fatalf("footer = %q, want the next offset after the shortened window", rec.Footer)
	}
	// The whole host reply envelope still fits the frame capacity.
	enc, err := encodeReply(reply{ID: 1, Value: raw}, TheABI.Limits.ResponseBytes)
	if err != nil || len(enc) > TheABI.Limits.ResponseBytes {
		t.Fatalf("encodeReply = %d bytes, %v; frame is %d", len(enc), err, TheABI.Limits.ResponseBytes)
	}
	// A normal ~48 KiB file still fits the page without shortening.
	body := strings.Repeat(strings.Repeat("x", 1000)+"\n", 48)
	if err := os.WriteFile(filepath.Join(dir, "plain.txt"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	plainRaw, cerr := call(t, loc, "read", `{"path":"plain.txt"}`)
	if cerr != nil || len(plainRaw) > readReplyBudget {
		t.Fatalf("plain read = %d bytes, %v; budget %d", len(plainRaw), cerr, readReplyBudget)
	}
	var plain ReadRecord
	if err := json.Unmarshal(plainRaw, &plain); err != nil {
		t.Fatal(err)
	}
	if !plain.Complete || plain.Content != body {
		t.Fatalf("plain read = complete %v content %d bytes, want complete and exact %d", plain.Complete, len(plain.Content), len(body))
	}
}
