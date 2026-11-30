package tools

// The batch's crash journal, structurally: internal/session owns the sidecar
// and internal/agent binds it to the outer tool_use identity; tools only
// records phases. The interface is here, not in session, because tools and
// session never import each other (AGENTS.md's layering).
//
// Ordering is the contract: Begin returns before the first change, Intent
// returns before each target's effect, and Landed returns after the postimage
// was verified. A failure from any of them is a refusal to continue with this
// batch, never a reason to write anyway.

// Journal is one outer call's crash journal.
type Journal interface {
	Begin(batch JournalBatch) error
	Intent(target JournalTarget) error
	Landed(target JournalTarget) error
	Abort(reason string) error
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
