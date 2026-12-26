package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"mvdan.cc/sh/v3/syntax"

	"github.com/adeotek/moca/internal/llm"
)

const (
	// ShellMaxOutput is the model-facing shell output cap; the full output
	// spills (overflow.go). Exported because the hermetic TUI gate's fixture
	// asserts its runtime marker sits past this cap, so the pager's copy
	// proves the display keeps the runner's pre-truncation capture.
	ShellMaxOutput = 12_000
	shellMaxOutput = ShellMaxOutput
	shellDetailMax = 30_000 // the TUI's expandable detail
)

type shellTool struct{}

func (shellTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Name: "shell", Description: "Run a shell command (bash -c on Unix, PowerShell on Windows). " +
		"Stateless: every call starts in the workdir, so use `cd dir && cmd` within one call. stdin is empty; " +
		"stdout and stderr are merged; output over 12K chars keeps head and tail and saves the full output to a file " +
		"you can read. Commands are checked against an allowlist; some need user approval and some are never allowed. " +
		"Don't use it to read, list or search files (use read, ls, search).",
		Schema: json.RawMessage(`{"type":"object","properties":{` +
			`"command":{"type":"string","description":"The command line"},` +
			`"timeout":{"type":"integer","minimum":1,"maximum":300,"description":"Seconds (default 30)"}},` +
			`"required":["command"],"additionalProperties":false}`)}
}

// uniqueNames deduplicates the classifier's tiers in order: need names
// first, then ask-every-time names, each once. Empty names are dropped (the
// analyser never emits one).
func uniqueNames(tiers ...[]string) []string {
	var out []string
	seen := make(map[string]bool)
	for _, tier := range tiers {
		for _, n := range tier {
			if n == "" || seen[n] {
				continue
			}
			seen[n] = true
			out = append(out, n)
		}
	}
	return out
}

// approve asks ONE question for the whole shell invocation (v0.8.0). The
// classifier still returns the per-segment tiers; the fan-out that used to
// ask once per name lives here, at the tool's approval boundary, so every
// front end (TUI, ACP) answers one question per invocation.
//
// Subject is the deduplicated constituent list (a single name is unchanged);
// Detail is always the untouched original command. Allow-always is offered
// only when there is at least one need name, no ask-every-time constituent
// and every need name is learnable — an ask-every-time name makes the whole
// question session-only, keyed by the exact command line. When it is
// offered, AllowNames carries the need list, so one answer can teach every
// constituent atomically (the TUI persists them in one config write).
func approve(ctx context.Context, env *Env, need, every []string, command string) error {
	names := uniqueNames(need, every)
	if len(names) == 0 {
		return nil
	}
	subject := strings.Join(names, ", ")
	lc, _ := env.Commands.(LearnableCommands)
	canAlways := len(need) > 0 && len(every) == 0
	if canAlways && lc != nil {
		for _, n := range need {
			// A name the checker would ignore (auto mode's unsure `rm`) is
			// not offered allow-always: the answer could never take effect.
			if !lc.Learnable(n) {
				canAlways = false
				break
			}
		}
	}
	q := Question{Kind: "shell", Subject: subject, Detail: command, CanAlways: canAlways,
		// Always the need list: only an AllowAlways/Session answer on an
		// offered question consumes it, but carrying it on every question
		// keeps the contract one shape.
		AllowNames: uniqueNames(need)}
	ans := Deny
	if env.Ask != nil {
		ans = env.Ask(ctx, q)
	}
	slog.Debug("approval", "name", subject, "answer", ans.String())
	switch ans {
	case AllowOnce:
		// runs once: nothing to record
		return nil
	case AllowAlways, AllowSession:
		// T-3: the answer is only offered when the checker will honour it
		// (CanAlways) — a non-conforming asker returning it anyway must not
		// persist a permanent allow the rules ignore.
		//
		// AllowSession learns the names in the checkers' in-memory rules
		// only (Rules.Learn; nothing writes to disk here), so a command
		// approved "for this session" is not asked again — and skips auto
		// mode's classifier call on the next invocation. The `canAlways`
		// guard also keeps the make-safety rule honest: it runs only for a
		// name an allow rule matched.
		if canAlways {
			for _, n := range q.AllowNames {
				env.Commands.Allow(n)
			}
		}
		return nil
	case Deny:
		if canAlways {
			return fmt.Errorf("refused: `%s` is not allowlisted and the user did not approve it; ask the user to allow it or use another approach%s", subject, tmpBinaryRefusalHint(names))
		}
		return fmt.Errorf("refused: `%s` needs explicit user approval for every call and it was not given%s", subject, tmpBinaryRefusalHint(names))
	default:
		// An out-of-range Answer — a non-conforming asker, or a value a
		// future front end sends that this build does not know — must
		// fail closed. The old fixed-size index panicked here (recovered
		// into an error result); falling through the switch would run
		// the command unapproved.
		return fmt.Errorf("refused: `%s` needs explicit user approval and the approval answer was not recognised — ask the user to allow it or use another approach", subject)
	}
}

