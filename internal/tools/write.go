package tools

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/adeotek/moca/internal/llm"
)

type writeTool struct{}

func (writeTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Name: "write", Description: "Create a file or replace its entire content. New files need " +
		"no prior read; an existing file must have been read in this session and be unchanged on disk since. " +
		"Parent directories are created. Prefer edit for changes to existing files.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","description":"File path, relative to the workdir or absolute"},` +
			`"content":{"type":"string","description":"Full file content"}},` +
			`"required":["path","content"],"additionalProperties":false}`)}
}

func countLines(s string) int {
	if s == "" {
		return 0
	}
	return strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
}

func (writeTool) Run(ctx context.Context, env *Env, input json.RawMessage) Result {
	var a struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if r := decode(input, &a); r != nil {
		return *r
	}
	abs, bad := writeTarget(ctx, env, a.Path)
	if bad != nil {
		return *bad
	}
	prevLines, hasPrev, exists := 0, false, false
	if fi, err := os.Stat(abs); err == nil && fi.Mode().IsRegular() {
		exists = true
		if n, err := countFileLines(abs); err == nil {
			prevLines, hasPrev = n, true
		}
	}
	// The failing-test protocol's gate applies to overwriting an existing
	// non-test file too (edit's rule, §10): a blind whole-file rewrite is the
	// same premature fix an edit would have refused. Creating new files and
	// writing test files stay open.
	if exists {
		if rel := journalDisplay(env, abs); !isTestPath(rel) {
			if msg := investigationRefusal(env, abs); msg != "" {
				if _, inSkills := skillRel(env, abs); !inSkills {
					env.internalRefusal = true // moca's own protocol: never recorded as project wisdom
					return errorf("%s", msg)
				}
			}
		}
	}
	w, err := prepareWrite(env, abs, []byte(a.Content))
	if err != nil {
		return errorf("%v", err)
	}
	sum := sha256.Sum256(w.data)
	w.skipRecord = true // the verified bytes below record the stamp without a reopen
	// The journal's begin and content-free intent are durable before the
	// commit; a required journal that could not record them refuses here,
	// when nothing has been written yet (P6b). The manifest derives
	// create/replace from the same absence marker the commit will see.
	jt, jbad := beginDirectFile(env, "", journalDisplay(env, abs), abs, w.data)
	if jbad != nil {
		return *jbad
	}
	if err := w.commit(env); err != nil {
		return errorf("%v", err)
	}
	if jt != nil {
		// A record only follows a postimage verified on disk: a write that
		// returned nil but left other bytes is unknown, not confirmed.
		if err := verifyDirectPost(abs, w.data); err != nil {
			return errorf("%s was written but its postimage could not be verified (%v); the journal keeps this call's intent, so a resume reports it unknown — read the file before changing it", a.Path, err)
		}
		if err := env.Journal.Landed(*jt); err != nil {
			slog.Debug("write: landed file could not be journaled; a resume reports it unknown", "path", a.Path, "err", err)
		}
	}
	var stamp *ReadStamp
	if env.Reads != nil {
		if now, serr := os.Stat(abs); serr == nil && now.Size() == int64(len(w.data)) {
			env.Reads.RecordStamp(abs, now.ModTime(), int64(len(w.data)), sum)
			stamp = &ReadStamp{AbsPath: abs, Size: int64(len(w.data)), SHA256: sum}
		}
	}
	if env.Plan {
		env.PlanWrote = true
	} else if _, ok := skillRel(env, abs); !ok {
		// A skill write is not a code change (F9): it must not disarm the
		// failing-test protocol or the repeat counter.
		noteChange(env, abs)
	}
	n := countLines(a.Content)
	if !hasPrev {
		return Result{Content: fmt.Sprintf("created %s (%d lines)", a.Path, n), Summary: fmt.Sprintf("%s [+%d]", a.Path, n), ReadStamp: stamp}
	}
	return Result{Content: fmt.Sprintf("wrote %s (%d lines, was %d)", a.Path, n, prevLines), Summary: fmt.Sprintf("%s [+%d −%d]", a.Path, n, prevLines), ReadStamp: stamp}
}

// countFileLines counts a file's lines by streaming it (a previous version
// loaded the whole file just for the count).
func countFileLines(path string) (int, error) {
	f, err := openRegularFile(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return 0, err
	}
	if !fi.Mode().IsRegular() {
		return 0, fmt.Errorf("%s is not a regular file (%s)", path, fi.Mode().Type())
	}
	var n, size int
	var last byte
	buf := make([]byte, 64<<10)
	for {
		k, rerr := f.Read(buf)
		if k > 0 {
			size += k
			last = buf[k-1]
			n += bytes.Count(buf[:k], []byte{'\n'})
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return 0, rerr
		}
	}
	if size == 0 {
		return 0, nil
	}
	if last != '\n' {
		n++
	}
	return n, nil
}
