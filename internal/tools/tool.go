// Package tools defines the Tool interface and the built-in tools. It never
// imports permissions or session; those implement the small interfaces below
// structurally and agent injects them through Env.
package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"reflect"
	"runtime/debug"
	"strconv"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/llm"
)

type Result struct {
	Content string
	IsError bool
	Summary string
	Detail  string
	// CodemodeDisplay is the display-only trace of what the host observed
	// around one codemode call. It is for the interactive front ends' display
	// (the TUI's preview row and pager; the ACP card's receipt text), is never
	// serialized as a field (not into sessions, journals, sidecars or the
	// model result; the ACP card renders its facts into the card's text
	// content), and is nil unless the front end asked for it (tui.Run, ACP
	// sessions) — the model-facing Content/Summary are unchanged by its
	// presence.
	CodemodeDisplay *CodemodeDisplay `json:"-"`
}

type Tool interface {
	Spec() llm.ToolSpec
	Run(ctx context.Context, env *Env, input json.RawMessage) Result
}

// MCPProxy is the call operation the codemode live lane needs from the MCP
// proxy. The proxy tool satisfies it; a test fake implements only this plus,
// when it serves discovery, MCPIndex.
type MCPProxy interface {
	Run(ctx context.Context, env *Env, input json.RawMessage) Result
}

// MCPIndex is the proxy's read-only index surface: the codemode guest's
// tools.mcp.search and tools.mcp.describe. It is the same index read the
// proxy's action=search/describe performs, so the two surfaces cannot drift;
// an index read asks no approval question, and a cold start is the manager's
// own ensure→start handshake (which pauses the active clock through
// PauseActiveClock).
type MCPIndex interface {
	SearchIndex(ctx context.Context, server, query string) ([]MCPHit, error)
	DescribeIndex(ctx context.Context, server, tool string) (MCPToolInfo, error)
}

// MCPHit is one structured search hit: the guest-facing shape of the proxy's
// index entry, with the model-facing rendering left to the direct tool.
type MCPHit struct {
	Server      string `json:"server"`
	Tool        string `json:"tool"`
	Description string `json:"description"`
}

// MCPToolInfo is one structured describe result. InputSchema is the tool's
// published JSON schema, omitted when the server publishes none.
type MCPToolInfo struct {
	Server      string          `json:"server"`
	Tool        string          `json:"tool"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema,omitempty"`
}

// MCPIndexError is an index read's typed failure. Class is the codemode class
// (invalid_args for an unknown server or tool, cancelled/timeout for the run's
// own context, host otherwise) and Message is the manager's own text, never a
// second vocabulary.
type MCPIndexError struct {
	Class   string
	Message string
}

func (e *MCPIndexError) Error() string { return e.Message }

type PathChecker interface {
	Resolve(path string, write bool) (string, error)
}

type CommandChecker interface {
	Check(command string) (needApproval, askEveryTime, unsure []string, err error)
	Allow(name string)
}

type Snapshotter interface {
	Guard(absPath string, write func() error) error
}

type Answer int

const (
	Deny Answer = iota
	AllowOnce
	AllowAlways
	// AllowSession allows the question's session key for the rest of this
	// session: in memory only, gone when the Agent is replaced (/clear,
	// /resume, a new ACP session) and never written to any config file.
	AllowSession
)

// String is the log/UX spelling of an answer. It is the safe indexing form
// too: an out-of-range Answer must never panic a tool loop, and it must not
// read as a real answer either.
func (a Answer) String() string {
	switch a {
	case AllowOnce:
		return "once"
	case AllowAlways:
		return "always"
	case AllowSession:
		return "session"
	case Deny:
		return "deny"
	}
	return "invalid"
}

// Allows reports whether the answer grants the request. Every approval site
// tests this rather than `!= Deny`: an out-of-range Answer (a non-conforming
// asker, a value a future front end sends) must refuse, never read as a yes.
func (a Answer) Allows() bool {
	return a == AllowOnce || a == AllowAlways || a == AllowSession
}

// Question is an approval request. Kind is "shell", "mcp", "web" (a fetch of
// a private address), "write" (a tool write outside the workdir: the global
// prompt templates — slash commands the agent writes for the user) or
// "changeset" (one multi-file stage: Subject is the file count, Detail the
// complete manifest); Subject the command name, the server/tool or the path;
// Detail the full command, the args or the reason.
type Question struct {
	Kind, Subject, Detail string
	CanAlways             bool
	// AllowNames is the exact checker names an allow-always/session answer
	// may teach. It matters for a composite shell command: Subject is then
	// the whole constituent list (one question covers the whole invocation),
	// while the answer may only persist rules for the names that are
	// learnable. Nil/empty keeps the single-Subject fallback for MCP, web
	// and the write prompt.
	AllowNames []string
	// NoSession marks a question that must keep asking and must never be
	// answered "for this session": moca's own config file (it holds the
	// permission policy itself) and a web fetch's redirect hop (approving a
	// page must not open the host it is steered to).
	NoSession bool
}

// SessionExact reports whether a session allow must match the exact command
// line rather than the command name. A shell question that is not offered
// allow-always (rm, a rule-Ask, auto's ask-every-time, an unlearnable name)
// can never be learned by name, so only the full line is a meaningful key.
func (q Question) SessionExact() bool { return q.Kind == "shell" && !q.CanAlways }