// tmpBinaryRefusalHint suggests the project's own runner when a refused name
// is an absolute binary path under a temp dir: `go build -o /tmp/x . && /tmp/x`
// fails at the approval ladder, and the generic "use another approach" text
// makes models retry variants instead of running the project's runner.
func tmpBinaryRefusalHint(names []string) string {
	for _, n := range names {
		p := tmpPathSlash(n)
		if !tmpPathAbsolute(p) {
			continue
		}
		for _, dir := range tmpBinDirs() {
			if tmpPathWithin(p, dir) {
				return "; run via the project runner (e.g. go run . / go test) instead of executing a compiled binary under /tmp"
			}
		}
	}
	return ""
}

// tmpPathSlash normalizes separators to forward slashes and cleans . and ..
// segments (a Windows drive prefix is preserved), so a path such as
// /tmp/../usr/bin/foo cannot pass the temp-root check.
func tmpPathSlash(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	drive := ""
	if len(p) >= 2 && ((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) && p[1] == ':' {
		drive, p = p[:2], p[2:]
	}
	if p != "" {
		p = path.Clean(p)
	}
	return drive + p
}

// tmpPathAbsolute reports whether a slash-normalized path is absolute on
// either platform: a leading slash or a Windows drive letter ("C:/…").
func tmpPathAbsolute(p string) bool {
	if strings.HasPrefix(p, "/") {
		return true
	}
	return len(p) >= 3 &&
		((p[0] >= 'A' && p[0] <= 'Z') || (p[0] >= 'a' && p[0] <= 'z')) &&
		p[1] == ':' && p[2] == '/'
}

// tmpPathWithin reports whether p is dir or a descendant of it, comparing
// case-insensitively on a case-folding filesystem (Windows).
func tmpPathWithin(p, dir string) bool {
	p, dir = tmpPathSlash(p), tmpPathSlash(dir)
	if dir == "" {
		return false
	}
	if caseInsensitiveFS {
		p, dir = strings.ToLower(p), strings.ToLower(dir)
	}
	return p == dir || strings.HasPrefix(p, dir+"/")
}

// tmpBinDirs are the temp roots an unallowlisted compiled binary may live
// under (/tmp, /var/tmp, $TMPDIR and the platform's os.TempDir), plus each
// root's symlink-resolved form so macOS's /private/tmp matches /tmp.
func tmpBinDirs() []string {
	seen := map[string]bool{}
	var out []string
	add := func(d string) {
		if d == "" {
			return
		}
		d = tmpPathSlash(d)
		if d == "" {
			return
		}
		key := d
		if caseInsensitiveFS {
			key = strings.ToLower(key)
		}
		if !seen[key] {
			seen[key] = true
			out = append(out, d)
		}
	}
	for _, d := range []string{"/tmp", "/var/tmp", os.TempDir(), os.Getenv("TMPDIR")} {
		if d == "" {
			continue
		}
		add(d)
		if resolved, err := filepath.EvalSymlinks(d); err == nil {
			add(resolved)
		}
	}
	return out
}

// ShellBeforeDispatch is the shell tool's pre-dispatch barrier: it records the
// effect's content-free journal intent and returns an error to refuse
// dispatch. It runs after every policy decision and immediately before the
// process starts, so a refusal here means nothing ran. Tests and the plain
// helper calls pass nil.
type ShellBeforeDispatch func() error

// shellRun is one shell invocation's full record: the ordinary Result plus the
// host facts the journal needs to settle an effect outcome without parsing
// model-facing text.
type shellRun struct {
	Result
	Started  bool // the process actually started
	ExitCode int
	TimedOut bool
	Output   string // the captured output before model-facing truncation
	CtxErr   error  // the parent context's error after the join, if any
	Err      error  // RunShell's error
	// Class names why nothing was dispatched: "invalid_args" (the call never
	// reached policy), "refused" (policy, a guard or the pre-dispatch barrier
	// said no) or "" (the call was admitted; Started says whether the process
	// actually started).
	Class string
}

// settleShell maps the shell tool's host facts to an effect outcome. A
// nonzero exit still COMPLETED: the command ran, and the ordinary result says
// its exit status. Only an effect that started and did not settle is unknown.
func settleShell(rep shellRun) (outcome, cause string) {
	switch {
	case rep.Started:
		if rep.Err == nil && !rep.TimedOut {
			return EffectCompleted, ""
		}
		switch {
		case rep.TimedOut || errors.Is(rep.CtxErr, context.DeadlineExceeded):
			return EffectUnknown, "timeout"
		case errors.Is(rep.CtxErr, context.Canceled):
			return EffectUnknown, "cancelled"
		default:
			return EffectUnknown, "host"
		}
	case rep.Class == "refused":
		return EffectRefused, ""
	default:
		return EffectNotStarted, ""
	}
}

// Run is one direct shell call. A mutating direct call is journaled in every
// mode (P6b): a content-free effect intent is synced after every policy
// decision and immediately before the process exists, and the host's outcome
// after it settles. A journal that could not be opened refuses dispatch —
// never an unjournaled effect — and a refused call writes no journal.
func (shellTool) Run(ctx context.Context, env *Env, input json.RawMessage) Result {
	if env.Journal == nil && !env.JournalRequired {
		return shellTool{}.run(ctx, env, input, nil).Result
	}
	if env.Journal == nil {
		return errorf("refused: the crash journal could not be opened with verified exclusive ownership; the command was not run and nothing changed (%s)", JournalRemedy)
	}
	id, ok := env.nextEffect()
	if !ok {
		return errorf("refused: this call has no persistence identity (no journal-anchored outer tool_use entry), so the command was refused rather than run unrecorded")
	}
	begun := false
	rep := shellTool{}.run(ctx, env, input, func() error {
		if err := env.Journal.BeginLive(); err != nil {
			return fmt.Errorf("the crash journal could not record this command before it ran (%v); the command was not run (%s)", err, journalRefusalRemedy(err))
		}
		if err := env.Journal.EffectIntent(JournalEffect{Seq: id.Seq, Op: "shell"}); err != nil {
			_ = env.Journal.Abort("the command's journal intent could not be recorded")
			return fmt.Errorf("the crash journal could not record this command's intent (%v); the command was not run (%s)", err, JournalRemedy)
		}
		begun = true
		return nil
	})
	if begun {
		outcome, cause := settleShell(rep)
		if err := env.Journal.EffectOutcome(JournalEffect{Seq: id.Seq, Op: "shell"}, outcome, cause); err != nil {
			slog.Debug("shell: effect outcome could not be journaled; a resume reports it unknown", "seq", id.Seq, "err", err)
		}
	}
	return rep.Result
}

// run is the whole ordinary shell tool. before is the journal barrier; a
// caller without a journal passes nil, so the policy ladder, guards, deadlines,
// output handling and verification accounting are the same code for both
// paths.
func (shellTool) run(ctx context.Context, env *Env, input json.RawMessage, before ShellBeforeDispatch) shellRun {
	var a struct {
		Command string `json:"command"`
		Timeout *int   `json:"timeout"`
	}
	if r := decode(input, &a); r != nil {
		return shellRun{Result: *r, Class: "invalid_args"}
	}
	timeout := 30
	if a.Timeout != nil {
		timeout = *a.Timeout
	}
	if timeout < 1 || timeout > 300 {
		return shellRun{Result: errorf("timeout must be 1..300 seconds (got %d; unit is seconds, not milliseconds)", timeout), Class: "invalid_args"}
	}
	if strings.TrimSpace(a.Command) == "" {
		return shellRun{Result: errorf("empty command"), Class: "invalid_args"}
	}
	need, every, unsure, err := env.Commands.Check(a.Command)
	if err != nil {
		slog.Debug("shell refused") // the analyser's reason carries the command text: not logged
		// The skill-dir refusal is the skill guard's shell side: moca's own
		// procedure, which must not arm the hint (H2/H3).
		var ie interface{ Internal() bool }
		if errors.As(err, &ie) && ie.Internal() {
			env.internalRefusal = true
		}
		return shellRun{Result: errorf("refused: %v", err), Class: "refused"}
	}
	// Stateful-file guard (§10): refuse a SQLite open that would consume a
	// sidecar the database engine will delete, unless the run has copied it.
	// Before the approvals: a command that will be refused must not spend the
	// user's attention on a prompt.
	refusal, copies := sqliteSidecarGuard(env, a.Command)
	if refusal != "" {
		env.internalRefusal = true // moca's own guard, not the project's wisdom
		return shellRun{Result: errorf("%s", refusal), Class: "refused"}
	}
	if len(unsure) > 0 {
		// The auto table's unsure tier goes to the classifier first (§7.5):
		// an allow clears the tier, anything else (or no judge) lands in
		// the ask ladder, once, with allow-always offered.
		if env.Judge != nil {
			if ok, _ := env.Judge(ctx, a.Command); ok { // the agent's judge() logs decision/ms/cached
				unsure = nil
			}
		}
		need = append(need, unsure...)
	}
	if err := approve(ctx, env, need, every, a.Command); err != nil {
		return shellRun{Result: errorf("%v", err), Class: "refused"}
	}
	// Everything that can refuse has refused. The journal records its
	// content-free intent here, before the process exists; an error refuses
	// dispatch rather than running an unrecorded effect.
	if before != nil {
		if err := before(); err != nil {
			return shellRun{Result: errorf("refused: %v", err), Class: "refused"}
		}
	}
	out, err := RunShell(ctx, env.Root, env.ShellEnv, a.Command, time.Duration(timeout)*time.Second)
	rep := shellRun{Started: out.Started, ExitCode: out.ExitCode, TimedOut: out.TimedOut,
		Output: out.Output, CtxErr: ctx.Err(), Err: err}
	if err != nil {
		rep.Result = errorf("%v", err)
		return rep
	}
	if out.ExitCode == 0 && !out.TimedOut {
		// Only a copy that actually happened unlocks a later open (§10); a
		// failed cp leaves the refusal in place.
		env.markCopied(copies...)
	}
	maxOut := env.ResultCap(shellMaxOutput)
	// Clean-pass noisy-runner compression (§10): a passing build/install/test
	// run's verbose output is mostly noise; keep a head + tail and a spill
	// pointer when the full pre-truncation output passed every guard. Runs
	// before the generic truncate + spill so a compressed result never spills
	// twice.
	body := ""
	if comp, ok := compressNoisyRunner(env, a.Command, out.Output, out.ExitCode, out.TimedOut); ok {
		body = comp
	} else {
		body = Truncate(out.Output, maxOut)
		if len(out.Output) > maxOut {
			if note, _ := Spill(env, "shell", out.Output); note != "" {
				if body != "" && !strings.HasSuffix(body, "\n") {
					body += "\n"
				}
				body += note + "\n"
			}
		}
	}
	if body != "" && !strings.HasSuffix(body, "\n") {
		body += "\n"
	}
	status := fmt.Sprintf("[exit %d]", out.ExitCode)
	if out.TimedOut {
		status = fmt.Sprintf("[timed out after %ds — process group killed]", timeout)
	}
	hint := ""
	if out.TimedOut {
		hint = shellTimeoutHint(a.Timeout, a.Command)
	}
	short := a.Command
	if len(short) > 60 {
		short = runePrefix(short, 57) + "..."
	}
	if verifies(a.Command) {
		env.Unverified = ""
	}
	// The skill-hint recovery trigger's state (task 6): a failing verifying
	// command, remembered so a later, different green one can arm the hint.
	// A purely mutating command (mkdir/cp/rm/…) exercises no code.
	if out.ExitCode != 0 || out.TimedOut {
		if verifies(a.Command) && !mutatesOnly(a.Command) {
			env.lastFailedVerify = normCommand(a.Command)
		}
	}
	if testRunCommand(a.Command) {
		switch {
		case out.TimedOut: // inconclusive — keep the state
		case env.Edited && !env.TestFailed:
			// The run's own work in progress (it changed files before this
			// red run): the investigation protocol is for failures the run
			// found, and arming it here locks edit out of the fix.
		case testRunFailed(a.Command, out.Output, out.ExitCode, out.TimedOut):
			if !env.TestFailed {
				env.TargetRead = false // a new failure starts the protocol fresh
			}
			env.TestFailed = true
			if !env.TestSeen {
				if f := findTestFile(out.Output); f != "" {
					env.FailingTest = f
				} else if env.FailingTest == "" {
					env.FailingTest = "the failing test file"
				}
			}
		default: // a green run ends the failing state
			env.TestFailed, env.FailingTest, env.TargetRead = false, "", false
		}
	}
	rep.Result = Result{Content: body + status + hint, IsError: out.ExitCode != 0 || out.TimedOut,
		Summary: fmt.Sprintf("%s %s", short, status), Detail: Truncate(out.Output, shellDetailMax)}
	return rep
}

// shellTimeoutHint is the one-line ergonomic hint appended to a timed-out
// shell result: a default-30s timeout points at the timeout argument, and an
// explicit one on a blind long sleep points at waiting on the process instead.
func shellTimeoutHint(timeoutArg *int, command string) string {
	if timeoutArg == nil {
		return "\n[hint: timed out at the default 30s — pass timeout (up to 300) for long builds/tests, or inspect progress incrementally]"
	}
	if hasLongSleep(command) {
		return "\n[hint: avoid blind long sleep loops — wait on the process directly or check bounded progress with short timeouts]"
	}
	return ""
}

// sleepSeconds parses a sleep duration argument (seconds, or s/m/h/d suffix).
func sleepSeconds(w string) (float64, bool) {
	s := strings.ToLower(strings.TrimSpace(w))
	mult := 1.0
	switch {
	case strings.HasSuffix(s, "ms"):
		return 0, false
	case strings.HasSuffix(s, "s"):
		s = strings.TrimSuffix(s, "s")
	case strings.HasSuffix(s, "m"):
		s, mult = strings.TrimSuffix(s, "m"), 60
	case strings.HasSuffix(s, "h"):
		s, mult = strings.TrimSuffix(s, "h"), 3600
	case strings.HasSuffix(s, "d"):
		s, mult = strings.TrimSuffix(s, "d"), 86400
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 {
		return 0, false
	}
	return v * mult, true
}

// hasLongSleep reports whether the command runs a sleep of at least 30s in
// any simple command (parsed with the shell AST, literal words only: a
// dynamic argument is not guessed at).
func hasLongSleep(command string) bool {
	f, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil {
		return false
	}
	found := false
	syntax.Walk(f, func(n syntax.Node) bool {
		if found {
			return false
		}
		call, ok := n.(*syntax.CallExpr)
		if !ok || len(call.Args) == 0 {
			return true
		}
		words := make([]string, len(call.Args))
		for i, a := range call.Args {
			gw := guardWordOf(a)
			if !gw.literal {
				return true
			}
			words[i] = gw.lit
		}
		i := 0
		for i < len(words) {
			w := words[i]
			if strings.Contains(w, "=") {
				i++
				continue
			}
			switch strings.ToLower(strings.TrimSuffix(filepath.Base(w), ".exe")) {
			case "time":
				i++
				for i < len(words) && strings.HasPrefix(words[i], "-") {
					i++
				}
				continue
			case "env":
				i++
				for i < len(words) && (strings.HasPrefix(words[i], "-") || strings.Contains(words[i], "=")) {
					switch words[i] {
					case "-u", "--unset", "-C", "--chdir", "-S", "--split-string":
						i += 2 // option with a value
					default:
						i++
					}
				}
				continue
			case "nice":
				i++
				for i < len(words) && strings.HasPrefix(words[i], "-") {
					if words[i] == "-n" || words[i] == "--adjustment" {
						i += 2
						continue
					}
					i++
				}
				continue
			case "sudo":
				i++
				for i < len(words) && strings.HasPrefix(words[i], "-") {
					switch words[i] {
					case "-u", "-g", "-C", "-h", "-p", "-t", "-r":
						i += 2 // option with a value
					default:
						i++
					}
				}
				continue
			}
			break
		}
		if i >= len(words) {
			return true
		}
		target := strings.ToLower(strings.TrimSuffix(filepath.Base(words[i]), ".exe"))
		if target != "sleep" && target != "start-sleep" {
			return true
		}
		args := words[i+1:]
		if target == "start-sleep" {
			// PowerShell's Start-Sleep takes a unit flag: -Milliseconds 500 is
			// 500 ms, not 500 seconds; only -Seconds/-Duration values are
			// seconds, and -Milliseconds values are divided by 1000 (L-5).
			for j := 0; j < len(args) && !found; j++ {
				a := strings.ToLower(args[j])
				if !strings.HasPrefix(a, "-") {
					if sec, ok := sleepSeconds(args[j]); ok && sec >= 30 {
						found = true
					}
					continue
				}
				name, val := strings.TrimLeft(a, "-"), ""
				if k := strings.IndexAny(name, ":="); k >= 0 {
					name, val = name[:k], name[k+1:]
				}
				switch {
				case name == "":
				case name == "ms" || strings.HasPrefix("milliseconds", name):
					if val == "" && j+1 < len(args) {
						j++
						val = args[j]
					}
					if v, err := strconv.ParseFloat(strings.TrimSpace(val), 64); err == nil && v >= 30_000 {
						found = true
					}
				case strings.HasPrefix("seconds", name), strings.HasPrefix("duration", name):
					if val == "" && j+1 < len(args) {
						j++
						val = args[j]
					}
					if sec, ok := sleepSeconds(val); ok && sec >= 30 {
						found = true
					}
				}
			}
		} else {
			for _, arg := range args {
				if strings.HasPrefix(arg, "-") {
					continue
				}
				if sec, ok := sleepSeconds(arg); ok && sec >= 30 {
					found = true
					break
				}
			}
		}
		return !found
	})
	return found
}

// noisyRunnerCap is the clean-pass compression threshold: output above it from
// a passing noisy runner collapses to a head + tail + spill pointer (§10).
const (
	noisyRunnerCap  = 4_000
	noisyRunnerHead = 500
	noisyRunnerTail = 3_500
)

// noisyBuildCmds are the build/install/test runner prefixes whose passing
// output is noisy enough to compress (the test runners come from testRunners).
var noisyBuildCmds = []string{
	"go build", "go vet", "cargo build", "cargo check", "npm install", "npm ci",
	"pnpm install", "yarn install", "pip install", "uv sync", "make",
	"docker build", "mvn", "gradle",
}

// compressNoisyRunner compresses a passing noisy runner's output to a 500-byte
// head + 3,500-byte tail on rune boundaries with a spill pointer (§10). It
// fails safe (returns false) on any failure signal: non-zero exit, timeout, a
// failing test run, an error marker in the full output, an unparseable/unknown
// final command, an rtk-prefixed command (already compressed) or no spill.
func compressNoisyRunner(env *Env, command, output string, exit int, timedOut bool) (string, bool) {
	if exit != 0 || timedOut || len(output) <= noisyRunnerCap {
		return "", false
	}
	if testRunFailed(command, output, exit, timedOut) {
		return "", false
	}
	if strings.HasPrefix(output, "FAIL") || strings.Contains(output, "\nFAIL") || strings.Contains(output, "panic:") ||
		strings.Contains(output, "ERROR:") || strings.Contains(output, "error[E") {
		return "", false
	}
	if !isNoisyRunnerFinalCmd(command) {
		return "", false
	}
	note, err := Spill(env, "shell", output)
	if err != nil || note == "" {
		return "", false
	}
	path := spillPathOf(note)
	if path == "" {
		return "", false
	}
	head := prefixRunesBytes(output, noisyRunnerHead)
	// Format the middle notice before sizing the tail: both the cap math and
	// the savings check must count its real length (a deep spill dir makes it
	// longer than any fixed reserve), and an output barely over the threshold
	// must never expand (L-4).
	notice := func(omitted int) string {
		return fmt.Sprintf("\n[… %d bytes of passing command output omitted; full output saved to %s …]\n", omitted, path)
	}
	// omitted can never exceed len(output), so this reservation is an upper
	// bound on the real notice's length.
	worstNotice := len(notice(len(output)))
	tailLen := min(noisyRunnerTail, len(output)-len(head)-worstNotice-1)
	// The model-facing result cap may be scaled down by the compact profile
	// (Env.ResultCap): keep the head, notice and tail inside the cap.
	if maxOut := env.ResultCap(shellMaxOutput); maxOut < shellMaxOutput {
		tailLen = min(tailLen, maxOut-len(head)-worstNotice)
	}
	if tailLen < 0 {
		tailLen = 0
	}
	tail := suffixRunesBytes(output, tailLen)
	omitted := len(output) - len(head) - len(tail)
	if omitted <= 0 {
		return "", false
	}
	mid := notice(omitted)
	if len(head)+len(mid)+len(tail) >= len(output) {
		return "", false
	}
	return head + mid + tail, true
}

// spillPathOf extracts the saved file path from a tools.Spill note.
func spillPathOf(note string) string {
	const marker = "saved to "
	i := strings.Index(note, marker)
	if i < 0 {
		return ""
	}
	p := note[i+len(marker):]
	if j := strings.Index(p, " — "); j >= 0 {
		p = p[:j]
	}
	return strings.TrimSpace(p)
}

func prefixRunesBytes(s string, n int) string {
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

func suffixRunesBytes(s string, n int) string {
	if n >= len(s) {
		return s
	}
	i := len(s) - n
	for i < len(s) && !utf8.RuneStart(s[i]) {
		i++
	}
	return s[i:]
}

// isNoisyRunnerFinalCmd reports whether the command's LAST simple command is a
// noisy runner (a test runner or a known build/install command), unwrapping
// pipelines and &&/|| to their right-hand side and env/time/nice/timeout/
// command wrappers. Every earlier statement (and the left side of a &&/||/|
// chain) must be a plain setup command (cd/export/unset/assignment): an
// arbitrary earlier command's stdout is captured too and must not be
// compressed into the runner's head+tail (L-4). A parse error or any dynamic
// word fails closed (false); an rtk-prefixed command is already compressed by
// rtk and returns false.
func isNoisyRunnerFinalCmd(command string) bool {
	f, err := syntax.NewParser().Parse(strings.NewReader(command), "")
	if err != nil || len(f.Stmts) == 0 {
		return false
	}
	for _, st := range f.Stmts[:len(f.Stmts)-1] {
		if !setupOnlyStmt(st) {
			return false
		}
	}
	call := noisyRunnerCall(f.Stmts[len(f.Stmts)-1])
	if call == nil || len(call.Args) == 0 {
		return false
	}
	words := make([]string, 0, len(call.Args))
	for _, w := range call.Args {
		gw := guardWordOf(w)
		if !gw.literal {
			return false
		}
		words = append(words, gw.lit)
	}
	// Skip leading wrappers with their options/values.
	for len(words) > 0 {
		switch words[0] {
		case "env":
			words = words[1:]
			for len(words) > 0 && (strings.HasPrefix(words[0], "-") || strings.Contains(words[0], "=")) {
				words = words[1:]
			}
		case "time":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				words = words[1:]
			}
		case "nice":
			words = words[1:]
			if len(words) >= 2 && words[0] == "-n" {
				words = words[2:]
			} else {
				for len(words) > 0 && strings.HasPrefix(words[0], "-") {
					words = words[1:]
				}
			}
		case "timeout":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				if words[0] == "-k" || words[0] == "-s" {
					if len(words) >= 2 {
						words = words[2:]
						continue
					}
					return false
				}
				words = words[1:]
			}
			if len(words) == 0 {
				return false
			}
			words = words[1:] // the duration
		case "command":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				words = words[1:]
			}
		default:
			goto done
		}
	}
done:
	if len(words) == 0 || filepath.Base(words[0]) == "rtk" {
		return false
	}
	joined := strings.ToLower(strings.Join(words, " "))
	for _, r := range testRunners {
		if r == "rtk test" {
			continue
		}
		if joined == r || strings.HasPrefix(joined, r+" ") {
			return true
		}
	}
	for _, pat := range noisyBuildCmds {
		if joined == pat || strings.HasPrefix(joined, pat+" ") {
			return true
		}
	}
	return false
}

