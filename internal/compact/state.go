package compact

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// SummaryState mirror types (§14.2): the deterministic, model-independent
// session state carried across compactions. The session owns the wire shape
// (session.SummaryState); the agent converts between the two (the packages
// never import each other).

type ConstraintRef struct {
	EntryID string
	Tokens  int
}

type ReadWindow struct {
	Path   string
	Offset int
	Limit  int
}

type CommandState struct {
	Command  string
	Exit     int
	Verified bool
}

type ErrorState struct {
	Tool     string
	Text     string
	Artifact string
	// Command is the shell command that produced the error, when known: a
	// later successful run of the same command clears it across chained
	// compactions (M-3).
	Command string
}

// State is the deterministic state a compaction carries forward.
type State struct {
	GoalID        string
	GoalStatus    string
	Constraints   []ConstraintRef
	ReadFiles     []string
	ModifiedFiles []string
	Reads         []ReadWindow
	Commands      []CommandState
	Errors        []ErrorState
	Artifacts     []string
	Decisions     []string
	Omitted       int
}

// Caps keep the block bounded (~200-400 tokens).
const (
	stateReadsCap     = 20
	stateCommandsCap  = 10
	stateErrorsCap    = 5
	stateArtifactsCap = 10
	stateErrorTextMax = 300
)

var (
	stateExitRe = regexp.MustCompile(`\[exit (\d+)\]`)
)

// pathOfInput extracts and cleans the "path" argument from a tool call input.
func pathOfInput(raw json.RawMessage) string {
	var in struct {
		Path string `json:"path"`
	}
	if json.Unmarshal(raw, &in) != nil || in.Path == "" {
		return ""
	}
	return filepath.Clean(in.Path)
}

// intOfInput reads an optional numeric field that may arrive as a JSON number
// or a string-encoded number (the model-facing coercion).
func intOfInput(raw json.RawMessage, key string) (int, bool) {
	var m map[string]json.RawMessage
	if json.Unmarshal(raw, &m) != nil {
		return 0, false
	}
	v, ok := m[key]
	if !ok {
		return 0, false
	}
	var n int
	if json.Unmarshal(v, &n) == nil {
		return n, true
	}
	var s string
	if json.Unmarshal(v, &s) == nil {
		if parsed, err := strconv.Atoi(strings.TrimSpace(s)); err == nil {
			return parsed, true
		}
	}
	return 0, false
}

// spillArtifact extracts the spill path a result or stub names, or "". It
// anchors on moca's own spill-note prefixes ("[output saved to " from
// tools.Spill, "full output saved to " from noisy-runner compression, "full
// text saved to " from oversized-prompt trim) so ordinary prose or source
// code containing "saved to " is never harvested as a pointer (M-5). The
// path may contain spaces (common on macOS/Windows), so it runs from the
// rightmost prefix to the first note delimiter (" — ", " …", "]", a line
// break) rather than a whitespace-delimited token; format-verb strings
// (e.g. a Go source literal "%s") are rejected.
func spillArtifact(content string) string {
	markers := [...]string{"[output saved to ", "full output saved to ", "full text saved to "}
	start, markerLen := -1, 0
	for _, m := range markers {
		if i := strings.LastIndex(content, m); i > start {
			start, markerLen = i, len(m)
		}
	}
	if start < 0 {
		return ""
	}
	rest := content[start+markerLen:]
	cut := len(rest)
	for _, sep := range []string{" — ", " …", "]", "\n", "\r"} {
		if j := strings.Index(rest, sep); j >= 0 && j < cut {
			cut = j
		}
	}
	p := strings.TrimSpace(rest[:cut])
	if p == "" || hasFormatVerb(p) {
		return ""
	}
	return p
}

// hasFormatVerb reports whether s looks like a printf format string (%s, %d,
// %+v, %% …) rather than a real path.
func hasFormatVerb(s string) bool {
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		j := i + 1
		for j < len(s) && strings.ContainsRune("+#- 0.123456789", rune(s[j])) {
			j++
		}
		if j < len(s) && (s[j] == '%' || (s[j] >= 'a' && s[j] <= 'z') || (s[j] >= 'A' && s[j] <= 'Z')) {
			return true
		}
	}
	return false
}

// headText bounds a string to n runes (runes so a multibyte error is not cut
// mid-sequence).
func headText(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n]) + "…"
}

