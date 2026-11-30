package agent

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/session"

	"github.com/adeotek/moca/internal/tools"
)

func codemodeConfig(mode string) config.Config {
	cfg := config.Default()
	m := mode
	cfg.Codemode.Mode = &m
	return cfg
}

// mode "on" declares exactly the two outer tools, in order, freezes the surface
// in the header and renders the codemode prompt variant — not the ordinary
// eight-tool prompt.
func TestOnStartDeclaresTheCodemodeSurface(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startWith(t, s, 40, `"codemode":{"mode":"on"}`, "")
	defer a.Session().Close()
	specs := a.opts.Tools.Specs()
	if len(specs) != 2 || specs[0].Name != "codemode" || specs[1].Name != "web" {
		t.Fatalf("mode on declared %v, want exactly [codemode web]", specs)
	}
	if web := tools.Builtins()[6].Spec(); specs[1].Description != web.Description || string(specs[1].Schema) != string(web.Schema) {
		t.Fatal("mode on must declare the frozen web tool")
	}
	for _, want := range []string{"codemode", "await tools.read", "tools.batchRead", "not available in this build"} {
		if !strings.Contains(a.opts.System, want) {
			t.Errorf("the on system prompt does not state %q", want)
		}
	}
	if strings.Contains(a.opts.System, "with the read tool") {
		t.Fatal("the on prompt must not name the read tool as available")
	}
	b, err := os.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Session session.Header `json:"session"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &line); err != nil {
		t.Fatal(err)
	}
	if line.Session.CodemodeSurface != codemodeSurfaceV1 {
		t.Fatalf("header codemodeSurface = %q, want %q", line.Session.CodemodeSurface, codemodeSurfaceV1)
	}
	if line.Session.SelfManagedSkills {
		t.Fatal("a mode-on header must not claim the self-managed skills block")
	}
}

// Off identity, where it is observable without a live surface: an explicit
// `codemode.mode "off"` starts exactly like main — the eight builtins in
// registry order, a system prompt that never mentions codemode, and a header
// with no codemode key.
func TestOffStartDeclaresTheOrdinarySurface(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startWith(t, s, 40, `"codemode":{"mode":"off"}`, "")
	defer a.Session().Close()
	want := []string{"read", "write", "edit", "shell", "search", "ls", "web", "mcp"}
	specs := a.opts.Tools.Specs()
	if len(specs) != len(want) {
		t.Fatalf("declared %d tools, want %d: %v", len(specs), len(want), specs)
	}
	for i, n := range want {
		if specs[i].Name != n {
			t.Fatalf("declared[%d] = %q, want %q (order is the off identity)", i, specs[i].Name, n)
		}
	}
	if strings.Contains(a.opts.System, "codemode") {
		t.Fatalf("an off system prompt must not mention codemode: %.200s", a.opts.System)
	}
	b, err := os.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(strings.SplitN(string(b), "\n", 2)[0], "codemodeSurface") {
		t.Fatal("an off header must carry no codemode surface key")
	}
}

func rewriteHeaderLine(t *testing.T, path, inject string) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitN(string(b), "\n", 2)
	if !strings.Contains(lines[0], `"workdir":`) {
		t.Fatalf("no header workdir in the first line: %.200s", lines[0])
	}
	lines[0] = strings.Replace(lines[0], `"workdir":`, inject+`,"workdir":`, 1)
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

// A session written by a codemode-enabled build carries header keys this
// build's typed decode drops. Resume must refuse from the raw header — never
// run a session whose stored prompt promises tools this build cannot declare
// — in both modes, and the refusal must not write a single byte of repair.
func TestResumeRefusesDonorHeaderKeys(t *testing.T) {
	dir := t.TempDir()
	w, err := session.Create(dir, session.Header{Workdir: dir}, "donor")
	if err != nil {
		t.Fatal(err)
	}
	path := w.Path()
	w.Close()
	rewriteHeaderLine(t, path, `"codemode":{}`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resume(StartOptions{Workdir: dir}, path)
	if err == nil {
		t.Fatal("a donor-header session must be refused")
	}
	if !strings.Contains(err.Error(), "codemode-enabled session") || !strings.Contains(err.Error(), "Restore the build that wrote it") {
		t.Fatalf("wrong error: %v", err)
	}
	_, err = Resume(StartOptions{Config: codemodeConfig(config.CodemodeOn), Workdir: dir}, path)
	if err == nil || !strings.Contains(err.Error(), "codemode-enabled session") {
		t.Fatalf("mode on must refuse a donor header too: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused resume must not change the session file")
	}
}

func TestResumeRefusesFrozenCodemodeSurface(t *testing.T) {
	dir := t.TempDir()
	w, err := session.Create(dir, session.Header{Workdir: dir, CodemodeSurface: codemodeSurfaceV1}, "frozen")
	if err != nil {
		t.Fatal(err)
	}
	path := w.Path()
	w.Close()
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resume(StartOptions{Workdir: dir}, path)
	if err == nil {
		t.Fatal("a session that froze a codemode surface must be refused by an off build")
	}
	if !strings.Contains(err.Error(), `froze codemode surface "exclusive-surface/1"`) {
		t.Fatalf("wrong error: %v", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("a refused resume must not change the session file")
	}
}

// The other direction: an off session (no frozen surface) is refused by a
// mode-on build, and an unknown on-revision is refused by both.
func TestResumeRefusesMismatchedCodemodeSurfaces(t *testing.T) {
	dir := t.TempDir()
	w, err := session.Create(dir, session.Header{Workdir: dir}, "offsession")
	if err != nil {
		t.Fatal(err)
	}
	path := w.Path()
	w.Close()
	_, err = Resume(StartOptions{Config: codemodeConfig(config.CodemodeOn), Workdir: dir}, path)
	if err == nil || !strings.Contains(err.Error(), `started with codemode.mode "off"`) {
		t.Fatalf("mode on must refuse an off session: %v", err)
	}
	dir2 := t.TempDir()
	w2, err := session.Create(dir2, session.Header{Workdir: dir2, CodemodeSurface: "exclusive-surface/2"}, "future")
	if err != nil {
		t.Fatal(err)
	}
	path2 := w2.Path()
	w2.Close()
	for _, mode := range []string{config.CodemodeOff, config.CodemodeOn} {
		_, err = Resume(StartOptions{Config: codemodeConfig(mode), Workdir: dir2}, path2)
		if err == nil || !strings.Contains(err.Error(), `froze codemode surface "exclusive-surface/2"`) {
			t.Fatalf("mode %s must refuse an unknown revision: %v", mode, err)
		}
	}
}

// A matching surface resumes in mode on, and the resumed run declares exactly
// the pair the stored prompt promised.
func TestResumeAcceptsMatchingCodemodeSurface(t *testing.T) {
	s := newScript(t, textTurn("ok"), textTurn("second"))
	a, work, _ := startWith(t, s, 40, `"codemode":{"mode":"on"}`, "")
	path, cfg := a.Session().Path(), a.opts.Config
	if err := a.Session().Close(); err != nil {
		t.Fatal(err)
	}
	b, err := Resume(StartOptions{Config: cfg, Workdir: work}, path)
	if err != nil {
		t.Fatalf("a matching surface must resume: %v", err)
	}
	defer b.Session().Close()
	specs := b.opts.Tools.Specs()
	if len(specs) != 2 || specs[0].Name != "codemode" || specs[1].Name != "web" {
		t.Fatalf("resumed run declared %v, want exactly [codemode web]", specs)
	}
	if b.opts.System != a.opts.System {
		t.Fatal("a same-surface resume must reuse the stored prompt verbatim")
	}
}
