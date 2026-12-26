package tools

import (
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

type editTool struct{}

// editMaxOutput caps the model-facing diff an edit returns; the full diff is
// spilled for offset/limit reads instead of injected into every later turn.
const editMaxOutput = 8_000

func (editTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Name: "edit", Description: "Replace old_string with new_string in a file that was read in " +
		"this session. old_string must match exactly once (include surrounding lines to disambiguate) unless " +
		"replace_all is set. If no exact match exists, one whitespace-insensitive match is accepted and " +
		"new_string is re-indented to fit. Copy text without read's `N|` prefixes. Returns a unified diff.",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"path":{"type":"string","description":"File path"},` +
			`"old_string":{"type":"string","description":"Exact text to replace (non-empty)"},` +
			`"new_string":{"type":"string","description":"Replacement text"},` +
			`"replace_all":{"type":"boolean","description":"Replace every exact occurrence (default false)"}},` +
			`"required":["path","old_string","new_string"],"additionalProperties":false}`)}
}

func (editTool) Run(ctx context.Context, env *Env, input json.RawMessage) Result {
	var a struct {
		Path       string `json:"path"`
		OldString  string `json:"old_string"`
		NewString  string `json:"new_string"`
		ReplaceAll bool   `json:"replace_all"`
	}
	if r := decode(input, &a); r != nil {
		return *r
	}
	abs, bad := writeTarget(ctx, env, a.Path)
	if bad != nil {
		return *bad
	}
	// One admitted descriptor reads the preimage: the freshness check and the
	// journal's pre digest both come from these bytes, so the file is not
	// opened and hashed again for each of those (§14).
	f, err := openRegularFile(abs)
	if err != nil {
		return errorf("%v (edit changes existing files; use write to create one)", err)
	}
	dfi, err := f.Stat()
	if err != nil {
		f.Close()
		return errorf("%v", err)
	}
	if !dfi.Mode().IsRegular() {
		f.Close()
		return errorf("%s is not a regular file (%s)", a.Path, dfi.Mode().Type())
	}
	if dfi.Size() > readMaxFileSize {
		f.Close()
		return errorf("%s is %d bytes; too large to edit in one call (limit %d MB)", a.Path, dfi.Size(), readMaxFileSize>>20)
	}
	rel := journalDisplay(env, abs)
	// The failing-test protocol's gate runs before the freshness check and
	// exempts test files exactly as write does (`write` over a test file stays
	// open; a second run's TestSeen reset must not lock an already-read test).
	// Both path-only refusals run before the bytes are read: an unread or
	// gated multi-megabyte file must not be pulled into memory to be refused.
	if !isTestPath(rel) {
		if msg := investigationRefusal(env, abs); msg != "" {
			if _, inSkills := skillRel(env, abs); !inSkills {
				f.Close()
				env.internalRefusal = true // moca's own protocol: never recorded as project wisdom
				return errorf("%s", msg)
			}
		}
	}
	if env.Reads != nil && !env.Reads.Has(abs) {
		f.Close()
		return errorf("%s exists and has not been read in this session; read it first", abs)
	}
	orig, err := io.ReadAll(io.LimitReader(f, readMaxFileSize+1))
	f.Close()
	if err != nil {
		return errorf("%v", err)
	}
	if len(orig) > readMaxFileSize {
		return errorf("%s is larger than %d MB; too large to edit in one call", a.Path, readMaxFileSize>>20)
	}
	if env.Reads != nil {
		if err := env.Reads.CheckBytes(abs, orig); err != nil {
			return errorf("%v", err)
		}
	}
	out, hunks, err := applyEdit(orig, a.OldString, a.NewString, a.ReplaceAll)
	if err != nil {
		return errorf("%s: %v", a.Path, err)
	}
	w, err := prepareWriteWith(env, abs, out, false)
	if err != nil {
		return errorf("%v", err)
	}
	// The journal's begin and content-free intent are durable before the
	// commit; a required journal that could not record them refuses here,
	// when nothing has been written yet (P6b). The preimage digest comes from
	// the bytes read above, not a second open.
	jt, jbad := beginDirectFileWith(env, "edit", rel, out, sumHex(orig), false)
	if jbad != nil {
		return *jbad
	}
	w.skipRecord = true // the post-commit RecordStamp below records the verified bytes
	if err := w.commit(env); err != nil {
		return errorf("%v", err)
	}
	if jt != nil {
		if err := verifyDirectPost(abs, w.data); err != nil {
			return errorf("%s was written but its postimage could not be verified (%v); the journal keeps this call's intent, so a resume reports it unknown — read the file before changing it", a.Path, err)
		}
		if err := env.Journal.Landed(*jt); err != nil {
			slog.Debug("edit: landed file could not be journaled; a resume reports it unknown", "path", a.Path, "err", err)
		}
	}
	var stamp *ReadStamp
	if env.Reads != nil {
		if now, serr := os.Stat(abs); serr == nil && now.Size() == int64(len(out)) {
			sum := sha256.Sum256(out)
			env.Reads.RecordStamp(abs, now.ModTime(), int64(len(out)), sum)
			stamp = &ReadStamp{AbsPath: abs, Size: int64(len(out)), SHA256: sum}
		}
	}
	if env.Plan {
		env.PlanWrote = true
	} else if _, ok := skillRel(env, abs); !ok {
		noteChange(env, abs)
	}
	norm := func(b []byte) []string {
		return splitLines(strings.ReplaceAll(strings.TrimPrefix(string(b), "\ufeff"), "\r\n", "\n"))
	}
	oL, nL := norm(orig), norm(out)
	fullDiff := formatDiff(a.Path, oL, nL, hunks)
	detail := Truncate(fullDiff, shellDetailMax)
	adds, dels := 0, 0
	for _, l := range strings.Split(fullDiff, "\n")[2:] { // skip the ---/+++ header
		switch {
		case strings.HasPrefix(l, "+"):
			adds++
		case strings.HasPrefix(l, "-"):
			dels++
		}
	}
	if env.editCounts == nil {
		env.editCounts = map[string]int{}
	}
	env.editCounts[abs]++
	modelDiff := fullDiff
	if env.editCounts[abs] >= 3 {
		// Third and later edit of the same file this run: compact context
		// (1 line, long unchanged lines clipped) while Detail keeps the full
		// 2-line render for the TUI pager.
		modelDiff = formatDiffWithContext(a.Path, oL, nL, hunks, 1, 160)
	}
	var ranges []string
	shift := 0
	for _, h := range hunks {
		start := h.Line + shift
		ranges = append(ranges, fmt.Sprintf("%d-%d", start, start+max(len(h.New), 1)-1))
		shift += len(h.New) - len(h.Old)
	}
	body := modelDiff
	tail := fmt.Sprintf("changed lines %s; file now %d lines", strings.Join(ranges, ", "), len(nL))
	capOut := env.ResultCap(editMaxOutput)
	if len(modelDiff)+len(tail) > capOut {
		note := ""
		if n, _ := Spill(env, "edit", fullDiff); n != "" {
			note = n + "\n"
		}
		// The whole model-facing result stays within the (profile-scaled)
		// edit cap — the spill note and summary included — so a capped edit
		// is not itself a big tool result. 64 bytes cover Truncate's marker.
		budget := capOut - len(tail) - len(note) - 64
		if budget < 0 {
			budget = 0
		}
		body = Truncate(modelDiff, budget)
		if !strings.HasSuffix(body, "\n") {
			body += "\n"
		}
		body += note
	}
	content := body + tail
	return Result{Content: content, Summary: fmt.Sprintf("%s [+%d −%d]", a.Path, adds, dels), Detail: detail, ReadStamp: stamp}
}
