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
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// toolsJournal adapts session.Journal to tools.Journal. Begin carries the
// outer tool_use entry id and ordinal — never the provider call id, which a
// provider may reuse on two turns — so a record always names the exact
// occurrence it belongs to. tool is that occurrence's own registry name
// ('write', 'edit', 'shell', 'mcp', 'codemode'): the journal records it so a
// crash receipt names the call the user made, never a codemode construct
// inferred from the ops.
type toolsJournal struct {
	j       *session.Journal
	entryID string
	ordinal int
	tool    string
}

func (t toolsJournal) Begin(b tools.JournalBatch) error {
	targets := make([]session.JournalTarget, 0, len(b.Targets))
	for _, tg := range b.Targets {
		targets = append(targets, session.JournalTarget{Op: tg.Op, Path: tg.Path, Absent: tg.Absent,
			Bytes: tg.Bytes, SHA256: tg.SHA256, Pre: tg.Pre})
	}
	return t.j.Begin(t.entryID, t.ordinal, targets, t.tool)
}

func (t toolsJournal) Intent(tg tools.JournalTarget) error {
	return t.j.Intent(session.JournalTarget{Op: tg.Op, Path: tg.Path, Absent: tg.Absent})
}

func (t toolsJournal) Landed(tg tools.JournalTarget) error {
	return t.j.Landed(session.JournalTarget{Op: tg.Op, Path: tg.Path, Absent: tg.Absent,
		Bytes: tg.Bytes, SHA256: tg.SHA256, Pre: tg.Pre})
}

func (t toolsJournal) Abort(reason string) error { return t.j.Abort(reason) }

// BeginLive starts a live program's effect journal: the same outer occurrence
// and owning tool, no file targets. A live command's intent and outcome follow
// it.
func (t toolsJournal) BeginLive() error { return t.j.BeginLive(t.entryID, t.ordinal, t.tool) }

func (t toolsJournal) EffectIntent(e tools.JournalEffect) error {
	return t.j.EffectIntent(session.JournalEffect{Seq: e.Seq, Op: e.Op})
}

func (t toolsJournal) EffectOutcome(e tools.JournalEffect, outcome, cause string) error {
	return t.j.EffectOutcome(session.JournalEffect{Seq: e.Seq, Op: e.Op}, outcome, cause)
}

// openCallJournal opens this call's journal handle and binds it to the outer
// tool_use entry's ordinal. The error names the sidecar (or the missing
// occurrence) so a refusal can say what could not be proven and what to do;
// a nil handle is never a fallback for a mutating call.
func (a *Agent) openCallJournal(use session.Entry) (*session.Journal, int, error) {
	path, ok := a.opts.Session.ExistingPath()
	if !ok {
		return nil, -1, fmt.Errorf("%s: the session transcript has not been materialized, so its changeset journal has no sidecar",
			session.ChangesetJournalPath(a.opts.Session.Path()))
	}
	a.mu.Lock()
	entries := append([]session.Entry(nil), a.entries...)
	a.mu.Unlock()
	ordinal := session.ToolUseOrdinal(entries, use.ID)
	if use.ID == "" || ordinal < 0 {
		// Without the persisted tool_use entry there is no occurrence to join
		// a record to, so no journal: the call refuses rather than run with
		// an identity that cannot be reconciled.
		return nil, -1, fmt.Errorf("%s: the outer tool_use entry is not in the transcript, so the journal has no occurrence to bind",
			session.ChangesetJournalPath(path))
	}
	// The journal's begin record is fsynced and names this tool_use entry, so
	// the witness must be durable first: a machine crash between the two
	// writes must never leave a journal naming an entry the transcript lost
	// (resume cannot join it and would refuse the whole session).
	if err := a.opts.Session.Sync(); err != nil {
		return nil, -1, fmt.Errorf("%s: the transcript could not be fsynced before its changeset journal was opened: %w",
			session.ChangesetJournalPath(path), err)
	}
	j, err := session.OpenChangesetJournal(path)
	if err != nil {
		return nil, -1, err
	}
	return j, ordinal, nil
}

// journalRefusal is the one factual result a mutating direct call owes when
// its journal cannot be opened with verified exclusive ownership. It names
// the sidecar/lock (the wrapped error carries both paths) and the remedy, and
// says plainly that nothing ran: an unjournaled mutating call is never a
// fallback.
func journalRefusal(toolName string, err error) tools.Result {
	verb := "written"
	switch toolName {
	case "shell":
		verb = "run"
	case "mcp":
		verb = "made"
	}
	return tools.Result{IsError: true, Content: fmt.Sprintf(
		"refused: the changeset journal could not be opened with verified exclusive ownership (%v); the %s call was not dispatched and nothing was %s. Remedy: %s; moca will not run a mutating call unjournaled",
		err, toolName, verb, tools.JournalRemedy)}
}

