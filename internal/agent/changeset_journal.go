package agent

// The changeset journal's two agent-side halves (plan §4.2, P2b-2): the
// adapter that binds one outer tool_use's persisted entry identity to the
// session's sidecar, and the second-process reconciliation that runs before
// session.Repair.
//
// The journal belongs to internal/session (the sidecar, its ownership and the
// records); internal/tools only records phases through a structural interface;
// this file is the only place that knows both, which keeps the packages'
// import direction intact.

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// toolsJournal adapts session.Journal to tools.Journal. Begin carries the
// outer tool_use entry id and ordinal — never the provider call id, which a
// provider may reuse on two turns — so a record always names the exact
// occurrence it belongs to.
type toolsJournal struct {
	j       *session.Journal
	entryID string
	ordinal int
}

func (t toolsJournal) Begin(b tools.JournalBatch) error {
	targets := make([]session.JournalTarget, 0, len(b.Targets))
	for _, tg := range b.Targets {
		targets = append(targets, session.JournalTarget{Op: tg.Op, Path: tg.Path, Absent: tg.Absent,
			Bytes: tg.Bytes, SHA256: tg.SHA256, Pre: tg.Pre})
	}
	return t.j.Begin(t.entryID, t.ordinal, targets)
}

func (t toolsJournal) Intent(tg tools.JournalTarget) error {
	return t.j.Intent(session.JournalTarget{Op: tg.Op, Path: tg.Path, Absent: tg.Absent})
}

func (t toolsJournal) Landed(tg tools.JournalTarget) error {
	return t.j.Landed(session.JournalTarget{Op: tg.Op, Path: tg.Path, Absent: tg.Absent,
		Bytes: tg.Bytes, SHA256: tg.SHA256, Pre: tg.Pre})
}

func (t toolsJournal) Abort(reason string) error { return t.j.Abort(reason) }

// BeginLive starts a live program's effect journal: the same outer occurrence,
// no file targets. A live command's intent and outcome follow it.
func (t toolsJournal) BeginLive() error { return t.j.BeginLive(t.entryID, t.ordinal) }

func (t toolsJournal) EffectIntent(e tools.JournalEffect) error {
	return t.j.EffectIntent(session.JournalEffect{Seq: e.Seq, Op: e.Op})
}

func (t toolsJournal) EffectOutcome(e tools.JournalEffect, outcome, cause string) error {
	return t.j.EffectOutcome(session.JournalEffect{Seq: e.Seq, Op: e.Op}, outcome, cause)
}

// openCallJournal opens this call's journal handle and binds it to the outer
// tool_use entry's ordinal. A failure is logged and represented by a nil
// handle: the batch then refuses (Env.JournalRequired), because an unlocked
// journal is not a fallback.
func (a *Agent) openCallJournal(use session.Entry) (*session.Journal, int) {
	path, ok := a.opts.Session.ExistingPath()
	if !ok {
		slog.Warn("changeset journal: the session has not materialized; file batches will refuse")
		return nil, -1
	}
	a.mu.Lock()
	entries := append([]session.Entry(nil), a.entries...)
	a.mu.Unlock()
	ordinal := session.ToolUseOrdinal(entries, use.ID)
	if use.ID == "" || ordinal < 0 {
		// Without the persisted tool_use entry there is no occurrence to join
		// a record to, so no journal: the batch will refuse rather than write
		// with an identity that cannot be reconciled.
		slog.Warn("changeset journal: the outer tool_use entry is not in the transcript; file batches will refuse")
		return nil, -1
	}
	j, err := session.OpenChangesetJournal(path)
	if err != nil {
		slog.Warn("changeset journal unavailable; file batches will refuse", "err", err)
		return nil, -1
	}
	return j, ordinal
}