// BuildState deterministically extracts and merges the session state from one
// summarized span on top of the previous compaction's state (§14.2): read and
// modified files, the latest read window per path (capped at 20), the latest
// command state per distinct command (capped at 10), up to 5 newest unresolved
// errors (cleared when the same command later succeeded), and the spill
// artifact pointers referenced by pruned/trimmed results (capped at 10).
func BuildState(es []Entry, prev State) State {
	st := prev
	st.ReadFiles, st.ModifiedFiles = TrackFiles(es, prev.ReadFiles, prev.ModifiedFiles)

	// Reads: latest window per path, ordered by recency, capped.
	reads := slices.Clone(st.Reads)
	setRead := func(w ReadWindow) {
		for i := range reads {
			if reads[i].Path == w.Path {
				reads = append(reads[:i], reads[i+1:]...)
				break
			}
		}
		reads = append(reads, w)
		if len(reads) > stateReadsCap {
			st.Omitted += len(reads) - stateReadsCap
			reads = reads[len(reads)-stateReadsCap:]
		}
	}
	// Commands: latest state per distinct command, ordered by recency, capped.
	commands := slices.Clone(st.Commands)
	setCommand := func(c CommandState) {
		for i := range commands {
			if commands[i].Command == c.Command {
				commands = append(commands[:i], commands[i+1:]...)
				break
			}
		}
		commands = append(commands, c)
		if len(commands) > stateCommandsCap {
			st.Omitted += len(commands) - stateCommandsCap
			commands = commands[len(commands)-stateCommandsCap:]
		}
	}
	errors := slices.Clone(st.Errors)
	artifacts := slices.Clone(st.Artifacts)
	addArtifact := func(p string) {
		if p == "" || slices.Contains(artifacts, p) {
			return
		}
		artifacts = append(artifacts, p)
		if len(artifacts) > stateArtifactsCap {
			st.Omitted += len(artifacts) - stateArtifactsCap
			artifacts = artifacts[len(artifacts)-stateArtifactsCap:]
		}
	}
	addError := func(e ErrorState) {
		if slices.Contains(errors, e) {
			return
		}
		errors = append(errors, e)
		if len(errors) > stateErrorsCap {
			st.Omitted += len(errors) - stateErrorsCap
			errors = errors[len(errors)-stateErrorsCap:]
		}
	}
	clearCommandErrors := func(cmd string) {
		if cmd == "" {
			return
		}
		key := headText(cmd, 200)
		kept := errors[:0]
		for _, e := range errors {
			if e.Tool == "shell" && e.Command != "" && e.Command == key {
				continue
			}
			kept = append(kept, e)
		}
		errors = kept
	}

	type callMeta struct {
		name   string
		path   string
		cmd    string
		offset int
		limit  int
	}
	calls := map[string]callMeta{}
	for _, e := range es {
		switch e.Kind {
		case KindToolUse:
			if e.Call == nil {
				continue
			}
			cm := callMeta{name: e.Call.Name}
			cm.path = pathOfInput(e.Call.Input)
			if cm.name == "read" {
				if o, ok := intOfInput(e.Call.Input, "offset"); ok {
					cm.offset = o
				}
				if l, ok := intOfInput(e.Call.Input, "limit"); ok {
					cm.limit = l
				}
			}
			if cm.name == "shell" {
				var in struct {
					Command string `json:"command"`
				}
				if json.Unmarshal(e.Call.Input, &in) == nil {
					cm.cmd = in.Command
				}
			}
			calls[e.Call.ID] = cm
		case KindToolResult:
			if e.Result == nil {
				continue
			}
			content := e.Result.Content
			addArtifact(spillArtifact(content))
			cm := calls[e.Result.CallID]
			if cm.name == "read" && cm.path != "" {
				off := cm.offset
				if off <= 0 {
					off = 1
				}
				setRead(ReadWindow{Path: cm.path, Offset: off, Limit: cm.limit})
			}
			if cm.name == "shell" && cm.cmd != "" {
				exit := 0
				if m := stateExitRe.FindAllStringSubmatch(content, -1); len(m) > 0 {
					// The footer the tool appends is the last status marker;
					// command output earlier may legitimately contain one too.
					exit, _ = strconv.Atoi(m[len(m)-1][1])
				} else if e.Result.IsError {
					exit = 1
				}
				verified := exit == 0 && !e.Result.IsError
				setCommand(CommandState{Command: headText(cm.cmd, 200), Exit: exit, Verified: verified})
				if verified {
					clearCommandErrors(cm.cmd)
				}
			}
			if e.Result.IsError {
				es := ErrorState{Tool: cm.name, Text: headText(content, stateErrorTextMax), Artifact: spillArtifact(content)}
				if cm.name == "shell" && cm.cmd != "" {
					es.Command = headText(cm.cmd, 200)
				}
				addError(es)
			}
		}
	}
	st.Reads, st.Commands, st.Errors, st.Artifacts = reads, commands, errors, artifacts
	return st
}

// FormatState renders the concise <session-state> block appended to a
// compaction summary. The <read-files> and <modified-files> tags keep their
// historical shape (newline-joined lists) for compatibility.
func FormatState(st State) string {
	var sb strings.Builder
	sb.WriteString("<session-state>\n<read-files>\n")
	sb.WriteString(strings.Join(st.ReadFiles, "\n"))
	sb.WriteString("\n</read-files>\n<modified-files>\n")
	sb.WriteString(strings.Join(st.ModifiedFiles, "\n"))
	sb.WriteString("\n</modified-files>")
	if len(st.Reads) > 0 {
		parts := make([]string, 0, len(st.Reads))
		for _, r := range st.Reads {
			s := fmt.Sprintf("%s@%d", r.Path, r.Offset)
			if r.Limit > 0 {
				s += fmt.Sprintf("+%d", r.Limit)
			}
			parts = append(parts, s)
		}
		sb.WriteString("\nreads: " + strings.Join(parts, "; "))
	}
	if len(st.Commands) > 0 {
		parts := make([]string, 0, len(st.Commands))
		for _, c := range st.Commands {
			state := fmt.Sprintf("exit %d", c.Exit)
			if c.Verified {
				state += ", verified"
			}
			parts = append(parts, fmt.Sprintf("`%s` (%s)", c.Command, state))
		}
		sb.WriteString("\ncommands: " + strings.Join(parts, "; "))
	}
	if len(st.Errors) > 0 {
		parts := make([]string, 0, len(st.Errors))
		for _, e := range st.Errors {
			s := fmt.Sprintf("%s: %s", e.Tool, oneLine(e.Text))
			if e.Artifact != "" {
				s += " [" + e.Artifact + "]"
			}
			parts = append(parts, s)
		}
		sb.WriteString("\nerrors: " + strings.Join(parts, "; "))
	}
	if len(st.Artifacts) > 0 {
		sb.WriteString("\nartifacts: " + strings.Join(st.Artifacts, "; "))
	}
	if st.GoalID != "" || st.GoalStatus != "" {
		sb.WriteString(fmt.Sprintf("\ngoal: %s (%s)", st.GoalID, st.GoalStatus))
	}
	sb.WriteString("\n</session-state>")
	return sb.String()
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }
