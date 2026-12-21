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
	// Surface mismatch is refused before prepare opens a registry or writes a
	// repair entry (§10.6): a session this build cannot honor must not be
	// "successfully" resumed into a run whose stored prompt promises a surface
	// it does not declare. The typed decode below drops the donor keys, so the
	// raw header is the only place they are visible.
	raw, err := session.ReadRawHeader(path)
	if err != nil {
		return nil, err
	}
	// A donor-marked header is incompatible with both modes: its stored prompt
	// describes a surface neither this build's off nor its on defines.
	if keys := session.RawHeaderCodemodeKeys(raw); len(keys) > 0 {
		return nil, fmt.Errorf("%s: a donor-marked codemode session (header keys: %s); this build declares codemode surface %q, which cannot read that donor header. Resume it with the build that wrote it or start a new session",
			filepath.Base(path), strings.Join(keys, ", "), codemodeSurfaceV1)
	}
	// The frozen surface must match the mode this process runs, in both
	// directions, and an unknown revision is refused in every mode (§2).
	mode := o.Config.CodemodeMode()
	want := expectedSurface(mode)
	switch {
	case h.CodemodeSurface != "" && h.CodemodeSurface != codemodeSurfaceV1 && h.CodemodeSurface != codemodeSurfaceMixedV1:
		return nil, fmt.Errorf("%s: session froze codemode surface %q, which this build does not know (it declares %q for codemode.mode %q); restore the build that wrote it or start a new session",
			filepath.Base(path), h.CodemodeSurface, want, mode)
	case h.CodemodeSurface == "" && mode != config.CodemodeOff:
		return nil, fmt.Errorf("%s: this session started with codemode.mode \"off\" (its header freezes no surface), and this build runs codemode.mode %q declaring %q. Resume it with codemode.mode \"off\" or start a new session",
			filepath.Base(path), mode, want)
	case h.CodemodeSurface != want:
		return nil, fmt.Errorf("%s: session froze codemode surface %q; this build runs codemode.mode %q and declares %q. Resume it with codemode.mode %q or start a new session",
			filepath.Base(path), h.CodemodeSurface, mode, want, modeForSurface(h.CodemodeSurface))
	}
	// The runtime codemode toggle is restored from the transcript (latest
	// codemode_toggle entry) and the --codemode flag forces it on. The header
	// surface stays the config's frozen one: an off-prompt session resumes
	// under codemode.mode off whether or not its toggle is on (§4).
	toggleOn := false
	if mode == config.CodemodeOff {
		if on, ok := session.LatestCodemodeToggle(head); ok {
			toggleOn = on
		}
		if o.Codemode {
			toggleOn = true
		}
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
	// The ownership probe takes the real journal lock, and a live session's
	// tool call needs that same lock: it runs only after session.Open (which
	// refuses a transcript another process holds), so a second --resume can
	// never contend with a running session's Begin. session.Open makes the
	// tail whole (it drops a torn final line and terminates the file with a
	// newline), so a refusal here can leave that repair behind — but it
	// appends no entry and changes no record. A platform (or a live
	// peer) that cannot give verified exclusive ownership refuses the resume
	// — never an unlocked reconciliation.
	if mode == config.CodemodeOn || mode == config.CodemodeMixed || toggleOn {
		if perr := session.ProbeJournalOwnership(path); perr != nil {
			w.Close()
			return nil, &StartError{fmt.Errorf("%s: codemode is active (codemode.mode %q, toggle %v), so resume needs verified exclusive changeset-journal ownership: %w", filepath.Base(path), mode, toggleOn, perr)}
		}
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
