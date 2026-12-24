package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// optionOf finds a config option by id (the list carries mode, model, …).
func optionOf(t *testing.T, opts []ConfigOption, id string) ConfigOption {
	t.Helper()
	for _, o := range opts {
		if o.ID == id {
			return o
		}
	}
	t.Fatalf("no %q option in %+v", id, opts)
	return ConfigOption{}
}

func newSessionFull(t *testing.T, c *testClient, cwd string) NewSessionResponse {
	t.Helper()
	res, err := c.call("session/new", NewSessionRequest{Cwd: cwd, MCPServers: []json.RawMessage{}})
	if err != nil {
		t.Fatal(err.Message)
	}
	var r NewSessionResponse
	json.Unmarshal(res, &r)
	return r
}

func TestNewSessionAdvertisesModesAndModels(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	r := newSessionFull(t, c, t.TempDir())
	conform(t, "NewSessionResponse", r)
	if r.Modes == nil || r.Modes.CurrentModeID != "auto" || len(r.Modes.AvailableModes) != 4 {
		t.Fatalf("modes %+v", r.Modes)
	}
	if len(r.ConfigOptions) != 3 {
		t.Fatalf("config options %+v", r.ConfigOptions)
	}
	// The modes API and the "mode" config option carry the same state.
	if m := optionOf(t, r.ConfigOptions, "mode"); m.Category != "mode" || m.CurrentValue != "auto" ||
		len(m.Options) != 4 || m.Options[0].Value != "ask" || m.Options[3].Value != "plan" {
		t.Fatalf("mode option %+v", m)
	}
	model := optionOf(t, r.ConfigOptions, "model")
	if model.CurrentValue != "fake/m" || len(model.Options) != 2 {
		t.Fatalf("model option %+v", model)
	}
}

func TestModeFlagSetsInitialMode(t *testing.T) {
	o := testOptions(t, newScript(t))
	o.Mode = "plan"
	c := startClient(t, o)
	if r := newSessionFull(t, c, t.TempDir()); r.Modes.CurrentModeID != "plan" {
		t.Fatalf("mode %q", r.Modes.CurrentModeID)
	}
}

func TestSetMode(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	sid := newSessionFull(t, c, t.TempDir()).SessionID
	for _, m := range []string{"plan", "auto", "yolo", "ask", "default"} {
		if _, err := c.call("session/set_mode", SetModeRequest{SessionID: sid, ModeID: m}); err != nil {
			t.Fatalf("%s: %v", m, err.Message)
		}
		// "default" is v0.7.1's name for ask: accepted, reported canonically.
		want := "ask"
		if m != "default" {
			want = m
		}
		ups := c.updatesOf(updCurrentMode)
		if len(ups) == 0 || ups[len(ups)-1]["currentModeId"] != want {
			t.Fatalf("after %s: %v", m, ups)
		}
	}
	if _, err := c.call("session/set_mode", SetModeRequest{SessionID: sid, ModeID: "turbo"}); err == nil || err.Code != codeInvalidParams {
		t.Fatalf("bogus mode: %+v", err)
	}
}

func TestSetModel(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	sid := newSessionFull(t, c, t.TempDir()).SessionID
	res, err := c.call("session/set_config_option", map[string]any{"sessionId": sid, "configId": "model", "value": "fake/m2"})
	if err != nil {
		t.Fatal(err.Message)
	}
	var r SetConfigOptionResponse
	json.Unmarshal(res, &r)
	if model := optionOf(t, r.ConfigOptions, "model"); model.CurrentValue != "fake/m2" {
		t.Fatalf("%+v", r)
	}
	for _, bad := range []map[string]any{
		{"sessionId": sid, "configId": "model", "value": "fake/nope"},
		{"sessionId": sid, "configId": "effort", "value": "high"},
	} {
		if _, err := c.call("session/set_config_option", bad); err == nil || err.Code != codeInvalidParams {
			t.Errorf("%v: %+v", bad, err)
		}
	}
}

func TestSetModeSendsOneUpdate(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	sid := newSessionFull(t, c, t.TempDir()).SessionID
	c.call("session/set_mode", SetModeRequest{SessionID: sid, ModeID: "plan"})
	before := len(c.updatesOf(updCurrentMode))
	c.call("session/set_mode", SetModeRequest{SessionID: sid, ModeID: "auto"})
	ups := c.updatesOf(updCurrentMode)[before:]
	if len(ups) != 1 || ups[0]["currentModeId"] != "auto" {
		t.Fatalf("plan→auto must be one update to auto, got %v", ups)
	}
	before = len(c.updatesOf(updCurrentMode))
	c.call("session/set_mode", SetModeRequest{SessionID: sid, ModeID: "auto"})
	if n := len(c.updatesOf(updCurrentMode)) - before; n != 0 {
		t.Fatalf("an unchanged mode sent %d updates", n)
	}
}

