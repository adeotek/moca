package permissions

import (
	"os"
	"path/filepath"
	"strings"
)

// Unjailed is the yolo-mode PathChecker (§7.5): it resolves paths like the
// jail does but never refuses. It keeps the session's read-only roots so the
// codemode guest's read backend sees the same skill/prompt/spill paths the
// mode-on prompt lists; yolo widens writes, never the guest's read roster.
type Unjailed struct {
	root      string
	readRoots []string
}

func NewUnjailed(root string) *Unjailed { return &Unjailed{root: root} }

// WithReadRoots copies the session's admitted read roots into the checker.
func (u *Unjailed) WithReadRoots(roots []string) *Unjailed {
	u.readRoots = append([]string(nil), roots...)
	return u
}

// ReadRoots implements tools.ReadRoots structurally.
func (u *Unjailed) ReadRoots() []string { return append([]string(nil), u.readRoots...) }

func (u *Unjailed) Resolve(path string, _ bool) (string, error) {
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, _ := os.UserHomeDir()
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(u.root, path)
	}
	// Symlinks resolved on the deepest existing ancestor, exactly like the
	// jail's resolver: a caller may compare the result against a scope the
	// jail produced (the skill write guard's SkillDir), and a lexical Clean
	// disagrees with it for every symlinked spelling — the guard then answers
	// "not under the skills dir" and silently turns off in this mode.
	return resolveDeep(filepath.Clean(path))
}

// AllowAll is the yolo-mode CommandChecker: no analysis, no hard-deny.
type AllowAll struct{}

func (AllowAll) Check(string) (_, _, _ []string, _ error) { return nil, nil, nil, nil }
func (AllowAll) Allow(string)                             {}
