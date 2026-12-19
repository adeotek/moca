package tui

// Replaying a resumed session into the scrollback: the last few exchanges,
// rendered through the same paths as live output (user bands, markdown
// responses, numbered tool and thinking items), so picking a conversation up
// again starts with a view of where it stood instead of one summary line.

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// replayTurns is how many user turns a resume shows.
const replayTurns = 3

// isUserTurn: a user message that carries text (not only tool results).
func isUserTurn(msg llm.Message) bool {
	if msg.Role != llm.RoleUser {
		return false
	}
	for _, b := range msg.Content {
		if b.Type == llm.BlockText {
			return true
		}
	}
	return false
}

// firstLine is a one-line rendering of a nudge for the replay header.
func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	if len(s) > 120 {
		s = s[:117] + "…"
	}
	return s
}

// replay prints the last `turns` user turns of msgs.
func (m *model) replay(msgs []llm.Message, turns int, nudges map[string]string) tea.Cmd {
	var starts []int
	for i, msg := range msgs {
		if isUserTurn(msg) && !strings.HasPrefix(strings.TrimSpace(llm.TextOf(msg)), session.SummaryPrefix) {
			starts = append(starts, i)
		}
	}
	from := 0
	var cmds []tea.Cmd
	if len(starts) > turns {
		from = starts[len(starts)-turns]
		cmds = append(cmds, m.printlnMuted(fmt.Sprintf("… %d earlier %s not shown — the session file has them", len(starts)-turns, plural(len(starts)-turns, "turn"))))
	}
	// Results pair with their own call by protocol adjacency: a tool use is
	// answered by the tool-result blocks of the immediately following message,
	// in block order (a provider may reuse a call ID, F4). A per-ID queue over
	// the whole window would let an unanswered use consume the next
	// occurrence's result — the crash/resume path appends its synthetic stub
	// at the transcript tail, after a later turn's real result — so the window
	// is the following message alone: a use with no result never borrows
	// another turn's.
	window := msgs[from:]
	for i, msg := range window {
		switch msg.Role {
		case llm.RoleUser:
			if !isUserTurn(msg) {
				continue // tool results: shown with their calls
			}
			text := strings.TrimSpace(llm.TextOf(msg))
			if strings.HasPrefix(text, session.SummaryPrefix) {
				cmds = append(cmds, m.printlnMuted("⋯ earlier conversation was summarized"))
				continue
			}
			// A nudge is moca's own text, not the user's (P3.8): show it as
			// what it was instead of attributing it to the person. A goal
			// continuation is a host round marker, named as such.
			if kind, ok := nudges[text]; ok {
				label := kind + " nudge"
				if strings.HasPrefix(kind, "goal_") {
					label = "goal continuation"
				}
				cmds = append(cmds, m.printlnMuted(fmt.Sprintf("· moca's %s (not sent by you): %s", label, firstLine(text))))
				continue
			}
			cmds = append(cmds, m.printlnUser(userMarker+text))
		case llm.RoleAssistant:
			// The following message's tool results, each usable once and in
			// block order: a reused ID's next occurrence is a later use's
			// result, never this use's.
			var pending []llm.ToolResult
			var taken []bool
			if i+1 < len(window) {
				for _, b := range window[i+1].Content {
					if b.Type == llm.BlockToolResult && b.ToolResult != nil {
						pending = append(pending, *b.ToolResult)
						taken = append(taken, false)
					}
				}
			}
			take := func(id string) (llm.ToolResult, bool) {
				for j := range pending {
					if !taken[j] && pending[j].CallID == id {
						taken[j] = true
						return pending[j], true
					}
				}
				return llm.ToolResult{}, false
			}
			for _, b := range msg.Content {
				switch b.Type {
				case llm.BlockThinking:
					if strings.TrimSpace(b.Text) != "" {
						it := m.items.AddThinking(b.Text, 0)
						cmds = append(cmds, m.printItem(it.Line+thinkingHint, false))
					}
				case llm.BlockText:
					if strings.TrimSpace(b.Text) != "" {
						cmds = append(cmds, m.printlnResponse(b.Text))
					}
				case llm.BlockToolUse:
					if b.ToolCall == nil {
						continue
					}
					r, _ := take(b.ToolCall.ID)
					res := tools.Result{Content: r.Content, IsError: r.IsError, Summary: toolArgSummary(*b.ToolCall)}
					if b.ToolCall.Name == "codemode" {
						// No display record survives a session: the stored envelope
						// is the receipt's only source, and the row says so rather
						// than inventing commands (V4-2, V3-12).
						res.Summary = codemodeReceiptRow(r.Content)
						res.Detail = codemodeReceiptBody(r.Content)
					}
					it := m.items.AddTool(*b.ToolCall, res, m.width)
					cmds = append(cmds, m.printItem(it.Line, r.IsError))
				}
			}
			m.md = mdState{}
		}
	}
	return tea.Sequence(cmds...)
}

// sessionsDir is where session files live.
func sessionsDir() string { return filepath.Join(config.DataDir(), "sessions") }

// otherSessions lists this directory's stored sessions except the open one.
func (m *model) otherSessions() []session.Info {
	cur := ""
	if m.agent != nil {
		cur = m.agent.Session().ID8()
	}
	return session.List(sessionsDir(), m.opts.Start.Workdir, cur, 20)
}

// sessionHint is the dropdown/picker description of a session: age and the
// first thing the user said.
func sessionHint(s session.Info) string {
	return fmtAge(time.Since(s.Modified)) + " · " + s.Preview
}

// fmtAge renders how long ago: 5m · 3h · 2d · 6w.
func fmtAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	case d < 14*24*time.Hour:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
	return fmt.Sprintf("%dw ago", int(d.Hours()/24/7))
}

// lastAssistantText is the last non-empty assistant answer in a session's
// history — what /copy copies after a resume. It scans the whole history, not
// the replayed window: the display cutoff (replayTurns) must not change what
// the clipboard holds.
func lastAssistantText(msgs []llm.Message) string {
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Role != llm.RoleAssistant {
			continue
		}
		if t := llm.TextOf(msgs[i]); strings.TrimSpace(t) != "" {
			return t
		}
	}
	return ""
}

// runResume is `/resume [id8]`: with an id, resume that session; without,
// pick one of this directory's other sessions.
func (m *model) runResume(args string) tea.Cmd {
	if cmd, refused := m.refuseRunning(); refused {
		return cmd
	}
	if id := strings.TrimSpace(args); id == "last" {
		// The newest of this directory's sessions is usually the open one:
		// `last` here is the newest other one.
		list := m.otherSessions()
		if len(list) == 0 {
			return m.printlnMuted("no other sessions for this directory")
		}
		return m.resumeSession(list[0].Path)
	} else if id != "" {
		path, err := session.Find(sessionsDir(), id, m.opts.Start.Workdir)
		if err != nil {
			return m.printlnError("error: " + err.Error())
		}
		// Like the picker, only this directory's sessions: the agent would
		// move to the other workdir while `!`, @mentions and the trust
		// decision stay with this one.
		if !session.InWorkdir(path, m.opts.Start.Workdir) {
			return m.printlnError("error: session " + id + " belongs to another directory — run moca --resume " + id + " from there")
		}
		return m.resumeSession(path)
	}
	list := m.otherSessions()
	if len(list) == 0 {
		return m.printlnMuted("no other sessions for this directory")
	}
	p := &pickState{title: "resume which session?", cancelNote: "resume cancelled", onChoose: m.resumeSession}
	for _, s := range list {
		p.items = append(p.items, pickItem{key: s.Path, label: s.ID8 + "  " + sessionHint(s)})
	}
	m.openPicker(p)
	return nil
}

