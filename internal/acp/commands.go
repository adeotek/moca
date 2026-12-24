package acp

import (
	"fmt"
	"net/url"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/skills"
)

// flatten turns prompt blocks into one user message: text verbatim, a
// resource_link as an @path mention (the model reads it itself, as with the
// TUI's @), embedded text resources as fenced blocks. Images, audio and
// binary resources are refused (promptCapabilities says so).
func flatten(cwd string, blocks []ContentBlock) (string, error) {
	var sb strings.Builder
	space := func() {
		if sb.Len() > 0 && !strings.HasSuffix(sb.String(), " ") && !strings.HasSuffix(sb.String(), "\n") {
			sb.WriteByte(' ')
		}
	}
	for _, b := range blocks {
		switch b.Type {
		case "text":
			if strings.HasPrefix(b.Text, " ") || strings.HasPrefix(b.Text, "\n") {
				sb.WriteString(b.Text)
			} else {
				space()
				sb.WriteString(b.Text)
			}
		case "resource_link":
			space()
			sb.WriteString("@" + mentionPath(cwd, b.URI))
		case "resource":
			if b.Resource == nil || b.Resource.Text == nil {
				return "", invalidParams("binary resources are not supported")
			}
			if sb.Len() > 0 {
				sb.WriteString("\n\n")
			}
			fmt.Fprintf(&sb, "%s:\n```\n%s\n```", mentionPath(cwd, b.Resource.URI), strings.TrimRight(*b.Resource.Text, "\n"))
		default:
			return "", invalidParams("%s content is not supported", b.Type)
		}
	}
	if strings.TrimSpace(sb.String()) == "" {
		return "", invalidParams("empty prompt")
	}
	return sb.String(), nil
}

// textBlocks joins the prompt's `text` blocks the way flatten joins
// everything: the part the user typed. Attached `resource`/`resource_link`
// blocks never count (Decision 15 — an attachment cannot authorize a write).
func textBlocks(blocks []ContentBlock) string {
	var sb strings.Builder
	space := func() {
		if sb.Len() > 0 && !strings.HasSuffix(sb.String(), " ") && !strings.HasSuffix(sb.String(), "\n") {
			sb.WriteByte(' ')
		}
	}
	for _, b := range blocks {
		if b.Type != "text" {
			continue
		}
		if strings.HasPrefix(b.Text, " ") || strings.HasPrefix(b.Text, "\n") {
			sb.WriteString(b.Text)
		} else {
			space()
			sb.WriteString(b.Text)
		}
	}
	return sb.String()
}

// mentionPath: a file:// URI as a path, relative to cwd when inside it.
func mentionPath(cwd, uri string) string {
	u, err := url.Parse(uri)
	if err != nil || u.Scheme != "file" {
		return uri
	}
	p := filepath.FromSlash(u.Path)
	if rel, err := filepath.Rel(cwd, p); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.ToSlash(rel)
	}
	return p
}

// promptDirs mirrors the TUI: project templates only for a trusted workdir, then the global ones.
func promptDirs(cwd string, trusted bool) []skills.Dir {
	var d []skills.Dir
	if trusted {
		d = append(d, skills.Dir{Path: filepath.Join(cwd, ".moca", "prompts"), Source: "project"})
	}
	return append(d, skills.Dir{Path: config.PromptsDir(), Source: "global"})
}