func TestSetModeRefusedWhileRunning(t *testing.T) {
	s, work := rmScript(t)
	c := startClient(t, askOptions(t, s))
	sid := c.newSession(work)
	got := make(chan *RPCError, 1)
	c.onPermission = func(RequestPermissionRequest) RequestPermissionResponse {
		_, err := c.call("session/set_mode", SetModeRequest{SessionID: sid, ModeID: "yolo"})
		got <- err
		return selected(optReject)
	}
	c.prompt(sid, "delete x")
	if err := <-got; err == nil || err.Code != codeInvalidRequest {
		t.Fatalf("mid-run set_mode: %+v", err)
	}
}

// The mode is offered under the config-options API too (the spec's transition
// rule), and choosing it there must reach the modes API as well.
func TestSetModeViaConfigOption(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	sid := newSessionFull(t, c, t.TempDir()).SessionID
	res, err := c.call("session/set_config_option", map[string]any{"sessionId": sid, "configId": "mode", "value": "plan"})
	if err != nil {
		t.Fatal(err.Message)
	}
	var r SetConfigOptionResponse
	json.Unmarshal(res, &r)
	if m := optionOf(t, r.ConfigOptions, "mode"); m.CurrentValue != "plan" {
		t.Fatalf("mode option %+v", m)
	}
	ups := c.updatesOf(updCurrentMode)
	if len(ups) != 1 || ups[0]["currentModeId"] != "plan" {
		t.Fatalf("the modes API must carry the same state: %v", ups)
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: sid, Update: ups[0]})
	if _, err := c.call("session/set_config_option", map[string]any{"sessionId": sid, "configId": "mode", "value": "turbo"}); err == nil || err.Code != codeInvalidParams {
		t.Fatalf("bogus mode: %+v", err)
	}
}

// session/set_mode (the modes API) must report the config option: a client
// that uses config options reads the mode from there, not from `modes`.
func TestSetModeReportsTheConfigOption(t *testing.T) {
	c := startClient(t, testOptions(t, newScript(t)))
	sid := newSessionFull(t, c, t.TempDir()).SessionID
	c.call("session/set_mode", SetModeRequest{SessionID: sid, ModeID: "yolo"})
	ups := c.updatesOf(updConfigOptions)
	if len(ups) != 1 {
		t.Fatalf("want one config_option_update, got %v", ups)
	}
	if b := mustJSON(ups[0]); !strings.Contains(b, `"id":"mode"`) || !strings.Contains(b, `"currentValue":"yolo"`) {
		t.Fatalf("update: %s", b)
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: sid, Update: ups[0]})
	// An unchanged mode reports nothing.
	before := len(c.updatesOf(updConfigOptions))
	c.call("session/set_mode", SetModeRequest{SessionID: sid, ModeID: "yolo"})
	if n := len(c.updatesOf(updConfigOptions)) - before; n != 0 {
		t.Fatalf("a repeated set_mode sent %d updates", n)
	}
}

const bigModelsCfg = `{"model":"fake/m","context":{"maxSteps":40},
	"providers":{"fake":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY",
	"models":{"m":{"contextWindow":1000000},"m32":{"contextWindow":32000}}}}}`

