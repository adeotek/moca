package skills

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"
)

func mkSkill(t *testing.T, dir, name, desc string) {
	t.Helper()
	os.MkdirAll(filepath.Join(dir, name), 0o755)
	os.WriteFile(filepath.Join(dir, name, "SKILL.md"), []byte("---\nname: "+name+"\ndescription: "+desc+"\n---\nbody\n"), 0o644)
}

func TestDiscoverPrecedence(t *testing.T) {
	proj, global := t.TempDir(), t.TempDir()
	mkSkill(t, proj, "deploy", "project deploy")
	mkSkill(t, global, "deploy", "global deploy")
	mkSkill(t, global, "notes", "take notes")
	os.MkdirAll(filepath.Join(global, "broken"), 0o755)
	os.WriteFile(filepath.Join(global, "broken", "SKILL.md"), []byte("---\nname: broken\n---\n"), 0o644)
	got, errs := Discover([]Dir{{proj, "project"}, {global, "global"}, {filepath.Join(proj, "missing"), "x"}})
	if len(got) != 2 || got[0].Name != "deploy" || got[0].Description != "project deploy" || got[1].Name != "notes" {
		t.Fatalf("%+v", got)
	}
	if !filepath.IsAbs(got[0].Path) {
		t.Fatal("absolute path")
	}
	if len(errs) != 1 {
		t.Fatalf("missing description is reported, missing dir is not: %v", errs)
	}
}

func TestExtractBuiltins(t *testing.T) {
	data := t.TempDir()
	dir, err := ExtractBuiltins(data)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(dir, filepath.Join(data, "builtin-skills")+string(filepath.Separator)) {
		t.Fatal(dir)
	}
	again, err := ExtractBuiltins(data)
	if err != nil || again != dir {
		t.Fatalf("extraction must be idempotent: %q vs %q, %v", dir, again, err)
	}
	got, errs := Discover([]Dir{{dir, "builtin"}})
	// The pin is by name, not by index: every new built-in used to shift
	// got[0..2] and cost a rewrite of the assertions below. rtk and graphify
	// are seeded standard skills, not built-ins — the built-in tree
	// (content-hashed, rewritten with every binary) must not carry them, or a
	// user's override would be shadowed on update.
	want := []string{"audit", "create-command", "debt", "review", "self-configure", "self-knowledge"}
	if len(errs) != 0 || len(got) != len(want) {
		t.Fatalf("%+v %v", got, errs)
	}
	byName := make(map[string]Skill, len(got))
	for _, s := range got {
		byName[s.Name] = s
	}
	for i, name := range want {
		if got[i].Name != name {
			t.Fatalf("builtin skill set: %+v", got)
		}
	}
	// create-command ships embedded (it used to be seeded into the config
	// dir): its frontmatter must parse — the description feeds /help and
	// the picker, and the argument-hint survives for /help.
	if strings.TrimSpace(byName["create-command"].Description) == "" || byName["create-command"].ArgumentHint == "" {
		t.Fatalf("create-command frontmatter lost: %+v", byName["create-command"])
	}
	// Every built-in carries a description — it is the one line /help and the
	// picker show, to a user deciding whether to run it.
	for _, name := range want {
		if strings.TrimSpace(byName[name].Description) == "" {
			t.Fatalf("%s frontmatter lost: %+v", name, byName[name])
		}
	}
}

func TestDiscoverReportsSymlinkedDir(t *testing.T) {
	root, real := t.TempDir(), t.TempDir()
	mkSkill(t, real, "linked", "via symlink")
	if err := os.Symlink(filepath.Join(real, "linked"), filepath.Join(root, "linked")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	got, errs := Discover([]Dir{{root, "global"}})
	if len(got) != 0 || len(errs) != 1 || !strings.Contains(errs[0].Error(), "symlink") {
		t.Fatalf("got=%v errs=%v", got, errs)
	}
}

// Changed embedded content must re-extract (development runs 0.0.0-dev, so a
// version-keyed directory would shadow the edit forever): the directory is
// keyed on the content hash, so the next run lands in a new one.
func TestExtractBuiltinsReExtractsOnContentChange(t *testing.T) {
	data := t.TempDir()
	mk := func(body string) fstest.MapFS {
		return fstest.MapFS{"builtin/self-configure/SKILL.md": &fstest.MapFile{Data: []byte(body)}}
	}
	d1, err := extractBuiltins(mk("---\nname: self-configure\ndescription: v1\n---\n"), data)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(d1, "self-configure", "SKILL.md")); !strings.Contains(string(b), "v1") {
		t.Fatalf("v1 not extracted: %q", b)
	}
	d2, err := extractBuiltins(mk("---\nname: self-configure\ndescription: v2\n---\n"), data)
	if err != nil {
		t.Fatal(err)
	}
	if d2 == d1 {
		t.Fatal("changed content must extract into a new directory")
	}
	if b, _ := os.ReadFile(filepath.Join(d2, "self-configure", "SKILL.md")); !strings.Contains(string(b), "v2") {
		t.Fatalf("v2 not extracted: %q", b)
	}
	if b, _ := os.ReadFile(filepath.Join(d1, "self-configure", "SKILL.md")); !strings.Contains(string(b), "v1") {
		t.Fatalf("the previous extraction must stay untouched: %q", b)
	}
}