// buildCommands lists prompt templates, then hand-written skills; the first
// owner of a name wins (the TUI's precedence, minus its other built-ins).
// remember is always reserved and listed first (with a note when self-managed
// skills are off, SPECS §9.5); auto skills are never advertised as commands.
func buildCommands(prompts []skills.Prompt, sk []skills.Skill, remember bool) []AvailableCommand {
	seen := map[string]bool{}
	out := []AvailableCommand{}
	add := func(name, desc, hint string) {
		if seen[name] {
			return
		}
		seen[name] = true
		c := AvailableCommand{Name: name, Description: desc}
		if hint != "" {
			c.Input = &AvailableCommandInput{Hint: hint}
		}
		out = append(out, c)
	}
	// N-10/N-17: reserved always, and added first so no prompt or skill named
	// `remember` can shadow it. It is advertised whether or not the feature is
	// on because typing it always does something the user can see: with the
	// feature off it is a refusal, never a template.
	desc := "record this as a project skill"
	if !remember {
		desc = "record this as a project skill (self-managed skills are off)"
	}
	add("remember", desc, "rule text")
	// v0.9.7: /fold and /compact are reserved like /remember, after it in the
	// same order the TUI's built-ins use, so no prompt template or skill named
	// fold/compact can shadow them in ACP.
	add("fold", "collapse tool outputs from completed earlier turns (keeps prompts & replies, $0)", "")
	add("compact", "summarize older context now (--all summarizes everything)", "[--all] [focus]")
	for _, p := range prompts {
		add(p.Name, p.Description, p.ArgumentHint)
	}
	for _, k := range sk {
		if k.Auto {
			continue
		}
		h := k.ArgumentHint
		if h == "" {
			h = "optional request"
		}
		add(k.Name, k.Description, h)
	}
	return out
}

// reloadCommands re-reads templates and skills; it reports whether the
// advertised list changed. Called only from the prompt handler (after
// begin) and before the session is published. It holds cmdMu: the agent's
// skill list and the command list are shared with a response's follow-up on
// another goroutine.
func (s *session) reloadCommands() bool {
	s.cmdMu.Lock()
	defer s.cmdMu.Unlock()
	s.agent.ReloadSkills()
	prompts := skills.LoadPrompts(promptDirs(s.cwd, s.trusted))
	cmds := buildCommands(prompts, s.agent.Skills(), s.agent.SelfManagedSkills())
	changed := !reflect.DeepEqual(cmds, s.commands)
	s.prompts, s.commands = prompts, cmds
	return changed
}

// sendCommands advertises the current command list. The list is taken under
// cmdMu and sent outside it — reloadCommands replaces the slice, never
// mutates it, so the value stays valid for the write.
func (s *session) sendCommands() {
	s.cmdMu.Lock()
	cmds := s.commands
	s.cmdMu.Unlock()
	s.send(AvailableCommandsUpdate{SessionUpdate: updCommands, AvailableCommands: cmds})
}

// acpCmdKind is the reserved-command classification expand returns.
type acpCmdKind int

const (
	cmdNone acpCmdKind = iota
	cmdRemember
	cmdFold
	cmdCompact
)

// expandResult is the classified expansion: the text a run would receive (for
// cmdNone) or the reserved command kind (cmdRemember / cmdFold / cmdCompact).
type expandResult struct {
	text string
	kind acpCmdKind
}

// expand applies a leading /name the TUI's way, through skills.ExpandCommand
// so the ACP surface and `moca -p` cannot drift: a template expands, a skill
// becomes its load-and-follow message, `/remember`, `/fold` and `/compact` are
// reserved (handled by the prompt handler without a run), `//` escapes, and
// anything else is sent as written (the model sees an unknown /word as text).
// The reserved /fold and /compact commands are classified from the typed text
// blocks only (typed): a resource-only prompt whose flattened mentionPath
// happens to start with "/compact …" is an attachment, not a command (L-1).
func (s *session) expand(text, typed string) expandResult {
	if t := strings.TrimSpace(typed); strings.HasPrefix(t, "/") && !strings.HasPrefix(t, "//") {
		if name, _ := skills.SplitCommand(t); name == "fold" || name == "compact" {
			if name == "fold" {
				return expandResult{text: text, kind: cmdFold}
			}
			return expandResult{text: text, kind: cmdCompact}
		}
	}
	s.cmdMu.Lock()
	prompts, sk := s.prompts, s.agent.Skills()
	s.cmdMu.Unlock()
	out, _, kind := skills.ExpandCommand(text, prompts, sk)
	res := expandResult{text: out}
	if kind == skills.ExpandRemember {
		res.kind = cmdRemember
	}
	return res
}
