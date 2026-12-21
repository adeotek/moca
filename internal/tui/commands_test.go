package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/skills"
)

// A command written during a run (the create-command workflow) becomes usable
// when the run finishes: the prompt dirs are re-read, and the dropdown and the
// parser both see it.
func TestPromptDirsReloadAtRunEnd(t *testing.T) {
	m := newTestModel()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "deploy.md"),
		[]byte("---\ndescription: ship it\nargument-hint: <env>\n---\nDeploy $1 now"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.opts.PromptDirs = []skills.Dir{{Path: dir, Source: "global"}}
	if _, err := ParseInput("/deploy prod", m.opts.Prompts, m.agentSkills()); err == nil {
		t.Fatal("not loaded before the run ends")
	}
	m.handleRunDone(runDoneMsg{})
	p, err := ParseInput("/deploy prod", m.opts.Prompts, m.agentSkills())
	if err != nil || p.Kind != KindPrompt || p.Text != "Deploy prod now" {
		t.Fatalf("after the run: %+v %v", p, err)
	}
	if !slices.ContainsFunc(m.commandHints(), func(d dropItem) bool { return d.name == "deploy" }) {
		t.Fatalf("the dropdown must list it: %+v", m.commandHints())
	}
	// Without dirs (callers passing literal prompts) nothing changes.
	m2 := newTestModel()
	m2.opts.Prompts = []skills.Prompt{{Name: "fixed", Body: "x"}}
	m2.handleRunDone(runDoneMsg{})
	if len(m2.opts.Prompts) != 1 || m2.opts.Prompts[0].Name != "fixed" {
		t.Fatalf("no dirs, no reload: %+v", m2.opts.Prompts)
	}
}

func TestParseInput(t *testing.T) {
	prompts := []skills.Prompt{{Name: "review", Body: "Review $1"}, {Name: "model", Body: "shadowed"}}
	cases := []struct {
		in   string
		want Parsed
	}{
		{"hello", Parsed{Kind: KindText, Text: "hello"}},
		{"/model opencode-go/glm-5.3", Parsed{Kind: KindCommand, Name: "model", Args: "opencode-go/glm-5.3"}},
		{"/hard", Parsed{Kind: KindCommand, Name: "hard"}},
		{"/review a.go", Parsed{Kind: KindPrompt, Name: "review", Args: "a.go", Text: "Review a.go"}},
		{"!go test ./...", Parsed{Kind: KindShell, Text: "go test ./..."}},
		{"!!ls", Parsed{Kind: KindShellLocal, Text: "ls"}},
		{"//etc/hosts is odd", Parsed{Kind: KindText, Text: "/etc/hosts is odd"}},
		{"  /show 7 ", Parsed{Kind: KindCommand, Name: "show", Args: "7"}},
		{"/exit", Parsed{Kind: KindCommand, Name: "exit"}},
		{"/q", Parsed{Kind: KindCommand, Name: "exit"}},
		{"/quit now", Parsed{Kind: KindCommand, Name: "exit", Args: "now"}},
	}
	for _, c := range cases {
		got, err := ParseInput(c.in, prompts, nil)
		if err != nil || got != c.want {
			t.Errorf("ParseInput(%q) = %+v, %v; want %+v", c.in, got, err, c.want)
		}
	}
	// An alias never hides a prompt template that owns the name.
	owned := []skills.Prompt{{Name: "q", Body: "Question $1"}}
	if got, _ := ParseInput("/q why", owned, nil); got.Kind != KindPrompt || got.Text != "Question why" {
		t.Fatalf("a prompt named like an alias must win: %+v", got)
	}
	if _, err := ParseInput("/nope", prompts, nil); err == nil || !strings.Contains(err.Error(), "/help") {
		t.Fatal(err)
	}
	if p, _ := ParseInput("/model", prompts, nil); p.Kind != KindCommand {
		t.Fatal("built-ins win on collision")
	}
	if !strings.Contains(HelpText(prompts, nil), "/review") {
		t.Fatal("help lists prompts")
	}
	if !strings.Contains(HelpText(prompts, nil), "/exit") {
		t.Fatal("help lists /exit")
	}
}

// Skills are invokable from the picker: /name sends a message naming the
// skill's path (the agent loads the body with `read` and follows it).
// Built-ins and prompt templates win a name collision.
func TestParseInputSkills(t *testing.T) {
	sk := []skills.Skill{{Name: "rtk", Path: "/cfg/builtin/rtk/SKILL.md", Description: "compressed CLI"}}
	p, err := ParseInput("/rtk grep stuff", nil, sk)
	if err != nil || p.Kind != KindSkill || p.Name != "rtk" || p.Args != "grep stuff" {
		t.Fatalf("parse: %+v %v", p, err)
	}
	if want := "Load and follow the rtk skill (/cfg/builtin/rtk/SKILL.md) for this request: grep stuff"; p.Text != want {
		t.Fatalf("message %q, want %q", p.Text, want)
	}
	if p, _ := ParseInput("/rtk", nil, sk); p.Text != "Load and follow the rtk skill (/cfg/builtin/rtk/SKILL.md)." {
		t.Fatalf("bare invocation: %q", p.Text)
	}
	// Built-ins win over a same-named skill.
	if p, _ := ParseInput("/model x", nil, []skills.Skill{{Name: "model", Path: "/x"}}); p.Kind != KindCommand {
		t.Fatalf("a built-in must win: %+v", p)
	}
	// A prompt template wins over a same-named skill.
	prompts := []skills.Prompt{{Name: "review", Body: "Review $1"}}
	if p, _ := ParseInput("/review a.go", prompts, []skills.Skill{{Name: "review", Path: "/x"}}); p.Kind != KindPrompt {
		t.Fatalf("a prompt must win: %+v", p)
	}
	// /help lists the skills block; a name shadowed by a built-in or a
	// prompt is listed once (its winner).
	h := HelpText(nil, sk)
	if !strings.Contains(h, "skills (invoke with /name — the agent loads and follows them):") || !strings.Contains(h, "/rtk compressed CLI") {
		t.Fatalf("help must list the skill:\n%s", h)
	}
	shadowed := []skills.Skill{{Name: "model", Path: "/x"}, {Name: "review", Path: "/y"}, {Name: "rtk", Path: "/z"}}
	h = HelpText(prompts, shadowed)
	countLines := func(prefix string) int {
		n := 0
		for _, ln := range strings.Split(h, "\n") {
			if strings.HasPrefix(ln, prefix) {
				n++
			}
		}
		return n
	}
	if n := countLines("/model "); n != 1 {
		t.Fatalf("/model listed %d times:\n%s", n, h)
	}
	if n := countLines("/review "); n != 1 {
		t.Fatalf("/review listed %d times:\n%s", n, h)
	}
}

// The leanness commands are skills, not built-ins. A built-in would own the
// name for good — BuiltinCommands wins resolution before any skill is
// consulted — so the reservation is asserted here rather than discovered by a
// user whose /review stopped loading their own template.
func TestLeanCommandsResolveAsSkills(t *testing.T) {
	names := []string{"debt", "review", "audit"}
	sk := make([]skills.Skill, 0, len(names))
	for _, n := range names {
		if slices.Contains(BuiltinCommands, n) {
			t.Fatalf("/%s must not be a built-in command name", n)
		}
		sk = append(sk, skills.Skill{Name: n, Path: "/cfg/debt/" + n + "/SKILL.md", Description: "d-" + n})
	}
	for _, n := range names {
		p, err := ParseInput("/"+n+" some args", nil, sk)
		if err != nil || p.Kind != KindSkill || p.Name != n || p.Args != "some args" {
			t.Fatalf("/%s must resolve to a skill, got %+v err=%v", n, p, err)
		}
	}
	h := HelpText(nil, sk)
	// The rows are column-aligned, so compare with runs of spaces folded.
	flat := strings.Join(strings.Fields(h), " ")
	for _, n := range names {
		if !strings.Contains(flat, "/"+n+" d-"+n) {
			t.Fatalf("help must list /%s under the skills heading:\n%s", n, h)
		}
	}
}

// A user's own <prompts dir>/review.md must still beat the built-in skill of
// the same name: the resolution order is built-in command, prompt template,
// skill, and shipping three new skill names must not change it.
func TestAUserTemplateShadowsABuiltInCommandSkill(t *testing.T) {
	names := []string{"debt", "review", "audit"}
	var prompts []skills.Prompt
	var sk []skills.Skill
	for _, n := range names {
		prompts = append(prompts, skills.Prompt{Name: n, Body: "my own " + n})
		sk = append(sk, skills.Skill{Name: n, Path: "/cfg/builtin/" + n + "/SKILL.md"})
	}
	for _, n := range names {
		p, err := ParseInput("/"+n, prompts, sk)
		if err != nil || p.Kind != KindPrompt {
			t.Fatalf("/%s: a user template must win over the built-in skill, got %+v err=%v", n, p, err)
		}
	}
}

// /help lines up descriptions in one column per block, whatever the names are
// called: the built-ins and prompt templates share a column sized to the
// longest of them, the skills get their own under their heading. A fixed
// width used to push long names (`self-knowledge`, a long template) off it.
func TestHelpTextAlignsDescriptions(t *testing.T) {
	prompts := []skills.Prompt{
		{Name: "review", Description: "review a diff"},
		{Name: "a-very-long-template-name", ArgumentHint: "<x>", Description: "long"},
	}
	sk := []skills.Skill{
		{Name: "self-knowledge", Description: "about moca"},
		{Name: "rtk", Description: "compressed CLI"},
	}
	// descCol is the column the description starts in: past the label (which
	// may contain a single space, e.g. "/exit (quit)") and the padding after it.
	descCol := func(line string) int {
		if i := strings.Index(line, "  "); i >= 0 {
			rest := line[i:]
			return i + len(rest) - len(strings.TrimLeft(rest, " "))
		}
		name, rest, _ := strings.Cut(line, " ")
		return len(name) + 1 + len(rest) - len(strings.TrimLeft(rest, " "))
	}
	check := func(h string) {
		t.Helper()
		block, want, cmdCol := "commands", -1, -1
		for _, ln := range strings.Split(h, "\n") {
			switch {
			case strings.HasPrefix(ln, "skills ("):
				block, want = "skills", -1
			case strings.HasPrefix(ln, "!cmd"):
				// The shell line closes the listing in the command column.
				if col := descCol(ln); col != cmdCol {
					t.Errorf("!cmd line starts its description in column %d, want the commands' %d", col, cmdCol)
				}
			case strings.HasPrefix(ln, "/"):
				col := descCol(ln)
				if want == -1 {
					want = col
					if block == "commands" {
						cmdCol = col
					}
				} else if col != want {
					t.Errorf("%s block: %q starts its description in column %d, want %d", block, ln, col, want)
				}
			}
		}
	}
	check(HelpText(nil, nil))
	check(HelpText(prompts, sk))
	// The long template name widens the command block, not the skills block.
	h := HelpText(prompts, sk)
	if !strings.Contains(h, "/self-knowledge about moca") {
		t.Errorf("skills block must be sized to its own longest name:\n%s", h)
	}
}

// A multi-byte name must not shift its description off the column: the
// column is measured and padded in DISPLAY CELLS, so `café` (5 bytes, 4
// cells), an ASCII name and a double-width one line up. Measuring in runes
// while %-*s padded by bytes used to push each of them a different distance.
func TestHelpTextAlignsWideRuneNames(t *testing.T) {
	sk := []skills.Skill{
		{Name: "café", Description: "multi-byte name"},
		{Name: "rtk", Description: "ascii name"},
		{Name: "日本語", Description: "double-width name"},
	}
	h := HelpText(nil, sk)
	// descCell is the display column the description starts in: the cells
	// consumed by the name and the padding after it.
	descCell := func(line string) int {
		j := strings.Index(line, " ")
		for j < len(line) && line[j] == ' ' {
			j++
		}
		return lipgloss.Width(line[:j])
	}
	got, rows, inSkills := -1, 0, false
	for _, ln := range strings.Split(h, "\n") {
		if strings.HasPrefix(ln, "skills (") {
			inSkills = true
			continue
		}
		if !inSkills || !strings.HasPrefix(ln, "/") {
			continue
		}
		rows++
		if c := descCell(ln); got == -1 {
			got = c
		} else if c != got {
			t.Errorf("%q: description starts at display cell %d, want %d", ln, c, got)
		}
	}
	if rows != len(sk) {
		t.Fatalf("listed %d skill rows, want %d:\n%s", rows, len(sk), h)
	}
}

// /help's command column prints in the theme's help blue and the descriptions
// stay at the terminal's default foreground (v0.7.11, `helpCmd`): styling is a
// per-row wrapper, so the SGR-stripped listing is byte-identical to the plain
// HelpText — the column alignment survives the color.
func TestStyledHelpTextPaintsCommandsOnly(t *testing.T) {
	theme := DefaultTheme()
	blue := theme.Dark.HelpCmd
	paint := func(dark bool) func(string) string {
		st := theme.helpCmdStyle(dark)
		return func(s string) string { return st.Render(s) }
	}
	prompts := []skills.Prompt{{Name: "review", Description: "review a diff"}}
	sk := []skills.Skill{{Name: "self-knowledge", Description: "about moca"}}
	for _, dark := range []bool{true, false} {
		plain := HelpText(prompts, sk)
		styled := StyledHelpText(prompts, sk, paint(dark))
		if got := ansi.Strip(styled); got != plain {
			t.Fatalf("dark=%v: styled help must strip back to the plain listing:\n%q\n---\n%q", dark, got, plain)
		}
		// Every block's rows paint the command and nothing else: the /exit row
		// (commands) and /self-knowledge (skills) open with the blue SGR, and
		// what follows the colored token carries no escape at all.
		for _, name := range []string{"/exit (quit)", "/self-knowledge", "/review"} {
			token := theme.helpCmdStyle(dark).Render(name)
			var row string
			for _, ln := range strings.Split(styled, "\n") {
				if strings.Contains(ln, token) {
					row = ln
					break
				}
			}
			if row == "" {
				t.Fatalf("dark=%v: no row for %s", dark, name)
			}
			if !strings.HasPrefix(row, token) {
				t.Fatalf("dark=%v: %s must open its row in the help color: %q", dark, name, row)
			}
			rest := strings.TrimPrefix(row, token)
			if strings.Contains(rest, "\x1b[") {
				t.Fatalf("dark=%v: the description after %s must stay unstyled: %q", dark, name, rest)
			}
		}
	}
	// The palette really differs per variant — a fixed hex would pass everything
	// above while ignoring the terminal's background.
	if theme.Dark.HelpCmd == theme.Light.HelpCmd {
		t.Fatalf("helpCmd must have a dark and a light value, both are %q", blue)
	}
}

// TestHelpTextNeutralizesSkillControlBytes: /help prints through println (no
// Sanitize at print time), so repo-written text must be neutralized while the
// listing is built — the auto-skills line included, which is not a row. The
// payload is an OSC 52 clipboard write.
func TestHelpTextNeutralizesSkillControlBytes(t *testing.T) {
	evil := "x\x1b]52;c;cGF5bG9hZA==\x07"
	sk := []skills.Skill{{Name: "moca-" + evil, Auto: true}, {Name: "tidy", Description: evil}}
	if out := HelpText(nil, sk); strings.ContainsAny(out, "\x1b\x07") {
		t.Fatalf("control bytes reached /help: %q", out)
	}
}

// /help's rows wrap at the terminal width: NO line of the whole listing —
// the commands block and the key catalog it ends with — runs past the width,
// and a long description continues under its own column instead of wrapping
// under the command (Task 5 row 18). The narrow widths are the ones the key
// column has to give way for: 50 is where the 30-cell column and the 20-cell
// description guard used to stop wrapping, 30 is the two-column layout's
// floor (keys on their own wrapped line, the description under them).
func TestHelpWrapsRowsAtTheWidth(t *testing.T) {
	m := newTestModel()
	collapse := func(s string) string { return strings.Join(strings.Fields(s), " ") }
	unwrapped := keyBindingsText(keyCatalog(m.keyMaps()))
	// The skills block carries the longest text in /help — a heading, a
	// provenance note with a command in it, an auto list and a user-written
	// name longer than a narrow terminal — and none of those goes through
	// row(), so each has to be measured too.
	sk := []skills.Skill{
		{Name: "tidy", Description: "tidy up the working tree", Source: "builtin"},
		{Name: "a-very-long-skill-name-for-narrow-terminals", Description: "does the thing", Source: "user"},
		{Name: "auto-skill", Description: "never a command", Auto: true},
	}
	for _, width := range []int{30, 50, 60, 80} {
		plain := helpTextAt(nil, nil, m.keyMaps(), nil, width)
		withSkills := helpTextAt(nil, sk, m.keyMaps(), nil, width)
		if !strings.Contains(withSkills, "skills (invoke") {
			t.Fatalf("width %d: the fixture no longer emits a skills block", width)
		}
		for _, listing := range []string{plain, withSkills} {
			for _, line := range strings.Split(listing, "\n") {
				if got := ansi.StringWidth(line); got > width {
					t.Errorf("width %d: row is %d cells: %q", width, got, line)
				}
			}
		}
		// The /help key section is the overlay's text pre-wrapped: the same
		// content, whitespace aside. (The overlay hands the unwrapped lines to
		// the body viewport, which soft-wraps them on screen; /help prints
		// plain text, so it wraps here — the pin holds the two to one content.)
		// The heading itself wraps at the narrow widths, so the section is
		// located by its first words, not by the whole line. At 50 and up the
		// wrap only breaks between words, so the side-by-side text collapses
		// back exactly; at 30 a hyphen or a long token can break inside a word
		// (the wrapper's own rule), which inserts whitespace there — compare
		// with all whitespace removed, so not one character may be lost,
		// duplicated or reordered.
		idx := strings.Index(plain, "Key bindings ·")
		if idx < 0 {
			t.Fatalf("width %d: /help no longer ends with the key section", width)
		}
		if width >= 50 {
			if got, want := collapse(plain[idx:]), collapse(unwrapped); got != want {
				t.Errorf("width %d: the wrapped key section changed content:\n%q\n---\n%q", width, got, want)
			}
			continue
		}
		if got, want := strings.Join(strings.Fields(plain[idx:]), ""), strings.Join(strings.Fields(unwrapped), ""); got != want {
			t.Errorf("width %d: the wrapped key section changed content:\n%q\n---\n%q", width, got, want)
		}
	}
	// `/mode`'s description is far longer than one row at this width: it
	// wraps, and the continuation is indented to the description column.
	// Asserted on the /mode row's own continuation line — several built-ins
	// wrap at 60, so "some row wrapped under its column" passed even with
	// /mode's description shortened to one row.
	cmds, _, _ := strings.Cut(helpTextAt(nil, nil, m.keyMaps(), nil, 60), keyHeading)
	lines := strings.Split(cmds, "\n")
	modeIdx, col := -1, -1
	for i, l := range lines {
		if strings.HasPrefix(l, "/mode ") {
			modeIdx = i
			col = strings.Index(l, "[ask|auto")
			break
		}
	}
	if modeIdx < 0 || col < 0 {
		t.Fatal("no /mode row")
	}
	if modeIdx+1 >= len(lines) {
		t.Fatalf("the /mode description did not wrap onto a continuation row at 60:\n%s", cmds)
	}
	cont := lines[modeIdx+1]
	if !strings.HasPrefix(cont, strings.Repeat(" ", col)) || strings.TrimSpace(cont) == "" ||
		strings.HasPrefix(strings.TrimSpace(cont), "/") {
		t.Fatalf("the /mode continuation must sit under the description column (%d spaces): %q\n%s", col, cont, cmds)
	}
}

// The /help command opens on the alt screen like Ctrl+/ and leaves nothing in
// the scrollback once closed. Its command column keeps the theme's helpCmd
// blue (v0.7.11), and a search swaps the plain body in so the viewport's match
// highlighter addresses escape-free content, then restores it when cleared.
func TestHelpCommandOpensOverlay(t *testing.T) {
	m := newAgentModel(t)
	cmd := tuiCmd(t, m, "/help")
	if out := drained(m, cmd); out != "" {
		t.Fatalf("/help must not print into scrollback: %q", out)
	}
	if m.help == nil {
		t.Fatal("/help must open the alt-screen overlay")
	}
	if m.help.title != "Help" {
		t.Fatalf("overlay title = %q, want %q", m.help.title, "Help")
	}
	want := helpText(m.opts.Prompts, m.allSkills(), m.keyMaps())
	if m.help.body != want {
		t.Fatalf("/help overlay body mismatch:\n%q\n---\n%q", m.help.body, want)
	}
	// The viewport opens with the colored listing: the command column
	// carries the helpCmd style and the output strips back to the plain body.
	token := m.th.helpCmdStyle(m.darkBG).Render("/model")
	styled := m.help.vp.GetContent()
	if !strings.Contains(styled, token) {
		t.Fatalf("/help command column lost the helpCmd color: %q", styled)
	}
	if ansi.Strip(styled) != want {
		t.Fatalf("styled /help must strip back to the plain listing:\n%q\n---\n%q", ansi.Strip(styled), want)
	}
	if !m.View().AltScreen {
		t.Fatal("/help overlay must render on the alt screen")
	}
	if v := m.View().Content; !strings.Contains(v, token) {
		t.Fatal("the rendered /help overlay does not draw the helpCmd color")
	}
	// A search moves the viewport to the escape-free body: the highlighter
	// misplaces ranges over ANSI (parseMatches indexes raw bytes against
	// stripped graphemes), so matches only render correctly there.
	m.Update(key("/"))
	m.Update(key("model"))
	m.Update(key("enter"))
	if m.help == nil || m.help.hits == 0 {
		t.Fatalf("search must find matches in the /help overlay: %+v", m.help)
	}
	if got := m.help.vp.GetContent(); got != want {
		t.Fatalf("an applied search must show the plain body:\n%q", got)
	}
	// A new query cancelled with esc clears the search and restores the color.
	m.Update(key("/"))
	m.Update(key("esc"))
	if m.help == nil || m.help.vp.GetContent() != styled {
		t.Fatalf("clearing the search must restore the styled /help listing")
	}
	m.Update(key("q"))
	if m.help != nil {
		t.Fatal("q must close the /help overlay")
	}
}

