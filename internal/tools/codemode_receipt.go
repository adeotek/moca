package tools

// codemode_receipt.go owns the read side of the codemode result envelope and
// the receipt sections the interactive front ends share. The envelope is the
// model-facing tool result; the display record (codemode_display.go) is the
// host-observed trace. The TUI pager and the ACP card render the same facts
// from these bytes — the version gate, the failure facts, the program's own
// return, the staged-file outcomes and the outcome words — while each front
// end keeps its own layout (the TUI's per-op pager blocks and the ACP card's
// commands-first text).

import (
	"encoding/json"
	"fmt"
	"strings"
)

// CodemodeEnvelope is the model-facing result envelope as the display layer
// reads it. Only data is taken from it: the display facts stay in
// CodemodeDisplay. The fields are the envelope's own (codemode.go).
type CodemodeEnvelope struct {
	Version   int                      `json:"version"`
	Status    string                   `json:"status"`
	Class     string                   `json:"class"`
	Message   string                   `json:"message"`
	Calls     int                      `json:"calls"`
	MS        int64                    `json:"ms"`
	Discarded int                      `json:"discarded"`
	Unknown   int                      `json:"unknown"`
	Landed    []string                 `json:"landed"`
	Applied   []CodemodeEnvelopeTarget `json:"applied"`
	Batch     *CodemodeEnvelopeBatch   `json:"batch"`
	Effects   []CodemodeEnvelopeEffect `json:"effects"`
	Stop      string                   `json:"stop"`
	Value     json.RawMessage          `json:"value"`
	Text      []string                 `json:"text"`
	Log       []string                 `json:"log"`
}

// CodemodeEnvelopeEffect is one live effect row as the envelope carries it:
// the call's sequence, its operation, its typed outcome and — for an unknown
// outcome — the cause. It is content-free by construction (effectRow carries
// no command, arguments or output), so a replay may show it verbatim: it is
// the only place the durable "an effect may have run" fact survives a
// session.
type CodemodeEnvelopeEffect struct {
	Seq     int    `json:"seq"`
	Op      string `json:"op"`
	Outcome string `json:"outcome"`
	Cause   string `json:"cause"`
}

