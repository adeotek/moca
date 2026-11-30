package config

import "fmt"

// CodemodeConfig is the code-mode switch (§4): mode "on" declares an
// exclusive `codemode` tool (plus `web`) and demotes every other builtin to
// script-only; "off" is this build's ordinary surface.
//
// The key exists in this build so a user can write it without a decode error,
// but "on" is refused at startup until the surface ships: a switch that
// silently behaved like off would make the off-identity tests meaningless and
// hand a user a tool that does not exist. That refusal lives with the agent
// start path (§3), not here — the config layer only owns what is legal to
// write.
type CodemodeConfig struct {
	// Mode is nil when the block or the key is absent — "missing means off" —
	// and "off"/"on" are the only accepted strings. A nil pointer also keeps
	// the switch out of the project layer by construction: ProjectConfig has
	// no codemode key, so its strict decode rejects one with a tailored
	// error (LoadProject).
	Mode *string `json:"mode,omitempty"`
}

// CodemodeOff and CodemodeOn are the two accepted values of codemode.mode.
const (
	CodemodeOff = "off"
	CodemodeOn  = "on"
)

// validate checks the switch. An absent key is off, and nothing else is
// legal — the strict decoder has already rejected unknown keys inside the
// block.
func (c CodemodeConfig) validate(path string) error {
	if c.Mode == nil {
		return nil
	}
	switch *c.Mode {
	case CodemodeOff, CodemodeOn:
		return nil
	default:
		return fmt.Errorf(`%s.mode must be "off" or "on", got %q`, path, *c.Mode)
	}
}

// CodemodeMode is the resolved switch: "off" for an absent block or key,
// otherwise the configured value.
func (c Config) CodemodeMode() string {
	if c.Codemode.Mode == nil {
		return CodemodeOff
	}
	return *c.Codemode.Mode
}
