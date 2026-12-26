// Package session owns the append-only JSONL transcript (§8) and the
// pre-edit snapshot store (§4).
package session

import (
	"time"

	"github.com/adeotek/moca/internal/llm"
)

const (
	TypeSession        = "session"
	TypeMessage        = "message"
	TypeToolUse        = "tool_use"
	TypeToolResult     = "tool_result"
	TypeCompaction     = "compaction"
	TypeModelChange    = "model_change"
	TypeSnapshot       = "snapshot"
	TypeError          = "error"
	TypePermissionMode = "permission_mode"
	TypeElision        = "elision"
	// TypeTrim marks a request-only head+tail window over persisted entries.
	// The transcript keeps the original; audit shows the notice, request uses
	// the window.
	TypeTrim = "trim"
	// TypeGoal is a full goal-state snapshot (§8/§14, v0.8.0): every
	// transition appends one, so the latest goal entry is the live state and
	// the history stays append-only. It is pre-conversation metadata: a goal
	// does not materialize a deferred session by itself.
	TypeGoal = "goal"
	// TypeGoalReview is one evidence-only reviewer call: its Usage/Cost make
	// the reviewer's spend durable through the same accounting as every
	// request, and its Model names what produced it. It never carries
	// reviewer text into the conversation.
	TypeGoalReview = "goal_review"
)

const (
	AbortedByUser = "aborted by user"
	Interrupted   = "interrupted — moca exited before completion"
)

type Header struct {
	Workdir      string    `json:"workdir"`
	Provider     string    `json:"provider"`
	Model        string    `json:"model"`
	Effort       string    `json:"effort"`
	StartedAt    time.Time `json:"startedAt"`
	MocaVersion  string    `json:"mocaVersion"`
	SystemPrompt string    `json:"systemPrompt"`
	Yolo         bool      `json:"yolo,omitempty"`
	Mode         string    `json:"mode,omitempty"` // recorded permission mode ("default" kept implicit for old sessions)
	// SelfManagedSkills records that the session's system prompt carries the
	// self-managed skills block. Resume reads it back instead of probing the
	// stored prompt, whose text embeds an absolute path (a moved repo or a
	// changed symlink layout would make the probe lie) — M7.
	SelfManagedSkills bool `json:"selfManagedSkills,omitempty"`
	// SpillDir is the session-scoped overflow directory admitted to the jail.
	// It is chosen before the header and reused on resume; old headers have
	// none and use a degraded stub for their pointers.
	SpillDir string `json:"spillDir,omitempty"`
}

type PermissionMode struct {
	Yolo bool   `json:"yolo"`
	Plan bool   `json:"plan,omitempty"`
	Mode string `json:"mode,omitempty"` // empty = the legacy yolo flag only
}

type ToolUse struct {
	MessageID string       `json:"messageId"`
	Call      llm.ToolCall `json:"call"`
}

type Compaction struct {
	Summary          string    `json:"summary"`
	FirstKeptEntryID string    `json:"firstKeptEntryId"`
	TokensBefore     int       `json:"tokensBefore"`
	Usage            llm.Usage `json:"usage"`
	ReadFiles        []string  `json:"readFiles,omitempty"`
	ModifiedFiles    []string  `json:"modifiedFiles,omitempty"`
	// Telemetry for /cost, status and the evals. Additive; old readers ignore.
	TokensAfter   int    `json:"tokensAfter,omitempty"`
	PrunedTokens  int    `json:"prunedTokens,omitempty"`
	SummaryTokens int    `json:"summaryTokens,omitempty"`
	Fallback      bool   `json:"fallback,omitempty"`
	SkipReason    string `json:"skipReason,omitempty"`
	// SummaryState is the deterministic, model-independent state carried
	// across compactions (P2). The prose Summary stays separate.
	SummaryState *SummaryState `json:"summaryState,omitempty"`
}

// ConstraintRef points at a raw user entry that carries a standing constraint.
type ConstraintRef struct {
	EntryID string `json:"entryId"`
	Tokens  int    `json:"tokens,omitempty"`
}