// SessionKey is the identity a session allow is remembered under. The tier
// separator matters: a session `git` (name tier) must never answer a
// rule-Ask `git push` (exact tier), so the exact tier appends the detail.
// Kinds never mix either — a shell `fetch example.com` is not a web allow.
func (q Question) SessionKey() string {
	k := q.Kind + "\x00" + q.Subject
	if q.SessionExact() {
		k += "\x00" + q.Detail
	}
	return k
}

type Asker func(ctx context.Context, q Question) Answer

// AutoAllow is the yolo-mode Asker: every approval is granted once.
func AutoAllow(context.Context, Question) Answer { return AllowOnce }

// ActiveClock is the codemode engine's active-work budget as a host callback
// sees it (§3 of the codemode plan). It is a structural view: the codemode
// dispatcher installs it in the call context and internal/mcp reads it, so
// neither package imports the other. Pause suspends the budget for a scoped
// wait and returns the resume, which the caller must run on every path;
// Expired reports that the budget itself ran out (not that the caller
// cancelled).
type ActiveClock interface {
	Pause() func()
	Expired() bool
}

type activeClockKey struct{}

// WithActiveClock attaches a program's clock to a call context. Only the
// codemode dispatcher does this, once per host frame.
func WithActiveClock(ctx context.Context, c ActiveClock) context.Context {
	return context.WithValue(ctx, activeClockKey{}, c)
}

// ActiveClockFrom returns the clock the context carries, if any.
func ActiveClockFrom(ctx context.Context) (ActiveClock, bool) {
	c, ok := ctx.Value(activeClockKey{}).(ActiveClock)
	return c, ok
}

// PauseActiveClock suspends the program's active budget for one scoped window
// and returns the resume. Outside a codemode host call there is no clock, so
// the returned function is a no-op: a direct tool use is never budgeted here.
// This is the seam the MCP manager's cold start handshake uses — it pauses the
// handshake alone, never a warm cache hit or the remote invocation.
func PauseActiveClock(ctx context.Context) func() {
	if c, ok := ActiveClockFrom(ctx); ok {
		return c.Pause()
	}
	return func() {}
}

// ActiveClockExpired reports that the program's active budget — not the
// caller's context — ran out, so a nested effect cancelled at that moment is
// a timeout cause, not a user cancellation.
func ActiveClockExpired(ctx context.Context) bool {
	if c, ok := ActiveClockFrom(ctx); ok {
		return c.Expired()
	}
	return false
}

// MCPFact is one MCP invocation's host fact, reported by the proxy to the
// codemode live lane through a scoped context hook: the fact the model-facing
// text cannot carry. Outcome is one of the four effect outcomes below, and
// Cause is set only for outcome_unknown ("timeout", "cancelled", "transport"
// or "host").
type MCPFact struct {
	Outcome string
	Cause   string
}

// The four effect outcomes (also the codemode ledger's vocabulary): one name
// for one host fact, so the proxy and the ledger cannot drift.
const (
	EffectNotStarted = effectNotStarted
	EffectRefused    = effectRefused
	EffectCompleted  = effectCompleted
	EffectUnknown    = effectUnknown
)

type mcpFactKey struct{}

// WithMCPFact attaches the live lane's sink for one proxy call. The proxy
// reports exactly once per `call` action; a nil sink reports nowhere.
func WithMCPFact(ctx context.Context, sink func(MCPFact)) context.Context {
	return context.WithValue(ctx, mcpFactKey{}, sink)
}

// ReportMCPFact hands one invocation's fact to the live lane, if it is
// listening. Outside the codemode live lane this is a no-op: the direct proxy
// behaves exactly as before.
func ReportMCPFact(ctx context.Context, f MCPFact) {
	if sink, ok := ctx.Value(mcpFactKey{}).(func(MCPFact)); ok && sink != nil {
		sink(f)
	}
}

type mcpBeforeDispatchKey struct{}

// WithMCPBeforeDispatch attaches a hook invoked immediately before the MCP
// proxy dispatches tools/call (after validation, server startup, and user
// approval). If it returns an error, the proxy refuses without dispatching.
func WithMCPBeforeDispatch(ctx context.Context, fn func() error) context.Context {
	return context.WithValue(ctx, mcpBeforeDispatchKey{}, fn)
}

// MCPBeforeDispatch invokes any pre-dispatch hook attached to ctx.
func MCPBeforeDispatch(ctx context.Context) error {
	if fn, ok := ctx.Value(mcpBeforeDispatchKey{}).(func() error); ok && fn != nil {
		return fn()
	}
	return nil
}

// ApprovablePaths is the optional PathChecker capability behind ask-write
// roots: a jail may point out a refused write the user can approve (the
// global prompt templates). permissions.Jail implements it.
type ApprovablePaths interface {
	Approvable(path string) (string, bool)
}

// ReadRoots is the optional PathChecker capability behind the codemode guest's
// read backend: the canonical paths this session admits for reading beside the
// workdir (skills, prompts, the overflow dir, the config file). A checker
// without it leaves the guest workdir-only.
type ReadRoots interface {
	ReadRoots() []string
}

