package acp

// codemode.go renders the ACP codemode card's text from the host-observed
// display record and the model-facing result envelope.
//
// The card is the only place an editor's user sees what a program did, and the
// raw result JSON did not serve that: the envelope leads with the program's
// value (the shell output, for the common `return r`), the whole content is
// head-capped at 8 KiB, and a shell program's command is not in the result at
// all — it exists only in the tool call's rawInput program, which the client
// does not render in the card. The receipt puts every operation's header,
// command and arguments first, then the outputs, the staged-file outcomes and
// the program's own return, with the outer failure or stop facts leading when
// the envelope carries them. A call with no display record (a replayed
// session, or a result the collector never saw) keeps the raw JSON content.
//
// Every fact is the record's own — dispatched and settled by the host, already
// redacted and capped by its producer (internal/tools/codemode_display.go).
// This file adds no second redaction policy.

import (
	"fmt"
	"strings"

	"github.com/adeotek/moca/internal/tools"
)

// codemodeReceipt renders one codemode call's card text. It returns "" only
// when there is nothing to say — an empty record with no readable envelope
// facts — and the caller then falls back to the raw result content.
func codemodeReceipt(rec *tools.CodemodeDisplay, content string) string {
	if rec == nil {
		return ""
	}
	var sections []string
	env, haveEnv := tools.ParseCodemodeEnvelope(content)
	if haveEnv {
		switch env.Status {
		case "failed", "unserializable":
			if facts := tools.CodemodeFailureFacts(content); facts != "" {
				sections = append(sections, facts)
			}
		case "stopped":
			if facts := codemodeStoppedFacts(env, rec.Stop); facts != "" {
				sections = append(sections, facts)
			}
		}
	}
	// Commands first: every operation's header, command/arguments and settle
	// facts are emitted before any output, so a long output cannot push a
	// later command out of the head-capped content.
	if cmds := codemodeOpsBlock(rec.Ops); cmds != "" {
		sections = append(sections, cmds)
	}
	if outs := codemodeOutputsBlock(rec.Ops); outs != "" {
		sections = append(sections, outs)
	}
	if len(rec.Files) > 0 {
		sections = append(sections, tools.CodemodeFilesBlock(rec.Files))
	}
	if haveEnv {
		if ret := tools.CodemodeProgramReturn(content); ret != "" {
			sections = append(sections, ret)
		}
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
// the numbered header line, the complete submitted command line (or the
// supplied arguments), cwd, timeout, exit code and the settle cause, plus the
// refusal reason of an operation that did not complete. Outputs and completed
// replies are deferred to codemodeOutputsBlock.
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
		// Text, never parsed: a capped argument copy is no longer JSON.
		lines = append(lines, "args: "+string(op.Args))
	}
	if op.Outcome != "completed" && op.Reply != "" {
		lines = append(lines, "reason: "+op.Reply)
	}
	return strings.Join(lines, "\n")
}

// codemodeOutputsBlock renders the captured output of every completed shell
// operation and the reply of every completed non-shell operation, numbered by
// the operation they belong to. It follows the commands block, so the content
// cap cuts outputs, never a command line.
func codemodeOutputsBlock(ops []tools.DisplayOp) string {
	var parts []string
	for i, op := range ops {
		if op.Outcome != "completed" {
			continue
		}
		if out := strings.TrimRight(op.Output, "\n"); out != "" {
			parts = append(parts, fmt.Sprintf("output #%d:\n%s", i+1, out))
		}
		if rep := strings.TrimRight(op.Reply, "\n"); rep != "" {
			parts = append(parts, fmt.Sprintf("reply #%d:\n%s", i+1, rep))
		}
	}
	return strings.Join(parts, "\n\n")
}
