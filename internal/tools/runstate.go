package tools

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/adeotek/moca/internal/llm"

	"mvdan.cc/sh/v3/syntax"
)

// isTestPath reports whether p names a test file in any language the
// failing-test protocol covers: Go *_test.go, Python test_*.py / *_test.py,
// JS/TS *.test.* and *.spec.*, Ruby *_spec.rb / *_test.rb, Java *Test.java /
// *Tests.java, C# *Tests.cs / *Test.cs, PHP *Test.php, and any file under a
// tests/ or __tests__/ directory (matched case-insensitively).
func isTestPath(p string) bool {
	norm := strings.ReplaceAll(p, `\`, "/")
	base := path.Base(norm)
	lower := strings.ToLower(base)
	switch {
	case strings.HasSuffix(lower, "_test.go"),
		strings.HasSuffix(lower, "_test.py"),
		strings.HasPrefix(lower, "test_") && strings.HasSuffix(lower, ".py"),
		strings.HasSuffix(lower, "_spec.rb"),
		strings.HasSuffix(lower, "_test.rb"):
		return true
	case strings.HasSuffix(base, "Test.java"), strings.HasSuffix(base, "Tests.java"),
		strings.HasSuffix(base, "Tests.cs"), strings.HasSuffix(base, "Test.cs"),
		strings.HasSuffix(base, "Test.php"):
		return true
	}
	switch path.Ext(lower) {
	case ".js", ".ts", ".jsx", ".tsx":
		if strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") {
			return true
		}
	case ".mjs", ".cjs":
		if strings.Contains(lower, ".test.") || strings.Contains(lower, ".spec.") {
			return true
		}
	}
	for _, seg := range strings.Split(norm, "/") {
		if strings.EqualFold(seg, "tests") || strings.EqualFold(seg, "__tests__") {
			return true
		}
	}
	return false
}

// Per-run state (§10/§14): what one agent run changed, whether it verified
// the change since, and which calls keep failing identically. The agent calls
// BeginRun at the start of every run; the tools update the rest.

// repeatHintAt is the identical-failure count from which a result carries
// the change-approach hint; the agent stops a run at RepeatStopAt.
const (
	repeatHintAt = 3
	RepeatStopAt = 5
)

// BeginRun resets the per-run state.
func (e *Env) BeginRun() {
	e.PlanWrote, e.Edited, e.Unverified = false, false, ""
	e.failures, e.MaxRepeat = nil, 0
	e.editCounts = nil
	e.callTrace, e.spinHints, e.callsSinceSpinHint = nil, 0, 0
	e.copied = nil
	e.SkillCreations, e.SkillUserSignal, e.SkillTyped = 0, false, nil
	// The executed set is per run: a resumed session's earlier commands are not
	// in this process's history, and claiming otherwise would let a rule cite
	// a command nobody ran here.
	e.Executed = nil
	e.SkillHintArmed, e.SkillHintDone, e.lastFailedVerify = false, false, ""
	e.SkillProvenCmd = ""
	// T-1: the investigation hints are per run. A search or a test read in run
	// 1 used to satisfy run 2's "you have not looked yet" gate, so the hint
	// never fired in a resumed session.
	e.TestSeen, e.TestFailed, e.Searched, e.TargetRead = false, false, false, false
	e.FailingTest = ""
}

// markCopied records a successful byte copy of abs (the SQLite sidecar guard
// then stops refusing opens of it, §10).
func (e *Env) markCopied(abs ...string) {
	if len(abs) == 0 {
		return
	}
	if e.copied == nil {
		e.copied = map[string]struct{}{}
	}
	for _, p := range abs {
		e.copied[p] = struct{}{}
	}
}

func (e *Env) copiedPath(abs string) bool {
	_, ok := e.copied[abs]
	return ok
}

// noteChange records a successful write/edit of abs: the run has changed
// files (a later red test run is its own work in progress, not a failure to
// investigate), a code file now needs verification, and earlier identical
// failures no longer count as repeats (the state they ran against is gone).
func noteChange(env *Env, abs string) {
	env.Edited = true
	env.failures = nil
	// An edit between a failing verification and the next green run means the
	// fix was in the code, not in how it is run: no recovery trigger.
	env.lastFailedVerify = ""
	if !isDocPath(abs) {
		rel, err := filepath.Rel(env.Root, abs)
		if err != nil || strings.HasPrefix(rel, "..") {
			rel = abs
		}
		env.Unverified = filepath.ToSlash(rel)
	}
}

func isDocPath(p string) bool {
	switch strings.ToLower(filepath.Ext(p)) {
	case ".md", ".markdown", ".txt", ".rst", ".adoc":
		return true
	}
	return false
}

// inspectOnly are commands that look at the tree without exercising the
// code: running only these after an edit is not verification.
var inspectOnly = map[string]bool{"cat": true, "ls": true, "head": true, "tail": true, "grep": true, "rg": true,
	"find": true, "echo": true, "printf": true, "wc": true, "git": true, "pwd": true, "which": true, "sed": true,
	"awk": true, "diff": true, "stat": true, "file": true, "tree": true, "cd": true, "true": true, "sort": true,
	"uniq": true, "cut": true, "tr": true, "less": true, "more": true, "type": true, "Get-Content": true,
	"xxd": true, "od": true, "hexdump": true, "strings": true,
	"Select-String": true, "Get-ChildItem": true}

// verifies reports whether a shell command line exercises the code (build,
// test, lint, run): any pipeline segment whose command is not inspect-only.
// Generous on purpose — the nudge it feeds must not fire on real checks.
func verifies(command string) bool {
	r := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n")
	for _, seg := range strings.Split(r.Replace(command), "\n") {
		f := strings.Fields(seg)
		for len(f) > 0 && (strings.Contains(f[0], "=") || f[0] == "rtk" || f[0] == "sudo" || f[0] == "time" || f[0] == "--") {
			f = f[1:]
		}
		if len(f) > 0 && !inspectOnly[f[0]] {
			return true
		}
	}
	return false
}

// spillPathRe matches the overflow file named in a Spill note: its name is
// random per call, so it must not make identical failures look different.
var spillPathRe = regexp.MustCompile(`saved to \S+ — `)

// executedCap bounds the per-run executed list: the evidence only has to cover
// commands a rule is likely to cite, and a long run must not grow a slice of
// every shell line it ever ran.
const executedCap = 256

// rtkRunVerbs are rtk's command-running subcommands (permissions/rtk.go's
// rtkRun table; re-checked on rtk 1.4.0, 2026-12-22 — unchanged since 1.3.0,
// which re-checked 1.2.0's rename of `proxy` to `bypass` that had been
// missing here until that pass):
// `rtk test -- make test` runs `make test`, so the
// evidence must carry the wrapped command, not the wrapper's verb — otherwise
// a true rule citing `make test` is refused for a command the session ran.
var rtkRunVerbs = map[string]bool{"test": true, "err": true, "summary": true, "bypass": true, "proxy": true, "run": true}

// ExecutedSegments splits a shell command line into normalized segments — the
// evidence form for the command-claim rule: `cd x && make test CALC_STRICT=1`
// yields "make test CALC_STRICT=1", so a rule's `make test` matches it.
func ExecutedSegments(command string) []string {
	r := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n")
	var out []string
	for _, seg := range strings.Split(r.Replace(command), "\n") {
		f := strings.Fields(seg)
		for len(f) > 0 {
			if strings.Contains(f[0], "=") || f[0] == "sudo" || f[0] == "time" || f[0] == "--" {
				f = f[1:]
				continue
			}
			// `rtk <verb> …` for a command-running verb: consume the wrapper
			// and its verb together (the analyser's own unwrap, §10) — the
			// eval checkers normalize the same way (§15), so the evidence
			// matches what they judge.
			if f[0] == "rtk" && len(f) > 1 && rtkRunVerbs[strings.ToLower(f[1])] {
				f = f[2:]
				continue
			}
			if f[0] == "rtk" {
				f = f[1:]
				continue
			}
			break
		}
		// `cd <dir>` is navigation, not a command a rule would cite — the eval
		// checkers normalize it away too (§15), so the evidence matches.
		if len(f) > 1 && f[0] == "cd" {
			f = f[2:]
		}
		// A standalone stderr-to-stdout merge is not part of the command a
		// rule cites: `make test 2>&1` normalizes to "make test" (the command
		// claim guard accepts the merge token too, autoskill splitShellChain).
		kept := f[:0]
		for _, tok := range f {
			if tok == "2>&1" {
				continue
			}
			kept = append(kept, tok)
		}
		f = kept
		if len(f) > 0 {
			out = append(out, strings.Join(f, " "))
		}
	}
	return out
}

// ExecutedFromCall returns a shell call's command split into evidence
// segments — nil for any other tool, and for input that does not parse. The
// agent seeds a resumed session's evidence with it; Registry.Run appends the
// same shape for every call that ran.
func ExecutedFromCall(call llm.ToolCall) []string {
	if call.Name != "shell" {
		return nil
	}
	var in struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return nil
	}
	return ExecutedSegments(in.Command)
}

// normCommand is the whitespace-collapsed form of a command line — the
// comparison form for "did the command change?" (verifies() applies the same
// collapsing per pipeline segment).
func normCommand(cmd string) string { return strings.Join(strings.Fields(cmd), " ") }

// mutatesOnly reports a command made only of state changes that exercise no
// code (mkdir/cp/mv/rm/touch/chmod/ln): not a verification, so a successful
// one after a failure is not a recovery.
func mutatesOnly(cmd string) bool {
	r := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n")
	seen := false
	for _, seg := range strings.Split(r.Replace(cmd), "\n") {
		f := strings.Fields(seg)
		for len(f) > 0 && (strings.Contains(f[0], "=") || f[0] == "rtk" || f[0] == "sudo" || f[0] == "time" || f[0] == "--") {
			f = f[1:]
		}
		if len(f) == 0 {
			continue
		}
		switch f[0] {
		case "mkdir", "cp", "mv", "rm", "touch", "chmod", "ln":
			seen = true
		default:
			return false
		}
	}
	return seen
}

// cmdOf extracts the shell command from a tool call's arguments.
func cmdOf(call llm.ToolCall) string {
	var a struct {
		Command string `json:"command"`
	}
	json.Unmarshal(call.Input, &a)
	return a.Command
}

// verifyingCall reports a shell call that exercises the code — not a purely
// mutating one (mkdir/cp/rm/…): the hint's arming and its delivery share this
// one predicate.
func verifyingCall(call llm.ToolCall) bool {
	if call.Name != "shell" {
		return false
	}
	c := cmdOf(call)
	return verifies(c) && !mutatesOnly(c)
}

// setupShaped are the first sub-words that install, inspect or explain a
// toolchain rather than verify a repository. A cold repo's first `go version`
// or `npm install` used to count as "how this repo is checked" and armed the
// hint with a fact the run never established (open item 8).
var setupShaped = map[string]bool{
	"version": true, "--version": true, "help": true, "--help": true,
	"install": true, "i": true, "ci": true, "add": true, "init": true, "create": true,
	"env": true, "mod": true, "get": true, "fetch": true, "download": true,
	"update": true, "upgrade": true, "list": true, "ls": true, "info": true,
	"show": true, "config": true, "doc": true, "clean": true, "prune": true, "cache": true,
}

// verificationShaped reports whether a call verifies *and* names work rather
// than a toolchain's own setup or inspection sub-word (`go version`,
// `npm install`, `cargo fetch`). Cold-repo arming uses this stricter predicate;
// the recovery path keeps the original one.
func verificationShaped(call llm.ToolCall) bool {
	if !verifyingCall(call) {
		return false
	}
	fields := strings.Fields(cmdOf(call))
	for _, w := range fields[1:] {
		if strings.HasPrefix(w, "-") {
			continue // a flag is not the sub-word
		}
		return !setupShaped[strings.ToLower(w)]
	}
	return true
}

// Rolling-window spin-loop detection (Phase 3, §10): trackFailure's exact-key
// map misses the expensive shapes — five inline shell scripts in a row that
// never become a file, or four consecutive failures against the same target
// (or shell failures with ever-changing args) with no read/search in between.
// Hints ride the same appendHint channel as every other notice: metadata-free,
// stripped by elision, and never arming SkillHintArmed.
const (
	spinTraceMax  = 8
	spinInlineRun = 5
	spinErrorRun  = 4
	spinHintsMax  = 2
	spinCooldown  = 6
)

type callTrace struct {
	Tool         string
	TargetPath   string
	IsError      bool
	InlineScript bool
}

const (
	spinInlineHint = "\n[hint: 5 consecutive inline shell scripts without writing a reusable script or code edit — save a small script to iterate cleanly or test one focused hypothesis]"
	spinErrorHint  = "\n[hint: 4 consecutive failing calls without reading new evidence — pause, read the exact error and relevant source lines, and change hypothesis before retrying]"
)

// inlineShellScript reports whether a long (>200 chars) shell command runs
// an interpreter's inline script: the shell AST's command head (after
// env/time/sudo wrappers) must be an interpreter with a -c/-e/--command/
// --eval flag, or a heredoc redirection attached to that statement (L-3).
// A word merely mentioning an interpreter inside an unrelated heredoc/commit
// message does not count.
func inlineShellScript(command string) bool {
	if len(command) <= 200 {
		return false
	}
	f, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return false
	}
	found := false
	syntax.Walk(f, func(n syntax.Node) bool {
		if found {
			return false
		}
		st, ok := n.(*syntax.Stmt)
		if !ok {
			return true
		}
		call, ok := st.Cmd.(*syntax.CallExpr)
		if !ok {
			return true
		}
		if callInlineInterpreter(call, st.Redirs) {
			found = true
			return false
		}
		return true
	})
	return found
}

// callInlineInterpreter decides whether one simple command is an inline
// interpreter invocation, skipping env/time/sudo wrappers and their flags.
func callInlineInterpreter(call *syntax.CallExpr, redirs []*syntax.Redirect) bool {
	words := make([]guardWord, len(call.Args))
	for i, arg := range call.Args {
		words[i] = guardWordOf(arg)
	}
	i := 0
	for i < len(words) {
		if !words[i].literal {
			return false
		}
		base := strings.ToLower(strings.TrimSuffix(filepath.Base(words[i].lit), ".exe"))
		switch base {
		case "env":
			i++
			for i < len(words) && words[i].literal &&
				(strings.HasPrefix(words[i].lit, "-") || strings.Contains(words[i].lit, "=")) {
				switch words[i].lit {
				case "-u", "--unset", "-C", "--chdir", "-S", "--split-string":
					i += 2 // option with a value
				default:
					i++
				}
			}
		case "time":
			i++
			for i < len(words) && words[i].literal && strings.HasPrefix(words[i].lit, "-") {
				i++
			}
		case "sudo":
			i++
			for i < len(words) && words[i].literal && strings.HasPrefix(words[i].lit, "-") {
				switch words[i].lit {
				case "-u", "-g", "-C", "-h", "-p", "-t", "-r":
					i += 2 // option with a value
				default:
					i++
				}
			}
		default:
			switch base {
			case "python", "python3", "perl", "node", "ruby", "bash", "sh", "pwsh", "powershell":
				if interpreterInlineFlag(base, words[i+1:]) {
					return true
				}
				for _, r := range redirs {
					if r.Op == syntax.Hdoc || r.Op == syntax.DashHdoc {
						return true
					}
				}
			}
			return false
		}
	}
	return false
}

// interpreterInlineFlag scans an interpreter's option list (the words after
// its binary) for an inline-code flag (-c/-e/--command/--eval). The scan stops
// at `--` or the first non-option argument — the script path — so a reusable
// script invocation whose own arguments include -c/-e (`python3 bench.py -c
// config.yaml`, `bash deploy.sh -e staging`) is not an inline script (L-1).
// Value-taking interpreter options (python -W/-X/-m, perl -I/-M/-m, node -r,
// bash/sh -o/+o) skip their operand, and combined short shell flags (-lc, -ec)
// count as the inline flag.
func interpreterInlineFlag(base string, args []guardWord) bool {
	for i := 0; i < len(args); i++ {
		w := args[i]
		if !w.literal {
			return false // dynamic word: could be a script path
		}
		lit := w.lit
		if lit == "--" {
			return false
		}
		if strings.HasPrefix(lit, "--") {
			low := strings.ToLower(lit)
			switch {
			case low == "--eval" || strings.HasPrefix(low, "--eval=") ||
				low == "--command" || strings.HasPrefix(low, "--command=") ||
				(base == "node" && (low == "--print" || strings.HasPrefix(low, "--print="))):
				return true
			case base == "node" && (low == "--require" || low == "--loader" || low == "--import"):
				i++ // option with a value
			}
			continue
		}
		if !strings.HasPrefix(lit, "-") || lit == "-" {
			return false // first positional argument: the script path
		}
		rest := lit[1:]
		switch base {
		case "bash", "sh":
			for j := 0; j < len(rest); j++ {
				switch rest[j] {
				case 'c':
					return true
				case 'o', 'O':
					if j == len(rest)-1 {
						i++ // -o optname / -O shopt takes the next word
					}
				}
			}
		case "python", "python3":
			for j := 0; j < len(rest); j++ {
				switch rest[j] {
				case 'c':
					return true
				case 'm':
					return false // -m runs a module: its own args are not python's
				case 'W', 'X':
					if j == len(rest)-1 {
						i++ // -W arg / -X opt
					}
					j = len(rest) // attached operand consumes the rest of the token
				}
			}
		case "perl":
		perlFlags:
			for j := 0; j < len(rest); j++ {
				switch rest[j] {
				case 'e', 'E':
					return true
				case 'I', 'M', 'm':
					if j == len(rest)-1 {
						i++
					}
					break perlFlags
				}
			}
		case "node":
		nodeFlags:
			for j := 0; j < len(rest); j++ {
				switch rest[j] {
				case 'e', 'p':
					return true
				case 'r':
					if j == len(rest)-1 {
						i++
					}
					break nodeFlags
				}
			}
		case "ruby":
		rubyFlags:
			for j := 0; j < len(rest); j++ {
				switch rest[j] {
				case 'e':
					return true
				case 'E', 'I', 'r':
					if j == len(rest)-1 {
						i++
					}
					break rubyFlags
				}
			}
		case "pwsh", "powershell":
			low := strings.ToLower(lit)
			switch low {
			case "-c", "-command", "-ec", "-enc", "-encodedcommand":
				return true
			case "-f", "-file":
				return false // runs a script file
			case "-configurationname", "-outputformat", "-inputformat", "-windowstyle":
				i++ // option with a value
			}
		}
	}
	return false
}

// spinHint records the call in the bounded trace and returns the one-shot
// spin hint when a pattern matches, within the per-run budget and cooldown.
// repeatHinted suppresses it on the call where trackFailure already spoke.
func spinHint(env *Env, call llm.ToolCall, isError, repeatHinted bool) string {
	tr := callTrace{Tool: call.Name, IsError: isError}
	switch call.Name {
	case "read", "write", "edit":
		var in struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(call.Input, &in) == nil && in.Path != "" {
			tr.TargetPath = filepath.Clean(in.Path)
		}
	case "shell":
		var in struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(call.Input, &in) == nil {
			tr.InlineScript = inlineShellScript(in.Command)
		}
	}
	env.callTrace = append(env.callTrace, tr)
	if len(env.callTrace) > spinTraceMax {
		env.callTrace = env.callTrace[len(env.callTrace)-spinTraceMax:]
	}
	if repeatHinted || env.spinHints >= spinHintsMax || (env.spinHints > 0 && env.callsSinceSpinHint < spinCooldown) {
		env.callsSinceSpinHint++
		return ""
	}
	if h := spinPattern(env); h != "" {
		env.spinHints++
		env.callsSinceSpinHint = 0
		return h
	}
	env.callsSinceSpinHint++
	return ""
}

func spinPattern(env *Env) string {
	n := len(env.callTrace)
	if n >= spinInlineRun {
		allInline := true
		for _, c := range env.callTrace[n-spinInlineRun:] {
			if c.Tool != "shell" || !c.InlineScript {
				allInline = false
				break
			}
		}
		if allInline {
			return spinInlineHint
		}
	}
	if n >= spinErrorRun {
		allErr, allShell, allSameTarget := true, true, true
		same := ""
		for _, c := range env.callTrace[n-spinErrorRun:] {
			if !c.IsError || c.Tool == "read" || c.Tool == "search" {
				allErr = false
				break
			}
			if c.Tool != "shell" {
				allShell = false
			}
			if c.Tool != "edit" && c.Tool != "write" {
				allSameTarget = false
			} else if c.TargetPath == "" {
				allSameTarget = false
			} else if same == "" {
				same = c.TargetPath
			} else if c.TargetPath != same {
				allSameTarget = false
			}
		}
		if allErr {
			if allShell || (allSameTarget && !env.Plan) {
				return spinErrorHint
			}
		}
	}
	return ""
}

// trackFailure counts identical failing calls (tool, normalized input,
// output) and returns the hint for a repeat.
func trackFailure(env *Env, name string, input json.RawMessage, content string) string {
	content = spillPathRe.ReplaceAllLiteralString(content, "saved to <overflow file> — ")
	var buf bytes.Buffer
	if json.Compact(&buf, input) != nil {
		buf.Reset()
		buf.Write(input)
	}
	key := name + "\x00" + buf.String() + "\x00" + content
	if env.failures == nil {
		env.failures = map[string]int{}
	}
	env.failures[key]++
	n := env.failures[key]
	env.MaxRepeat = max(env.MaxRepeat, n)
	if n >= repeatHintAt {
		return fmt.Sprintf("\n[hint: this exact call has failed %d times with the same result — retrying will not help; change approach, or stop and explain what is blocking you]", n)
	}
	return ""
}