// TestCreateCommandReservesEveryBuiltin: a user template named after a
// built-in is shadowed silently (built-ins win), so the create-command
// skill's reserved list must name every command. The list had drifted by
// three (goal, remember, clear-models-cache) while still naming the removed
// /yolo — a model following it could author a /goal command that never runs.
func TestCreateCommandReservesEveryBuiltin(t *testing.T) {
	dir, err := skills.ExtractBuiltins(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join(dir, "create-command", "SKILL.md"))
	if err != nil {
		t.Fatal(err)
	}
	line := ""
	for _, l := range strings.Split(string(body), "\n") {
		if strings.Contains(l, "never use:") {
			line = l
			break
		}
	}
	if line == "" {
		t.Fatal("create-command: no reserved-name list (the wording changed — update this pin with it)")
	}
	_, list, _ := strings.Cut(line, "never use: ")
	list, _, _ = strings.Cut(list, " (")
	reserved := map[string]bool{}
	for _, tok := range strings.Split(list, ",") {
		reserved[strings.TrimSpace(tok)] = true
	}
	for _, name := range BuiltinCommands {
		if !reserved[name] {
			t.Errorf("create-command's reserved list omits the built-in /%s", name)
		}
	}
}

// The exported help functions take no keyMaps: an outside caller has no model
// to read, so they must fill the widget rows from the same constructor newModel
// installs. A zero keyMaps{} would silently truncate the list to the app rows
// (a zero key.Binding is not Enabled()), which is why the type stays in the
// package and the default is applied here.
func TestHelpTextDefaultsToTheLiveWidgetKeyMaps(t *testing.T) {
	want := keyBindingsText(keyCatalog(defaultKeyMaps()))
	plain := HelpText(nil, nil)
	if !strings.HasSuffix(plain, want) {
		t.Fatalf("the exported HelpText must end with the default catalog:\n%q\n---\n%q", plain, want)
	}
	if !strings.Contains(plain, "copy the selection to the system clipboard") {
		t.Fatal("the exported HelpText dropped the composer's widget rows — a zero keyMaps truncates the list")
	}
	if styled := ansi.Strip(StyledHelpText(nil, nil, func(s string) string { return s })); styled != plain {
		t.Fatalf("the exported StyledHelpText must render the same rows:\n%q\n---\n%q", styled, plain)
	}
}

