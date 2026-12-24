package tui

import (
	"fmt"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"

	"github.com/adeotek/moca/internal/skills"
)

type InputKind int

const (
	KindText InputKind = iota
	KindCommand
	KindPrompt
	KindShell
	KindShellLocal
	// KindSkill is a skill invoked from the picker or by name (/rtk args):
	// the submission is a message telling the agent to load and follow the
	// skill's body (no new mechanism — the body loads via read).
	KindSkill
)

// Parsed is the classified input line: a message, a built-in command, an
// expanded prompt template, a skill invocation, or a shell command (`!` =
// to the model, `!!` = local only).
type Parsed struct {
	Kind             InputKind
	Name, Args, Text string
}

// BuiltinCommands win over prompt templates on a name collision (§10).
var BuiltinCommands = []string{"model", "effort", "hard", "mode", "plan", "goal", "execute", "remember", "clear", "resume", "sessions", "compact", "fold", "cost", "undo", "copy", "show", "login", "logout", "clear-models-cache", "help", "exit"}

// builtinAliases resolve to their built-in unless a prompt template already
// owns the name (`/q`, `/quit` → `/exit`) — only the full built-in names are
// reserved.
var builtinAliases = map[string]string{"q": "exit", "quit": "exit"}

// builtinLabel is the display label for a built-in command in /help and the
// `/` command picker (without the leading `/`).
func builtinLabel(name string) string {
	if name == "exit" {
		return "exit (quit)"
	}
	return name
}

var builtinHelp = map[string]string{
	"model":              "[provider/model]  pick a model or switch (forfeits prompt cache)",
	"effort":             "[level]  show or set effort (off|minimal|low|medium|high|xhigh|max)",
	"hard":               "toggle modelHard at modelHardEffort (default high)",
	"mode":               "[ask|auto|yolo|plan]  pick the permission mode (no argument opens the picker; shift+tab cycles ask→auto→plan→yolo; between runs only)",
	"plan":               "[request]  toggle plan mode (runs write an implementation plan to docs/plans/, change nothing else); with a request, plan it now",
	"goal":               "[<objective>|pause|resume|clear]  work toward an objective (bounded rounds)",
	"execute":            "<plan.md> [instructions]  execute an implementation plan step by step, ticking its - [ ] boxes",
	"remember":           "<text>  record <text> as a project skill later sessions follow",
	"clear":              "start a new session (the old one stays resumable)",
	"resume":             "[id]  pick an earlier session of this directory to continue",
	"sessions":           "list, switch or delete this directory's sessions",
	"compact":            "[--all] [focus]  summarize older context now (--all summarizes everything)",
	"fold":               "collapse tool outputs from completed earlier turns (keeps prompts & replies, $0)",
	"clear-models-cache": "delete the cached provider model lists and re-read the current model's provider now",
	"cost":               "session token and cost detail",
	"undo":               "revert the last write/edit of this session",
	"copy":               "copy the last assistant message (OSC 52)",
	"show":               "<n>  open item #n in the pager",
	"login":              "[provider]  store an API key or sign in to a subscription provider",
	"logout":             "[provider]  remove a stored login or API key",
	"help":               "this help",
	"exit":               "quit (/q, /quit — same as ctrl+c twice)",
}

// ParseInput classifies one input line. Rules: `!!x` → local shell, `!x` →
// shell, `/name args` → built-in command, prompt template, or skill (unknown
// → error), a leading `//` escapes to text, anything else is a message.
func ParseInput(s string, prompts []skills.Prompt, sk []skills.Skill) (Parsed, error) {
	s = strings.TrimSpace(s)
	switch {
	case strings.HasPrefix(s, "!!"):
		return Parsed{Kind: KindShellLocal, Text: strings.TrimSpace(s[2:])}, nil
	case strings.HasPrefix(s, "!"):
		return Parsed{Kind: KindShell, Text: strings.TrimSpace(s[1:])}, nil
	case strings.HasPrefix(s, "//"):
		return Parsed{Kind: KindText, Text: s[1:]}, nil
	case strings.HasPrefix(s, "/"):
		name, args, _ := strings.Cut(s[1:], " ")
		args = strings.TrimSpace(args)
		if t := builtinAliases[name]; t != "" && !slices.ContainsFunc(prompts, func(p skills.Prompt) bool { return p.Name == name }) {
			name = t
		}
		if slices.Contains(BuiltinCommands, name) {
			return Parsed{Kind: KindCommand, Name: name, Args: args}, nil
		}
		for _, p := range prompts {
			if p.Name == name {
				return Parsed{Kind: KindPrompt, Name: name, Args: args, Text: skills.ExpandPrompt(p.Body, args)}, nil
			}
		}
		for _, k := range sk {
			if k.Name == name {
				return Parsed{Kind: KindSkill, Name: name, Args: args, Text: skills.SkillMessage(k, args)}, nil
			}
		}
		return Parsed{}, fmt.Errorf("unknown command /%s (try /help)", name)
	}
	return Parsed{Kind: KindText, Text: s}, nil
}

