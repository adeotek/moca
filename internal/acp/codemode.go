package acp

// codemode.go renders the ACP codemode card's text from the host-observed
// display record and the model-facing result envelope.
//
// The card is the only place an editor's user sees what a program did, and the
// raw result JSON did not serve that: the envelope used to lead with the
// program's value (the shell output, for the common `return r`), the whole
// content is head-capped at 8 KiB, and a shell program's command is not in the
// result at all — it exists only in the tool call's rawInput program, which
// the client does not render in the card. The receipt puts every operation's
// header and command first, then the staged-file outcome rows, then the
// outputs (large per-op arguments and reasons, shell outputs, replies), the
// staged-file diffs and the program's own return, with the outer failure or
// stop facts leading when the envelope carries them. A call with no display
// record (a replayed session, or a result the collector never saw) keeps the
// raw JSON content.
//
// Every fact is the record's own — dispatched and settled by the host, already
// redacted and capped by its producer (internal/tools/codemode_display.go).
// This file adds no second redaction policy.

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/tools"
)

// opHeadFieldCap bounds the inline args:/reason: preview in the commands
// block. A longer field is deferred whole to the outputs block (args #n: /
// reason #n:), so one huge argument or reply can never push a later command
// past the head cap.
const opHeadFieldCap = 256

// codemodeReceipt renders one codemode call's card text. It returns "" only
// when there is nothing to say — an empty record with no readable envelope
// facts — and the caller then falls back to the raw result content.
func codemodeReceipt(rec *tools.CodemodeDisplay, content string, isError bool) string {
	if rec == nil {
		return ""
	}
	var sections []string
	env, haveEnv := tools.ParseCodemodeEnvelope(content)
	if haveEnv {
		switch env.Status {
		case "failed", "unserializable":
			if facts := env.FailureFacts(); facts != "" {
				sections = append(sections, facts)
			}
		case "stopped":
			if facts := codemodeStoppedFacts(env, rec.Stop); facts != "" {
				sections = append(sections, facts)
			}
		}
	} else {
		// A failed call whose result never became a readable envelope — a
		// recovered panic, a marshal failure — still owes the card its own
		// leading facts: the outer error or stop must not vanish behind the
		// operations that happened to be recorded.
		if rec.Stop != "" {
			if facts := codemodeStoppedFacts(tools.CodemodeEnvelope{}, rec.Stop); facts != "" {
				sections = append(sections, facts)
			}
		}
		if isError {
			if msg := strings.TrimSpace(content); msg != "" {
				sections = append(sections, "failure:\nmessage: "+msg)
			}
		}
	}
	// Commands first: every operation's header, command/arguments preview and
	// settle facts are emitted before any output, so a long output cannot push
	// a later command out of the head-capped content.
	if cmds := codemodeOpsBlock(rec.Ops); cmds != "" {
		sections = append(sections, cmds)
	}
	// Staged-file outcome rows come before the outputs for the same reason:
	// the stage lane's bulk reads carry large replies, and which files
	// changed is the outcome the user opened the card for. The diffs follow
	// the outputs so one large diff cannot hide a later file's row.
	if files := tools.CodemodeFilesSummary(rec.Files); files != "" {
		sections = append(sections, files)
	}
	if outs := codemodeOutputsBlock(rec.Ops); outs != "" {
		sections = append(sections, outs)
	}
	if diffs := tools.CodemodeFilesDiffs(rec.Files); diffs != "" {
		sections = append(sections, diffs)
	}
	if haveEnv {
		if ret := env.ProgramReturn(); ret != "" {
			sections = append(sections, ret)
		}
	}
	if len(sections) == 0 && haveEnv && env.Status == "" {
		// A live program that dispatched nothing and returned null: the card
		// still says the call computed locally instead of falling back to the
		// raw envelope JSON.
		return "computed locally (0 host calls)"
	}
	return strings.Join(sections, "\n\n")
}

// codemodeStoppedFacts is the leading section of a call the admission barrier
// stopped: the cause (the envelope's own stop, else the record's) with the
// envelope's class and message. The TUI names the stop in the pager title; the
// ACP card has no such title, so the facts have to say it.
func codemodeStoppedFacts(env tools.CodemodeEnvelope, recStop string) string {
	cause := env.Stop
	if cause == "" {
		cause = recStop
	}
	head := "stopped:"
	if cause != "" {
		head = "stopped (" + cause + "):"
	}
	lines := []string{head}
	if env.Class != "" {
		lines = append(lines, "class: "+env.Class)
	}
	if env.Message != "" {
		lines = append(lines, "message: "+env.Message)
	}
	return strings.Join(lines, "\n")
}

// codemodeOpsBlock renders every operation's invocation in dispatch order:
// the numbered header line, the complete submitted command line (or a
// single-line preview of the supplied arguments), cwd, timeout, exit code and
// the settle cause, plus a preview of the refusal reason of an operation that
// did not complete. Outputs, completed replies and the full copy of any
// truncated argument or reason are deferred to codemodeOutputsBlock.
func codemodeOpsBlock(ops []tools.DisplayOp) string {
	var blocks []string
	for i, op := range ops {
		blocks = append(blocks, codemodeOpHead(i+1, op))
	}
	return strings.Join(blocks, "\n")
}