// resumeSession swaps the running session for a stored one. The replacement
// is opened first so a failure leaves the current session untouched; the
// stored model/effort win (as with --resume).
func (m *model) resumeSession(path string) tea.Cmd {
	opts := m.start
	opts.Model, opts.Effort = "", ""
	if m.agent != nil && strings.HasSuffix(strings.TrimSuffix(path, ".jsonl"), m.agent.Session().ID8()) {
		return m.printlnMuted("that is the current session")
	}
	a, err := agent.Resume(opts, path)
	if err != nil {
		return m.printlnError("error: " + err.Error())
	}
	if m.agent != nil {
		m.agent.Close()
	}
	m.agent = a
	m.items.Reset()
	m.live.Reset()
	m.thinking.Reset()
	m.md = mdState{}
	m.sessionUsed = true
	// /copy follows the resumed session, not the one it replaced (Task 5
	// row 3; the Resumed event seeds the same value — this path is what makes
	// it hold even when events are not wired, as in tests).
	m.lastAssistant = lastAssistantText(a.History())
	// A clipboard read started in the session being replaced must not land,
	// the empty-list notes belong to the session they were shown in, and a
	// model refresh held for an alt-screen close is dropped with the session
	// that asked for it (Task 5 row 2).
	m.pasteGen++
	m.emptyHints = nil
	m.pendingModels = nil
	m.status.Transient = ""
	m.refreshStatus()
	// The Resumed event (through the pipe) prints the header and the replay.
	return m.branchCmd()
}

// codemodeReceiptBody renders a replayed codemode call from the stored
// model-facing envelope: the receipt's own facts — status, counts, the live
// effect ledger, confirmed paths and duration — plus the not-saved notice.
//
// Two stored shapes are not envelopes. A crash-recovered call's content is the
// journal's own plain-text receipt, which is the ONLY durable fact about that
// call ("an effect may have run; check it before continuing") — it is paged as
// written under its own heading, because dropping it to "details unavailable"
// would remove the safety sentence exactly when a person needs it. A
// receipt-shaped payload this build cannot read (malformed, or an older
// version) still says only that the details are unavailable: nothing here may
// reconstruct a command from JS.
func codemodeReceiptBody(content string) string {
	e, ok := tools.ParseCodemodeEnvelope(content)
	if !ok {
		if isPlainReceipt(content) {
			return "recovered receipt:\n" + strings.TrimRight(content, "\n")
		}
		return "details unavailable"
	}
	status := e.Status
	if status == "" {
		status = "ok"
	}
	if unknown := codemodeUnknownEffects(e); unknown > 0 {
		// Never a bare `ok` over an effect that may have run: the status is
		// the envelope's own completion word, and the count is the fact that
		// qualifies it.
		status = fmt.Sprintf("%s (%d %s outcome unknown)", status, unknown, plural(unknown, "effect"))
	}
	lines := []string{"status: " + status}
	if e.Class != "" {
		lines = append(lines, "class: "+e.Class)
	}
	if e.Message != "" {
		lines = append(lines, "message: "+e.Message)
	}
	lines = append(lines, fmt.Sprintf("calls: %d", e.Calls), fmt.Sprintf("elapsed: %dms", e.MS))
	if e.Discarded > 0 {
		lines = append(lines, fmt.Sprintf("discarded: %d", e.Discarded))
	}
	if e.Unknown > 0 {
		lines = append(lines, fmt.Sprintf("unknown: %d", e.Unknown))
	}
	if fx := codemodeEffectsBlock(e); len(fx) > 0 {
		lines = append(lines, fx...)
	}
	if paths := codemodeConfirmedPaths(e); len(paths) > 0 {
		lines = append(lines, "applied: "+strings.Join(paths, ", "))
	}
	lines = append(lines, "Full command details were not saved.")
	return strings.Join(lines, "\n")
}