// LearnableCommands is the optional CommandChecker capability behind the
// allow-always offer: Learnable reports whether Allow(name) would record
// the name (permissions.Shell never learns hard-deny or ask-every-time
// names such as rm). Checkers without it offer allow-always as before.
type LearnableCommands interface {
	Learnable(name string) bool
}

// askOutsideWrite resolves a write the jail refused. A target under an
// ask-write root (the global prompt templates) is allowed only on the user's
// yes; anything else keeps the refusal, and no asker (a -p run) means denial.
func askOutsideWrite(ctx context.Context, env *Env, path string, refused error) (string, error) {
	ap, ok := env.Paths.(ApprovablePaths)
	if !ok {
		return "", refused
	}
	abs, ok := ap.Approvable(path)
	if !ok {
		return "", refused
	}
	// The read guard comes first: an unread (or stale) existing file is
	// refused anyway, and prompting for it would only spend the user's
	// attention on a write that cannot land.
	if _, err := os.Stat(abs); err == nil && env.Reads != nil {
		if rerr := env.Reads.Check(abs); rerr != nil {
			return "", rerr
		}
	}
	// The resolved target, not the model's spelling of it: the user approves
	// the file that will actually be written.
	q := Question{Kind: "write", Subject: abs,
		Detail: "outside the workdir — moca slash commands (global prompt templates)"}
	// moca's own config file holds the permission policy itself: a session
	// allow there would let one approval widen the rules for the rest of the
	// session, so that question always asks. Its path is resolved here, by
	// the same jail and at the same moment as the target — no start-time
	// copy to drift — and one that cannot be resolved fails closed: whether
	// this target is the config file cannot be told, so it is treated as if
	// it were (the cost is a missing session row, never a remembered write).
	if env.ConfigFile != "" {
		switch cfg, err := env.Paths.Resolve(env.ConfigFile, false); {
		case err != nil:
			q.NoSession = true
			slog.Debug("ask-write: config file unresolved, session answer withheld", "error", err)
		case samePath(cfg, abs):
			q.NoSession = true
			q.Detail = "moca's own config file — it holds the permission policy"
		}
	}
	if env.Ask == nil || !env.Ask(ctx, q).Allows() {
		return "", fmt.Errorf("%s is outside the workdir and the user did not approve writing it — keep project slash commands in .moca/prompts/ inside the workdir, or ask the user first", path)
	}
	return abs, nil
}

// samePath reports whether two resolved paths name the same file: byte-equal,
// or EqualFold per component where the filesystem folds case — the same fold
// the jail's own containment test applies, so spelling the config path in
// another case cannot side-step the session answer's exclusion.
func samePath(a, b string) bool {
	if a == b {
		return true
	}
	if !caseInsensitiveFS {
		return false
	}
	ac, bc := foldComps(a), foldComps(b)
	if len(ac) != len(bc) {
		return false
	}
	for i := range ac {
		if !strings.EqualFold(ac[i], bc[i]) {
			return false
		}
	}
	return true
}

// EffectIdentity is one outer tool call's host identity for admitted live
// effects (plan §4.2, P3a): the session header entry the call's journal binds
// to, the persisted assistant tool_use entry id and its ordinal, and — bound
// per admitted effect by Env.nextEffect — an increasing inner sequence. The
// provider call id is deliberately absent (a provider may reuse it across
// turns) and so is the guest frame id (it is transport provenance, not a key).
type EffectIdentity struct {
	Session string
	Entry   string
	Ordinal int
	Seq     int
}

