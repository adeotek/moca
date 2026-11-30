package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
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
	prevLines, hasPrev := 0, false
	if fi, err := os.Stat(abs); err == nil && !fi.IsDir() {
		if n, err := countFileLines(abs); err == nil {
			prevLines, hasPrev = n, true
		}
	}
	w, err := prepareWrite(env, abs, []byte(a.Content))
	if err != nil {
		return errorf("%v", err)
	}
	if err := w.commit(env); err != nil {
		return errorf("%v", err)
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
		return Result{Content: fmt.Sprintf("created %s (%d lines)", a.Path, n), Summary: fmt.Sprintf("%s [+%d]", a.Path, n)}
	}
	return Result{Content: fmt.Sprintf("wrote %s (%d lines, was %d)", a.Path, n, prevLines), Summary: fmt.Sprintf("%s [+%d −%d]", a.Path, n, prevLines)}
}

// countFileLines counts a file's lines by streaming it (a previous version
// loaded the whole file just for the count).
func countFileLines(path string) (int, error) {
	f, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer f.Close()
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
