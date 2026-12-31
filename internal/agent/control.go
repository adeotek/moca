package agent

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/session"
)

type savedModel struct {
	model  string
	effort llm.Effort
}

// SteeringApplied is emitted when queued steering texts are appended to the
// transcript (after the current tool batch's results).
type SteeringApplied struct{ Texts []string }

func (SteeringApplied) isEvent() {}

// Status is a consistent snapshot for the TUI status bar (§11). It is safe to
// call while a run is in progress.
type Status struct {
	Model           provider.Model
	Effort          llm.Effort
	ContextTokens   int
	Window          int
	EffectiveWindow int
	Trigger         int
	// Target is the active soft working-set target (context.profile balanced
	// with a targetTokens below the trigger); 0 when inactive. The TUI shows
	// it as the `tgt` segment and measures the percent against it.
	Target int
	// TargetDeferred marks an active soft target that softTargetWarmDeferred
	// is holding off on a warm high-discount route below the trigger: the
	// target is a working-set preference, not the percent's divisor.
	TargetDeferred bool
	Usage          llm.Usage
	Cost           float64
	Sub            bool
	Hard           bool
	Yolo           bool
	Plan           bool
}

// Models lists the catalog for /model (sorted by qualified id).
func (a *Agent) Models() []provider.Model { return a.opts.Providers.Models() }

// RefreshModels re-reads every provider's model list (models added since
// startup appear; removed ones go) and a configured Ollama server's. It
// returns the first hard failure — an unreachable Ollama server — and nil
// otherwise: a cloud provider that fails discovery keeps its cache.
func (a *Agent) RefreshModels(ctx context.Context) error {
	return a.opts.Providers.Refresh(ctx)
}

// ActiveModels is the model list the pickers show: rows whose provider can
// actually run (a stored key, a resolvable env reference, or a local server).
func (a *Agent) ActiveModels() []provider.Model { return a.opts.Providers.ActiveModels() }

// ClearModelsCache deletes every provider's cached model list and re-reads
// rescan — the caller passes the current model's provider — at once. Nothing
// the session uses stops resolving; the other providers refetch when a picker
// opens or the next session starts. Safe off the UI goroutine: it touches the
// registry only.
func (a *Agent) ClearModelsCache(ctx context.Context, rescan string) (provider.ClearReport, error) {
	return a.opts.Providers.ClearModelsCache(ctx, rescan)
}

// HasCredential reports whether a request to the qualified model could be
// authenticated (the check SetModel makes: an env lookup or the stored
// login, never the network).
func (a *Agent) HasCredential(q string) bool { return a.opts.Providers.CheckCredential(q) == nil }

// History is the conversation as the model sees it (after any compaction
// summary): a copy of the stored messages, thinking blocks included, for a
// front end to replay.
func (a *Agent) History() []llm.Message {
	a.mu.Lock()
	defer a.mu.Unlock()
	return session.Messages(a.entries)
}

// NudgeTexts maps each user message a bounded nudge produced (§14) to the
// nudge's name. A front end replaying History() gets plain user messages, so a
// resumed session showed "record what this run proved …" as if the user had
// typed it — the marker lives on the entry, not in llm.Message, because the
// message is what goes on the wire (P3.8).
func (a *Agent) NudgeTexts() map[string]string {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]string)
	for _, e := range a.entries {
		if e.Type != session.TypeMessage || e.Nudge == "" || e.Message == nil {
			continue
		}
		if t := strings.TrimSpace(llm.TextOf(*e.Message)); t != "" {
			out[t] = e.Nudge
		}
	}
	return out
}

// recordModel persists a model_change entry and drops the usage anchor: after
// a switch the estimate falls back to chars/4 of the whole request (§6). The
// previous model's cache does not carry over (a model or effort switch starts
// a new cache), so lastTurnAt resets to the unwarmed state instead of letting
// the warm-cache gates treat the new route as warm.
func (a *Agent) recordModel() {
	a.mu.Lock()
	q, eff := a.model.Qualified(), string(a.effort)
	a.mu.Unlock()
	a.append(session.Entry{Type: session.TypeModelChange,
		ModelChange: &session.ModelChange{Model: q, Effort: eff}})
	a.mu.Lock()
	a.anchorValid = false
	a.rewriteSeq++
	a.charsPerToken = 0
	a.lastTurnAt = time.Time{}
	a.batchesSinceWarmElide = 0
	a.lastCacheTokens, a.lastUncachedTokens = 0, 0
	a.keepaliveSpent = 0
	a.lastReq = llm.Request{}
	a.mu.Unlock()
}

// ContextProfile returns the session's configured context profile
// ("auto"|"compact"|"balanced"|"full"): the session-local override when one
// is set, else the configured context.profile (§14.2).
func (a *Agent) ContextProfile() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.contextProfileLocked()
}

// contextProfileLocked resolves the session profile; the caller holds a.mu.
func (a *Agent) contextProfileLocked() string {
	if a.profileOverride != "" {
		return a.profileOverride
	}
	return a.opts.Config.Context.EffectiveProfile()
}