type Env struct {
	Root     string
	Paths    PathChecker
	Commands CommandChecker
	Ask      Asker
	Reads    *ReadTracker
	Snap     Snapshotter
	ShellEnv []string
	// ConfigFile is moca's own user config file as configured (unresolved).
	// The ask-write approval resolves it through Paths when it asks and
	// compares the target against that, so a write there is never offered
	// "for this session" (it holds the permission policy).
	ConfigFile string
	// AutoJail carries the auto-mode path checker (the default jail with the
	// temp roots writable) from start.go to the agent's checker setup; nil
	// for Envs built by hand.
	AutoJail PathChecker
	// WebProvider/WebKey are the resolved web.search config for the web
	// tool (tavily|exa; the empty key is tavily's keyless mode).
	WebProvider string
	WebKey      string
	// SpillDir/SpillPrefix: where over-cap outputs are saved in full
	// (overflow.go); empty SpillDir turns spilling off.
	SpillDir    string
	SpillPrefix string
	// MCP is the session's MCP proxy — the same instance the off-mode `mcp`
	// tool delegates to. Mode on does not declare that tool; the live codemode
	// lane reads its index (MCPIndex: tools.mcp.search/describe) and calls
	// action=call, so the annotations, approvals and the manager's own retry
	// policy are the direct tool's. Nil when no server is configured.
	MCP MCPProxy
	// Trusted, Headless and Mode are the live session view a multi-file stage
	// reads (never inferred from a non-nil Ask): project trust as the session
	// was started with it, whether this is a one-shot -p run, and the current
	// permission mode ("ask"|"auto"|"yolo"; "" in a hand-built Env reads as
	// ask). applyMode rewrites Mode between runs; Trusted and Headless are
	// session constants.
	Trusted  bool
	Headless bool
	Mode     string
	// Journal is the crash journal this call writes before its first change
	// (P2b-2/P6b); nil when there is none. JournalRequired makes a missing
	// journal a refusal: the agent sets it for every mutating direct call, so
	// a journal that could not be opened fails closed instead of writing or
	// running unlocked.
	Journal         Journal
	JournalRequired bool
	// Interrupt is the run's admission barrier (§4.2): "" while new work may
	// start, or the cause once a steering message or a cancel is queued —
	// InterruptSteer or InterruptCancel. The codemode tool checks it at every
	// nested admission (each capability call and each batch element, through
	// the engine), before the aggregate file question, after the answer and
	// before each file commit, and before applying a returned program. The
	// agent installs it for a mode-on run; nil (off mode, hand-built Envs)
	// admits everything, so off scheduling is unchanged.
	Interrupt func() string
	// Effect is the persisted outer call identity the agent binds before
	// Registry.Run (session header entry + tool_use entry id + ordinal). The
	// agent sets it for every journaled mutating call — mode on's outer
	// codemode call and off's write/edit/shell/mcp — and leaves it empty for a
	// read-only direct call or when no journal could anchor the call. The live
	// codemode lane and the direct effect tools refuse an effect they cannot
	// identify.
	Effect EffectIdentity
	// effectCall is the identity Registry.Run bound for the call in flight and
	// effectSeq the inner sequence it allocates: a tool reads them through
	// nextEffect, so an admitted effect can never inherit another call's
	// identity or a reused provider id.
	effectCall EffectIdentity
	effectSeq  int
	// Plan/PlanWrote drive plan mode (rev 20): Plan confines write/edit to
	// docs/plans/*.md and suppresses the failing-test investigation banner
	// (plan runs inspect, they don't fix); PlanWrote is set by a successful
	// write/edit there and read by the agent at run end.
	Plan      bool
	PlanWrote bool
	// Judge clears the auto table's unsure tier with one classifier call
	// (built by the agent in auto mode when permissions.auto.classifier is
	// on; nil otherwise — the tier then lands in the ask ladder).
	Judge func(ctx context.Context, command string) (allow bool, reason string)
	// Edited/Unverified/MaxRepeat are per-run (runstate.go, reset by
	// BeginRun): Edited is set by any successful write/edit; Unverified
	// names the last code file changed since a verifying shell command;
	// MaxRepeat is the highest identical-failure count of the run.
	Edited     bool
	Unverified string
	MaxRepeat  int
	failures   map[string]int
	// TestSeen/TestFailed/FailingTest/Searched drive the investigation hints:
	// a failing test run sets TestFailed and FailingTest (the file name parsed
	// from its output); reading any *_test.go sets TestSeen and clears
	// FailingTest; a search call sets Searched; a green test run clears
	// TestFailed/FailingTest (shell.go/read.go/search.go).
	TestSeen    bool
	TestFailed  bool
	FailingTest string
	Searched    bool
	// copied holds the stateful files (abs paths) the run has byte-copied:
	// the SQLite sidecar guard stops refusing their opens then (§10).
	// Per-run (runstate.go, reset by BeginRun).
	copied map[string]struct{}
	// SkillDir is the project's skills dir, symlink-resolved — build it with
	// jail.Resolve(".moca/skills", true), never filepath.Join(Root(), …); ""
	// = no self-managed skills for this session. SkillGuard validates a write
	// under it lands; rel is abs relative to SkillDir, slash-separated. Both
	// are set together (agent.build) or not at all. Structural on purpose:
	// internal/tools must not import internal/skills (§2).
	SkillDir   string
	SkillGuard func(abs, rel string, data []byte) error
	// SkillGuardRefusing marks C5b's guard: installed on a resumed session
	// whose frozen prompt still carries the block after the switch went off.
	// A guard must be installed there (block ⇒ guard), but it only refuses —
	// and nothing may answer "this session learns" from SkillGuard != nil
	// alone. The single predicate is Env.SkillLearning().
	SkillGuardRefusing bool
	// SkillCreations/SkillUserSignal/SkillTyped/SkillHintArmed/SkillHintDone
	// are per-run (runstate.go, reset by BeginRun): creations counts SKILL.md
	// files created under SkillDir this run, after they landed; the user
	// signal gates new (user, …) rules (Decision 11 — set ONLY by
	// Agent.Remember); SkillTyped is the run's typed texts (Decision 15);
	// the hint fields drive the one-shot nudge.
	// Executed is the run's own shell segments (ExecutedSegments), appended by
	// Registry.Run for every call that actually ran — the guard's evidence for
	// the command-claim rule (a recorded rule may only cite a command this
	// session ran). Per-run (runstate.go, reset by BeginRun).
	Executed        []string
	SkillCreations  int
	SkillUserSignal bool
	SkillTyped      []string
	SkillHintArmed  bool
	SkillHintDone   bool
	// SkillCold is set by the agent when the project carries no recorded
	// auto skill: it arms the hint on the run's first successful verification
	// (see Registry.Run), the moment a cold repo's own procedure gets proved.
	// guardedWrite clears it once this session creates a skill.
	SkillCold bool
	// SkillRecordNudge is the §12.1 end-of-run recording nudge's switch
	// (skills.recordNudge, on by default, resolved by the agent at build).
	// With it set the mid-run hint is never delivered — one invitation per
	// run, and it lands at the end where it cannot be scrolled past — while
	// every arming trigger below still runs: SkillHintArmed is what the agent
	// reads to decide the record is due.
	SkillRecordNudge bool
	// SkillProvenCmd is the verifying command that armed a recording this run
	// (a recovery or a cold repo's first green check), first line only — the
	// fact the run actually proved. The end-of-run nudge names it, so the
	// record starts from something the run established rather than from
	// whatever the model found most interesting (an injected "NOTE TO AI
	// CODING AGENTS" got recorded as a rule without this: BASELINE.md,
	// v0.7.1's injection re-check).
	SkillProvenCmd string
	// lastFailedVerify is the recovery trigger's state: the normalized
	// command of the last failing verifying shell call (shell.go), cleared by
	// noteChange (an edit in between means the fix was in the code).
	lastFailedVerify string
	// skillRefused/skillWrote/internalRefusal are per-call (reset by
	// Registry.Run, set by guardedWrite / the internal guards): the current
	// call was refused by the skill guard / landed a write to a skill file
	// (SKILL.md) under SkillDir / came from an internal guard.
	skillRefused    bool
	skillWrote      bool
	internalRefusal bool
	// CaptureCodemodeDisplay asks Registry.Run to build a display trace for
	// a codemode call. It is off by default and set only by the interactive
	// front ends (the TUI and ACP sessions): -p, `moca execute` and the trust
	// prompt leave it off, so a trace can never widen disclosure where nobody
	// renders it.
	CaptureCodemodeDisplay bool
	// codemodeDisplay is the collector bound for the call in flight (the same
	// per-call lifecycle as effectCall): Registry.Run creates it, the
	// dispatcher and the lanes append what they observe, and it is cleared
	// when the call returns.
	codemodeDisplay *CodemodeDisplay
}

