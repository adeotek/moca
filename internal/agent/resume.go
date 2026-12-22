package agent

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/session"
)

// The retired codemode surfaces a legacy session header may carry. Decode
// tolerance only: resume refuses them (codemode has been removed).
const (
	legacySurfaceExclusive = "exclusive-surface/1"
	legacySurfaceMixed     = "mixed-stage-surface/1"
)

// Resumed reports a session opened by --resume/--continue: the TUI prints it
// once so the user knows the scrollback continues from a file.
type Resumed struct {
	ID8      string
	Messages int
}

func (Resumed) isEvent() {}

// Resume reopens a session file: the stored system prompt is reused verbatim
// (the same cache prefix and reproducible requests), the workdir from the
// header becomes the jail root, and the model/effort come from the latest
// model_change (else the header). The resuming process's --model/--effort win
// over the stored pair and are recorded as a model_change. Unanswered tool
// calls from a crash get Interrupted results before anything else. Yolo is
// never restored from the file — it comes from the resuming process's
// flag/config (§7.5). A session another moca process has open is refused
// (session.ErrInUse): repairing its in-flight calls would corrupt it.
func Resume(o StartOptions, path string) (*Agent, error) {
	// Everything that can fail without touching the file runs before the
	// writer opens: a resume that cannot work must not append repair entries.
	head, err := session.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(head) == 0 || head[0].Session == nil {
		return nil, fmt.Errorf("%s: not a moca session", path)
	}
	h := head[0].Session
	// Only from the session's own workdir: the caller's trust decision,
	// project rules and skills are the cwd's, so a session elsewhere would
	// run under another directory's permissions.
	if !session.InWorkdir(path, o.Workdir) {
		return nil, fmt.Errorf("session %s belongs to another directory (%s); resume it from there", filepath.Base(path), h.Workdir)
	}
	if fi, err := os.Stat(h.Workdir); err != nil || !fi.IsDir() {
		if err == nil {
			err = errors.New("not a directory")
		}
		return nil, fmt.Errorf("session workdir %s is not available: %w", h.Workdir, err)
	}
	// Legacy codemode sessions are refused before prepare opens a registry or
	// writes a repair entry (§10.6, Phase 3B policy): a session whose stored
	// prompt promised a surface this build no longer declares must not be
	// "successfully" resumed into an 8-tool run. The typed decode drops the
	// donor keys, so the raw header is the only place they are visible.
	raw, err := session.ReadRawHeader(path)
	if err != nil {
		return nil, err
	}
	if keys := session.RawHeaderCodemodeKeys(raw); len(keys) > 0 {
		return nil, fmt.Errorf("%s: a donor-marked codemode session (header keys: %s); this build has no codemode surface, so it cannot read that donor header. Resume it with the build that wrote it or start a new session",
			filepath.Base(path), strings.Join(keys, ", "))
	}
	// Accept "" only: pre-upgrade 8-tool sessions (including Branch 3C
	// transcripts carrying ignored codemode_toggle entries) resume normally.
	// The retired surfaces and any unknown revision are refused outright.
	switch h.CodemodeSurface {
	case "":
		// the ordinary 8-tool surface
	case legacySurfaceExclusive, legacySurfaceMixed:
		return nil, fmt.Errorf("%s: session froze the retired codemode surface %q; codemode has been removed, so this session cannot be resumed. Resume it with the build that wrote it or start a new session",
			filepath.Base(path), h.CodemodeSurface)
	default:
		return nil, fmt.Errorf("%s: session froze codemode surface %q, which this build does not know (codemode has been removed); restore the build that wrote it or start a new session",
			filepath.Base(path), h.CodemodeSurface)
	}
	stored, storedEffort := h.Model, llm.Effort(h.Effort)
	for _, e := range head {
		if e.Type == session.TypeModelChange {
			stored, storedEffort = e.ModelChange.Model, llm.Effort(e.ModelChange.Effort)
		}
	}
	// The resuming process's flags win (§12.5): --model replaces the stored
	// model (which may no longer be configured at all) and --effort the stored
	// level.
	model, effort := stored, storedEffort
	if o.Model != "" {
		model = o.Model
	}
	if o.Effort != "" {
		e, err := llm.ParseEffort(o.Effort)
		if err != nil {
			return nil, err
		}
		effort = e
	}
	resumeModel := ""
	if o.Model == "" {
		resumeModel = stored
	}
	st, err := prepare(o, h.Workdir, false, h.SpillDir, resumeModel)
	if err != nil {
		var se *StartError
		if errors.As(err, &se) {
			return nil, fmt.Errorf("resume: session workdir %s: %w", h.Workdir, err)
		}
		return nil, err
	}
	// The frozen prompt carries the date the session started: the skill
	// guard's provenance check must accept that date, not only the resume
	// day (prepare() stamps time.Now(), which is right for a fresh Start).
	if !h.StartedAt.IsZero() {
		st.sessionDate = h.StartedAt
	}
	if _, _, err := st.reg.Resolve(model); err != nil {
		if errors.Is(err, provider.ErrUnknownModel) && o.Model == "" {
			return nil, fmt.Errorf("resume: the session's model is not configured (%w); pass --model <provider/model> to continue with another", err)
		}
		return nil, fmt.Errorf("resume: %w", err)
	}
	if model != stored {
		if err := st.reg.CheckCredential(model); err != nil {
			return nil, err
		}
	}

	if o.InitCtx != nil && o.InitCtx.Err() != nil {
		return nil, o.InitCtx.Err()
	}

	w, entries, err := session.Open(path)
	if err != nil {
		if errors.Is(err, session.ErrInUse) {
			return nil, &StartError{err}
		}
		return nil, err
	}
	// Journal reconciliation runs before generic Repair in every mode, under
	// the same ownership: an unanswered use with journal evidence gets ONE
	// factual result (confirmed/unknown/not-started rows), a committed result
	// wins once, and occurrence-aware RepairPairs then handles the genuinely
	// unanswered siblings. Nothing is re-executed. A journal this process
	// cannot own refuses the resume before anything is appended.
	if entries, err = reconcileJournal(w, entries, o.Emit); err != nil {
		w.Close()
		var se *StartError
		if errors.Is(err, session.ErrJournalHeld) && !errors.As(err, &se) {
			return nil, &StartError{err}
		}
		return nil, err
	}
	for _, p := range session.RepairPairs(entries, session.Interrupted) {
		e, aerr := w.Append(p.Result)
		if aerr != nil {
			w.Close()
			return nil, aerr
		}
		entries = append(entries, e)
	}
	a, err := build(o, st, w, h.SystemPrompt, model, effort, entries, filepath.Join(config.DataDir(), "snapshot"))
	if err != nil {
		w.Close()
		return nil, fmt.Errorf("resume: %w", err)
	}
	// A process restart never resumes a goal autonomously: the recovered
	// active state becomes a paused transition with a fixed host reason, and
	// only an explicit /goal resume (a fresh round budget) starts new work.
	if g, ok := a.Goal(); ok && g.Status == session.GoalActive {
		if err := a.pauseWithReason(g.ID, "moca restarted while the goal was active"); err != nil {
			w.Close()
			return nil, fmt.Errorf("resume: %w", err)
		}
	}
	if model != stored || a.effort != storedEffort {
		a.recordModel()
	}
	if o.Model == "" && stored == o.Config.ModelHard && o.Config.Model != stored {
		a.restoreHard()
	}
	a.emit(Resumed{ID8: w.ID8(), Messages: len(session.Messages(entries))})
	return a, nil
}
