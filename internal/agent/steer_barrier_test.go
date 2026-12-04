package agent

// Steering and cancellation inside a codemode program (§4.2, P3b-2) at the
// level the model sees: one result per outer call (a skipped sibling gets a
// factual result, never silence), the queued text delivered exactly once after
// every tool_use/result pair, admitted effects reported, and off scheduling
// untouched.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

// steerOnce queues text from whatever hook runs first, exactly once.
type steerOnce struct {
	text string
	done bool
}

func (s *steerOnce) fire(a *Agent) {
	if s.done || a == nil {
		return
	}
	s.done = true
	a.Steer(s.text, "")
}

// transcriptShape returns the entry kinds in order plus the tool_result call ids
// and the user texts — the evidence for "pairs before text".
func transcriptShape(t *testing.T, path string) ([]string, []string, []string) {
	t.Helper()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var kinds, resultIDs, userTexts []string
	for _, e := range entries {
		switch e.Type {
		case session.TypeToolUse:
			if e.ToolUse != nil {
				kinds = append(kinds, "use:"+e.ToolUse.Call.ID)
			}
		case session.TypeToolResult:
			if e.ToolResult != nil {
				kinds = append(kinds, "result:"+e.ToolResult.CallID)
				resultIDs = append(resultIDs, e.ToolResult.CallID)
			}
		case session.TypeMessage:
			if e.Message != nil && e.Message.Role == llm.RoleUser {
				if txt := llm.TextOf(*e.Message); txt != "" {
					kinds = append(kinds, "user:"+txt)
					userTexts = append(userTexts, txt)
				}
			}
		}
	}
	return kinds, resultIDs, userTexts
}

func countText(list []string, s string) int {
	n := 0
	for _, v := range list {
		if strings.Contains(v, s) {
			n++
		}
	}
	return n
}