// SetContextProfile sets a session-local context profile override and
// re-syncs Env tool caps from the newly resolved Policy() (§14.2). It is a
// between-runs setter like SetModel / SetEffort; callers refuse while a run is
// in progress. An empty profile normalizes to "auto".
func (a *Agent) SetContextProfile(profile string) error {
	profile = strings.TrimSpace(profile)
	if profile == "" {
		profile = config.DefaultContextProfile
	}
	if !slices.Contains(config.ContextProfiles, profile) {
		return fmt.Errorf("context profile %q is not one of %s", profile, strings.Join(config.ContextProfiles, ", "))
	}
	a.mu.Lock()
	a.profileOverride = profile
	a.mu.Unlock()
	a.syncToolCaps()
	return nil
}

// AutoPolicy resolves the policy `auto` would choose for the active model,
// ignoring a session-local profile override: the ACP context_profile option
// names what Auto currently resolves to (§9.5).
func (a *Agent) AutoPolicy() compact.Policy {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.policyForLocked(config.DefaultContextProfile)
}

// PolicyFor resolves the policy one profile selection would choose for the
// active model/config pair without switching to it; "" and "auto" resolve
// from the window. Front ends use it to describe an option that is not the
// current one (the ACP context_profile Balanced entry).
func (a *Agent) PolicyFor(profile string) compact.Policy {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.policyForLocked(profile)
}

// SetModel switches model (and effort; "" = the model's default) for the next
// run/turn. The provider credential is checked first (an env lookup, or a stored
// login for OAuth; never the network), so a missing key refuses the switch and nothing changes. Callers
// must not switch while a run is in progress (the TUI refuses; §11).
func (a *Agent) SetModel(q string, e llm.Effort) error {
	if err := a.opts.Providers.CheckCredential(q); err != nil {
		return err
	}
	return a.applyModel(q, e)
}

// restoreModel is /hard's way back to the model the session ran before it.
// A relist that retired that id meanwhile must not strand the session in hard
// mode — Resolve still serves a row it handed out — so the switch is checked
// against the provider's credential only; a user's /model switch to a retired
// id is still refused (SetModel → CheckCredential).
func (a *Agent) restoreModel(q string, e llm.Effort) error {
	pn, _, err := config.SplitModel(q)
	if err != nil {
		return err
	}
	if err := a.opts.Providers.ProviderCredential(pn); err != nil {
		return err
	}
	return a.applyModel(q, e)
}

// applyModel makes the switch SetModel and restoreModel have checked: the
// previous pair is restored if the new model does not resolve.
func (a *Agent) applyModel(q string, e llm.Effort) error {
	a.mu.Lock()
	prev, prevAd, prevE := a.model, a.adapter, a.effort
	a.mu.Unlock()
	if err := a.setModel(q, e); err != nil {
		a.mu.Lock()
		a.model, a.adapter, a.effort = prev, prevAd, prevE
		a.mu.Unlock()
		return err
	}
	// A new model has its own keepalive compatibility: a refusal from the old
	// model must not carry over (the cache/request resets live in recordModel,
	// which both a model and an effort switch call).
	a.mu.Lock()
	a.keepaliveOff = false
	a.mu.Unlock()
	a.recordModel()
	// A model switch can change the resolved profile and window: the
	// window-scaled tool caps follow the new model (§14.2).
	a.syncToolCaps()
	return nil
}

// SetEffort clamps to the current model's supported levels and records the
// effective level.
func (a *Agent) SetEffort(e llm.Effort) (llm.Effort, error) {
	a.mu.Lock()
	a.effort = a.model.ClampEffort(e)
	eff := a.effort
	a.mu.Unlock()
	a.recordModel()
	return eff, nil
}

func (a *Agent) HardOn() bool { return a.hard != nil }

// restoreHard re-enters hard mode after a resume: the saved pair is not in
// the transcript, so it is the configured default model at the effort a fresh
// session starts it at (what /hard would have saved — the pair it escalated
// FROM, not the hard effort it escalated to). A default that no longer
// resolves leaves hard mode off.
func (a *Agent) restoreHard() {
	m, _, err := a.opts.Providers.Resolve(a.opts.Config.Model)
	if err != nil {
		return
	}
	a.hard = &savedModel{m.Qualified(), startEffort(m, a.opts.Config, "")}
}

// hardEffort is the level /hard escalates to: config modelHardEffort, else
// high (§4). The caller clamps it to the hard model's own levels.
func hardEffort(cfg config.Config) llm.Effort {
	if cfg.ModelHardEffort != "" {
		return llm.Effort(cfg.ModelHardEffort)
	}
	return llm.EffortHigh
}

// Carry is the model and effort a replacement session (/clear) should start
// with: the current pair, or the saved pair while hard mode is on (the new
// session starts outside hard mode, so /hard restores correctly).
func (a *Agent) Carry() (string, llm.Effort) {
	if a.hard != nil {
		return a.hard.model, a.hard.effort
	}
	return a.model.Qualified(), a.effort
}