// /help keeps the commands, templates, skills and the !/!! row first and then
// appends the complete headed Key bindings section — and the Ctrl+/ overlay's
// standalone text is exactly that suffix, so the two surfaces cannot drift
// (Task 4 Steps 2 and 5). The byte-equality below is the width-agnostic form
// (/help at width 0, the exported HelpText); at a terminal width /help
// pre-wraps the same catalog for the scrollback while the overlay soft-wraps
// it in the viewport, and TestHelpWrapsRowsAtTheWidth holds those two to one
// content by a whitespace-collapsed comparison (Task 5 row 18).
func TestHelpTextEndsWithTheKeyBindings(t *testing.T) {
	m := newTestModel()
	m.opts.Prompts = []skills.Prompt{{Name: "review", Description: "review a diff"}}
	sk := []skills.Skill{{Name: "tidy", Description: "tidy up"}}
	plain := helpText(m.opts.Prompts, sk, m.keyMaps())
	section := keyBindingsText(keyCatalog(m.keyMaps()))
	if !strings.HasSuffix(plain, section) {
		t.Fatalf("/help must end with the key catalog:\n%q\n---\n%q", plain, section)
	}
	// Commands first: the last command row and the shell row precede the
	// heading, and the heading occurs exactly once.
	head := strings.Index(plain, keyHeading)
	if head < 0 || strings.Count(plain, keyHeading) != 1 {
		t.Fatalf("the Key bindings heading must appear once: %q", plain)
	}
	for _, before := range []string{"/exit", "/review", "/tidy", "!cmd"} {
		if i := strings.Index(plain, before); i < 0 || i > head {
			t.Fatalf("%q must precede the Key bindings section (%d > %d)", before, i, head)
		}
	}
	// The groups keep the catalog's order.
	prev := head
	for _, ctx := range keyCatalog(m.keyMaps()) {
		i := strings.Index(plain[head:], "\n"+ctx.name+"\n")
		if i < 0 {
			t.Fatalf("the %q group is missing from /help", ctx.name)
		}
		if head+i < prev {
			t.Fatalf("the %q group is out of order", ctx.name)
		}
		prev = head + i
	}
	// The standalone surface is the suffix itself, unstyled.
	m.Update(keyMsg("ctrl+/"))
	if m.help == nil {
		t.Fatal("ctrl+/ must open the key list")
	}
	standalone := m.help.vp.GetContent()
	if standalone != section {
		t.Fatalf("the standalone list must be the /help suffix:\n%q\n---\n%q", standalone, section)
	}
	if !strings.HasSuffix(plain, standalone) {
		t.Fatal("the standalone text is not a suffix of /help")
	}
	// The styled listing still strips back to the plain one, key section
	// included (the alignment/color pins hold for the new rows too).
	styled := styledHelpText(m.opts.Prompts, sk, m.keyMaps(), func(s string) string {
		return m.th.helpCmdStyle(true).Render(s)
	})
	if got := ansi.Strip(styled); got != plain {
		t.Fatalf("styled /help must strip back to the plain listing:\n%q\n---\n%q", got, plain)
	}
}

// /codemode toggles the stage-only ninth tool on an off session between
// runs, refuses mid-run or with a bad argument, explains itself when
// codemode.mode fixes the surface, and is discoverable in /help.
func TestCodemodeCommandTogglesTheStageOnlyTool(t *testing.T) {
	m := newAgentModel(t)
	if out := drained(m, tuiCmd(t, m, "/codemode")); !strings.Contains(out, "codemode on") {
		t.Fatalf("/codemode must report on: %q", out)
	}
	if on, fixed := m.agent.Codemode(); !on || fixed {
		t.Fatalf("state after /codemode = %v/%v, want on, not fixed", on, fixed)
	}
	if out := drained(m, tuiCmd(t, m, "/codemode on")); !strings.Contains(out, "already on") {
		t.Fatalf("idempotent /codemode on: %q", out)
	}
	m.running = true
	if out := drained(m, tuiCmd(t, m, "/codemode off")); !strings.Contains(out, "finish or interrupt the run first") {
		t.Fatalf("a mid-run /codemode must refuse, not toggle: %q", out)
	}
	if on, _ := m.agent.Codemode(); !on {
		t.Fatal("a refused /codemode must not change the state")
	}
	m.running = false
	if out := drained(m, tuiCmd(t, m, "/codemode off")); !strings.Contains(out, "codemode off") {
		t.Fatalf("off: %q", out)
	}
	if out := drained(m, tuiCmd(t, m, "/codemode maybe")); !strings.Contains(out, "usage: /codemode") {
		t.Fatalf("bad argument must print usage: %q", out)
	}
	if on, _ := m.agent.Codemode(); on {
		t.Fatal("state must stay off after a bad argument")
	}
	if !strings.Contains(helpText(nil, nil, m.keyMaps()), "/codemode") {
		t.Fatal("/help must list the /codemode command")
	}
	// codemode.mode on/mixed fixes the surface: /codemode explains, never toggles.
	base := newAgentModel(t)
	so := base.start
	fixed := config.CodemodeMixed
	so.Config.Codemode.Mode = &fixed
	m2 := newAgentModelCfg(t, so, base.opts.ConfigPath)
	if out := drained(m2, tuiCmd(t, m2, "/codemode")); !strings.Contains(out, "controlled by codemode.mode") {
		t.Fatalf("fixed config message: %q", out)
	}
	if on, isFixed := m2.agent.Codemode(); on || !isFixed {
		t.Fatalf("fixed config state = %v/%v", on, isFixed)
	}
}