// codemodeOpHead is one operation's invocation block. It mirrors the TUI
// pager's block fields (codemodeOpBlock) without the output and reply bodies.
func codemodeOpHead(n int, op tools.DisplayOp) string {
	kind := op.Kind
	if kind == "" {
		kind = "operation"
	}
	lines := []string{fmt.Sprintf("#%d · %s · %s · %dms", n, kind, tools.CodemodeOutcomeWord(op.Outcome), op.Elapsed.Milliseconds())}
	if op.Kind == "shell" || op.Command != "" {
		if cmd := op.Command; cmd != "" {
			lines = append(lines, "command: "+cmd)
		} else if op.Target != "" {
			lines = append(lines, "command: "+op.Target)
		}
		if op.Cwd != "" {
			lines = append(lines, "cwd: "+op.Cwd)
		}
		if op.Timeout > 0 {
			lines = append(lines, "timeout: "+op.Timeout.String())
		}
	}
	if op.Exit != nil && (op.Outcome == "completed" || op.Outcome == "outcome_unknown") {
		lines = append(lines, fmt.Sprintf("exit: %d", *op.Exit))
	}
	if op.Cause != "" {
		lines = append(lines, "cause: "+op.Cause)
	}
	if len(op.Args) > 0 {
		// Text, never parsed: a capped argument copy is no longer JSON. Only
		// a compact preview is inline; the full copy is deferred to outputs.
		p, _ := fieldPreview(string(op.Args), opHeadFieldCap)
		lines = append(lines, "args: "+p)
	}
	if op.Outcome != "completed" && op.Reply != "" {
		if op.Kind == "shell" && op.Output != "" {
			// A timed-out command's reply is its whole captured output plus
			// the status line: keep the status inline, the body goes to
			// outputs as a partial output.
			lines = append(lines, "reason: "+lastLinePreview(op.Reply, opHeadFieldCap))
		} else {
			p, _ := fieldPreview(op.Reply, opHeadFieldCap)
			lines = append(lines, "reason: "+p)
		}
	}
	return strings.Join(lines, "\n")
}

// codemodeOutputsBlock renders, after the commands and the file outcome rows,
// everything that can be large: the captured output of every completed shell
// operation, the reply of every completed non-shell operation, the partial
// output of a shell operation whose settle is unknown, and the full copy of
// any argument or refusal reason the commands block previewed. Entries are
// numbered by the operation they belong to, so a long body is where the
// content cap cuts — never a command line or a file row.
func codemodeOutputsBlock(ops []tools.DisplayOp) string {
	var parts []string
	for i, op := range ops {
		n := i + 1
		if op.Outcome == "completed" {
			if out := strings.TrimRight(op.Output, "\n"); out != "" {
				parts = append(parts, fmt.Sprintf("output #%d:\n%s", n, out))
			}
			if rep := strings.TrimRight(op.Reply, "\n"); rep != "" {
				parts = append(parts, fmt.Sprintf("reply #%d:\n%s", n, rep))
			}
		} else {
			shellPartial := op.Kind == "shell" && op.Output != ""
			if shellPartial {
				if out := strings.TrimRight(op.Output, "\n"); out != "" {
					parts = append(parts, fmt.Sprintf("output #%d (partial):\n%s", n, out))
				}
			}
			// For an unknown-outcome shell op the reply is the output plus
			// its status line (previewed inline): the partial output above
			// already carries the body.
			if rep := strings.TrimRight(op.Reply, "\n"); rep != "" && !shellPartial {
				if _, cut := fieldPreview(op.Reply, opHeadFieldCap); cut {
					parts = append(parts, fmt.Sprintf("reason #%d:\n%s", n, rep))
				}
			}
		}
		if len(op.Args) > 0 {
			if _, cut := fieldPreview(string(op.Args), opHeadFieldCap); cut {
				parts = append(parts, fmt.Sprintf("args #%d:\n%s", n, string(op.Args)))
			}
		}
	}
	return strings.Join(parts, "\n\n")
}

// fieldPreview shortens s to one line of at most max bytes (cut on a rune
// boundary) and reports whether anything was dropped.
func fieldPreview(s string, max int) (string, bool) {
	short := false
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
		short = true
	}
	if len(s) > max {
		cut := max
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut]
		short = true
	}
	if short {
		return s + "…", true
	}
	return s, false
}

// lastLinePreview is the last non-empty line of s as a bounded single-line
// preview.
func lastLinePreview(s string, max int) string {
	lines := strings.Split(strings.TrimRight(s, "\r\n"), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if l := strings.TrimSpace(lines[i]); l != "" {
			p, _ := fieldPreview(l, max)
			return p
		}
	}
	return ""
}
