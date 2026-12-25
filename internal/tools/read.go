package tools

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/adeotek/moca/internal/llm"
)

const (
	readMaxLines     = 2000
	readDefaultLines = 400 // the window when no limit is given
	readMaxBytes     = 50_000
	readMaxLineLen   = 2000
	readMaxFileSize  = 256 << 20
)

type readTool struct{}

// readRegularPrefix opens and reads up to limit bytes of a regular file
// without blocking on a FIFO or device (H-16 class): side reads that are not
// the guarded write path (ignore files, a database WAL header, a postimage
// check) use it so a planted FIFO cannot wedge the tool call.
func readRegularPrefix(path string, limit int64) ([]byte, error) {
	f, err := openRegularFile(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a regular file", path)
	}
	return io.ReadAll(io.LimitReader(f, limit+1))
}

func (readTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Name: "read", Description: "Read a text file (or a PNG/JPEG/GIF/WebP image on vision models). Returns lines as `N|content` plus a " +
		"`[lines A-B of TOTAL]` footer. Without limit it returns at most 400 lines; limit allows up to 2000 lines " +
		"(50K chars). Page with offset/limit, or search for the lines you need, instead of re-reading whole files. " +
		"Lines longer than 2000 chars are truncated. " +
		"Non-image binary files are refused. A file must be read before write/edit may change it.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","description":"File path, relative to the workdir or absolute"},` +
			`"offset":{"type":"integer","minimum":1,"description":"1-based first line (default 1)"},` +
			`"limit":{"type":"integer","minimum":1,"description":"Max lines to return (default 400, max 2000)"}},` +
			`"required":["path"],"additionalProperties":false}`)}
}

func (readTool) Run(_ context.Context, env *Env, input json.RawMessage) Result {
	var a struct {
		Path   string `json:"path"`
		Offset *int   `json:"offset"`
		Limit  *int   `json:"limit"`
	}
	if r := decode(input, &a); r != nil {
		return *r
	}
	offset, limit := 1, readDefaultLines
	if env.ReadDefaultLines > 0 {
		limit = env.ReadDefaultLines
	}
	if a.Offset != nil {
		offset = *a.Offset
	}
	if a.Limit != nil {
		limit = min(*a.Limit, readMaxLines)
	}
	maxBytes := readMaxBytes
	if env.MaxResultBytes > 0 && env.MaxResultBytes < maxBytes {
		maxBytes = env.MaxResultBytes
	}
	if offset < 1 || limit < 1 {
		return errorf("offset and limit must be >= 1")
	}
	abs, err := env.Paths.Resolve(a.Path, false)
	if err != nil {
		return errorf("%v", err)
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return errorf("%v", err)
	}
	if fi.IsDir() {
		return errorf("%s is a directory; use ls", a.Path)
	}
	if !fi.Mode().IsRegular() {
		return errorf("%s is not a regular file (%s); not read", a.Path, fi.Mode().Type())
	}
	if fi.Size() > readMaxFileSize {
		return errorf("%s is %d bytes; too large to read in one call (limit %d MB) — use shell (head/tail) or search",
			a.Path, fi.Size(), readMaxFileSize>>20)
	}
	f, err := openRegularFile(abs)
	if err != nil {
		return errorf("%v", err)
	}
	defer f.Close()
	dfi, err := f.Stat()
	if err != nil {
		return errorf("%v", err)
	}
	if !dfi.Mode().IsRegular() {
		return errorf("%s is not a regular file (%s); not read", a.Path, dfi.Mode().Type())
	}
	if dfi.Size() > readMaxFileSize {
		return errorf("%s is %d bytes; too large to read in one call (limit %d MB) — use shell (head/tail) or search",
			a.Path, dfi.Size(), readMaxFileSize>>20)
	}
	head := make([]byte, 8192)
	n, rerr := io.ReadFull(f, head)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return errorf("%v", rerr)
	}
	if mime := imageMimeOf(head[:n]); mime != "" {
		return readImage(env, f, a.Path, mime, dfi, head[:n])
	}
	if bytes.IndexByte(head[:n], 0) >= 0 {
		return errorf("%s is a binary file (%d bytes, %s); not shown", a.Path, dfi.Size(), http.DetectContentType(head[:n]))
	}

	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return errorf("%v", err)
	}
	h := sha256.New()
	cw := &countingHash{h: h}
	br := bufio.NewReaderSize(io.TeeReader(io.LimitReader(f, readMaxFileSize+1), cw), 64<<10)
	var sb strings.Builder
	lineNo, last, total := 0, offset-1, 0
	stoppedBytes := false
	for {
		line, more, rerr := readLine(br, readMaxLineLen)
		if rerr != nil {
			if rerr != io.EOF {
				return errorf("%v", rerr)
			}
			break
		}
		if cw.n > readMaxFileSize {
			return errorf("%s exceeds %d MB while reading — use shell (head/tail) or search", a.Path, readMaxFileSize>>20)
		}
		lineNo++
		total = lineNo
		if lineNo < offset || lineNo >= offset+limit || stoppedBytes {
			continue
		}
		if more {
			line += "[… line truncated]"
		}
		entry := fmt.Sprintf("%d|%s\n", lineNo, line)
		if sb.Len()+len(entry) > maxBytes && lineNo > offset {
			stoppedBytes = true
			continue // keep scanning to report the real total
		}
		sb.WriteString(entry)
		last = lineNo
	}
	if cw.n > readMaxFileSize {
		return errorf("%s exceeds %d MB while reading — use shell (head/tail) or search", a.Path, readMaxFileSize>>20)
	}
	recordRead := func() *ReadStamp {
		var sum [32]byte
		copy(sum[:], h.Sum(nil))
		var st *ReadStamp
		if env.Reads != nil {
			now, serr := os.Stat(abs)
			if serr == nil && os.SameFile(dfi, now) && now.Size() == cw.n {
				env.Reads.RecordStamp(abs, now.ModTime(), cw.n, sum)
				st = &ReadStamp{AbsPath: abs, Size: cw.n, SHA256: sum}
			}
		}
		rel := journalDisplay(env, abs)
		if isTestPath(rel) {
			env.TestSeen = true
			env.FailingTest = ""
		} else if env.TestSeen {
			env.TargetRead = true
		}
		return st
	}
	if total == 0 {
		return Result{Content: "[empty file]", Summary: a.Path, ReadStamp: recordRead()}
	}
	if offset > total {
		return errorf("offset %d is past the end (%d lines)", offset, total)
	}
	st := recordRead()
	footer := fmt.Sprintf("[lines %d-%d of %d]", offset, last, total)
	if last < total {
		footer = fmt.Sprintf("[lines %d-%d of %d — use offset=%d to continue, or search for what you need]", offset, last, total, last+1)
	}
	sb.WriteString(footer)
	return Result{Content: sb.String(), Summary: fmt.Sprintf("%s %d-%d/%d", a.Path, offset, last, total), ReadStamp: st}
}

type countingHash struct {
	h io.Writer
	n int64
}

func (c *countingHash) Write(p []byte) (int, error) {
	k, err := c.h.Write(p)
	c.n += int64(k)
	return k, err
}

// readLine reads one line (without its newline; a trailing \r is trimmed),
// capped at max bytes with more=true when the line continues past the cap.
// io.EOF is returned only when nothing was read.
func readLine(br *bufio.Reader, max int) (line string, more bool, err error) {
	var sb strings.Builder
	for {
		b, err := br.ReadByte()
		if err != nil {
			if sb.Len() > 0 {
				return sb.String(), more, nil
			}
			return "", false, err
		}
		if b == '\n' {
			return strings.TrimSuffix(sb.String(), "\r"), more, nil
		}
		if sb.Len() < max {
			sb.WriteByte(b)
		} else {
			more = true
		}
	}
}