// typedText is the part of a submission the user typed: a plain message is
// itself, while a template expansion or a skill message carries the user's
// own words in Args (the body is the template's, not theirs) — Decision 15.
func typedText(p Parsed) string {
	if p.Kind != KindText {
		return p.Args
	}
	return p.Text
}

// promptNamed reports whether a prompt template owns the name (built-in
// commands > prompts > skills: a shadowed name is listed once, resolved to
// its winner).
func promptNamed(prompts []skills.Prompt, name string) bool {
	return slices.ContainsFunc(prompts, func(p skills.Prompt) bool { return p.Name == name })
}

// allSkills is the agent's current skill list, unfiltered (nil without an
// agent — setup mode has nothing to invoke). /help needs it: auto skills are
// listed on their own line there, just not as commands (H9: /help runs before
// the unconfigured() gate, so the nil check lives here).
func (m *model) allSkills() []skills.Skill {
	if m.agent == nil {
		return nil
	}
	return m.agent.Skills()
}

// agentSkills is what may be invoked: the hand-written skills. Auto skills are
// the agent's own notes, never slash commands (SPECS §12).
func (m *model) agentSkills() []skills.Skill {
	all := m.allSkills()
	out := make([]skills.Skill, 0, len(all))
	for _, s := range all {
		if !s.Auto {
			out = append(out, s)
		}
	}
	return out
}

// HelpText is the /help listing. Descriptions line up in one column per block
// — built-ins with the prompt templates, then the skills under their own
// heading — sized to the longest name in the block, since a template or skill
// can be named anything (a hard-coded width broke on `self-knowledge`). The
// listing ends with the one key catalog (keybindings.go), rendered from the
// default widget keymaps: a caller outside the package has no live model to
// read, so it gets the same constructor newModel installs. (The live path is
// helpText, below — a keyMaps parameter could not be exported sensibly.)
func HelpText(prompts []skills.Prompt, sk []skills.Skill) string {
	return helpText(prompts, sk, defaultKeyMaps())
}

// StyledHelpText is HelpText with the command column wrapped by cmd — the
// /help overlay's command column (v0.7.11: `helpCmd` blue, descriptions at
// the terminal's default foreground). The column is measured and padded on
// the PLAIN text, so the styled output strips back to exactly HelpText and
// the descriptions stay aligned.
func StyledHelpText(prompts []skills.Prompt, sk []skills.Skill, cmd func(string) string) string {
	return styledHelpText(prompts, sk, defaultKeyMaps(), cmd)
}

// helpText is HelpText against a live model's widget keymaps: /help's own path,
// so the printed list follows a rebound widget key. It is unexported with the
// keyMaps argument on purpose — only the package can name that type, and the
// exported surface must never accept a zero keyMaps{}, which would silently
// drop every widget row (a zero key.Binding is not Enabled()).
func helpText(prompts []skills.Prompt, sk []skills.Skill, km keyMaps) string {
	return renderHelp(prompts, sk, km, nil, 0)
}

// helpTextAt is the /help the TUI prints at a known width: rows whose
// description would run past it are wrapped, and the continuation hangs under
// the description column instead of under the command (Task 5 row 18). A
// width ≤ 0 leaves every row on one line (HelpText's width-agnostic form).
func helpTextAt(prompts []skills.Prompt, sk []skills.Skill, km keyMaps, cmdStyle func(string) string, width int) string {
	return renderHelp(prompts, sk, km, cmdStyle, width)
}

// styledHelpText is styled /help against the live widget keymaps — the same
// split as HelpText/helpText, for the same reason.
func styledHelpText(prompts []skills.Prompt, sk []skills.Skill, km keyMaps, cmd func(string) string) string {
	return renderHelp(prompts, sk, km, cmd, 0)
}