// CodemodeEnvelopeTarget is one staged target row the envelope carries
// (applied rows and batch targets).
type CodemodeEnvelopeTarget struct {
	Op      string `json:"op"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Bytes   int    `json:"bytes"`
	Created bool   `json:"created"`
}

// CodemodeEnvelopeBatch is the aggregate batch the envelope carries for a
// multi-target stage.
type CodemodeEnvelopeBatch struct {
	Outcome string                   `json:"outcome"`
	Targets []CodemodeEnvelopeTarget `json:"targets"`
}

// ParseCodemodeEnvelope accepts only an envelope this build understands: a
// missing, malformed or older receipt must say so, never borrow facts. The
// accepted version is CodemodeEnvelopeVersion, the constant the producer
// stamps, so a producer-side bump can never leave a reader silently reading
// an older wire shape.
func ParseCodemodeEnvelope(content string) (CodemodeEnvelope, bool) {
	var e CodemodeEnvelope
	if strings.TrimSpace(content) == "" {
		return e, false
	}
	if json.Unmarshal([]byte(content), &e) != nil || e.Version != CodemodeEnvelopeVersion {
		return e, false
	}
	return e, true
}

// codemodeEnvelopeFailed reports whether the outer envelope is a failure the
// display must state: an ordinary failed run, or a program whose return JSON
// cannot carry (a completion status that is still an error). A stopped or
// successful envelope is not one — a stop's own word and a success say what
// happened.
func codemodeEnvelopeFailed(e CodemodeEnvelope) bool {
	return e.Status == "failed" || e.Status == "unserializable"
}

// CodemodeFailureFacts is the outer result's own receipt — status, class and
// message — as a leading section for a failed call. It reads the model-facing
// envelope, never the display record: a call that dispatched operations and
// then failed keeps the record's operations, and this section is how the
// outer failure reaches the same view. A success, stop or unreadable envelope
// adds nothing.
func CodemodeFailureFacts(content string) string {
	e, ok := ParseCodemodeEnvelope(content)
	if !ok {
		return ""
	}
	return e.FailureFacts()
}

// FailureFacts is CodemodeFailureFacts for an envelope already parsed: one
// json.Unmarshal serves both the failure facts and the program return.
func (e CodemodeEnvelope) FailureFacts() string {
	if !codemodeEnvelopeFailed(e) {
		return ""
	}
	lines := []string{"failure:", "status: " + e.Status}
	if e.Class != "" {
		lines = append(lines, "class: "+e.Class)
	}
	if e.Message != "" {
		lines = append(lines, "message: "+e.Message)
	}
	return strings.Join(lines, "\n")
}

// CodemodeProgramReturn is the program's own return — guest text, log and
// value — as data under distinct labels, never as host operation rows.
func CodemodeProgramReturn(content string) string {
	e, ok := ParseCodemodeEnvelope(content)
	if !ok {
		return ""
	}
	return e.ProgramReturn()
}

// ProgramReturn is CodemodeProgramReturn for an envelope already parsed.
func (e CodemodeEnvelope) ProgramReturn() string {
	var parts []string
	if len(e.Text) > 0 {
		parts = append(parts, "text:\n"+strings.TrimRight(strings.Join(e.Text, "\n"), "\n"))
	}
	if len(e.Log) > 0 {
		parts = append(parts, "log:\n"+strings.TrimRight(strings.Join(e.Log, "\n"), "\n"))
	}
	if v := strings.TrimSpace(string(e.Value)); v != "" && v != "null" {
		parts = append(parts, "value: "+v)
	}
	if len(parts) == 0 {
		return ""
	}
	return "program return:\n" + strings.Join(parts, "\n")
}

// codemodeFileRow is one staged file's outcome line: verb, path, status and
// byte count.
func codemodeFileRow(f DisplayFile) string {
	verb := "replaced"
	switch {
	case f.Op == "edit":
		verb = "edited"
	case f.Op == "create" || f.Created:
		verb = "created"
	}
	status := f.Status
	if status == "" {
		status = "unknown"
	}
	return fmt.Sprintf("%s %s · %s · %d bytes", verb, f.Path, status, f.Bytes)
}

// CodemodeFilesBlock is the staged-file outcomes section: the confirmed stage
// rows, their verb and bytes, and the pre-rendered diff for an applied text
// change. The diff is the display record's own generated hunk — printed,
// never regenerated — so a discarded proposal cannot grow a diff it never
// had.
func CodemodeFilesBlock(files []DisplayFile) string {
	lines := []string{"files:"}
	for i, f := range files {
		if i > 0 {
			lines = append(lines, "")
		}
		lines = append(lines, codemodeFileRow(f))
		if f.Diff != "" {
			lines = append(lines, strings.TrimRight(f.Diff, "\n"))
		}
	}
	return strings.Join(lines, "\n")
}

// CodemodeFilesSummary is the files: header with one outcome row per staged
// file and no diffs. The ACP receipt puts it before the outputs so every
// outcome survives the head cap even when one diff is large; the diffs follow
// the outputs (CodemodeFilesDiffs).
func CodemodeFilesSummary(files []DisplayFile) string {
	if len(files) == 0 {
		return ""
	}
	lines := []string{"files:"}
	for _, f := range files {
		lines = append(lines, codemodeFileRow(f))
	}
	return strings.Join(lines, "\n")
}

// CodemodeFilesDiffs is each staged file's pre-rendered diff under its own
// `diff <path>:` header, in landing order; empty when no file carries one.
func CodemodeFilesDiffs(files []DisplayFile) string {
	var parts []string
	for _, f := range files {
		if d := strings.TrimRight(f.Diff, "\n"); d != "" {
			parts = append(parts, "diff "+f.Path+":\n"+d)
		}
	}
	return strings.Join(parts, "\n\n")
}

// CodemodeOutcomeWord is an observed operation outcome in display words. A
// refused or unstarted operation says `not run — refused`; the record's cause
// field keeps timeout/cancel distinct.
func CodemodeOutcomeWord(outcome string) string {
	switch outcome {
	case "completed":
		return "completed"
	case "outcome_unknown":
		return "started · outcome unknown"
	case "refused", "not_started":
		return "not run — refused"
	case "":
		return "unknown"
	}
	return outcome
}
