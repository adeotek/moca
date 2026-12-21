package agent

import (
	"fmt"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// codemodeSurfaceV1 is the frozen surface a mode-on session records in its
// header (§2). It is separate from Header.Mode (which is the permission mode)
// and absent for off — an unmarked header is an off session, including every
// header main wrote before the surface existed.
const codemodeSurfaceV1 = "exclusive-surface/1"

// codemodeSurfaceMixedV1 is the frozen surface a mode-mixed session records
// in its header (§2): the ordinary eight builtin tools plus the stage-only
// codemode tool as the ninth.
const codemodeSurfaceMixedV1 = "mixed-stage-surface/1"

// expectedSurface is the surface a process running mode declares and a
// session started in that mode freezes: "" for off (the field is omitempty,
// so an off header carries no codemode key at all), the exclusive surface
// for on, the mixed surface for mixed.
func expectedSurface(mode string) string {
	switch mode {
	case config.CodemodeOn:
		return codemodeSurfaceV1
	case config.CodemodeMixed:
		return codemodeSurfaceMixedV1
	}
	return ""
}

// modeForSurface names the codemode.mode whose surface is s ("" = off): the
// resume refusal names the legal remedy, never an impossible mode.
func modeForSurface(s string) string {
	switch s {
	case codemodeSurfaceV1:
		return config.CodemodeOn
	case codemodeSurfaceMixedV1:
		return config.CodemodeMixed
	}
	return config.CodemodeOff
}

// hasCodemode reports whether this session declares any codemode tool —
// exclusive on or the mixed stage-only ninth tool. The journal, admission
// barrier, result fsync and surface checks key on it; the prompt-variant
// selector stays a.codemode (exclusive on only).
func (a *Agent) hasCodemode() bool {
	return a.codemodeMode == config.CodemodeOn || a.codemodeMode == config.CodemodeMixed
}

// Codemode reports the session's runtime stage-only codemode toggle and
// whether codemode.mode in the config controls the surface instead (on or
// mixed). On is meaningful only when fixed is false: on an off session it is
// the /codemode toggle state.
func (a *Agent) Codemode() (on, fixed bool) {
	return a.codemodeToggle, a.opts.Config.CodemodeMode() != config.CodemodeOff
}

// SetCodemode toggles the stage-only codemode ninth tool between runs on a
// codemode.mode "off" session (§4). It never changes the frozen system prompt
// or the header surface: the tool's own description carries the routing
// boundary, the declared tool list changes (one prompt-cache reset), and a
// codemode_toggle entry records the state resume restores. Toggling on needs
// the same verified exclusive changeset-journal ownership a mixed start
// probes; a session whose file does not exist yet (deferred) checks on its
// first codemode Begin instead.
func (a *Agent) SetCodemode(on bool) error {
	if mode := a.opts.Config.CodemodeMode(); mode != config.CodemodeOff {
		return fmt.Errorf("codemode is controlled by codemode.mode %q in the config", mode)
	}
	if on == a.codemodeToggle {
		return nil
	}
	if on {
		if a.opts.Session != nil && a.opts.Session.Created() {
			if err := session.ProbeJournalOwnership(a.opts.Session.Path()); err != nil {
				return fmt.Errorf("codemode needs verified exclusive changeset-journal ownership: %w", err)
			}
		}
		a.opts.Tools.Register(tools.StageOnlyCodemode())
		a.codemodeMode = config.CodemodeMixed
		a.codemodeToggle = true
		if a.opts.Env != nil {
			a.opts.Env.Interrupt = a.interrupt
		}
	} else {
		a.opts.Tools.Unregister("codemode")
		a.codemodeMode = config.CodemodeOff
		a.codemodeToggle = false
		if a.opts.Env != nil {
			a.opts.Env.Interrupt = nil
		}
	}
	a.append(session.Entry{Type: session.TypeCodemodeToggle, CodemodeToggle: &session.CodemodeToggle{On: on}})
	return nil
}