// The context_profile option reports the resolved profile and its soft target,
// updates live on profile and model switches, and rejects invalid values.
func TestContextProfileOption(t *testing.T) {
	s := newScript(t)
	c := startClient(t, testOptionsWith(t, s, bigModelsCfg, s.srv.URL))
	res, err := c.call("session/new", NewSessionRequest{Cwd: t.TempDir(), MCPServers: []json.RawMessage{}})
	if err != nil {
		t.Fatal(err.Message)
	}
	var r NewSessionResponse
	json.Unmarshal(res, &r)
	conform(t, "NewSessionResponse", r)
	opt := optionOf(t, r.ConfigOptions, "context_profile")
	if opt.Category != "model_config" || opt.Type != "select" || opt.Name != "Context" ||
		opt.CurrentValue != "auto" || len(opt.Options) != 4 {
		t.Fatalf("context_profile option: %+v", opt)
	}
	if !strings.Contains(opt.Description, "Active: balanced · 120k target") ||
		!strings.Contains(opt.Description, "sweep → fold → compact") {
		t.Fatalf("default description: %q", opt.Description)
	}
	byVal := map[string]ConfigOptionValue{}
	for _, v := range opt.Options {
		byVal[v.Value] = v
	}
	if !strings.Contains(byVal["auto"].Description, "balanced · 120k target") {
		t.Fatalf("auto option must name what auto resolves to: %q", byVal["auto"].Description)
	}
	if !strings.Contains(byVal["balanced"].Description, "120k target") {
		t.Fatalf("balanced option must name the target: %q", byVal["balanced"].Description)
	}
	if byVal["full"].Name != "Full" || byVal["compact"].Name != "Compact" {
		t.Fatalf("option names: %+v", byVal)
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: r.SessionID,
		Update: ConfigOptionUpdate{SessionUpdate: updConfigOptions, ConfigOptions: r.ConfigOptions}})

	// Switching to full clears the target from the description.
	res, err = c.call("session/set_config_option", map[string]any{"sessionId": r.SessionID, "configId": "context_profile", "value": "full"})
	if err != nil {
		t.Fatal(err.Message)
	}
	var set SetConfigOptionResponse
	json.Unmarshal(res, &set)
	opt = optionOf(t, set.ConfigOptions, "context_profile")
	if opt.CurrentValue != "full" || !strings.Contains(opt.Description, "Active: full · 1M window") ||
		strings.Contains(opt.Description, "target") {
		t.Fatalf("full description: %+v", opt)
	}
	// Invalid values (including empty/whitespace) are rejected with invalidParams.
	for _, bad := range []string{"turbo", "", "   "} {
		if _, err := c.call("session/set_config_option", map[string]any{"sessionId": r.SessionID, "configId": "context_profile", "value": bad}); err == nil || err.Code != codeInvalidParams {
			t.Fatalf("invalid context_profile %q: %+v", bad, err)
		}
	}
	// Switching to a 32K model updates the description to compact.
	res, err = c.call("session/set_config_option", map[string]any{"sessionId": r.SessionID, "configId": "model", "value": "fake/m32"})
	if err != nil {
		t.Fatal(err.Message)
	}
	json.Unmarshal(res, &set)
	opt = optionOf(t, set.ConfigOptions, "context_profile")
	if opt.CurrentValue != "full" || !strings.Contains(opt.Description, "Active: full · 32k window") {
		t.Fatalf("full on 32k: %+v", opt)
	}
	// Back to auto on the 32K model: compact, 32k window.
	res, err = c.call("session/set_config_option", map[string]any{"sessionId": r.SessionID, "configId": "context_profile", "value": "auto"})
	if err != nil {
		t.Fatal(err.Message)
	}
	json.Unmarshal(res, &set)
	opt = optionOf(t, set.ConfigOptions, "context_profile")
	if !strings.Contains(opt.Description, "Active: compact · 32k window") {
		t.Fatalf("auto on 32k: %+v", opt)
	}
	for _, v := range opt.Options {
		if v.Value == "auto" && !strings.Contains(v.Description, "compact · 32k window") {
			t.Fatalf("auto option on 32k: %+v", v)
		}
	}
	conform(t, "SessionNotification", SessionNotification{SessionID: r.SessionID,
		Update: ConfigOptionUpdate{SessionUpdate: updConfigOptions, ConfigOptions: set.ConfigOptions}})
}

// A context_profile switch during a running prompt is refused as busy.
func TestContextProfileBusyMidRun(t *testing.T) {
	work := t.TempDir()
	if err := os.WriteFile(filepath.Join(work, "victim.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newScript(t, toolTurn([2]string{"shell", `{"command":"rm victim.txt"}`}), textTurn("done"))
	c := startClient(t, askOptions(t, s))
	sid := c.newSession(work)
	entered := make(chan struct{})
	release := make(chan struct{})
	c.onPermission = func(RequestPermissionRequest) RequestPermissionResponse {
		close(entered)
		<-release
		return selected(optAllowOnce)
	}
	done := make(chan struct{})
	go func() {
		c.prompt(sid, "delete it")
		close(done)
	}()
	<-entered
	_, err := c.call("session/set_config_option", map[string]any{"sessionId": sid, "configId": "context_profile", "value": "full"})
	if err == nil || err.Code != codeInvalidRequest || !strings.Contains(err.Message, "wait for the current prompt") {
		close(release)
		<-done
		t.Fatalf("mid-run context_profile switch: %+v", err)
	}
	close(release)
	<-done
}

// L-5: with profile=compact on a 64K window, auto resolves compact; the
// Balanced option in the picker still names the target it would configure
// when selected (from the balanced policy, not from auto/the current one).
func TestContextProfileBalancedOptionTargetOnCompactWindow(t *testing.T) {
	s := newScript(t)
	cfg := `{"model":"fake/m","context":{"profile":"compact","targetTokens":32000},
		"providers":{"fake":{"baseUrl":%q,"protocol":"openai-completions","auth":"api_key","apiKey":"env:MOCA_T_KEY",
		"models":{"m":{"contextWindow":65536}}}}}`
	c := startClient(t, testOptionsWith(t, s, cfg, s.srv.URL))
	res, err := c.call("session/new", NewSessionRequest{Cwd: t.TempDir(), MCPServers: []json.RawMessage{}})
	if err != nil {
		t.Fatal(err.Message)
	}
	var r NewSessionResponse
	json.Unmarshal(res, &r)
	opt := optionOf(t, r.ConfigOptions, "context_profile")
	if opt.CurrentValue != "compact" {
		t.Fatalf("CurrentValue = %q, want compact", opt.CurrentValue)
	}
	byVal := map[string]ConfigOptionValue{}
	for _, v := range opt.Options {
		byVal[v.Value] = v
	}
	if !strings.Contains(byVal["balanced"].Description, "32k target") {
		t.Fatalf("balanced option must resolve its own target when auto is compact: %q", byVal["balanced"].Description)
	}
	if strings.Contains(byVal["compact"].Description, "target") {
		t.Fatalf("compact option has no soft target: %q", byVal["compact"].Description)
	}
}