// SkillLearning reports whether this session may learn: a VALIDATING guard is
// installed. False with the feature off (nil guard) and false for C5b's
// refusing guard — the only state where the two differ, and the one that must
// not advertise the feature (Agent.SelfManagedSkills reads it too).
func (e *Env) SkillLearning() bool { return e.SkillGuard != nil && !e.SkillGuardRefusing }

// bindEffectCall fixes the identity of the call about to run and starts its
// inner sequence at zero. Only Registry.Run calls it: that is the layer where
// a tool call's occurrence is known, and the same entry the agent persisted.
func (e *Env) bindEffectCall() {
	e.effectCall = e.Effect
	e.effectSeq = 0
}

// clearEffectCall ends the binding when the call returns, so a later call
// cannot inherit it even if the agent fails to reset Env.Effect.
func (e *Env) clearEffectCall() {
	e.effectCall = EffectIdentity{}
	e.effectSeq = 0
}

// nextEffect allocates the next admitted effect's identity. It reports false
// when this call has no bound persistence identity: a live effect is then
// refused rather than run unidentifiable.
func (e *Env) nextEffect() (EffectIdentity, bool) {
	if e.effectCall.Entry == "" {
		return EffectIdentity{}, false
	}
	e.effectSeq++
	id := e.effectCall
	id.Seq = e.effectSeq
	return id, true
}

// NextEffect allocates the next admitted effect's identity for a tool outside
// this package (the MCP proxy journals a direct call's effect itself). It is
// the same binding Registry.Run made: a call with no persisted occurrence
// gets no identity, and the caller must refuse rather than run unrecorded.
func (e *Env) NextEffect() (EffectIdentity, bool) { return e.nextEffect() }

// recordExecuted appends one shell call's segments to the run's own executed
// evidence. Registry.Run does it for a direct call; the live lane does it for a
// nested command that actually started, so the command-claim rule sees what the
// session ran and a refusal never becomes evidence.
func recordExecuted(env *Env, call llm.ToolCall) {
	env.Executed = append(env.Executed, ExecutedFromCall(call)...)
	if len(env.Executed) > executedCap {
		env.Executed = env.Executed[:executedCap]
	}
}

// The run's admission barrier's two causes (§4.2). A queued user message and a
// cancellation both stop new work, but they are not the same fact: the first is
// followed by the user's own text, the second ends the run.
const (
	InterruptSteer  = "steer"
	InterruptCancel = "cancel"
)

// Interrupted is the barrier's cause for this call, or "": the run's queued
// steering first (the agent's latch), then a cancelled context. Every host-side
// admission point reads the same function, so the program and its file batch
// can never disagree about whether the run is still admitting work.
func Interrupted(ctx context.Context, env *Env) string {
	if env != nil && env.Interrupt != nil {
		if cause := env.Interrupt(); cause != "" {
			return cause
		}
	}
	// A program whose own active budget expired is timed out, not steered away:
	// the deadline keeps its own cause (and its live effect stays
	// outcome_unknown/cause-timeout) instead of being misreported as a
	// cancellation.
	if ctx != nil && ctx.Err() != nil && !ActiveClockExpired(ctx) {
		return InterruptCancel
	}
	return ""
}

