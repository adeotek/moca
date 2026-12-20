package agent

import "github.com/adeotek/moca/internal/config"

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