// M-27: a symlinked SKILL.md inside a regular skill directory must be skipped
// or refused by Discover, CountAutoSkills, ValidateStored, and PruneAutoSkills
// so outside files can never be read into the prompt or modified by hygiene.
func TestSymlinkedSkillMDRejectedEverywhere(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	secretFile := filepath.Join(outside, "outside.md")
	content := "---\nname: moca-leak\ndescription: leaked auto skill\nauto: true\n---\n- **Old**: stale rule (×1, 2020-01-01)\n"
	if err := os.WriteFile(secretFile, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	skillDir := filepath.Join(root, "moca-leak")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secretFile, filepath.Join(skillDir, "SKILL.md")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}

	got, errs := Discover([]Dir{{root, "project"}})
	if len(got) != 0 || len(errs) != 1 || !strings.Contains(errs[0].Error(), "symlink") {
		t.Fatalf("Discover on symlinked SKILL.md: got=%+v errs=%v", got, errs)
	}
	cnt, err := CountAutoSkills(root, "")
	if err != nil || cnt.Auto != 0 {
		t.Fatalf("CountAutoSkills counted symlinked SKILL.md: cnt=%+v err=%v", cnt, err)
	}
	if err := ValidateStored(root, "moca-leak"); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("ValidateStored accepted symlinked SKILL.md: %v", err)
	}
	rep, err := PruneAutoSkills(root, time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC), false)
	if err != nil || rep.RulesRemoved != 0 || len(rep.SkillsRemoved) != 0 {
		t.Fatalf("PruneAutoSkills touched symlinked SKILL.md: rep=%+v err=%v", rep, err)
	}
	if b, err := os.ReadFile(secretFile); err != nil || string(b) != content {
		t.Fatalf("outside file was modified: %q %v", b, err)
	}
}

// M-27: Discover and validate must trim spaces in skill names and reject
// control characters / newlines (preventing prompt-line injection and dedup
// mismatches).
func TestSkillNameTrimsAndRejectsControlChars(t *testing.T) {
	proj, global := t.TempDir(), t.TempDir()
	// Padded name in project should trim to "deploy" and shadow global "deploy".
	os.MkdirAll(filepath.Join(proj, "deploy"), 0o755)
	os.WriteFile(filepath.Join(proj, "deploy", "SKILL.md"),
		[]byte("---\nname: \"  deploy  \"\ndescription: project deploy\n---\nbody\n"), 0o644)
	mkSkill(t, global, "deploy", "global deploy")

	// Multiline / control-char names must be rejected by Discover.
	os.MkdirAll(filepath.Join(proj, "badnl"), 0o755)
	os.WriteFile(filepath.Join(proj, "badnl", "SKILL.md"),
		[]byte("---\nname: \"good\\n- injected: bad\"\ndescription: desc\n---\nbody\n"), 0o644)
	os.MkdirAll(filepath.Join(proj, "badtab"), 0o755)
	os.WriteFile(filepath.Join(proj, "badtab", "SKILL.md"),
		[]byte("---\nname: \"good\\tbad\"\ndescription: desc\n---\nbody\n"), 0o644)

	got, errs := Discover([]Dir{{proj, "project"}, {global, "global"}})
	if len(got) != 1 || got[0].Name != "deploy" || got[0].Description != "project deploy" {
		t.Fatalf("expected trimmed deduplicated deploy only, got=%+v errs=%v", got, errs)
	}
	if len(errs) != 2 {
		t.Fatalf("expected 2 control-char errors, got %v", errs)
	}

	// validate also rejects control chars in name (including hand-written edits).
	prev := []byte("---\nname: hand\ndescription: hand skill\n---\nbody\n")
	next := []byte("---\nname: \"hand\\ninjected\"\ndescription: hand skill\n---\nbody\n")
	ctx := wc("hand")
	ctx.Prev = prev
	ctx.Named = true
	if err := ValidateSkill(next, ctx); err == nil || !strings.Contains(err.Error(), "control characters") {
		t.Fatalf("ValidateSkill accepted newline in name: %v", err)
	}
}
