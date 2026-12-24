package acp

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/provider"
)

// sessionModes are moca's permission modes plus the plan scope (which rides
// on default), worded as the TUI's mode badge and notices.
var sessionModes = []SessionMode{
	{ID: "ask", Name: "Ask", Description: "Allowlisted actions run; everything else asks"},
	{ID: "auto", Name: "Auto", Description: "Safe actions run, risky ones ask, unsure ones get a classifier's opinion"},
	{ID: "yolo", Name: "Yolo", Description: "All permission checks are off"},
	{ID: "plan", Name: "Plan", Description: "Write an implementation plan to docs/plans/; write/edit reach nothing else"},
}

func (s *session) modeID() string {
	if s.agent.Plan() {
		return "plan"
	}
	return string(s.agent.Mode())
}

// modeState builds the modes block of a session/new or session/load
// response and records the id the client is told.
func (s *session) modeState() *SessionModeState {
	id := s.modeID()
	s.mu.Lock()
	s.lastMode = id
	s.mu.Unlock()
	return &SessionModeState{CurrentModeID: id, AvailableModes: sessionModes}
}

// reportMode sends current_mode_update when the mode id differs from the
// last one the client saw. SetMode from plan to auto emits PlanChanged
// (mode still default) and then ModeChanged, so set_mode mutes the events
// while it runs and reports once; agent-side changes report directly.
func (s *session) reportMode() {
	id := s.modeID()
	s.mu.Lock()
	if s.modeMuted || id == s.lastMode {
		s.mu.Unlock()
		return
	}
	s.lastMode = id
	s.mu.Unlock()
	s.send(CurrentModeUpdate{SessionUpdate: updCurrentMode, CurrentModeID: id})
}

func (s *session) muteMode(on bool) {
	s.mu.Lock()
	s.modeMuted = on
	s.mu.Unlock()
}

// buildConfigOptions offers the modes, the models whose credential is
// available (the current one always) and the effort select when the model has
// levels to pick. ACP's transition rule: an agent that offers mode-like
// configuration sends both APIs — clients that support config options use them
// and ignore `modes` — so the two carry the same state (session/set_mode
// reports the option too).
func (s *session) buildConfigOptions() []ConfigOption {
	opts := []ConfigOption{s.modeOption()}
	cur := s.agent.Model().Qualified()
	var vals []ConfigOptionValue
	// ActiveModels: one credential probe per provider, not one store read
	// per model — discovery puts hundreds of OpenRouter rows in this list.
	for _, m := range s.agent.ActiveModels() {
		q := m.Qualified()
		vals = append(vals, ConfigOptionValue{Value: q, Name: q})
	}
	if !slices.ContainsFunc(vals, func(v ConfigOptionValue) bool { return v.Value == cur }) {
		vals = append([]ConfigOptionValue{{Value: cur, Name: cur}}, vals...)
	}
	opts = append(opts, ConfigOption{ID: "model", Name: "Model", Category: "model", Type: "select", CurrentValue: cur, Options: vals})
	if e := effortOption(s.agent.Model(), s.agent.Effort()); e != nil {
		opts = append(opts, *e)
	}
	opts = append(opts, s.contextProfileOption())
	return opts
}

// fmtWindowACP renders a token count for the config-option text: 120000 →
// "120k", 1000000 → "1M".
func fmtWindowACP(n int) string {
	switch {
	case n <= 0:
		return "0"
	case n >= 1_000_000 && n%1_000_000 == 0:
		return fmt.Sprintf("%dM", n/1_000_000)
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1000 && n%1000 == 0:
		return fmt.Sprintf("%dk", n/1000)
	case n%1024 == 0:
		return fmt.Sprintf("%dk", n/1024)
	case n >= 1000:
		return fmt.Sprintf("%dk", (n+500)/1000)
	}
	return fmt.Sprintf("%d", n)
}