// noisyRunnerCall returns the final simple command of a statement, following
// pipelines and &&/|| to their right-hand side and unwrapping a time clause,
// only when every earlier simple command in the chain is a plain setup command
// (so the captured output belongs to the runner alone, L-4).
func noisyRunnerCall(st *syntax.Stmt) *syntax.CallExpr {
	if st == nil {
		return nil
	}
	switch c := st.Cmd.(type) {
	case *syntax.CallExpr:
		return c
	case *syntax.BinaryCmd:
		if !setupOnlyStmt(c.X) {
			return nil
		}
		return noisyRunnerCall(c.Y)
	case *syntax.TimeClause:
		return noisyRunnerCall(c.Stmt)
	}
	return nil
}

// setupOnlyStmt reports whether st (and every command chained with it) is a
// plain setup command: cd/export/unset or a bare variable assignment.
func setupOnlyStmt(st *syntax.Stmt) bool {
	if st == nil {
		return false
	}
	switch c := st.Cmd.(type) {
	case *syntax.CallExpr:
		if len(c.Args) == 0 {
			return len(c.Assigns) > 0
		}
		w := guardWordOf(c.Args[0])
		if !w.literal {
			return false
		}
		switch filepath.Base(w.lit) {
		case "cd", "export", "unset":
			return true
		}
		return false
	case *syntax.DeclClause:
		// `export FOO=1` parses as a declaration clause, not a call.
		return c.Variant != nil && c.Variant.Value == "export"
	case *syntax.BinaryCmd:
		return setupOnlyStmt(c.X) && setupOnlyStmt(c.Y)
	}
	return false
}