// isPlainReceipt reports whether a stored codemode result is the journal's
// own crash receipt rather than a (possibly unreadable) envelope or an
// ordinary rejection. The test is the receipt's own opening sentence — the
// only prose the recovery path writes for a call — not "anything that is not
// JSON": a call refused before the guest ran (invalid arguments, an unknown
// tool) and a recovered panic both answer with a plain error string, and
// neither is evidence that moca restarted and left a journal.
func isPlainReceipt(content string) bool {
	return strings.HasPrefix(strings.TrimSpace(content), "moca restarted before this call's result was recorded.")
}

// codemodeUnknownEffects counts the ledger rows whose outcome is unknown: each
// one may have run.
func codemodeUnknownEffects(e tools.CodemodeEnvelope) int {
	n := 0
	for _, f := range e.Effects {
		if f.Outcome == effectOutcomeUnknown {
			n++
		}
	}
	return n
}

// codemodeEffectsBlock renders the ledger rows that are not plain completions:
// an effect that did not complete is a fact the reader has to act on, and a
// completed one is already counted by `calls`. The text is content-free — op,
// sequence, outcome, cause — and the unknown row carries the same sentence the
// model's own receipt and the live display use.
func codemodeEffectsBlock(e tools.CodemodeEnvelope) []string {
	out := make([]string, 0, len(e.Effects)+1)
	for _, f := range e.Effects {
		if f.Outcome == effectOutcomeCompleted || f.Outcome == "" {
			continue
		}
		op := f.Op
		if op == "" {
			op = "effect"
		}
		cause := ""
		if f.Cause != "" {
			cause = ", cause " + f.Cause
		}
		var line string
		switch f.Outcome {
		case effectOutcomeUnknown:
			line = fmt.Sprintf("effect %d: %s outcome unknown (cause %s) — it may have run; check its effects", f.Seq, op, causeOr(f.Cause, "no outcome"))
		case effectOutcomeRefused:
			line = fmt.Sprintf("effect %d: %s refused%s — it was not dispatched", f.Seq, op, cause)
		default:
			line = fmt.Sprintf("effect %d: %s %s%s", f.Seq, op, f.Outcome, cause)
		}
		out = append(out, line)
	}
	if len(out) == 0 {
		return nil
	}
	return append([]string{"effects:"}, out...)
}

func causeOr(cause, fallback string) string {
	if cause == "" {
		return fallback
	}
	return cause
}

// codemodeConfirmedPaths is what the receipt proves landed: the applied array
// when present, else the landed list, else the batch's applied rows.
func codemodeConfirmedPaths(e tools.CodemodeEnvelope) []string {
	var out []string
	for _, f := range e.Applied {
		if f.Path != "" {
			out = append(out, fmt.Sprintf("%s (%d bytes)", f.Path, f.Bytes))
		}
	}
	if len(out) > 0 {
		return out
	}
	for _, p := range e.Landed {
		if p != "" {
			out = append(out, p)
		}
	}
	if len(out) > 0 {
		return out
	}
	if e.Batch != nil {
		for _, t := range e.Batch.Targets {
			if t.Status == "applied" && t.Path != "" {
				out = append(out, fmt.Sprintf("%s (%d bytes)", t.Path, t.Bytes))
			}
		}
	}
	return out
}

// codemodeReceiptRow is the replayed call's one-line tail: what the row can
// still say once the commands were never saved. It reads the same envelope as
// the body, so row and pager agree, and a crash-recovered receipt says so
// instead of claiming its details are unavailable.
func codemodeReceiptRow(content string) string {
	e, ok := tools.ParseCodemodeEnvelope(content)
	if !ok {
		if isPlainReceipt(content) {
			return "· receipt only (recovered)"
		}
		return "· receipt only (details unavailable)"
	}
	row := fmt.Sprintf("· receipt only (%d %s, %dms)", e.Calls, plural(e.Calls, "call"), e.MS)
	if unknown := codemodeUnknownEffects(e); unknown > 0 {
		// The row is the only part of a receipt a collapsed item shows, so the
		// ambiguity rides here too — never a clean count over an effect that
		// may have run.
		row += fmt.Sprintf(" · %d %s unknown", unknown, plural(unknown, "effect"))
	}
	return row
}
