// Package permissions implements the path jail, shell command analysis and
// project trust. It implements interfaces declared in tools without
// importing it (§2).
package permissions

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

type Jail struct {
	root     string
	readOnly []string
	// askWrite are user-owned roots outside the workdir where a write needs
	// the user's approval first (the global prompt templates: slash commands
	// the agent writes for the user). Resolve still refuses them; Approvable
	// hands them out so the caller can ask.
	askWrite []string
	// writable are extra read+write roots beside the workdir (auto mode adds
	// the temp roots); canonical, see WithWritable.
	writable []string
}

func NewJail(root string, readOnly, askWrite []string) (*Jail, error) {
	r, err := canonical(root)
	if err != nil {
		return nil, fmt.Errorf("jail root: %w", err)
	}
	j := &Jail{root: r}
	for _, ro := range readOnly {
		abs, err := filepath.Abs(ro)
		if err != nil {
			continue
		}
		// resolveDeep, not canonical: a read root that does not exist yet
		// (the global skills directory is routinely absent at session
		// start) must stay a root — EvalSymlinks would drop it and every
		// read under it would refuse once the directory appears.
		c, err := resolveDeep(abs)
		if err != nil {
			continue
		}
		j.readOnly = append(j.readOnly, c)
	}
	for _, aw := range askWrite {
		abs, err := filepath.Abs(aw)
		if err != nil {
			continue
		}
		c, err := resolveDeep(abs) // same reason as the read roots: may not exist yet
		if err != nil {
			continue
		}
		j.askWrite = append(j.askWrite, c)
	}
	return j, nil
}

func (j *Jail) Root() string { return j.root }

// WithWritable returns a copy of the jail whose read and write area also
// covers roots. Each root is made absolute and canonicalized with
// resolveDeep; empty or missing roots are skipped, and so are the
// filesystem root and the home directory or any ancestor of it (a stray
// TMPDIR=/ or TMPDIR=$HOME must not open the whole tree). The original jail
// is not modified.
func (j *Jail) WithWritable(roots ...string) *Jail {
	c := *j
	c.readOnly = slices.Clone(j.readOnly)
	c.askWrite = slices.Clone(j.askWrite)
	c.writable = slices.Clone(j.writable)
	home := ""
	if h, err := os.UserHomeDir(); err == nil {
		if hc, err := resolveDeep(filepath.Clean(h)); err == nil {
			home = hc
		}
	}
	for _, r := range roots {
		if r == "" {
			continue
		}
		abs, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		if _, err := os.Stat(abs); err != nil {
			continue
		}
		res, err := resolveDeep(abs)
		if err != nil || filepath.Dir(res) == res || (home != "" && homeWithin(res, home)) {
			continue
		}
		if !slices.Contains(c.writable, res) {
			c.writable = append(c.writable, res)
		}
	}
	return &c
}

