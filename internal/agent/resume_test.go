package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
)

func mustJSONString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func TestResumeRebuildsExactContext(t *testing.T) {
	s := newScript(t, textTurn("first answer"), textTurn("second answer"))
	a, work, _ := startTestWith(t, s, "", "")
	a.Run(context.Background(), "first question")
	a.SetEffort(llm.EffortLow)
	path := a.Session().Path()
	sys := a.opts.System
	a.Session().Close()

	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	if b.opts.System != sys || b.Effort() != a.Effort() || b.opts.Env.Root != a.opts.Env.Root {
		t.Fatal("system prompt verbatim, effort restored, workdir from header")
	}
	if b.Workdir() != a.Workdir() {
		t.Fatal("workdir from header, not the resuming process")
	}
	b.Run(context.Background(), "second question")
	msgs := s.bodies[1]["messages"].([]any)
	if msgs[0].(map[string]any)["content"] != sys || len(msgs) != 4 {
		t.Fatalf("resumed request = stored system + full history + new prompt: %v", msgs)
	}
	_ = work
}

func TestResumeAfterCrashMidTool(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, "", "")
	// simulate a crash: assistant message + tool_use persisted, no result
	m, _ := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m.ID, Call: llm.ToolCall{ID: "c1", Name: "shell"}}})
	path := a.Session().Path()
	a.Session().Close()
	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := session.ReadFile(b.Session().Path())
	last := entries[len(entries)-1]
	if last.ToolResult == nil || last.ToolResult.Content != session.Interrupted {
		t.Fatalf("%+v", last)
	}
}

func TestResumeNeverRestoresYolo(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, "", "")
	a.SetMode(ModeYolo)
	path := a.Session().Path()
	a.Session().Close()
	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil || b.Yolo() {
		t.Fatal("resume starts with checks on unless the resuming process asks for yolo", err)
	}
	b.Session().Close()
	c, _ := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client(), Mode: ModeYolo}, path)
	if !c.Yolo() {
		t.Fatal("--yolo on resume applies")
	}
	c.Session().Close()
}

func TestResumeHonoursCompaction(t *testing.T) {
	s := newScript(t, textTurn("ok"))
	a, _, _ := startTestWith(t, s, "", "")
	u1, _ := a.append(session.Entry{Type: session.TypeMessage, Message: userText("old")})
	a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant, Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "old answer"}}}})
	u2, _ := a.append(session.Entry{Type: session.TypeMessage, Message: userText("kept")})
	a.append(session.Entry{Type: session.TypeCompaction, Compaction: &session.Compaction{Summary: "SUMMARY", FirstKeptEntryID: u2.ID}})
	_ = u1
	path := a.Session().Path()
	a.Session().Close()
	b, _ := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	b.Run(context.Background(), "new")
	body := mustJSONString(s.bodies[0])
	if !strings.Contains(body, "SUMMARY") || strings.Contains(body, "old answer") {
		t.Fatal(body)
	}
}