// ToggleHard switches to modelHard at the configured hard effort (default
// high, clamped) and back to the saved pair on the next call (§11).
func (a *Agent) ToggleHard() (bool, error) {
	if a.hard != nil {
		saved := *a.hard
		if err := a.restoreModel(saved.model, saved.effort); err != nil {
			return true, err
		}
		a.hard = nil
		return false, nil
	}
	if a.opts.Config.ModelHard == "" {
		return false, errors.New("modelHard is not configured")
	}
	saved := savedModel{a.model.Qualified(), a.effort}
	if err := a.SetModel(a.opts.Config.ModelHard, hardEffort(a.opts.Config)); err != nil {
		return false, err
	}
	a.hard = &saved
	return true, nil
}

// steerMsg is one queued steering message: what is appended to the
// transcript, and the part of it the user typed ("" for none).
type steerMsg struct{ text, typed string }

// Steer queues a message to be appended after the current tool batch's
// results (thread-safe: the TUI calls it from another goroutine). typed is
// the part the user typed — a mid-run "fix the deploy skill too" names it
// (Decision 15); the text alone is not typed.
func (a *Agent) Steer(text, typed string) {
	a.mu.Lock()
	a.steer = append(a.steer, steerMsg{text: text, typed: typed})
	a.mu.Unlock()
}

// PendingSteering is the number of queued steering messages not yet applied.
func (a *Agent) PendingSteering() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.steer)
}

// TakeSteering drains the queue (an aborted run's texts return to the editor).
func (a *Agent) TakeSteering() []string {
	msgs := a.takeSteering()
	out := make([]string, len(msgs))
	for i, m := range msgs {
		out[i] = m.text
	}
	return out
}

func (a *Agent) takeSteering() []steerMsg {
	a.mu.Lock()
	defer a.mu.Unlock()
	s := a.steer
	a.steer = nil
	return s
}

// applySteering appends queued texts as user messages; reports whether any.
// A steering message's typed part joins the run's typed text (Decision 15),
// and any steering arms the one-shot skill hint.
func (a *Agent) applySteering() (bool, error) {
	msgs := a.takeSteering()
	for i := 0; i < len(msgs); i++ {
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText(msgs[i].text)}); err != nil {
			// A failed append must not swallow the rest of the queue:
			// re-queue the messages that did not land — this one included
			// (an aborted run's texts return to the editor through
			// TakeSteering).
			a.mu.Lock()
			a.steer = append(msgs[i:], a.steer...)
			a.mu.Unlock()
			return false, err
		}
	}
	if len(msgs) > 0 {
		texts := make([]string, len(msgs))
		for i, m := range msgs {
			texts[i] = m.text
			if m.typed != "" {
				a.opts.Env.SkillTyped = append(a.opts.Env.SkillTyped, m.typed)
			}
		}
		a.opts.Env.SkillHintArmed = true // any steering arms the hint, never the signal
		a.emit(SteeringApplied{Texts: texts})
	}
	return len(msgs) > 0, nil
}

// AddNote appends a user message without running (the `!` prefix).
func (a *Agent) AddNote(text string) error {
	_, err := a.append(session.Entry{Type: session.TypeMessage, Message: userText(text)})
	return err
}

// Undo reverts the most recent snapshotted write/edit of this session (§4).
func (a *Agent) Undo() (string, error) { return a.opts.Snapshots.Undo() }

// ContextTokens is the §6 estimate of the next request:
// usage-anchored when possible, chars/4 of the whole request otherwise.
func (a *Agent) ContextTokens() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.contextTokensLocked()
}

func (a *Agent) contextTokensLocked() int {
	cpt := a.charsPerToken
	if cpt <= 0 {
		cpt = 4
	}
	replays := a.model.ReplaysThinkingOnWire()
	includeSig := a.model.Protocol == "openai-responses"
	vision := a.model.SupportsVision
	if a.anchorValid {
		chars, imgs := 0, 0
		for _, m := range session.Messages(a.entries[a.anchorEntries:]) {
			chars += compact.MessageTextCharsOnWire(m, replays, includeSig)
			imgs += compact.MessageImageTokens(m, vision)
		}
		return a.anchorTokens + compact.TokensAt(chars, cpt) + imgs
	}
	return compact.RequestTokensOnWire(a.opts.System, a.opts.Tools.Specs(),
		TransformHistory(a.messagesLocked(), a.model.Qualified()), cpt, replays, includeSig, vision)
}

func (a *Agent) Status() Status {
	a.mu.Lock()
	defer a.mu.Unlock()
	b := a.Budget()
	pol := a.policyForLocked(a.contextProfileLocked())
	return Status{Model: a.model, Effort: a.effort, ContextTokens: a.contextTokensLocked(), Window: a.model.ContextWindow,
		EffectiveWindow: b.Effective, Trigger: b.Trigger(), Target: pol.SoftTarget,
		TargetDeferred: pol.SoftTarget > 0 && a.softTargetWarmDeferredLocked(b, pol),
		Usage:          a.usage, Cost: a.cost, Sub: a.opts.Config.Providers[a.model.Provider].Auth == "oauth", Hard: a.hard != nil, Yolo: a.mode == ModeYolo, Plan: a.plan}
}
