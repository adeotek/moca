package compact

import (
	"context"
	"strings"

	"github.com/adeotek/moca/internal/llm"
)

// SummarySystem instructs the cheap model to produce the structured summary
// the rebuilt context continues from (§6, Pi's proven shape).
const SummarySystem = `You compress a coding-agent conversation into a summary that lets the agent continue the work without the original messages.
Write exactly these sections, in this order, as Markdown headings:
## Goal
## Constraints & Preferences
## Progress
### Done
### In progress
### Blocked
## Key Decisions
## Next Steps
## Critical Context
Rules: keep exact identifiers (file paths, function names, commands, error messages, versions). Prefer facts over narration. Omit pleasantries. If a section is empty write "none". Do not invent anything not in the conversation.`

const currentTurnNote = "This is the beginning of the CURRENT turn, still in progress. Summarize the request and progress so far.\n\n"

// Summarizer runs one summary request; agent injects the cheap model here so
// this package never imports provider.
type Summarizer func(ctx context.Context, system, user string) (string, llm.Usage, error)

// Prev is the previous compaction's state; a repeated compaction updates its
// summary instead of restarting from scratch. State is the carried
// deterministic session state (BuildState merges the new span onto it).
type Prev struct {
	Summary        string
	Read, Modified []string
	State          State
}

type Result struct {
	Summary, FirstKept string
	Usage              llm.Usage
	Read, Modified     []string
	State              State
}

// Options tunes one compaction call (§14.2).
type Options struct {
	// All summarizes the entire live window and keeps nothing: the summary
	// is the whole rebuilt context (FirstKept is empty).
	All bool
	// Focus is a user focus instruction appended to the summarizer payload.
	Focus string
}

// Compact summarizes the part of es before the cut point. ok=false means
// there is nothing to summarize; no summarizer call happens then. On error the
// Result still carries the usage of the calls that did run (they were billed).
// A cut
// inside a turn produces two summaries (prior history + the turn prefix)
// merged into one.
func Compact(ctx context.Context, es []Entry, prev Prev, keepRecent, inputCapChars int, sum Summarizer) (Result, bool, error) {
	return CompactWith(ctx, es, prev, keepRecent, inputCapChars, sum, Options{})
}

// CompactWith is Compact with the /compact options: All summarizes the whole
// window (cut = len(es), FirstKept = ""), Focus appends the user's focus
// instruction to every summarizer payload.
func CompactWith(ctx context.Context, es []Entry, prev Prev, keepRecent, inputCapChars int, sum Summarizer, o Options) (Result, bool, error) {
	var cut, turnStart int
	var ok bool
	if o.All {
		if len(es) == 0 {
			return Result{}, false, nil
		}
		cut, turnStart, ok = len(es), -1, true
	} else {
		cut, turnStart, ok = FindCut(es, keepRecent)
	}
	if !ok {
		return Result{}, false, nil
	}
	focusBlock := ""
	if o.Focus != "" {
		focusBlock = "\n\nFocus instructions from the user: " + o.Focus + "\n"
	}
	prevBlock := ""
	if prev.Summary != "" {
		prevBlock = "Previous summary (update it, don't drop facts):\n" + prev.Summary + "\n\n"
	}
	var usage llm.Usage
	call := func(prefix, span string) (string, error) {
		// Keep the previous summary out of the capped span: the span may be
		// shortened, but cumulative memory is not the thing to drop.
		room := max(0, inputCapChars-len(prefix)-len(focusBlock))
		s, u, err := sum(ctx, SummarySystem, prefix+CapChars(span, room)+focusBlock)
		usage = usage.Add(u)
		return strings.TrimSpace(s), err
	}
	var summary string
	var err error
	if turnStart < 0 {
		summary, err = call(prevBlock, Serialize(es[:cut]))
	} else {
		var a, b string
		if turnStart > 0 || prevBlock != "" {
			if a, err = call(prevBlock, Serialize(es[:turnStart])); err != nil {
				return Result{Usage: usage}, false, err
			}
		}
		if b, err = call(currentTurnNote, Serialize(es[turnStart:cut])); err != nil {
			return Result{Usage: usage}, false, err
		}
		summary = strings.TrimSpace(a + "\n\n## Current turn (in progress)\n" + b)
	}
	if err != nil {
		return Result{Usage: usage}, false, err
	}
	prevState := prev.State
	if len(prevState.ReadFiles) == 0 && len(prev.Read) > 0 {
		prevState.ReadFiles = prev.Read
	}
	if len(prevState.ModifiedFiles) == 0 && len(prev.Modified) > 0 {
		prevState.ModifiedFiles = prev.Modified
	}
	st := BuildState(es[:cut], prevState)
	read, mod := st.ReadFiles, st.ModifiedFiles
	summary = strings.TrimSpace(summary) + "\n\n" + FormatState(st)
	firstKept := ""
	if cut < len(es) {
		firstKept = es[cut].ID
	}
	return Result{Summary: summary, FirstKept: firstKept, Usage: usage, Read: read, Modified: mod, State: st}, true, nil
}