// runTool dispatches one outer call with its journal wired in. In off mode the
// env is untouched. In on mode the journal is required for the duration of the
// call: a stage that cannot record its begin refuses before writing.
func (a *Agent) runTool(ctx context.Context, call llm.ToolCall, use session.Entry) (tools.Result, *session.Journal) {
	if !a.codemode {
		return a.opts.Tools.Run(ctx, a.opts.Env, call), nil
	}
	j, ordinal := a.openCallJournal(use)
	// The host identity of an admitted live effect is the persisted outer
	// occurrence — the session header entry the journal binds to, the tool_use
	// entry id and its ordinal — never the provider call id.
	a.opts.Env.Effect = tools.EffectIdentity{}
	if j != nil {
		a.opts.Env.Journal = toolsJournal{j: j, entryID: use.ID, ordinal: ordinal}
		a.opts.Env.Effect = tools.EffectIdentity{Session: j.Identity().Entry, Entry: use.ID, Ordinal: ordinal}
	}
	a.opts.Env.JournalRequired = true
	defer func() {
		a.opts.Env.Journal = nil
		a.opts.Env.JournalRequired = false
		a.opts.Env.Effect = tools.EffectIdentity{}
	}()
	return a.opts.Tools.Run(ctx, a.opts.Env, call), j
}

// reconcileJournal runs before session.Repair on a second-process resume. It
// re-reads the journal under verified ownership, joins each batch to its exact
// outer tool_use occurrence, and — only when no committed result answers that
// occurrence — appends ONE factual result with confirmed/unknown/not-started
// rows. It never re-executes a write, never reconstructs a store delta, and
// retires the evidence only after the receipt is fsynced.
func reconcileJournal(w *session.Writer, entries []session.Entry, emit func(Event)) ([]session.Entry, error) {
	j, err := session.OpenChangesetJournal(w.Path())
	if err != nil {
		return entries, err
	}
	recs := j.Records()
	if len(recs) == 0 {
		// No evidence (or only an empty lock file): nothing to reconcile.
		if err := j.Retire(); err != nil {
			return entries, err
		}
		return entries, nil
	}
	uses, err := session.JournalUses(recs)
	if err != nil {
		_ = j.Close()
		return entries, err
	}
	answered := session.AnsweredUses(entries)
	for _, u := range uses {
		use, ok := session.EntryByID(entries, u.Entry)
		if !ok || use.Type != session.TypeToolUse || use.ToolUse == nil {
			_ = j.Close()
			return entries, fmt.Errorf("%w: the journal names tool_use entry %s, which is not in the transcript — refusing to guess which call it meant", session.ErrJournalMismatch, u.Entry)
		}
		if answered[u.Entry] {
			// A committed result wins once: no second receipt for this use.
			continue
		}
		e, aerr := session.AppendWithJournal(w, session.Entry{Type: session.TypeToolResult,
			ToolResult: &llm.ToolResult{CallID: use.ToolUse.Call.ID, Content: u.Receipt(), IsError: true}}, j)
		if aerr != nil {
			_ = j.Close()
			return entries, aerr
		}
		entries = append(entries, e)
		if emit != nil {
			emit(Warning{recoveredBatchWarning(u)})
		}
	}
	// The receipts are durable (AppendWithJournal fsyncs and writes the
	// terminal record); the evidence may now be removed.
	if err := j.Retire(); err != nil {
		return entries, err
	}
	return entries, nil
}

// recoveredBatchWarning is the bounded human notice for one reconciled batch:
// counts only, never file contents.
func recoveredBatchWarning(u session.JournalUse) string {
	if u.Live {
		var completed, refused, notStarted, unknown int
		for _, r := range u.Effects() {
			switch r.Status {
			case "completed":
				completed++
			case "refused":
				refused++
			case "not_started":
				notStarted++
			default:
				unknown++
			}
		}
		return fmt.Sprintf("recovered an interrupted live program: %d commands completed, %d refused, %d not started, %d outcome unknown — no command was retried",
			completed, refused, notStarted, unknown)
	}
	var confirmed, unknown, notStarted int
	for _, r := range u.Rows() {
		switch r.Status {
		case "confirmed":
			confirmed++
		case "unknown":
			unknown++
		default:
			notStarted++
		}
	}
	return fmt.Sprintf("recovered an interrupted file batch: %d confirmed landed, %d unknown, %d not started — no write was retried",
		confirmed, unknown, notStarted)
}