// mcpIndexRead reports whether a direct mcp call is one of the proxy's
// read-only index reads (action=search/describe). They change nothing, so they
// open no journal: a session that only searched the index must leave no
// sidecar, exactly like a read.
func mcpIndexRead(call llm.ToolCall) bool {
	if call.Name != "mcp" {
		return false
	}
	var a struct {
		Action string `json:"action"`
	}
	if json.Unmarshal(call.Input, &a) != nil {
		return false
	}
	return a.Action == "search" || a.Action == "describe"
}

// runTool dispatches one outer call with its journal wired in. Every mutating
// direct call — write, edit, shell, mcp — is journaled in every mode; a
// read-only direct call (read, search, ls, web, and the mcp tool's
// action=search/describe index reads) opens nothing and takes no lock. In off
// mode a mutating call whose journal cannot be opened with
// verified exclusive ownership refuses before dispatch — never an unjournaled
// effect. Mode on's outer tool is codemode and the journal is required for
// the whole call: a stage or effect that cannot record itself refuses before
// writing or running. Mixed mode carries both families: direct read-only calls
// keep the unjournaled fast path, direct mutating calls journal and refuse via
// journalRefusal, and the outer codemode call journals like mode on — it is
// never routed by IsMutatingTool, which lists only the direct mutators.
func (a *Agent) withSubdirHint(call llm.ToolCall, res tools.Result) tools.Result {
	if a.subdirHints != nil && a.opts.Env != nil && a.opts.Env.Trusted && !res.IsError {
		if hint := a.subdirHints.Check(call); hint != "" {
			res = tools.AppendNotice(res, call.Name, "subdirHint", hint)
		}
	}
	return res
}

func (a *Agent) runTool(ctx context.Context, call llm.ToolCall, use session.Entry) (tools.Result, *session.Journal) {
	if call.Name == "shell" || call.Name == "codemode" {
		stop := a.startKeepalive(ctx)
		defer stop()
	}
	// The codemode outer call is journaled in on and mixed alike, explicitly:
	// IsMutatingTool lists only the direct mutators, so without this the
	// mixed-mode codemode call would short-circuit unjournaled and the stage
	// lane would land files with no crash journal at all.
	codemodeCall := call.Name == "codemode" && a.hasCodemode()
	if !codemodeCall && (!tools.IsMutatingTool(call.Name) || mcpIndexRead(call)) {
		return a.withSubdirHint(call, a.opts.Tools.Run(ctx, a.opts.Env, call)), nil
	}
	j, ordinal, jerr := a.openCallJournal(use)
	if jerr != nil {
		if !codemodeCall {
			return journalRefusal(call.Name, jerr), nil
		}
		slog.Warn("changeset journal unavailable; the codemode call will refuse its batch/effects", "err", jerr)
	}
	// The host identity of an admitted effect is the persisted outer
	// occurrence — the session header entry the journal binds to, the tool_use
	// entry id and its ordinal — never the provider call id.
	a.opts.Env.Effect = tools.EffectIdentity{}
	if j != nil {
		a.opts.Env.Journal = toolsJournal{j: j, entryID: use.ID, ordinal: ordinal, tool: call.Name}
		a.opts.Env.Effect = tools.EffectIdentity{Session: j.Identity().Entry, Entry: use.ID, Ordinal: ordinal}
	}
	a.opts.Env.JournalRequired = true
	defer func() {
		a.opts.Env.Journal = nil
		a.opts.Env.JournalRequired = false
		a.opts.Env.Effect = tools.EffectIdentity{}
	}()
	return a.withSubdirHint(call, a.opts.Tools.Run(ctx, a.opts.Env, call)), j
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
			return entries, fmt.Errorf("%w: the journal names tool_use entry %s, which is not in the transcript — refusing to guess which call it meant; the evidence is %s — delete that file to discard it and resume with a generic interrupted result",
				session.ErrJournalMismatch, u.Entry, session.ChangesetJournalPath(w.Path()))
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
		return fmt.Sprintf("recovered %s: %d commands completed, %d refused, %d not started, %d outcome unknown — no command was retried",
			u.InterruptedCall(), completed, refused, notStarted, unknown)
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
	return fmt.Sprintf("recovered %s: %d confirmed landed, %d unknown, %d not started — no write was retried",
		u.InterruptedCall(), confirmed, unknown, notStarted)
}