// TempRoots lists the temporary directories auto mode may write to:
// os.TempDir(), plus /tmp on Unix when different, plus $TMPDIR when set.
func TempRoots() []string {
	var out []string
	add := func(p string) {
		if p == "" {
			return
		}
		p = filepath.Clean(p)
		if !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	add(os.TempDir())
	if runtime.GOOS != "windows" {
		add("/tmp")
	}
	add(os.Getenv("TMPDIR"))
	return out
}

func withinAny(bases []string, p string) bool {
	for _, b := range bases {
		if within(b, p) {
			return true
		}
	}
	return false
}

// homeWithin is the $HOME exclusion for WithWritable: macOS volumes fold case
// even when the confinement predicate must not.
func homeWithin(p, home string) bool {
	if runtime.GOOS == "darwin" {
		return withinFoldCase(p, home)
	}
	return within(p, home)
}

func canonical(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(abs)
}

// resolveDeep evaluates symlinks on the deepest existing ancestor and
// re-appends the non-existent tail (new files, new dirs). Dangling symlinks
// are followed by hand: EvalSymlinks reports ErrNotExist both for a
// component that does not exist and for a symlink whose target does not
// exist, and treating the latter as a new file would let a write follow the
// link out of the jail.
func resolveDeep(p string) (string, error) {
	const maxHops = 40
	var tail []string
	cur := p
	hops := 0
	for {
		r, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(append([]string{r}, tail...)...), nil
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		fi, lerr := os.Lstat(cur)
		switch {
		case lerr == nil && fi.Mode()&os.ModeSymlink != 0:
			hops++
			if hops > maxHops {
				return "", fmt.Errorf("%s: too many levels of symbolic links", p)
			}
			target, rerr := os.Readlink(cur)
			if rerr != nil {
				return "", rerr
			}
			nextCur, extraTail, derr := walkSymlinkTarget(cur, target)
			if derr != nil {
				return "", derr
			}
			if len(extraTail) > 0 {
				tail = append(extraTail, tail...)
			}
			cur = nextCur
			continue
		case lerr != nil && !errors.Is(lerr, fs.ErrNotExist):
			return "", lerr
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Join(append([]string{cur}, tail...)...), nil
		}
		tail = append([]string{filepath.Base(cur)}, tail...)
		cur = parent
	}
}

func within(base, p string) bool {
	return withinOS(base, p, runtime.GOOS)
}

// withinFoldCase is the case-folded containment test used only where the
// platform's own filesystem layouts fold case for a fixed root ($HOME and a
// stray TMPDIR on macOS). Confinement checks stay byte-exact: on a
// case-sensitive volume /work and /WORK are different directories.
func withinFoldCase(base, p string) bool {
	return withinOS(strings.ToLower(base), strings.ToLower(p), "linux")
}

func withinOS(base, p, goos string) bool {
	if base == "" {
		return false
	}
	if goos == "windows" {
		base = strings.ToLower(strings.ReplaceAll(base, `\`, "/"))
		p = strings.ToLower(strings.ReplaceAll(p, `\`, "/"))
		if p == base {
			return true
		}
		if strings.HasSuffix(base, "/") {
			return strings.HasPrefix(p, base)
		}
		return strings.HasPrefix(p, base+"/")
	}
	if p == base {
		return true
	}
	const sep = "/"
	if strings.HasSuffix(base, sep) {
		return strings.HasPrefix(p, base)
	}
	return strings.HasPrefix(p, base+sep)
}

// walkSymlinkTarget resolves a symlink target component-by-component so that
// a `symlink/..` inside a dangling symlink target is never lexically collapsed
// before the kernel would follow `symlink`. If an intermediate component is
// itself a dangling symlink, it returns that symlink as nextCur along with the
// unwalked remaining components so the outer loop continues with its hop budget.
func walkSymlinkTarget(linkPath, target string) (nextCur string, rem []string, err error) {
	var base string
	var rest string
	if filepath.IsAbs(target) {
		vol := filepath.VolumeName(target)
		base = vol + string(filepath.Separator)
		rest = strings.TrimLeft(target[len(vol):], `/\`)
	} else {
		base, err = filepath.EvalSymlinks(filepath.Dir(linkPath))
		if err != nil {
			return "", nil, err
		}
		rest = target
	}
	parts := strings.FieldsFunc(rest, func(r rune) bool {
		return r == '/' || (runtime.GOOS == "windows" && r == '\\')
	})
	cur := base
	for i, comp := range parts {
		switch comp {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
		default:
			next := filepath.Join(cur, comp)
			if r, e := filepath.EvalSymlinks(next); e == nil {
				cur = r
				continue
			} else if !errors.Is(e, fs.ErrNotExist) {
				return "", nil, e
			}
			if fi, le := os.Lstat(next); le == nil && fi.Mode()&os.ModeSymlink != 0 {
				return next, parts[i+1:], nil
			} else if le != nil && !errors.Is(le, fs.ErrNotExist) {
				return "", nil, le
			}
			cur = next
		}
	}
	return cur, nil, nil
}

// isWindowsRelativeEscape reports Windows drive-root-relative (`\x`, `/x`)
// and drive-relative (`D:x`) paths that filepath.IsAbs reports false for on
// Windows, preventing filepath.Join(root, path) from silently anchoring them
// inside the workdir.
func isWindowsRelativeEscape(p string) bool {
	if p == "" {
		return false
	}
	if strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\`) {
		return true
	}
	if len(p) >= 2 && ((p[0] >= 'a' && p[0] <= 'z') || (p[0] >= 'A' && p[0] <= 'Z')) && p[1] == ':' {
		if len(p) == 2 || (p[2] != '/' && p[2] != '\\') {
			return true
		}
	}
	return false
}

// ReadRoots names every canonical path this jail admits for reading: the
// workdir, the extra writable roots and the read-only roots. The codemode
// guest backend uses it so a programmed read can open the skill/prompt/spill
// paths the system prompt lists — the same set the direct read tool reaches.
// It never widens writing: the staged and direct write paths resolve through
// Resolve(path, true).
func (j *Jail) ReadRoots() []string {
	out := make([]string, 0, 2+len(j.writable)+len(j.readOnly))
	out = append(out, j.root)
	out = append(out, j.writable...)
	out = append(out, j.readOnly...)
	return out
}

func (j *Jail) Resolve(path string, write bool) (string, error) {
	res, err := j.resolve(path)
	if err != nil {
		return "", err
	}
	if within(j.root, res) || withinAny(j.writable, res) {
		return res, nil
	}
	if !write {
		for _, ro := range j.readOnly {
			if within(ro, res) {
				return res, nil
			}
		}
		return "", fmt.Errorf("%s is outside the workdir %s (symlinks resolved); reading is limited to the workdir and skill directories", path, j.root)
	}
	return "", fmt.Errorf("%s is outside the workdir %s (symlinks resolved); writes are confined to the workdir", path, j.root)
}

// resolve expands ~, joins relative paths to the root and resolves symlinks
// on the deepest existing ancestor (see resolveDeep).
func (j *Jail) resolve(path string) (string, error) {
	// T-9: `~user/x` and `~+/x` are host shell expansions moca does not perform;
	// joining them to the workdir would silently address a directory literally
	// named `~user`, while the analyser refuses the same form. Refuse here too.
	if strings.HasPrefix(path, "~") && path != "~" && !strings.HasPrefix(path, "~/") {
		return "", fmt.Errorf("%s: only ~ and ~/… are expanded; moca does not resolve this form", path)
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", fmt.Errorf("cannot expand ~: %w", err)
		}
		path = filepath.Join(home, strings.TrimPrefix(path, "~"))
	}
	if !filepath.IsAbs(path) {
		if runtime.GOOS == "windows" && isWindowsRelativeEscape(path) {
			return "", fmt.Errorf("%s: drive-relative or root-relative path is not resolved inside the workdir", path)
		}
		path = filepath.Join(j.root, path)
	}
	return resolveDeep(filepath.Clean(path))
}

// Approvable resolves a write the jail refused when the target lies under an
// ask-write root — the global prompt templates, where the user may approve a
// slash command the agent writes for them. The caller must still ask; every
// other path reports false so a refusal cannot be laundered through this.
func (j *Jail) Approvable(path string) (string, bool) {
	res, err := j.resolve(path)
	if err != nil || within(j.root, res) {
		return "", false
	}
	for _, aw := range j.askWrite {
		if within(aw, res) {
			return res, true
		}
	}
	return "", false
}
