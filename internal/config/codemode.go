package config

import "fmt"

// CodemodeConfig is the code-mode switch (§4): mode "on" declares the
// exclusive surface — exactly `[codemode, web]`, the codemode tool first —
// "mixed" keeps the eight builtins and adds the stage-only codemode tool as
// the ninth, and "off" is the ordinary eight-tool surface. The surface itself
// (its prompt variant, session-header surface and resume rule) lives with the
// agent start path; this layer only owns which values are legal to write.
type CodemodeConfig struct {
	// Mode is nil when the block or the key is absent — "missing means off" —
	// and "off", "on" and "mixed" are the only accepted strings. A nil pointer
	// also keeps the switch out of the project layer by construction:
	// ProjectConfig has no codemode key, so its strict decode rejects one with
	// a tailored error (LoadProject).
	Mode *string `json:"mode,omitempty"`
}

// CodemodeOff, CodemodeOn and CodemodeMixed are the three accepted values of
// codemode.mode.
const (
	CodemodeOff   = "off"
	CodemodeOn    = "on"
	CodemodeMixed = "mixed"
)

// validate checks the switch. An absent key is off, and nothing else is
// legal — the strict decoder has already rejected unknown keys inside the
// block.
func (c CodemodeConfig) validate(path string) error {
	if c.Mode == nil {
		return nil
	}
	switch *c.Mode {
	case CodemodeOff, CodemodeOn, CodemodeMixed:
		return nil
	default:
		return fmt.Errorf(`%s.mode must be "off", "on", or "mixed", got %q`, path, *c.Mode)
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
