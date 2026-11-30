package config

import (
	"fmt"
	"strings"
)

// projectCodemodeRejection completes the project file's strict-decode error
// for the codemode key: "unknown field" alone does not say why it is a
// project error and not just an unknown one. The switch is user-level by
// design (§4) — a repository cannot turn code mode on for everyone who opens
// it, and a trusted project cannot opt a future mode out either (there is no
// project codemode key at all, not even "off").
func projectCodemodeRejection(path string, err error) error {
	if !strings.Contains(err.Error(), `unknown field "codemode"`) {
		return fmt.Errorf("%s: %w", path, err)
	}
	return fmt.Errorf(`%s: %w — codemode is a user-level switch (user config), never a project one: a repository must not turn code mode on for everyone who opens it`, path, err)
}