// A pre-Task-7 session header has no "mode" key (default was kept implicit)
// and recorded yolo only as a bare flag: it must resume as default mode with
// checks on, never yolo, and nothing must be rewritten on disk.
func TestResumeOldSessionDefaultsMode(t *testing.T) {
	s := newScript(t)
	a, work, _ := startTestWith(t, s, "", "")
	a.Session().Close()
	path := filepath.Join(t.TempDir(), "old.jsonl")
	// One JSON line per file line — no "mode" key (default kept implicit
	// pre-Task-7) and yolo only as the bare flag.
	line := `{"id":"s1","ts":"2026-01-02T03:04:05Z","type":"session","session":{"workdir":"` + work + `","provider":"fake","model":"fake/m",` +
		`"startedAt":"2026-01-02T03:04:05Z","mocaVersion":"v0","systemPrompt":"SYS","yolo":true}}`
	if err := os.WriteFile(path, []byte(line+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	if b.Mode() != ModeAuto || b.Yolo() {
		// v0.7.2: a session with no recorded mode resumes at the new default.
		t.Fatalf("an old session must resume at the default mode (auto) with checks on, got %s (yolo=%v)", b.Mode(), b.Yolo())
	}
	// No mode rewrite: default stays implicit, and the only extra entry is
	// the model_change that records the model's default effort ("" in the
	// header vs "off") — never a permission_mode entry.
	if entries, _ := session.ReadFile(path); len(entries) != 2 ||
		entries[1].Type != session.TypeModelChange ||
		entries[1].PermissionMode != nil {
		for i, e := range entries {
			t.Errorf("entry %d: type=%q line=%+v", i, e.Type, e)
		}
	}
}

func TestResumeNotASession(t *testing.T) {
	if _, err := Resume(StartOptions{}, t.TempDir()+"/nope.jsonl"); err == nil {
		t.Fatal("missing file must fail")
	}
}

// A session resumes only from its own workdir: another directory's trust
// decision and project rules must never apply to it. Nothing is written.
func TestResumeRefusesAnotherWorkdir(t *testing.T) {
	s := newScript(t)
	a, work, _ := startTestWith(t, s, "", "")
	path := a.Session().Path()
	a.Session().Close()
	before, _ := session.ReadFile(path)
	for _, wd := range []string{t.TempDir(), ""} {
		_, err := Resume(StartOptions{Config: a.opts.Config, Workdir: wd, HTTP: s.srv.Client()}, path)
		if err == nil || !strings.Contains(err.Error(), "another directory") || !strings.Contains(err.Error(), session.WorkdirOf(path)) {
			t.Fatalf("workdir %q: %v", wd, err)
		}
	}
	if after, _ := session.ReadFile(path); len(after) != len(before) {
		t.Fatalf("a refused resume wrote entries: before=%d after=%d", len(before), len(after))
	}
	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: work, HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatalf("own workdir must resume: %v", err)
	}
	b.Close()
}

// A session whose workdir no longer exists must fail with a clear message
// and must not append repair entries for a resume that never became usable.
func TestResumeMissingWorkdir(t *testing.T) {
	s := newScript(t)
	a, work, _ := startTestWith(t, s, "", "")
	// Make it a crash: an unanswered tool_use that a resume would repair.
	m, _ := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m.ID, Call: llm.ToolCall{ID: "c1", Name: "shell"}}})
	path := a.Session().Path()
	a.Session().Close()
	before, _ := session.ReadFile(path)
	if err := os.RemoveAll(work); err != nil {
		t.Fatal(err)
	}
	_, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err == nil || !strings.Contains(err.Error(), "workdir") || !strings.Contains(err.Error(), work) {
		t.Fatalf("%v", err)
	}
	after, _ := session.ReadFile(path)
	if len(after) != len(before) {
		t.Fatalf("no repair entries may be appended: before=%d after=%d", len(before), len(after))
	}
}