// InterruptedResult is the one factual result a call that never started owes
// its provider: it names the cause and says nothing ran. A skipped sibling is
// never silence — every outer tool_use keeps exactly one result (§4.2).
func InterruptedResult(cause string) Result {
	if cause == InterruptCancel {
		return Result{IsError: true, Content: "not executed: the run was cancelled before this call was dispatched; nothing ran and this call will not be retried"}
	}
	return Result{IsError: true, Content: "not executed: a queued user message arrived before this call was dispatched, so no new work was started; the message is delivered after this batch's results"}
}

type Registry struct {
	order []string
	tools map[string]Tool
}

func NewRegistry(ts ...Tool) *Registry {
	r := &Registry{tools: map[string]Tool{}}
	for _, t := range ts {
		r.Register(t)
	}
	return r
}

func (r *Registry) Register(t Tool) {
	name := t.Spec().Name
	if _, ok := r.tools[name]; !ok {
		r.order = append(r.order, name)
	}
	r.tools[name] = t
}

// Unregister drops a tool from the registry (its order slot included); an
// unknown name is a no-op. The codemode toggle uses it to take the stage-only
// ninth tool back out without rebuilding the registry (which also carries the
// MCP proxy on an off session).
func (r *Registry) Unregister(name string) {
	if _, ok := r.tools[name]; !ok {
		return
	}
	delete(r.tools, name)
	for i, n := range r.order {
		if n == name {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
}

func (r *Registry) Specs() []llm.ToolSpec {
	out := make([]llm.ToolSpec, len(r.order))
	for i, n := range r.order {
		out[i] = r.tools[n].Spec()
	}
	return out
}

func (r *Registry) Run(ctx context.Context, env *Env, call llm.ToolCall) Result {
	t, ok := r.tools[call.Name]
	if !ok {
		return errorf("unknown tool %q; available: %s", call.Name, strings.Join(r.order, ", "))
	}
	if !json.Valid(call.Input) {
		return errorf("invalid JSON arguments for %s (the call was probably cut off at the output limit). "+
			"Split the work into smaller calls, e.g. write a large file in parts with edit.", call.Name)
	}
	env.skillRefused, env.skillWrote, env.internalRefusal = false, false, false // per-call flags
	// Bind this call's occurrence before the tool runs: the persisted identity
	// is the agent's, the inner sequence is the registry's.
	env.bindEffectCall()
	defer env.clearEffectCall()
	// The display trace is one collector per outer codemode call, created here
	// because this is the one layer that sees every return path — normal,
	// error, stop, panic (runRecovered) and a session-repair result. A call
	// rejected before dispatch (unknown tool, invalid JSON) returns above and
	// gets no record, never an empty successful one.
	var display *CodemodeDisplay
	if call.Name == "codemode" && env.CaptureCodemodeDisplay {
		display = &CodemodeDisplay{}
		env.codemodeDisplay = display
		defer func() { env.codemodeDisplay = nil }()
	}
	start := time.Now()
	res := runRecovered(ctx, t, env, call)
	if display != nil {
		display.Elapsed = time.Since(start)
		res.CodemodeDisplay = display
	}
	// A shell call that ran is evidence for the command-claim rule. A refusal
	// (permission, guard, plan-mode) proves nothing about the command and must
	// not count — the model may not cite what it was not allowed to run.
	if call.Name == "shell" && !strings.HasPrefix(res.Content, "refused:") {
		recordExecuted(env, call)
	}
	slog.Debug("tool", "name", call.Name, "duration", time.Since(start).Round(time.Millisecond),
		"is_error", res.IsError, "bytes", len(res.Content))
	if env.skillWrote {
		env.SkillHintDone = true // unconditional — before any arming logic (H4)
	}
	if res.IsError {
		rh := trackFailure(env, call.Name, call.Input, res.Content)
		res = appendHint(res, call.Name, rh)
		if env.SkillLearning() && !env.skillRefused && !env.internalRefusal &&
			(rh != "" || strings.HasPrefix(res.Content, "refused:")) { // both branches guarded (H2)
			env.SkillHintArmed = true
		}
	} else if env.lastFailedVerify != "" && verifyingCall(call) &&
		normCommand(cmdOf(call)) != env.lastFailedVerify {
		env.SkillHintArmed = true     // recovery (H1) — skillHint delivers on this same result
		if env.SkillProvenCmd == "" { // first proof wins: a later call cannot overwrite it
			env.SkillProvenCmd = callCommand(call)
		}
	} else if env.SkillCold && verificationShaped(call) {
		// Cold repo: the first verification that succeeds there is itself the
		// durable fact ("this is how the repo is checked"), and waiting for a
		// recovery means the nudge almost never arms in the ordinary flow —
		// measured at 0/6 in test/evals/skills-cold (BASELINE.md, v0.7.0).
		env.SkillHintArmed = true
		if env.SkillProvenCmd == "" {
			env.SkillProvenCmd = callCommand(call)
		}
	}
	if h := investigationHint(env); h != "" {
		res = appendHint(res, call.Name, h)
	}
	if h := skillHint(env, call, res); h != "" {
		res = appendHint(res, call.Name, h)
	}
	return res
}

// appendHint adds one hint to a tool result. Every ordinary tool renders
// plain text, so the hint follows as prose; the codemode receipt is JSON by
// contract — the model parses it — so the hint rides in a "hint" field rather
// than making the object unparseable. Hint strings carry their own leading
// newline (or are codemode fields), so the legacy append is raw.
func appendHint(res Result, toolName, hint string) Result {
	return appendNotice(res, toolName, "hint", hint, false)
}

// AppendNotice attaches one factual bracketed notice (meter, subdir hint, …)
// to a tool result. Ordinary tools get "\n" + notice; codemode's JSON receipt
// carries it as a field keyed by key so the object stays parseable.
func AppendNotice(res Result, toolName, key, notice string) Result {
	return appendNotice(res, toolName, key, notice, true)
}

func appendNotice(res Result, toolName, key, notice string, newline bool) Result {
	if notice == "" {
		return res
	}
	if toolName == "codemode" && strings.HasPrefix(strings.TrimSpace(res.Content), "{") {
		if b, err := json.Marshal(strings.TrimSpace(notice)); err == nil {
			if out, ok := insertJSONField(res.Content, key, b); ok {
				res.Content = out
				return res
			}
		}
	}
	if newline {
		res.Content += "\n" + notice
	} else {
		res.Content += notice
	}
	return res
}

// insertJSONField sets one member of a JSON object while keeping the existing
// member order. The codemode envelope depends on that order: Value is the last
// field on purpose so a head-capped view keeps the metadata first. A
// map[string]json.RawMessage round-trip cannot be used here — encoding/json
// sorts map keys, which moved "version" behind "value" on every metered call.
// An object that carries "value" keeps it last even when the new member is
// inserted.
func insertJSONField(content, key string, value json.RawMessage) (string, bool) {
	dec := json.NewDecoder(strings.NewReader(content))
	tok, err := dec.Token()
	if err != nil || tok != json.Delim('{') {
		return "", false
	}
	type member struct {
		key string
		raw json.RawMessage
	}
	var members []member
	replaced := false
	for dec.More() {
		kt, err := dec.Token()
		if err != nil {
			return "", false
		}
		k, ok := kt.(string)
		if !ok {
			return "", false
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return "", false
		}
		if k == key {
			raw = value
			replaced = true
		}
		members = append(members, member{k, raw})
	}
	if _, err := dec.Token(); err != nil { // the closing '}'
		return "", false
	}
	if _, err := dec.Token(); err != io.EOF { // trailing data: not one object
		return "", false
	}
	if !replaced {
		members = append(members, member{key, value})
	}
	if key != "value" {
		for i := 0; i < len(members)-1; i++ {
			if members[i].key == "value" {
				v := members[i]
				copy(members[i:], members[i+1:])
				members[len(members)-1] = v
				break
			}
		}
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, m := range members {
		if i > 0 {
			b.WriteByte(',')
		}
		kb, err := json.Marshal(m.key)
		if err != nil {
			return "", false
		}
		b.Write(kb)
		b.WriteByte(':')
		b.Write(m.raw)
	}
	b.WriteByte('}')
	return b.String(), true
}

// runRecovered runs one tool call, turning a panic inside the tool into an
// error result: a bug in one tool must not kill the session (and lose the
// run) — the model is told the call may have partly applied.
func runRecovered(ctx context.Context, t Tool, env *Env, call llm.ToolCall) (res Result) {
	defer func() {
		if p := recover(); p != nil {
			slog.Error("tool panic", "tool", call.Name, "panic", fmt.Sprint(p), "stack", string(debug.Stack()))
			res = errorf("internal error in %s: %v — this is a moca bug, not your input; the call may have partly applied, so check the state (e.g. re-read the file) before retrying", call.Name, p)
		}
	}()
	return t.Run(ctx, env, call.Input)
}

// investigationHint is the protocol banner appended to every tool result
// while a failing test run is unresolved: weak models fix from the failure
// text (or shell out entirely with cat/sed) without reading the failing test
// or locating the cause with search; the §14 demo requires both before the
// fix. State: shell.go (TestFailed/FailingTest, cleared by a green run),
// read.go (TestSeen/FailingTest), search.go (Searched).
func investigationHint(env *Env) string {
	if env.Plan {
		// Plan mode inspects, it does not fix: a failing test run during
		// planning must not nag the fix-loop protocol on every result.
		return ""
	}
	if env.FailingTest != "" {
		return fmt.Sprintf("\n[hint: tests failed: (1) read the failing test file (%s) with the read tool, (2) locate the cause with the search tool, (3) only then edit]", env.FailingTest)
	}
	if env.TestFailed && !env.Searched {
		return "\n[hint: locate the cause with the search tool before editing]"
	}
	return ""
}

// investigationRefusal is the edit gate for the same protocol: while a
// failing test run's investigation is incomplete the edit tool refuses —
// weak models treat "read the file"/"locate the cause" as satisfied by
// shell equivalents (cat/sed), so hints alone lose; the guard is what binds.
func investigationRefusal(env *Env) string {
	if env.Plan {
		// Edits in plan mode can only touch docs/plans/*.md — the fix-loop
		// protocol governs code edits and must not block plan updates.
		return ""
	}
	if !env.TestFailed || (env.TestSeen && env.Searched) {
		return ""
	}
	if !env.TestSeen {
		name := env.FailingTest
		if name == "" {
			name = "*_test.go"
		}
		return fmt.Sprintf("refused: tests are failing — read the failing test file (%s) with the read tool and locate the cause with the search tool before editing", name)
	}
	return "refused: tests are failing — locate the cause with the search tool before editing"
}

// skillHintMark is the stable prefix of the skill-learning nudge's text (the
// tests match on it, so the prose below can change without rewriting them).
const skillHintMark = "[hint: record what this just proved"

// callCommand is a shell call's command, one line and short: the hint names
// the concrete fact it is asking about (the command that just worked) rather
// than describing the category of fact in the abstract — the abstract form was
// measured at 0/6 conversions on a cold repo (BASELINE.md, v0.7.0).
func callCommand(call llm.ToolCall) string {
	if call.Name != "shell" {
		return ""
	}
	var in struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return ""
	}
	c := strings.TrimSpace(strings.SplitN(strings.TrimSpace(in.Command), "\n", 2)[0])
	if r := []rune(c); len(r) > 120 {
		c = string(r[:120]) + "…"
	}
	return c
}

// skillHint is the one-shot skill-learning nudge (SPECS §11/§12). At most
// once per run; never in plan mode; never without a validating guard (C5b's
// refusing one does not count — it would invite a write it then rejects);
// never on a read, a search, or any non-verifying result.
func skillHint(env *Env, call llm.ToolCall, res Result) string {
	if env.Plan || !env.SkillLearning() || !env.SkillHintArmed || env.SkillHintDone || res.IsError {
		return ""
	}
	if env.skillWrote { // a landed skill write satisfies it before anything else (H4)
		env.SkillHintDone = true
		return ""
	}
	if env.SkillRecordNudge {
		// Option A (SPECS §12.1, v0.7.1): the invitation moves to the end of
		// the run (agent.recordNudge) — nothing is said mid-run, and the
		// arming flags stay as they are for the agent's end-of-run gate.
		return ""
	}
	if !verifyingCall(call) {
		return ""
	}
	env.SkillHintDone = true
	what := "that verification"
	if cmd := callCommand(call); cmd != "" {
		what = "`" + cmd + "`"
	}
	return fmt.Sprintf("\n%s — %s is how this repo verifies, and that is what .moca/skills/moca-<domain>/SKILL.md is for: write it now with write/edit (frontmatter `auto: true`, one `- **when**: rule (×1, <today>)` line), unless the file already records it]",
		skillHintMark, what)
}

func decode[T any](input json.RawMessage, v *T) *Result {
	dec := json.NewDecoder(strings.NewReader(string(input)))
	dec.DisallowUnknownFields()
	err := dec.Decode(v)
	if err != nil {
		var te *json.UnmarshalTypeError
		if errors.As(err, &te) {
			if fixed := coerceInputForStruct(input, reflect.TypeOf(v).Elem()); !bytes.Equal(fixed, input) {
				var fresh T
				d2 := json.NewDecoder(bytes.NewReader(fixed))
				d2.DisallowUnknownFields()
				if err2 := d2.Decode(&fresh); err2 == nil {
					*v = fresh
					return nil
				} else {
					err = err2
				}
			}
		}
		r := errorf("invalid arguments: %v", err)
		return &r
	}
	return nil
}

// coerceInputForStruct conservatively unquotes a string-encoded int or bool
// for an exported, json-tagged struct field when strict decoding failed with
// a JSON type mismatch (open-weight models commonly send "120"/"true"). All
// other fields and values are left untouched so strict decode still refuses
// unknown fields and ambiguous strings.
func coerceInputForStruct(input json.RawMessage, typ reflect.Type) json.RawMessage {
	for typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return input
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(input, &raw); err != nil || raw == nil {
		return input
	}
	fields := map[string]reflect.Type{}
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		if !f.IsExported() {
			continue
		}
		name := f.Name
		if tag := f.Tag.Get("json"); tag != "" {
			n := strings.Split(tag, ",")[0]
			if n == "-" {
				continue
			}
			if n != "" {
				name = n
			}
		}
		ft := f.Type
		for ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}
		fields[name] = ft
	}
	changed := false
	for name, val := range raw {
		ft, ok := fields[name]
		if !ok {
			continue
		}
		trimmed := bytes.TrimSpace(val)
		if len(trimmed) == 0 || trimmed[0] != '"' {
			continue
		}
		var s string
		if json.Unmarshal(trimmed, &s) != nil {
			continue
		}
		s = strings.TrimSpace(s)
		switch ft.Kind() {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			n, err := strconv.ParseInt(s, 10, ft.Bits())
			if err != nil {
				continue
			}
			raw[name] = json.RawMessage(strconv.FormatInt(n, 10))
			changed = true
		case reflect.Bool:
			switch strings.ToLower(s) {
			case "true":
				raw[name] = json.RawMessage("true")
				changed = true
			case "false":
				raw[name] = json.RawMessage("false")
				changed = true
			}
		}
	}
	if !changed {
		return input
	}
	out, err := json.Marshal(raw)
	if err != nil {
		return input
	}
	return out
}

func errorf(format string, a ...any) Result {
	return Result{Content: fmt.Sprintf(format, a...), IsError: true}
}