// A message typed while a live command runs stops the program before its next
// call: the admitted command still settles and is reported, the second sibling
// never starts but still gets exactly one factual result, and the text is
// delivered once, after both results.
func TestSteerMidProgramSkipsTheNextSiblingAndDeliversOnce(t *testing.T) {
	first := `{"program":"await tools.shell({command:\"touch .ran && sleep 0.4\"}); await tools.shell({command:\"echo nope > two.txt\"}); return \"unreachable\";","lane":"live"}`
	second := `{"program":"await tools.stageWrite({path:\"second.txt\", content:\"s\\n\"}); return \"ran\";"}`
	s := newScript(t, toolTurn([2]string{"codemode", first}, [2]string{"codemode", second}), textTurn("stopped as asked"))
	var a *Agent
	steer := &steerOnce{text: "stop, do X instead"}
	a, work, evs := startWith(t, s, 10, `"codemode":{"mode":"on"}`, "", func(o *StartOptions) {
		o.Ask = func(context.Context, tools.Question) tools.Answer { return tools.AllowOnce }
	})
	defer a.Session().Close()
	// The user types while the command is running (a marker, not a guess).
	ran := make(chan struct{})
	go func() {
		// Generous: the first program in the process pays the reactor compile.
		for i := 0; i < 3000; i++ {
			if _, err := os.Stat(filepath.Join(work, ".ran")); err == nil {
				steer.fire(a)
				close(ran)
				return
			}
			time.Sleep(5 * time.Millisecond)
		}
	}()
	out, err := a.Run(context.Background(), "run a live program and then another")
	if err != nil {
		t.Fatalf("run: %v (text %q)", err, out.Text)
	}
	select {
	case <-ran:
	default:
		t.Fatal("the steer never fired: the command did not start")
	}
	if out.Text != "stopped as asked" {
		t.Fatalf("final text = %q", out.Text)
	}
	if _, err := os.Stat(filepath.Join(work, ".ran")); err != nil {
		t.Fatalf("the admitted command's effect was undone: %v", err)
	}
	for _, name := range []string{"two.txt", "second.txt"} {
		if _, err := os.Stat(filepath.Join(work, name)); !os.IsNotExist(err) {
			t.Fatalf("%s was written after the steer: %v", name, err)
		}
	}
	kinds, ids, users := transcriptShape(t, a.Session().Path())
	if len(ids) != 2 || ids[0] != "call_0" || ids[1] != "call_1" {
		t.Fatalf("tool results = %v, want exactly call_0 and call_1", ids)
	}
	lastResult, steerAt := -1, -1
	for i, k := range kinds {
		if strings.HasPrefix(k, "result:") {
			lastResult = i
		}
		if k == "user:"+steer.text && steerAt < 0 {
			steerAt = i
		}
	}
	if lastResult < 0 || steerAt < 0 || steerAt < lastResult {
		t.Fatalf("the queued text (%d) must follow the result pairs (%d): %v", steerAt, lastResult, kinds)
	}
	if n := countText(users, steer.text); n != 1 {
		t.Fatalf("steering text appears %d times, want exactly once: %v", n, users)
	}
	applied := 0
	for _, e := range *evs {
		if sa, ok := e.(SteeringApplied); ok {
			applied++
			if len(sa.Texts) != 1 || sa.Texts[0] != steer.text {
				t.Fatalf("SteeringApplied = %v", sa.Texts)
			}
		}
	}
	if applied != 1 {
		t.Fatalf("SteeringApplied events = %d, want exactly one", applied)
	}
	if got := a.PendingSteering(); got != 0 {
		t.Fatalf("pending steering after the run = %d", got)
	}
	bodies := s.bodies
	if len(bodies) < 2 {
		t.Fatalf("provider requests = %d, want the tool-result turn", len(bodies))
	}
	var contents []string
	for _, m := range bodies[1]["messages"].([]any) {
		if mm, ok := m.(map[string]any); ok && mm["role"] == "tool" {
			contents = append(contents, mm["content"].(string))
		}
	}
	if len(contents) != 2 {
		t.Fatalf("tool messages = %d, want exactly two: %v", len(contents), contents)
	}
	if !strings.Contains(contents[0], `"stop":"steer"`) || !strings.Contains(contents[0], `"outcome":"completed"`) {
		t.Fatalf("the first result must carry the stop and its settled effect row: %s", contents[0])
	}
	if !strings.HasPrefix(contents[1], "not executed:") {
		t.Fatalf("the skipped sibling must get a factual result, not silence: %q", contents[1])
	}
}

// A message typed while the aggregate file question was open commits nothing:
// one question, no files, the batch's rows all not_started, and the text once
// after the result.
func TestSteerDuringTheBatchQuestionCommitsNothing(t *testing.T) {
	program := `{"program":"await tools.stageWrite({path:\"a.txt\", content:\"a\\n\"}); await tools.stageWrite({path:\"b.txt\", content:\"b\\n\"}); return \"staged\";"}`
	s := newScript(t, toolTurn([2]string{"codemode", program}), textTurn("understood"))
	var a *Agent
	steer := &steerOnce{text: "wait - use b.txt only"}
	a, work, _ := startWith(t, s, 10, `"codemode":{"mode":"on"}`, "", func(o *StartOptions) {
		o.Trusted = true
		o.Ask = func(ctx context.Context, q tools.Question) tools.Answer {
			if q.Kind == "changeset" {
				steer.fire(a)
			}
			return tools.AllowOnce
		}
	})
	defer a.Session().Close()
	out, err := a.Run(context.Background(), "stage two files")
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	if out.Text != "understood" {
		t.Fatalf("final text = %q", out.Text)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if _, err := os.Stat(filepath.Join(work, name)); !os.IsNotExist(err) {
			t.Fatalf("%s landed although the run was steered: %v", name, err)
		}
	}
	_, ids, users := transcriptShape(t, a.Session().Path())
	if len(ids) != 1 || ids[0] != "call_0" {
		t.Fatalf("tool results = %v", ids)
	}
	if n := countText(users, steer.text); n != 1 {
		t.Fatalf("steering text appears %d times, want once: %v", n, users)
	}
	entries, err := session.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	var last string
	for _, e := range entries {
		if e.Type == session.TypeToolResult && e.ToolResult != nil {
			last = e.ToolResult.Content
		}
	}
	for _, want := range []string{`"stop":"steer"`, `"status":"stopped"`, `"discarded":2`, `"outcome":"discarded"`} {
		if !strings.Contains(last, want) {
			t.Fatalf("the stop result lacks %s: %s", want, last)
		}
	}
}

// A cancel while a live command runs: the guest stops, the admitted effect is
// reported as an unknown outcome with the cancelled cause, and the outer call
// keeps exactly one result.
func TestCancelMidProgramKeepsOneResultAndTheRows(t *testing.T) {
	program := `{"program":"await tools.shell({command:\"sleep 5\"}); return 1;","lane":"live"}`
	s := newScript(t, toolTurn([2]string{"codemode", program}), textTurn("never reached"))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	a, _, _ := startWith(t, s, 10, `"codemode":{"mode":"on"}`, "", func(o *StartOptions) {
		o.Ask = func(context.Context, tools.Question) tools.Answer {
			go func() {
				time.Sleep(300 * time.Millisecond)
				cancel()
			}()
			return tools.AllowOnce
		}
	})
	defer a.Session().Close()
	if _, err := a.Run(ctx, "run a command that does not finish"); err == nil {
		t.Fatal("a cancelled run must return an error")
	}
	entries, err := session.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	var results []*llm.ToolResult
	for _, e := range entries {
		if e.Type == session.TypeToolResult && e.ToolResult != nil {
			results = append(results, e.ToolResult)
		}
		if e.Type == session.TypeMessage && e.Message != nil && e.Message.Role == llm.RoleUser &&
			strings.Contains(llm.TextOf(*e.Message), "never reached") {
			t.Fatal("the cancelled run appended a repaired answer")
		}
	}
	if len(results) != 1 {
		t.Fatalf("tool results = %d, want exactly one for the outer call", len(results))
	}
	got := results[0].Content
	for _, want := range []string{`"stop":"cancel"`, `"status":"stopped"`, `"outcome":"outcome_unknown"`, `"cause":"cancelled"`} {
		if !strings.Contains(got, want) {
			t.Fatalf("the cancelled result lacks %s: %s", want, got)
		}
	}
}

// A message queued before the program starts means no new work at all: every
// sibling is skipped with its own factual result, never silence, and the text
// still arrives once.
func TestSteerBeforeTheProgramSkipsEverySiblingOnce(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"codemode", `{"program":"return 1;"}`}, [2]string{"codemode", `{"program":"return 2;"}`}),
		textTurn("done"))
	var a *Agent
	steer := &steerOnce{text: "hold on"}
	var evs []Event
	a, _, _ = startWith(t, s, 10, `"codemode":{"mode":"on"}`, "", func(o *StartOptions) {
		o.Emit = func(e Event) {
			evs = append(evs, e)
			if _, ok := e.(ToolStart); ok {
				steer.fire(a)
			}
		}
	})
	defer a.Session().Close()
	if out, err := a.Run(context.Background(), "two programs"); err != nil || out.Text != "done" {
		t.Fatalf("run = %+v, %v", out, err)
	}
	_, ids, users := transcriptShape(t, a.Session().Path())
	if len(ids) != 2 {
		t.Fatalf("tool results = %v, want one per sibling", ids)
	}
	if n := countText(users, steer.text); n != 1 {
		t.Fatalf("steering text appears %d times, want once: %v", n, users)
	}
	applied := 0
	for _, e := range evs {
		if _, ok := e.(SteeringApplied); ok {
			applied++
		}
	}
	if applied != 1 {
		t.Fatalf("SteeringApplied events = %d, want one", applied)
	}
	bodies := s.bodies
	if len(bodies) < 2 {
		t.Fatalf("provider requests = %d", len(bodies))
	}
	var toolMsgs []string
	for _, m := range bodies[1]["messages"].([]any) {
		mm, _ := m.(map[string]any)
		if mm != nil && mm["role"] == "tool" {
			toolMsgs = append(toolMsgs, mm["content"].(string))
		}
	}
	if len(toolMsgs) != 2 {
		t.Fatalf("tool messages = %d, want two", len(toolMsgs))
	}
	// The call already admitted when the message arrived reports the stop it
	// hit before any work; the sibling after it is skipped outright. Neither
	// is silence.
	if !strings.Contains(toolMsgs[0], `"stop":"steer"`) || !strings.Contains(toolMsgs[0], `"calls":0`) {
		t.Fatalf("the admitted call's result is not the stop it hit: %q", toolMsgs[0])
	}
	if !strings.HasPrefix(toolMsgs[1], "not executed:") {
		t.Fatalf("a skipped sibling's result is not factual: %q", toolMsgs[1])
	}
}