func renderHelp(prompts []skills.Prompt, sk []skills.Skill, km keyMaps, cmdStyle func(string) string, wrap int) string {
	var listedPrompts []skills.Prompt
	for _, p := range prompts {
		if !slices.Contains(BuiltinCommands, p.Name) {
			listedPrompts = append(listedPrompts, p)
		}
	}
	var listedSkills []skills.Skill
	var autoNames []string
	for _, k := range sk {
		if k.Auto {
			autoNames = append(autoNames, k.Name) // never a command; one line below
			continue
		}
		if !slices.Contains(BuiltinCommands, k.Name) && !promptNamed(prompts, k.Name) {
			listedSkills = append(listedSkills, k)
		}
	}

	w := 0
	for _, c := range BuiltinCommands {
		w = max(w, lipgloss.Width(builtinLabel(c)))
	}
	for _, p := range listedPrompts {
		w = max(w, lipgloss.Width(p.Name))
	}

	var sb strings.Builder
	// The column is measured and padded in DISPLAY CELLS (lipgloss.Width):
	// a %-*s pads by bytes, so measuring in runes and padding in bytes left a
	// multi-byte name (`café`, a CJK skill) with its description one column
	// right of the rest. row keeps at least one separating space.
	row := func(width int, cmd, desc string) {
		// Control bytes are neutralized here, at the one place every row goes
		// through: /help prints with println (styled output must not be
		// Sanitized at print time), and a skill's or template's name/description
		// is user-written text.
		cmd, desc = Sanitize(cmd), Sanitize(desc)
		if budget := wrap - width - 2; wrap > 0 && budget >= 20 {
			pad := strings.Repeat(" ", max(width+2-lipgloss.Width(cmd), 1))
			lines := strings.Split(lipgloss.Wrap(desc, budget, ""), "\n")
			first := cmd
			if cmdStyle != nil {
				first = cmdStyle(cmd)
			}
			sb.WriteString(first + pad + lines[0] + "\n")
			for _, l := range lines[1:] {
				sb.WriteString(strings.Repeat(" ", width+2) + l + "\n")
			}
			return
		}
		if wrap > 0 {
			// Narrow terminal: no description column is left beside the
			// command, so the command keeps its own row and the description
			// wraps under a two-cell indent — a /help row never runs past
			// the width. The command itself is clamped: a skill's name is
			// user-written and can be longer than the terminal.
			cmd = clampCells(cmd, wrap)
			first := cmd
			if cmdStyle != nil {
				first = cmdStyle(cmd)
			}
			sb.WriteString(first + "\n")
			for _, l := range strings.Split(lipgloss.Wrap(desc, max(1, wrap-2), ""), "\n") {
				sb.WriteString("  " + l + "\n")
			}
			return
		}
		if cmdStyle != nil {
			cmd = cmdStyle(cmd)
		}
		pad := strings.Repeat(" ", max(width+2-lipgloss.Width(cmd), 1))
		sb.WriteString(cmd + pad + desc + "\n")
	}
	// block writes a line that is not a row — a block heading, the built-in
	// provenance note, the auto-skills list — at the width the rows around it
	// keep. Without it those three sentences were the only lines in /help that
	// could run past the terminal, which is exactly the block whose text is
	// longest (a skill name and a provenance command are user-visible prose,
	// not a measured column).
	block := func(s string) {
		if wrap > 0 {
			s = lipgloss.Wrap(s, wrap, "")
		}
		sb.WriteString(s + "\n")
	}
	// The commands open their own block, headed like the skills one: /help is
	// a list of blocks, not one undifferentiated run of rows (Task 5 row 18).
	block("commands:")
	for _, c := range BuiltinCommands {
		row(w, "/"+builtinLabel(c), builtinHelp[c])
	}
	for _, p := range listedPrompts {
		// Join, don't "%s %s": an empty argument hint would otherwise leave a
		// double space and push the description a column right of the rest.
		row(w, "/"+p.Name, strings.TrimSpace(p.ArgumentHint+" "+p.Description))
	}
	if len(listedSkills) > 0 {
		sw := 0
		for _, k := range listedSkills {
			sw = max(sw, lipgloss.Width(k.Name))
		}
		block("skills (invoke with /name — the agent loads and follows them):")
		builtins := 0
		for _, k := range listedSkills {
			row(sw, "/"+k.Name, k.Description)
			if k.Source == "builtin" {
				builtins++
			}
		}
		// Provenance, once per block rather than per row: a built-in follows
		// the binary, so an edit to its file does not survive an update. The
		// fork command is the way to own one, and /help is where a user looks.
		if builtins > 0 {
			block("  built-in skills follow the binary — `moca skills fork <name>` copies one into your own skills dir")
		}
	}
	if len(autoNames) > 0 {
		// Not a row, so sanitized here: /help prints with println, and an auto
		// skill's name is repo- or agent-written text.
		block("auto skills: " + Sanitize(strings.Join(autoNames, ", ")))
	}
	row(w, "!cmd", "run cmd, output goes to the model   !!cmd  run cmd locally only")
	hint := "type / for the command dropdown — ↑/↓ select · tab complete · enter on an exact name sends"
	if wrap > 0 {
		hint = lipgloss.Wrap(hint, wrap, "")
	}
	sb.WriteString(hint + "\n")
	// The complete key reference closes the listing: one catalog, the same text
	// the Ctrl+/ overlay shows alone (Task 4), pre-wrapped to this width like
	// every command row above it (Task 5 row 18). The overlay instead gives the
	// unwrapped lines to the body viewport, whose soft wrap shows the same
	// content.
	sb.WriteString("\n" + keyBindingsTextAt(keyCatalog(km), wrap))
	return sb.String()
}