// catalogConfig declares two catalog models (which support efforts, unlike
// custom ones that clamp everything to "off") against the script server.
func catalogConfig(t *testing.T, s *scriptServer, top string) config.Config {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("MOCA_T_KEY", "k")
	cfg, err := config.Parse([]byte(fmt.Sprintf(`{"model":"opencode-go/glm-5.3-flash"%s,"providers":{"opencode-go":{
		"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY",
		"models":{"glm-5.3-flash":{},"glm-5.3":{}}}}}`, top, s.srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

func startCatalog(t *testing.T, s *scriptServer, cfg config.Config) *Agent {
	t.Helper()
	a, err := Start(StartOptions{Config: cfg, Workdir: t.TempDir(), HTTP: s.srv.Client(), Slug: "t"})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func lastModelChange(t *testing.T, path string) *session.ModelChange {
	t.Helper()
	entries, err := session.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var mc *session.ModelChange
	for _, e := range entries {
		if e.Type == session.TypeModelChange {
			mc = e.ModelChange
		}
	}
	return mc
}

// §8: "model_change … resume restores both". The custom test models clamp
// every effort to "off", so this runs on catalog models where the restored
// values can differ from the defaults.
func TestResumeRestoresModelAndEffortFromModelChange(t *testing.T) {
	s := newScript(t)
	cfg := catalogConfig(t, s, "")
	a := startCatalog(t, s, cfg)
	if err := a.SetModel("opencode-go/glm-5.3", llm.EffortHigh); err != nil {
		t.Fatal(err)
	}
	a.SetEffort(llm.EffortLow)
	path := a.Session().Path()
	a.Session().Close()
	b, err := Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	if b.Model().Qualified() != "opencode-go/glm-5.3" || b.Effort() != llm.EffortLow {
		t.Fatalf("restored %s/%s, want opencode-go/glm-5.3/low", b.Model().Qualified(), b.Effort())
	}
}

// §12.5: --effort overrides the effort for this session — on resume too.
func TestResumeEffortFlagOverridesStored(t *testing.T) {
	s := newScript(t)
	cfg := catalogConfig(t, s, "")
	a := startCatalog(t, s, cfg)
	a.SetEffort(llm.EffortLow)
	path := a.Session().Path()
	a.Session().Close()
	b, err := Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(path), Effort: "high", HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	if b.Effort() != llm.EffortHigh {
		t.Fatalf("effort %s, want high", b.Effort())
	}
	b.Session().Close()
	if mc := lastModelChange(t, path); mc == nil || mc.Effort != "high" {
		t.Fatalf("the override must be recorded: %+v", mc)
	}
	c, err := Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Session().Close()
	if c.Effort() != llm.EffortHigh {
		t.Fatalf("a later plain resume restores the recorded override, got %s", c.Effort())
	}
	if _, err := Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(path), Effort: "bogus", HTTP: s.srv.Client()}, path); err == nil {
		t.Fatal("a bad effort is an error, not ignored")
	}
}

// A stored model that is no longer configured must not strand the session:
// --model replaces it, and without --model the error names the cause and the
// way out — before any repair entry is written.
func TestResumeStoredModelNoLongerConfigured(t *testing.T) {
	s := newScript(t)
	a, _, _ := startTestWith(t, s, "", "")
	m, _ := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m.ID, Call: llm.ToolCall{ID: "c1", Name: "shell"}}})
	path := a.Session().Path()
	a.Session().Close()
	before, _ := session.ReadFile(path)
	cfg, err := config.Parse([]byte(fmt.Sprintf(`{"model":"other/x","providers":{"other":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"x":{"contextWindow":65536}}}}}`, s.srv.URL)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err == nil || !strings.Contains(err.Error(), "not configured") || !strings.Contains(err.Error(), "--model") || strings.Contains(err.Error(), "workdir") {
		t.Fatalf("want a clear model error, got: %v", err)
	}
	if after, _ := session.ReadFile(path); len(after) != len(before) {
		t.Fatalf("a failed resume must not append repair entries: %d → %d", len(before), len(after))
	}
	b, err := Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(path), Model: "other/x", HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatalf("--model must rescue the session: %v", err)
	}
	defer b.Session().Close()
	if b.Model().Qualified() != "other/x" {
		t.Fatalf("model %s", b.Model().Qualified())
	}
	if mc := lastModelChange(t, path); mc == nil || mc.Model != "other/x" {
		t.Fatalf("the override must be recorded: %+v", mc)
	}
}

// Two writers on one session would interleave histories, and the second
// process would "repair" the first one's in-flight tool call, leaving two
// results for one call.
func TestResumeRefusesSessionHeldByAnotherProcess(t *testing.T) {
	if runtime.GOOS == "windows" {
		// internal/session now has a real LockFileEx writer lock there, but a
		// Linux CI run cannot prove its exclusion; the journal's runtime
		// self-probe is the cross-platform guard, and this pin is exercised on
		// a native Windows host.
		t.Skip("native Windows lock behaviour is not exercised by this host")
	}
	s := newScript(t)
	a, _, _ := startTestWith(t, s, "", "")
	m, _ := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant}})
	a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: m.ID, Call: llm.ToolCall{ID: "c1", Name: "shell"}}})
	path := a.Session().Path()
	before, _ := session.ReadFile(path)
	_, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	var se *StartError
	if !errors.Is(err, session.ErrInUse) || !errors.As(err, &se) {
		t.Fatalf("resume of a live session must be refused as a runtime error: %v", err)
	}
	if after, _ := session.ReadFile(path); len(after) != len(before) {
		t.Fatal("a refused resume must not repair the other process's in-flight call")
	}
	a.Session().Close()
	b, err := Resume(StartOptions{Config: a.opts.Config, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatalf("once the holder is gone the session resumes (and is repaired): %v", err)
	}
	b.Session().Close()
}

// Hard mode is not in the transcript as a pair: a session that ended on
// modelHard must resume with /hard able to leave it again.
func TestResumeRestoresHardMode(t *testing.T) {
	s := newScript(t)
	cfg := catalogConfig(t, s, `,"modelHard":"opencode-go/glm-5.3"`)
	a := startCatalog(t, s, cfg)
	if on, err := a.ToggleHard(); err != nil || !on {
		t.Fatal(on, err)
	}
	path := a.Session().Path()
	a.Session().Close()
	b, err := Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	if !b.HardOn() || b.Model().Qualified() != "opencode-go/glm-5.3" {
		t.Fatalf("hard mode must survive resume: hard=%v model=%s", b.HardOn(), b.Model().Qualified())
	}
	if on, err := b.ToggleHard(); err != nil || on || b.Model().Qualified() != "opencode-go/glm-5.3-flash" {
		t.Fatalf("/hard must return to the default model: on=%v model=%s err=%v", on, b.Model().Qualified(), err)
	}
	// A session that never used hard mode stays out of it.
	c := startCatalog(t, s, cfg)
	cpath := c.Session().Path()
	c.Session().Close()
	d, err := Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(cpath), HTTP: s.srv.Client()}, cpath)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Session().Close()
	if d.HardOn() {
		t.Fatal("a normal session must not resume in hard mode")
	}
}