// Off scheduling is untouched: a message queued before the call still lets the
// call run, and lands after its result — exactly main's behavior.
func TestOffSteerSchedulingIsUnchanged(t *testing.T) {
	s := newScript(t, toolTurn([2]string{"read", `{"path":"a.txt"}`}), textTurn("read it"))
	var a *Agent
	steer := &steerOnce{text: "also check b.txt"}
	a, work, _ := startWith(t, s, 10, "", "", func(o *StartOptions) {
		o.Emit = func(e Event) {
			if _, ok := e.(ToolStart); ok {
				steer.fire(a)
			}
		}
	})
	defer a.Session().Close()
	if err := os.WriteFile(filepath.Join(work, "a.txt"), []byte("alpha\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := a.Run(context.Background(), "read a.txt")
	if err != nil || out.Text != "read it" {
		t.Fatalf("run = %+v, %v", out, err)
	}
	_, ids, users := transcriptShape(t, a.Session().Path())
	if len(ids) != 1 {
		t.Fatalf("tool results = %v, want the read's result", ids)
	}
	bodies := s.bodies
	if len(bodies) < 2 {
		t.Fatalf("provider requests = %d", len(bodies))
	}
	got := ""
	for _, m := range bodies[1]["messages"].([]any) {
		mm, _ := m.(map[string]any)
		if mm != nil && mm["role"] == "tool" {
			got = mm["content"].(string)
		}
	}
	if !strings.Contains(got, "1|alpha") {
		t.Fatalf("off must still run the call the steer arrived before: %q", got)
	}
	if n := countText(users, steer.text); n != 1 {
		t.Fatalf("steering text appears %d times, want once", n)
	}
}

// Every ToolStart owes exactly one ToolEnd, including the synthetic
// "not executed" results a stopped run appends: an event consumer pairs them by
// call, and a missing end leaves a row spinning forever (M10).
func TestStoppedRunPairsEveryToolStartWithAnEnd(t *testing.T) {
	s := newScript(t,
		toolTurn([2]string{"codemode", `{"program":"return 1;"}`}, [2]string{"codemode", `{"program":"return 2;"}`}),
		textTurn("done"))
	var a *Agent
	steer := &steerOnce{text: "hold on"}
	var starts, ends int
	a, _, _ = startWith(t, s, 10, `"codemode":{"mode":"on"}`, "", func(o *StartOptions) {
		o.Emit = func(e Event) {
			switch e.(type) {
			case ToolStart:
				starts++
				steer.fire(a)
			case ToolEnd:
				ends++
			}
		}
	})
	defer a.Session().Close()
	if _, err := a.Run(context.Background(), "two programs"); err != nil {
		t.Fatalf("run: %v", err)
	}
	if starts != 2 || ends != starts {
		t.Fatalf("ToolStart=%d ToolEnd=%d, want two of each", starts, ends)
	}
}
