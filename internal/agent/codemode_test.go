package agent

import (
	"os"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/session"
)

func codemodeConfig(mode string) config.Config {
	cfg := config.Default()
	m := mode
	cfg.Codemode.Mode = &m
	return cfg
}

// mode "on" is refused before anything happens — no registry, no session
// file, no bytes anywhere. A switch that ran as off would make the
// off-identity tests meaningless and promise the model a tool that is not in
// its request.
func TestStartRefusesCodemodeOn(t *testing.T) {
	dir := t.TempDir()
	_, err := Start(StartOptions{Config: codemodeConfig(config.CodemodeOn), Workdir: dir})
	if err == nil {
		t.Fatal(`mode "on" must be refused in a build without the surface`)
	}
	if !strings.Contains(err.Error(), `codemode.mode "on" is not available in this build`) {
		t.Fatalf("wrong error: %v", err)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 0 {
		t.Fatalf("a refused start must write nothing, wrote %d entries", len(ents))
	}
}

// Off identity, where it is observable without a live surface: an explicit
// `codemode.mode "off"` starts exactly like main — the eight builtins in
// registry order, and a system prompt that never mentions codemode.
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
// — and the refusal must not write a single byte of repair into the file.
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
	w, err := session.Create(dir, session.Header{Workdir: dir, CodemodeSurface: "exclusive-surface/1"}, "frozen")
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