// testRunners identify a test run from its command line (case-insensitive).
var testRunners = []string{"go test", "pytest", "python -m unittest",
	"python3 -m unittest", "cargo test", "dotnet test", "npm test", "npm run test",
	"yarn test", "pnpm test", "bun test", "jest", "vitest", "rspec", "phpunit", "mvn test", "gradle test",
	"make test", "rtk test"}

// testRunCommand reports whether the command line runs tests.
func testRunCommand(command string) bool {
	lc := strings.ToLower(command)
	for _, m := range testRunners {
		if strings.Contains(lc, m) {
			return true
		}
	}
	return false
}

// testRunFailed reports a failing test run: a runner marker in the command
// and a failure signal (exit != 0, or `fail` in the output — piped runs mask
// the exit code).
func testRunFailed(command, output string, exit int, timedOut bool) bool {
	return !timedOut && testRunCommand(command) &&
		(exit != 0 || strings.Contains(strings.ToLower(output), "fail"))
}

// testFileRe matches a path-like token that may name a test file in any
// runner's output (Go, pytest, Jest/Vitest, RSpec, JUnit, dotnet, PHPUnit,
// Cargo); isTestPath is the final word on whether the token counts.
var testFileRe = regexp.MustCompile(`[A-Za-z0-9_.\-]+(?:[/\\][A-Za-z0-9_.\-]+)*\.(?:go|py|js|ts|jsx|tsx|mjs|cjs|rb|java|cs|php|rs)`)

// findTestFile returns the first file named in test output that isTestPath
// recognizes ("calc_test.go:17: ...", "FAILED tests/test_calc.py::test_add",
// "src/a.test.ts:12:5", "CalculatorTest.java:12", "CalculatorTests.cs(12,5)").
func findTestFile(output string) string {
	for _, tok := range testFileRe.FindAllString(output, -1) {
		if isTestPath(tok) {
			return tok
		}
	}
	return ""
}