// ReadWindow identifies one read of a file; latest-result identity is the
// tuple, not just the path.
type ReadWindow struct {
	Path   string `json:"path"`
	Offset int    `json:"offset"`
	Limit  int    `json:"limit"`
}

// CommandState is one shell command with its latest result evidence.
type CommandState struct {
	Command  string `json:"command"`
	Exit     int    `json:"exit,omitempty"`
	Verified bool   `json:"verified,omitempty"`
}

// ErrorState is one exact critical error and its artifact pointer.
type ErrorState struct {
	Tool     string `json:"tool,omitempty"`
	Text     string `json:"text"`
	Artifact string `json:"artifact,omitempty"`
	// Command is the shell command that produced the error: a later successful
	// run of the same command clears it across chained compactions (M-3).
	Command string `json:"command,omitempty"`
}

// SummaryState is the deterministic state block carried on a compaction.
type SummaryState struct {
	GoalID        string          `json:"goalId,omitempty"`
	GoalStatus    string          `json:"goalStatus,omitempty"`
	Constraints   []ConstraintRef `json:"constraints,omitempty"`
	ReadFiles     []string        `json:"readFiles,omitempty"`
	ModifiedFiles []string        `json:"modifiedFiles,omitempty"`
	Reads         []ReadWindow    `json:"reads,omitempty"`
	Commands      []CommandState  `json:"commands,omitempty"`
	Errors        []ErrorState    `json:"errors,omitempty"`
	Artifacts     []string        `json:"artifacts,omitempty"`
	Decisions     []string        `json:"decisions,omitempty"`
	Omitted       int             `json:"omitted,omitempty"`
}

// Trim is a request-only window over persisted entries: the transcript keeps
// the original; the request view uses HeadBytes/TailBytes and Notice.
type Trim struct {
	IDs       []string `json:"ids"`
	Path      string   `json:"path,omitempty"`
	HeadBytes int      `json:"headBytes,omitempty"`
	TailBytes int      `json:"tailBytes,omitempty"`
	Notice    string   `json:"notice,omitempty"`
}

// Elision marks superseded tool results (§6): request rebuilds replace
// their content with ElidedStub; the transcript keeps the originals. Stubs
// carries per-ID replacement text for results pruned with a spill pointer.
type Elision struct {
	IDs    []string          `json:"ids"`    // tool_result entry ids
	Tokens int               `json:"tokens"` // estimated tokens saved
	Stubs  map[string]string `json:"stubs,omitempty"`
	// StripThinkingBeforeID is a request-rebuild boundary (§14.2): assistant
	// messages strictly before that entry drop their thinking blocks. Written
	// once on a cold-cache fold or compaction of a ReplayReasoning route so
	// completed turns replay no stale reasoning while the active tool-call
	// chain keeps its own (append-only: the marker persists, so later warm
	// requests stay byte-identical).
	StripThinkingBeforeID string `json:"stripThinkingBeforeId,omitempty"`
	// StripThinkingUpToSelf extends that boundary to every assistant entry
	// strictly before this elision entry itself: written when a clean-boundary
	// fold or compaction leaves no later user turn to anchor on, so every
	// completed turn's thinking drops while entries appended later keep theirs.
	StripThinkingUpToSelf bool `json:"stripThinkingUpToSelf,omitempty"`
}

// ReadStamp is the persisted freshness identity of a file a successful
// read/write/edit verified: path (workdir-relative when inside it), byte
// size and SHA-256 hex digest. Metadata only, never sent on the wire; a
// resumed session replays it into the ReadTracker so an unchanged file needs
// no re-read while a changed one is still refused.
type ReadStamp struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

type ModelChange struct {
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

type SnapshotRec struct {
	Path  string `json:"path"`
	Blob  string `json:"blob,omitempty"`  // sha256 of pre-edit content; "" = did not exist
	After string `json:"after,omitempty"` // sha256 of content moca wrote
	Git   bool   `json:"git,omitempty"`   // skipped: tracked + clean in git
	Mode  uint32 `json:"mode,omitempty"`  // pre-edit permission bits, restored by undo
	// Absent marks a created file explicitly: the preimage did not exist, which
	// is not the same as a zero-byte file. Undo removes the created file rather
	// than restoring an empty blob. (Entries written before this field existed
	// carry Blob=="" for the same case, and undo keeps honouring that.)
	Absent bool `json:"absent,omitempty"`
}

type ErrorInfo struct {
	Message string `json:"message"`
}

// GoalStatus is one of four terminal states for a session's single goal: it
// is active (work + review rounds run), paused (a human must resume), acked
// complete by the evidence reviewer, or cleared by the user.
type GoalStatus string

const (
	GoalActive   GoalStatus = "active"
	GoalPaused   GoalStatus = "paused"
	GoalComplete GoalStatus = "complete"
	GoalCleared  GoalStatus = "cleared"
)

// Goal is one full goal-state snapshot (v0.8.0). Objective ≤ 2,000 runes is
// enforced by the agent, not here; Rounds/Stalls are the automatic
// continuation and consecutive no-tool budgets; Reason is a fixed host string
// (never reviewer or model text) explaining a pause.
type Goal struct {
	ID        string     `json:"id"`
	Objective string     `json:"objective"`
	Status    GoalStatus `json:"status"`
	Rounds    int        `json:"rounds,omitempty"`
	Stalls    int        `json:"stalls,omitempty"`
	Reason    string     `json:"reason,omitempty"`
}

type Entry struct {
	ID             string          `json:"id"`
	ParentID       string          `json:"parentId,omitempty"`
	Type           string          `json:"type"`
	Time           time.Time       `json:"ts"`
	Session        *Header         `json:"session,omitempty"`
	Message        *llm.Message    `json:"message,omitempty"`
	ToolUse        *ToolUse        `json:"toolUse,omitempty"`
	ToolResult     *llm.ToolResult `json:"toolResult,omitempty"`
	Usage          *llm.Usage      `json:"usage,omitempty"`
	Model          string          `json:"model,omitempty"` // producing model on assistant messages
	Cost           float64         `json:"cost,omitempty"`
	Compaction     *Compaction     `json:"compaction,omitempty"`
	ModelChange    *ModelChange    `json:"modelChange,omitempty"`
	Snapshot       *SnapshotRec    `json:"snapshot,omitempty"`
	Error          *ErrorInfo      `json:"error,omitempty"`
	PermissionMode *PermissionMode `json:"permissionMode,omitempty"`
	Elision        *Elision        `json:"elision,omitempty"`
	Trim           *Trim           `json:"trim,omitempty"`
	Goal           *Goal           `json:"goal,omitempty"`
	// GoalID ties a user message to a goal (v0.8.0): metadata only, never
	// wire content. The goal envelopes a request renders for the entry are
	// selected from GoalID + Nudge; the objective itself comes from the
	// transcript's goal entries, so clearing or replacing a goal never
	// rewrites an earlier request.
	GoalID string `json:"goalId,omitempty"`
	// Nudge names the bounded nudge that produced this user message (§14,
	// metadata only — never sent with the request): empty, action, plan,
	// plan_reserve, verify, progress, execute.
	Nudge string `json:"nudge,omitempty"`
	// Plan marks a user message entry appended while plan mode was on: the
	// request rendering appends that entry's plan envelope right after its own
	// blocks, so toggling plan mode never rewrites an earlier message (§14).
	Plan bool `json:"plan,omitempty"`
	// ReadStamp carries the on-disk freshness identity a successful read,
	// write or edit tool result verified. Metadata only, never wire content;
	// resume replays it into the in-memory ReadTracker (§10).
	ReadStamp *ReadStamp `json:"readStamp,omitempty"`
	// ThinkingDropped counts the thinking blocks the provider reported
	// dropping for this turn (anthropic input_transformations,
	// prefix_binding_mismatch) — a preserved-thinking route's signal that the
	// history it was sent no longer matches the prefix it was produced
	// against. Plumbed now, parsed by the anthropic adapter later (§14).
	ThinkingDropped int `json:"thinkingDropped,omitempty"`
}