// profileSummary renders a resolved profile and its soft target or effective
// window for the context_profile option description:
// "balanced · 120k target" / "compact · 32k window" / "full · 1M window".
func profileSummary(pol compact.Policy, st agent.Status) string {
	switch pol.Name {
	case "balanced":
		if pol.SoftTarget > 0 {
			return "balanced · " + fmtWindowACP(pol.SoftTarget) + " target"
		}
		return "balanced · " + fmtWindowACP(st.EffectiveWindow) + " window"
	case "compact":
		return "compact · " + fmtWindowACP(st.EffectiveWindow) + " window"
	default:
		return "full · " + fmtWindowACP(st.EffectiveWindow) + " window"
	}
}

// contextProfileOption is the "context_profile" select (v0.9.7, §9.5): the
// resolved context-hygiene strategy and its active soft target, reported in
// the description so the editor shows what the model/window combination
// actually runs. The Auto option names what `auto` currently resolves to.
func (s *session) contextProfileOption() ConfigOption {
	cur := s.agent.ContextProfile()
	pol := s.agent.Policy()
	st := s.agent.Status()
	desc := "Active: " + profileSummary(pol, st)
	if pol.SoftTarget > 0 {
		desc += " (sweep → fold → compact)"
	}
	o := ConfigOption{ID: "context_profile", Name: "Context", Category: "model_config", Type: "select",
		Description: desc, CurrentValue: cur}
	autoPol := s.agent.AutoPolicy()
	balancePol := s.agent.PolicyFor("balanced")
	balancedDesc := "Planned sweeps, cold-cache folding, and soft target"
	if balancePol.SoftTarget > 0 {
		balancedDesc += " (" + fmtWindowACP(balancePol.SoftTarget) + " target)"
	}
	o.Options = append(o.Options,
		ConfigOptionValue{Value: "auto", Name: "Auto", Description: "Auto — " + profileSummary(autoPol, st)},
		ConfigOptionValue{Value: "compact", Name: "Compact", Description: "Tight caps and eager folding for small/local windows"},
		ConfigOptionValue{Value: "balanced", Name: "Balanced", Description: balancedDesc},
		ConfigOptionValue{Value: "full", Name: "Full", Description: "Keep history verbatim until 75% window compaction"},
	)
	return o
}

// modeOption is the "mode" config option: the permission modes and the plan
// scope, the same four ids the modes API advertises.
func (s *session) modeOption() ConfigOption {
	o := ConfigOption{ID: "mode", Name: "Mode", Category: "mode", Type: "select",
		Description: "How moca asks before acting", CurrentValue: s.modeID()}
	for _, m := range sessionModes {
		o.Options = append(o.Options, ConfigOptionValue{Value: m.ID, Name: m.Name, Description: m.Description})
	}
	return o
}

func modeByID(id string) (SessionMode, bool) {
	for _, m := range sessionModes {
		if m.ID == id {
			return m, true
		}
	}
	return SessionMode{}, false
}

func modeIDs() string {
	ids := make([]string, 0, len(sessionModes))
	for _, m := range sessionModes {
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, ", ")
}

// applyModeID switches the session's mode: session/set_mode and the "mode"
// config option share it. Plan is the plan scope riding on ask; any other id
// clears it. The legacy id "default" is accepted and normalized to ask. The
// agent's own events are muted — the caller reports once.
func (s *session) applyModeID(id string) error {
	id = agent.CanonicalMode(id) // a v0.7.1 client's "default" is `ask` now
	if _, ok := modeByID(id); !ok {
		return fmt.Errorf("mode %q is not one of %s", id, modeIDs())
	}
	s.muteMode(true)
	if id == "plan" {
		s.agent.SetPlan(true)
	} else {
		if s.agent.Plan() {
			s.agent.SetPlan(false)
		}
		s.agent.SetMode(agent.PermMode(id))
	}
	s.muteMode(false)
	return nil
}

// configOptions builds the options for a response and records them as what
// the client has seen.
func (s *session) configOptions() []ConfigOption {
	opts := s.buildConfigOptions()
	b, _ := json.Marshal(opts)
	s.mu.Lock()
	s.lastConfig = string(b)
	s.mu.Unlock()
	return opts
}

