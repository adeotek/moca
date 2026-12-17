package permissions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func setup(t *testing.T) (root, outside, ro string) {
	t.Helper()
	base := t.TempDir()
	root = filepath.Join(base, "work")
	outside = filepath.Join(base, "outside")
	ro = filepath.Join(base, "skills")
	for _, d := range []string{root, outside, ro, filepath.Join(root, "sub")} {
		os.MkdirAll(d, 0o755)
	}
	os.WriteFile(filepath.Join(outside, "secret"), []byte("s"), 0o644)
	os.WriteFile(filepath.Join(ro, "SKILL.md"), []byte("k"), 0o644)
	os.Symlink(outside, filepath.Join(root, "escape"))
	os.Symlink(filepath.Join(root, "sub"), filepath.Join(root, "inner"))
	return
}

func TestJail(t *testing.T) {
	root, outside, ro := setup(t)
	j, err := NewJail(root, []string{ro}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ok := []struct {
		p     string
		write bool
	}{
		{"a.go", true}, {"sub/new/deep.go", true}, {"inner/x", true},
		{filepath.Join(root, "sub"), false}, {filepath.Join(ro, "SKILL.md"), false},
	}
	for _, c := range ok {
		if _, err := j.Resolve(c.p, c.write); err != nil {
			t.Errorf("Resolve(%q, %v) refused: %v", c.p, c.write, err)
		}
	}
	bad := []struct {
		p     string
		write bool
	}{
		{"../outside/secret", false}, {filepath.Join(outside, "secret"), false},
		{"escape/secret", false}, {"escape/new.txt", true},
		{filepath.Join(ro, "SKILL.md"), true}, {"/etc/passwd", false},
	}
	for _, c := range bad {
		if _, err := j.Resolve(c.p, c.write); err == nil {
			t.Errorf("Resolve(%q, %v) must be refused", c.p, c.write)
		} else if !strings.Contains(err.Error(), "outside") {
			t.Errorf("error should explain the jail: %v", err)
		}
	}
}

func TestJailResolvedPathIsCanonical(t *testing.T) {
	root, _, _ := setup(t)
	j, _ := NewJail(root, nil, nil)
	got, _ := j.Resolve("inner/f.go", true)
	if got != filepath.Join(j.Root(), "sub", "f.go") {
		t.Fatalf("symlink must resolve: %s", got)
	}
}

func TestJailApprovable(t *testing.T) {
	root := t.TempDir()
	prompts := filepath.Join(t.TempDir(), "prompts") // may not exist yet: an ask-write root is kept
	j, err := NewJail(root, []string{prompts}, []string{prompts})
	if err != nil {
		t.Fatal(err)
	}
	// Reads under the prompts dir are allowed (the agent may update a command
	// it was asked about)…
	if _, err := j.Resolve(filepath.Join(prompts, "x.md"), false); err != nil {
		t.Fatalf("read: %v", err)
	}
	// …a write is not: Resolve keeps refusing, Approvable hands the path out
	// for the approval ask.
	if _, err := j.Resolve(filepath.Join(prompts, "x.md"), true); err == nil {
		t.Fatal("a write outside the workdir must not resolve silently")
	}
	abs, ok := j.Approvable(filepath.Join(prompts, "x.md"))
	if !ok || abs != filepath.Join(prompts, "x.md") {
		t.Fatalf("approvable: %q %v", abs, ok)
	}
	// Inside the workdir needs no approval; anything else is not approvable.
	if _, ok := j.Approvable(filepath.Join(root, "a.go")); ok {
		t.Fatal("a workdir path must not be approvable")
	}
	for _, p := range []string{"/etc/passwd", filepath.Join(prompts, "..", "config.jsonc")} {
		if _, ok := j.Approvable(p); ok {
			t.Fatalf("%s must not be approvable", p)
		}
	}
	// A symlink out of the ask root cannot launder a write through it.
	out := t.TempDir()
	if err := os.MkdirAll(prompts, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(out, filepath.Join(prompts, "sneaky")); err != nil {
		t.Fatal(err)
	}
	if _, ok := j.Approvable(filepath.Join(prompts, "sneaky", "x.md")); ok {
		t.Fatal("a symlinked escape must not be approvable")
	}
}

// The user config file is the self-configure root: read allowed, writes
// approvable — and exactly that file: auth.json beside it stays out of
// reach, for reads and approvals alike (the sibling-file guarantee).
func TestJailConfigFileRoot(t *testing.T) {
	root := t.TempDir()
	cfgDir := t.TempDir()
	cfg := filepath.Join(cfgDir, "config.jsonc")
	skillsDir := filepath.Join(cfgDir, "skills")
	j, err := NewJail(root, []string{cfg}, []string{skillsDir, cfg})
	if err != nil {
		t.Fatal(err)
	}
	// The file need not exist yet (a fresh install can create it): the read
	// root survives resolveDeep.
	if _, err := j.Resolve(cfg, false); err != nil {
		t.Fatalf("read: %v", err)
	}
	if _, err := j.Resolve(cfg, true); err == nil {
		t.Fatal("a config write must go through the approval ask")
	}
	if abs, ok := j.Approvable(cfg); !ok || abs != cfg {
		t.Fatalf("approvable: %q %v", abs, ok)
	}
	// The global skills dir is ask-write too (self-configure installs skills).
	if _, ok := j.Approvable(filepath.Join(skillsDir, "x", "SKILL.md")); !ok {
		t.Fatal("the skills dir must be an ask-write root")
	}
	// auth.json beside the config file: unreachable either way.
	auth := filepath.Join(cfgDir, "auth.json")
	if _, err := j.Resolve(auth, false); err == nil {
		t.Fatal("auth.json must not be readable")
	}
	if _, ok := j.Approvable(auth); ok {
		t.Fatal("auth.json must not be approvable")
	}
	if _, err := j.Resolve(auth, true); err == nil {
		t.Fatal("auth.json must not resolve for write")
	}
}

func TestJailTildeExpands(t *testing.T) {
	root, _, _ := setup(t)
	t.Setenv("HOME", root)
	j, _ := NewJail(root, nil, nil)
	if _, err := j.Resolve("~/x.txt", true); err != nil {
		t.Fatal(err)
	}
}

func TestJailDanglingSymlinks(t *testing.T) {
	root, outside, _ := setup(t)
	j, _ := NewJail(root, nil, nil)
	mk := func(target, link string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	mk(filepath.Join(outside, "new.txt"), "dangle-file") // missing file outside
	mk(filepath.Join(outside, "newdir"), "dangle-dir")   // missing dir outside
	mk(filepath.Join(root, "chain-2"), "chain-1")        // chain of dangling links ending outside
	mk(filepath.Join(outside, "new2.txt"), "chain-2")
	mk(filepath.Join("sub", "fresh.txt"), "rel-inside") // relative, lands inside
	mk("loop", "loop")                                  // self-loop
	mk("cyc-2", "cyc-1")                                // two-link cycle
	mk("cyc-1", "cyc-2")

	for _, p := range []string{"dangle-file", "dangle-dir/new.txt", "chain-1", "loop", "cyc-1"} {
		for _, write := range []bool{true, false} {
			if _, err := j.Resolve(p, write); err == nil {
				t.Errorf("Resolve(%q, write=%v) must be refused (dangling/looping symlink)", p, write)
			}
		}
	}
	got, err := j.Resolve("rel-inside", true)
	if err != nil {
		t.Fatalf("relative dangling link inside the jail must resolve: %v", err)
	}
	if want := filepath.Join(j.Root(), "sub", "fresh.txt"); got != want {
		t.Fatalf("resolved to %q, want %q", got, want)
	}
}

// A read-only root that does not exist when the jail is built must be kept:
// the global skills directory is routinely absent at session start and is
// created later — its files must become readable, and writes stay refused.
func TestJailKeepsNotYetExistingReadOnlyRoot(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "work")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	future := filepath.Join(base, "skills", "deploy")
	j, err := NewJail(root, []string{future}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := j.Resolve(filepath.Join(future, "references", "api.md"), false); err != nil {
		t.Fatalf("read under a not-yet-existing read-only root must resolve: %v", err)
	}
	if _, err := j.Resolve(filepath.Join(future, "x"), true); err == nil {
		t.Fatal("writes under a read-only root must stay refused")
	}
}

func TestJailDanglingRelativeSymlinkAcrossSymlinkedParent(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "work")
	outsideDir := filepath.Join(base, "outside", "dir")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(root, "sub")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../pwned", filepath.Join(outsideDir, "escape")); err != nil {
		t.Fatal(err)
	}
	j, err := NewJail(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, write := range []bool{false, true} {
		if got, err := j.Resolve("sub/escape", write); err == nil {
			t.Fatalf("Resolve(sub/escape, write=%v) = %q, must be refused", write, got)
		}
	}
}

func TestWithinOSRootsAndCaseFolding(t *testing.T) {
	cases := []struct {
		goos, base, p string
		want          bool
	}{
		{"linux", "/", "/foo", true},
		{"linux", "/", "/", true},
		{"linux", "/work", "/work2", false},
		{"linux", "/Users/alice", "/USERS/alice", false},
		{"darwin", "/Users/alice", "/USERS/alice", false},
		{"darwin", "/Users/alice", "/Users/alice/sub", true},
		{"darwin", "/", "/foo", true},
		{"windows", `C:\`, `C:\foo`, true},
		{"windows", `C:\`, `c:\foo\bar`, true},
		{"windows", `C:\`, `D:\foo`, false},
		{"windows", `C:\Users\Alice`, `c:\users\alice\tmp`, true},
		{"linux", "", "/foo", false},
	}
	for _, c := range cases {
		if got := withinOS(c.base, c.p, c.goos); got != c.want {
			t.Errorf("withinOS(%q, %q, %q) = %v, want %v", c.base, c.p, c.goos, got, c.want)
		}
	}
	// macOS folds case only for the $HOME exclusion, never for confinement.
	if !withinFoldCase("/Users/alice", "/USERS/alice") || !withinFoldCase("/Users/alice", "/Users/alice/tmp") || withinFoldCase("/Users/alice", "/Users/alice2") {
		t.Error("withinFoldCase must fold path separators/case like the $HOME exclusion")
	}
}

func TestResolveDeepSymlinkDotDotTargetAndWindowsRelativeEscapes(t *testing.T) {
	// Dangling symlink whose target traverses a symlinked subdir and then `..`
	// must resolve `sub2` before applying `..` (never lexically collapsing to root).
	root := t.TempDir()
	outside := t.TempDir()
	outsideSub := filepath.Join(outside, "sub")
	if err := os.MkdirAll(outsideSub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideSub, filepath.Join(root, "sub2")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("sub2/../pwned", filepath.Join(root, "escape")); err != nil {
		t.Fatal(err)
	}
	j, err := NewJail(root, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, write := range []bool{false, true} {
		if got, err := j.Resolve("escape", write); err == nil {
			t.Fatalf("Resolve(escape, write=%v) = %q, must be refused", write, got)
		}
	}
	// Windows drive-root-relative and drive-relative escapes.
	for _, bad := range []string{`\outside.txt`, `/outside.txt`, `D:outside.txt`, `D:`} {
		if !isWindowsRelativeEscape(bad) {
			t.Errorf("isWindowsRelativeEscape(%q) = false, want true", bad)
		}
	}
	for _, ok := range []string{`sub\file.txt`, `sub/file.txt`, `C:\work\a.txt`, `C:/work/a.txt`} {
		if isWindowsRelativeEscape(ok) {
			t.Errorf("isWindowsRelativeEscape(%q) = true, want false", ok)
		}
	}
}