// Leaving a resumed hard mode lands at the default model's normal effort
// (modelEffort), not at modelHardEffort — the restored pair is the one /hard
// escalated from.
func TestResumeRestoresHardModeEffort(t *testing.T) {
	s := newScript(t)
	cfg := catalogConfig(t, s, `,"modelEffort":"low","modelHard":"opencode-go/glm-5.3","modelHardEffort":"max"`)
	a := startCatalog(t, s, cfg)
	if on, err := a.ToggleHard(); err != nil || !on {
		t.Fatal(on, err)
	}
	path := a.Session().Path()
	a.Session().Close()
	b, err := Resume(StartOptions{Config: cfg, Workdir: session.WorkdirOf(path), HTTP: s.srv.Client()}, path)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Session().Close()
	if on, err := b.ToggleHard(); err != nil || on || b.Effort() != llm.EffortLow {
		t.Fatalf("/hard off after resume: on=%v effort=%q err=%v", on, b.Effort(), err)
	}
}

// M-15: Resume without --model must opt in the stored model's local provider
// (e.g. ollama) on a config copy and revalidate a stored discovered model that
// was not in the fresh cache.
func TestResumeWithoutModelFlagDiscoversStoredModels(t *testing.T) {
	t.Run("opts in stored local provider on config copy", func(t *testing.T) {
		cfg, err := config.Parse([]byte(`{"model":"fake/m","providers":{"fake":{"baseUrl":"http://127.0.0.1:1","protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY","models":{"m":{"contextWindow":65536}}}}}`))
		if err != nil {
			t.Fatal(err)
		}
		eff := effectiveConfig(StartOptions{Config: cfg}, "ollama/llama3.1:8b")
		if _, ok := eff.Providers["ollama"]; !ok {
			t.Fatal("effectiveConfig must opt in stored ollama provider")
		}
		if _, ok := cfg.Providers["ollama"]; ok {
			t.Fatal("effectiveConfig must not mutate caller's Config.Providers")
		}
		if eff.Model != "fake/m" {
			t.Fatalf("effectiveConfig must keep configured default model, got %q", eff.Model)
		}
	})

	t.Run("revalidates stored newly discovered cloud model", func(t *testing.T) {
		var list atomic.Value
		list.Store(`{"data":[{"id":"m1"},{"id":"m2"}]}`)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet {
				w.Header().Set("Content-Type", "application/json")
				io.WriteString(w, list.Load().(string))
				return
			}
			w.Header().Set("Content-Type", "text/event-stream")
			io.WriteString(w, textTurn("ok"))
		}))
		t.Cleanup(srv.Close)
		t.Setenv("XDG_DATA_HOME", t.TempDir())
		t.Setenv("XDG_CONFIG_HOME", t.TempDir())
		t.Setenv("MOCA_T_KEY", "k")
		cfg, err := config.Parse([]byte(fmt.Sprintf(`{"model":"gw/m1","providers":{"gw":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY"}}}`, srv.URL)))
		if err != nil {
			t.Fatal(err)
		}
		work := t.TempDir()
		// Start session on gw/m2 (ad-hoc --model) and close it.
		a, err := Start(StartOptions{Config: cfg, Workdir: work, Model: "gw/m2", HTTP: srv.Client(), Slug: "t"})
		if err != nil {
			t.Fatal(err)
		}
		path := a.Session().Path()
		a.Close()

		// Simulate a fresh cache that only knows gw/m1 (e.g. another session
		// populated the cache before gw/m2 existed), while the server now lists gw/m2.
		list.Store(`{"data":[{"id":"m1"}]}`)
		prime, err := Start(StartOptions{Config: cfg, Workdir: work, HTTP: srv.Client(), Slug: "prime"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := prime.ClearModelsCache(context.Background(), "gw"); err != nil {
			t.Fatal(err)
		}
		prime.Close()

		// Now the server lists gw/m2 again, while the on-disk cache is fresh
		// with only gw/m1. Resuming without --model must revalidate gw/m2.
		list.Store(`{"data":[{"id":"m1"},{"id":"m2"}]}`)
		b, err := Resume(StartOptions{Config: cfg, Workdir: work, HTTP: srv.Client()}, path)
		if err != nil {
			t.Fatalf("Resume without --model must revalidate stored model gw/m2: %v", err)
		}
		defer b.Close()
		if b.Model().Qualified() != "gw/m2" {
			t.Fatalf("resumed model = %q, want gw/m2", b.Model().Qualified())
		}
	})
}