// reportConfig sends config_option_update when the options changed since
// the client last saw them — e.g. a `moca login` in a terminal made another
// provider's models usable. Called after each prompt.
func (s *session) reportConfig() {
	opts := s.buildConfigOptions()
	b, _ := json.Marshal(opts)
	s.mu.Lock()
	changed := string(b) != s.lastConfig
	s.lastConfig = string(b)
	s.mu.Unlock()
	if changed {
		s.send(ConfigOptionUpdate{SessionUpdate: updConfigOptions, ConfigOptions: opts})
	}
}

// effortLevels are the efforts m takes as-is, in llm.Efforts order; a model
// without thinking takes only "off".
func effortLevels(m provider.Model) []llm.Effort {
	var out []llm.Effort
	for _, e := range llm.Efforts {
		if m.ClampEffort(e) == e {
			out = append(out, e)
		}
	}
	return out
}

// effortOption is the "effort" select, or nil when m has fewer than two
// levels (nothing to pick).
func effortOption(m provider.Model, cur llm.Effort) *ConfigOption {
	lv := effortLevels(m)
	if len(lv) < 2 {
		return nil
	}
	o := ConfigOption{ID: "effort", Name: "Effort", Category: "thought_level", Type: "select", CurrentValue: string(cur)}
	for _, e := range lv {
		o.Options = append(o.Options, ConfigOptionValue{Value: string(e), Name: string(e)})
	}
	return &o
}

func (srv *Server) setMode(params json.RawMessage) (any, error) {
	req, err := decode[SetModeRequest](params)
	if err != nil {
		return nil, err
	}
	s, err := srv.lookup(req.SessionID)
	if err != nil {
		return nil, err
	}
	// The legacy id is accepted here too, and normalized before the report
	// so the client's currentModeId is the canonical `ask`.
	req.ModeID = agent.CanonicalMode(req.ModeID)
	if _, ok := modeByID(req.ModeID); !ok {
		return nil, invalidParams("unknown mode %q", req.ModeID)
	}
	return s.idle(func() (any, error) {
		if err := s.applyModeID(req.ModeID); err != nil {
			return nil, invalidParams("%v", err)
		}
		s.reportMode()
		s.reportConfig() // the "mode" config option carries the same state
		return struct{}{}, nil
	})
}

func (srv *Server) setConfigOption(params json.RawMessage) (any, error) {
	req, err := decode[SetConfigOptionRequest](params)
	if err != nil {
		return nil, err
	}
	s, err := srv.lookup(req.SessionID)
	if err != nil {
		return nil, err
	}
	var value string
	if err := json.Unmarshal(req.Value, &value); err != nil {
		return nil, invalidParams("%s value must be a string", req.ConfigID)
	}
	var apply func() error
	var after func() // reported once the change landed, still idle
	switch req.ConfigID {
	case "mode":
		apply = func() error { return s.applyModeID(value) }
		after = s.reportMode // the modes API carries the same state
	case "model":
		apply = func() error { return s.agent.SetModel(value, "") }
	case "effort":
		apply = func() error {
			if !slices.Contains(effortLevels(s.agent.Model()), llm.Effort(value)) {
				return fmt.Errorf("effort %q is not offered by %s", value, s.agent.Model().Qualified())
			}
			_, err := s.agent.SetEffort(llm.Effort(value))
			return err
		}
	case "context_profile":
		apply = func() error {
			if !slices.Contains(config.ContextProfiles, value) {
				return fmt.Errorf("context profile %q is not one of %s", value, strings.Join(config.ContextProfiles, ", "))
			}
			return s.agent.SetContextProfile(value)
		}
	default:
		return nil, invalidParams("unknown config option %q", req.ConfigID)
	}
	return s.idle(func() (any, error) {
		if err := apply(); err != nil {
			return nil, invalidParams("%v", err)
		}
		if after != nil {
			after()
		}
		return SetConfigOptionResponse{ConfigOptions: s.configOptions()}, nil
	})
}
