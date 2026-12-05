package agent

import "github.com/adeotek/moca/internal/config"

// codemodeSurfaceV1 is the frozen surface a mode-on session records in its
// header (§2). It is separate from Header.Mode (which is the permission mode)
// and absent for off — an unmarked header is an off session, including every
// header main wrote before the surface existed.
const codemodeSurfaceV1 = "exclusive-surface/1"

// codemodeEnabled reports whether this process's config declares the
// exclusive surface.
func codemodeEnabled(cfg config.Config) bool { return cfg.CodemodeMode() == config.CodemodeOn }

// codemodeSurface names the surface a fresh session freezes, "" for off (the
// field is omitempty, so an off header carries no codemode key at all).
func codemodeSurface(on bool) string {
	if on {
		return codemodeSurfaceV1
	}
	return ""
}
