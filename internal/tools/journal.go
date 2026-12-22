package tools

import "strings"

// The batch's crash journal, structurally: internal/session owns the sidecar
// and internal/agent binds it to the outer tool_use identity; tools only
// records phases. The interface is here, not in session, because tools and
// session never import each other (AGENTS.md's layering).
//
// Ordering is the contract: Begin returns before the first change, Intent
// returns before each target's effect, and Landed returns after the postimage
// was verified. A failure from any of them is a refusal to continue with this
// batch, never a reason to write anyway.

// JournalRemedy is the one remedy every mutating call's journal refusal
// names: exclusive ownership is per session transcript, so a journal
// another process owns cannot be shared. It says outright that retrying in
// this session cannot succeed: the old wording ended in "and retry", which a
// model reads as an instruction and follows — a held lock is unbreakable from
// inside, so each retry bought another full round trip and nothing else (the
// S3 scenario in test/windows/win-test.ps1 spun on it for 115k tokens).
const JournalRemedy = "only one moca process can own a session's journal — another process holds this one, so retrying here cannot succeed; tell the user to close the other moca process (or resume a copy of the transcript) before trying again"

// JournalPendingRemedy is the remedy for a journal this process can own but
// must not extend: an earlier batch in this transcript is unfinished, and only
// a resume can reconcile it. It is deliberately different from JournalRemedy:
// telling the user to close a process that does not exist is a false lead.
const JournalPendingRemedy = "an earlier batch in this transcript was interrupted and must be reconciled first; retrying here cannot succeed, so resume this transcript to reconcile it before changing anything"

// journalRefusalRemedy picks the remedy that matches the journal error: a held
// lock names the other process, while unfinished evidence names the resume.
// The two sentinels live in internal/session, which this package cannot import
// (AGENTS.md's layering), so the match is on their stable text.
func journalRefusalRemedy(err error) string {
	if err != nil && strings.Contains(err.Error(), "unfinished changeset journal") {
		return JournalPendingRemedy
	}
	return JournalRemedy
}

// Journal is one outer call's crash journal.
type Journal interface {
	Begin(batch JournalBatch) error
	Intent(target JournalTarget) error
	Landed(target JournalTarget) error
	Abort(reason string) error
	// P3a live effects. BeginLive returns before the program's first effect;
	// EffectIntent returns before that effect is dispatched and EffectOutcome
	// after it is joined. A live effect never becomes a file target, and an
	// unknown outcome is a fact about what this journal knows, never a claim
	// that the command did not run.
	BeginLive() error
	EffectIntent(effect JournalEffect) error
	EffectOutcome(effect JournalEffect, outcome, cause string) error
}

// JournalBatch is the immutable manifest the begin record carries: every
// target in declaration order with its operation, path, absence marker and the
// whole image's digest.
type JournalBatch struct {
	Targets []JournalTarget
}

// JournalTarget is one file of the batch. Pre is the preimage's digest ("" for
// an absent target); SHA256 the proposed whole image's digest.
type JournalTarget struct {
	Op     string
	Path   string
	Absent bool
	Bytes  int
	SHA256 string
	Pre    string
}

// JournalEffect is one live effect's content-free identity: the operation
// class (shell) and the increasing inner sequence the host bound to this outer
// call. Command text, arguments and output never enter the journal.
type JournalEffect struct {
	Seq int
	Op  string
}

// The four effect outcomes: one name for one host fact, so a tool and the
// journal cannot drift.
const (
	EffectNotStarted = "not_started"
	EffectRefused    = "refused"
	EffectCompleted  = "completed"
	EffectUnknown    = "outcome_unknown"
)
