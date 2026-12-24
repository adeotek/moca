package acp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/provider"
	"github.com/adeotek/moca/internal/skills"
)

// Options configures Serve; cmd/moca fills it from the config and flags.
type Options struct {
	Config     config.Config
	ConfigPath string
	Model      string // --model override ("" = config)
	Effort     string // --effort override
	Mode       string // --mode value ("" = resolved per session)
	// Trust decides project trust for a session's workdir (cmd/moca's
	// resolver: flag > yolo > saved trust.json decision > trusted). nil
	// trusts every workdir (tests).
	Trust   func(cwd string) (bool, error)
	Version string
	HTTP    *http.Client // nil = the provider default (cmd/moca); tests inject one

	testEmit func(*session) // tests only: runs on a new session once it is ready
}

// Server maps ACP sessions onto moca agents.
type Server struct {
	opts     Options
	conn     *Conn
	mu       sync.Mutex
	sessions map[string]*session
	// the client's advertised session extensions (guarded by mu)
	notices, compaction bool
}

// Serve speaks ACP on r/w until r ends or ctx is done, then closes every
// session's agent (which also stops its MCP servers).
func Serve(ctx context.Context, r io.Reader, w io.Writer, o Options) error {
	srv := &Server{opts: o, sessions: map[string]*session{}}
	srv.conn = NewConn(w, srv)
	err := srv.conn.Serve(ctx, r)
	srv.closeAll()
	return err
}

func (srv *Server) closeAll() {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for id, s := range srv.sessions {
		s.agent.Close()
		delete(srv.sessions, id)
	}
}

func decode[T any](params json.RawMessage) (T, error) {
	var v T
	if len(params) == 0 {
		params = json.RawMessage("{}")
	}
	if err := json.Unmarshal(params, &v); err != nil {
		return v, invalidParams("invalid params: %v", err)
	}
	return v, nil
}

func (srv *Server) Request(ctx context.Context, method string, params json.RawMessage) (any, error) {
	slog.Debug("acp request", "method", method)
	switch method {
	case "initialize":
		return srv.initialize(params)
	case "authenticate":
		return srv.authenticate(ctx, params)
	case "session/new":
		return srv.newSession(ctx, params)
	case "session/prompt":
		return srv.prompt(ctx, params)
	case "session/set_mode":
		return srv.setMode(params)
	case "session/set_config_option":
		return srv.setConfigOption(params)
	case "session/list":
		return srv.listSessions(params)
	case "session/load":
		return srv.loadSession(ctx, params)
	case "session/close":
		return srv.closeSession(params)
	case "session/resume":
		return srv.resumeSession(ctx, params)
	case "session/delete":
		return srv.deleteSession(params)
	}
	return nil, &RPCError{Code: codeMethodNotFound, Message: "method not found: " + method}
}

func (srv *Server) Notify(ctx context.Context, method string, params json.RawMessage) {
	if method != "session/cancel" {
		slog.Debug("acp: ignored notification", "method", method)
		return
	}
	n, err := decode[CancelNotification](params)
	if err != nil {
		return
	}
	if s, ok := srv.get(n.SessionID); ok {
		s.cancelPrompt()
	}
}

func (srv *Server) initialize(params json.RawMessage) (any, error) {
	req, err := decode[InitializeRequest](params)
	if err != nil {
		return nil, err
	}
	if sc := req.ClientCapabilities.Session; sc != nil {
		srv.mu.Lock()
		srv.notices, srv.compaction = sc.Notices != nil, sc.Compaction != nil
		srv.mu.Unlock()
	}
	return InitializeResponse{
		ProtocolVersion: ProtocolVersion,
		AgentCapabilities: AgentCapabilities{
			LoadSession:         true,
			PromptCapabilities:  PromptCapabilities{EmbeddedContext: true},
			SessionCapabilities: SessionCapabilities{List: &struct{}{}, Delete: &struct{}{}, Resume: &struct{}{}, Close: &struct{}{}},
		},
		AuthMethods: []AuthMethod{authMethodLogin},
		AgentInfo:   Implementation{Name: "moca", Title: "moca", Version: srv.opts.Version},
	}, nil
}

// authMethodLogin is the one method initialize advertises: ACP's default
// `agent` kind (no `type` field), whose id is what `authenticate` receives.
//
// Not the `terminal` kind, deliberately. ACP says an agent may advertise a
// terminal method only when the client enabled its terminal authentication
// capability, and the client then re-runs the configured agent invocation
// interactively — for `moca acp` that is a second ACP server on a terminal,
// not a login (and `moca login` needs a provider name on the command line, so
// it cannot be expressed as appended args). The `agent` kind is what moca
// actually does: it resolves the credential itself and reports the result.
var authMethodLogin = AuthMethod{
	ID:          "login",
	Name:        "Sign in",
	Description: "Run `moca login <provider>` in a terminal (API key, or the OpenAI subscription flow), then set \"model\" in the config or pass --model to `moca acp`.",
}

// authenticate answers the method initialize advertises. There is nothing to
// hand over — moca's credentials live in ~/.config/moca/auth.json, outside the
// editor — so the call re-checks the configured model's credential and reports
// success, or the same error `session/new` would have given, which names the
// fix. It is never a bare no-op success: an editor that offers "Sign in" must
// not be told it worked while no credential resolves.
func (srv *Server) authenticate(ctx context.Context, params json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := decode[AuthenticateRequest](params)
	if err != nil {
		return nil, err
	}
	if req.MethodID != authMethodLogin.ID {
		return nil, invalidParams("unknown authentication method %q: moca advertises %q", req.MethodID, authMethodLogin.ID)
	}
	// No model is session/new's answer too: checkModel alone would report
	// SplitModel's complaint about an empty string, not the fix.
	if srv.opts.Model == "" && srv.opts.Config.Model == "" {
		return nil, srv.noModel()
	}
	o := agent.StartOptions{Config: srv.opts.Config, Model: srv.opts.Model, HTTP: srv.opts.HTTP}
	if _, err := srv.checkModel(ctx, o); err != nil {
		return nil, err
	}
	return AuthenticateResponse{}, nil
}

// clientSupports reports the client's notices and compaction extensions:
// ACP forbids sending those updates to a client that did not advertise them.
func (srv *Server) clientSupports() (notices, compaction bool) {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	return srv.notices, srv.compaction
}

func (srv *Server) add(s *session) {
	srv.mu.Lock()
	srv.sessions[s.id] = s
	srv.mu.Unlock()
}

func (srv *Server) remove(id string) {
	srv.mu.Lock()
	delete(srv.sessions, id)
	srv.mu.Unlock()
}

func (srv *Server) get(id string) (*session, bool) {
	srv.mu.Lock()
	defer srv.mu.Unlock()
	s, ok := srv.sessions[id]
	return s, ok
}

func (srv *Server) lookup(id string) (*session, error) {
	if s, ok := srv.get(id); ok {
		// A request that names this id proves the client already has it, so
		// the updates session/new held back (§markReady) may flow now: flush
		// them before this request's own notifications, or they would queue
		// behind its response and arrive out of order.
		s.markReady()
		return s, nil
	}
	return nil, notFound("unknown session %q", id)
}

// sessionConfig validates cwd and returns the config for a session there
// (the --model override, and the project file when the workdir is trusted)
// plus the trust decision. requireModel gates the "no model configured"
// error: a new session needs one, while a stored session (load/resume) uses
// the model recorded in its header — a config without "model" must not block
// it (the same rule as the CLI, where the check gates -p, not --resume).
func (srv *Server) sessionConfig(cwd string, requireModel bool) (config.Config, bool, error) {
	cfg := srv.opts.Config
	if !filepath.IsAbs(cwd) {
		return cfg, false, invalidParams("cwd must be an absolute path, got %q", cwd)
	}
	if fi, err := os.Stat(cwd); err != nil || !fi.IsDir() {
		return cfg, false, invalidParams("cwd %s is not a directory", cwd)
	}
	if srv.opts.Model != "" {
		cfg.Model = srv.opts.Model
	}
	if requireModel && cfg.Model == "" {
		return cfg, false, srv.noModel()
	}
	trusted := true
	if srv.opts.Trust != nil {
		t, err := srv.opts.Trust(cwd)
		if err != nil {
			return cfg, false, &RPCError{Code: codeInternal, Message: err.Error()}
		}
		trusted = t
	}
	if trusted {
		p, err := config.LoadProject(cwd)
		if err != nil {
			return cfg, false, &RPCError{Code: codeInternal, Message: err.Error()}
		}
		cfg.Project = p
	}
	return cfg, trusted, nil
}

// noModel is the answer to a session/new or an authenticate with no model
// configured. -32603, not ACP's auth-required: the fix is outside the editor
// (run `moca login <provider>` in a terminal, set "model"), and a -32000 hides
// that text behind "Authentication required". The advertised `login` method
// makes the affordance discoverable, but calling it cannot configure a model
// either — so the error still carries the fix as itself (§9.5).
func (srv *Server) noModel() *RPCError {
	return &RPCError{Code: codeInternal, Message: fmt.Sprintf(
		"no model configured: run `moca login <provider>` in a terminal, then set \"model\" in %s (or pass --model to `moca acp`)", srv.opts.ConfigPath)}
}

// checkModel rejects a session whose configured model is unknown or whose
// provider has no usable credential, before anything starts. Both are -32603
// with moca's own fix in the message (run `moca login`, name the model): the
// credential lives outside the editor, so ACP's auth-required would replace
// the fix with a prompt that cannot succeed (§9.5). `authenticate` runs the
// same check, so the editor's sign-in affordance reports the same answer.
//
// The registry is the session's own (agent.OpenRegistry: the --model flag
// applied, a local provider it names added, every provider's list — a
// configured Ollama's included — discovered before Verify gates the model,
// whose message names the nearest discovered ids for a typo). session/new
// hands it to agent.Start, so a session discovers once.
// initTransport binds an initial request's context (e.g. session/new or
// authenticate) to HTTP discovery calls until detach is called, so
// $/cancel_request aborts in-flight discovery without tying later session turns
// to the finished request context.
type initTransport struct {
	base http.RoundTripper
	mu   sync.RWMutex
	ctx  context.Context
}

type cancelBody struct {
	io.ReadCloser
	cleanup func()
}

func (b *cancelBody) Close() error {
	err := b.ReadCloser.Close()
	b.cleanup()
	return err
}

func (t *initTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	base := t.base
	if base == nil {
		base = http.DefaultTransport
	}
	t.mu.RLock()
	c := t.ctx
	t.mu.RUnlock()
	if c == nil {
		return base.RoundTrip(req)
	}
	if err := c.Err(); err != nil {
		return nil, err
	}
	rctx, cancel := context.WithCancel(req.Context())
	stop := context.AfterFunc(c, cancel)
	resp, err := base.RoundTrip(req.Clone(rctx))
	if err != nil {
		stop()
		cancel()
		return nil, err
	}
	resp.Body = &cancelBody{
		ReadCloser: resp.Body,
		cleanup: func() {
			stop()
			cancel()
		},
	}
	return resp, nil
}

func (t *initTransport) detach() {
	t.mu.Lock()
	t.ctx = nil
	t.mu.Unlock()
}

func bindInitHTTP(ctx context.Context, hc *http.Client) (*http.Client, func()) {
	if hc == nil {
		// Production (cmd/moca) passes nil and the registry substitutes
		// provider.DefaultHTTPClient; binding a copy of that client is what
		// makes $/cancel_request reach an in-flight discovery call.
		hc = provider.DefaultHTTPClient()
	}
	tr := &initTransport{base: hc.Transport, ctx: ctx}
	c := *hc
	c.Transport = tr
	return &c, tr.detach
}

func (srv *Server) checkModel(ctx context.Context, o agent.StartOptions) (*provider.Registry, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var detach func()
	o.HTTP, detach = bindInitHTTP(ctx, o.HTTP)
	defer detach()
	reg, err := agent.OpenRegistry(o)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &RPCError{Code: codeInternal, Message: err.Error()}
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	model := o.Model
	if model == "" {
		model = o.Config.Model
	}
	if err := reg.CheckCredential(model); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &RPCError{Code: codeInternal, Message: err.Error()}
	}
	return reg, nil
}

// discardStarted closes a just-started agent and removes the header-only
// session transcript agent.Start created, so a cancelled session/new leaves
// no empty, resumable session behind (same close-then-remove order as
// agent.Start's own build-failure cleanup).
func discardStarted(a *agent.Agent) {
	sw := a.Session()
	_ = a.Close()
	if sw != nil && sw.Created() {
		if rmErr := os.Remove(sw.Path()); rmErr != nil {
			slog.Debug("acp cancelled start: session file remains", "path", sw.Path(), "err", rmErr)
		}
	}
}

func (srv *Server) startOptions(cfg config.Config, s *session) agent.StartOptions {
	mode, plan := config.ResolveMode(srv.opts.Mode, cfg)
	slog.Info("mode", "mode", mode, "plan", plan) // final: after the project layer (§13.5)
	return agent.StartOptions{Config: cfg, Workdir: s.cwd, Model: srv.opts.Model, Effort: srv.opts.Effort,
		Trusted: s.trusted, Mode: agent.PermMode(mode), Plan: plan, Ask: s.ask, Emit: s.emit,
		HTTP: srv.opts.HTTP, Slug: "acp", ConfigPath: srv.opts.ConfigPath}
}

func (srv *Server) newSession(ctx context.Context, params json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	req, err := decode[NewSessionRequest](params)
	if err != nil {
		return nil, err
	}
	cfg, trusted, err := srv.sessionConfig(req.Cwd, true)
	if err != nil {
		return nil, err
	}
	if len(req.MCPServers) > 0 {
		slog.Debug("acp: client MCP servers ignored", "count", len(req.MCPServers))
	}
	// The session exists before the check: the registry's retry notices and
	// discovery warnings go to its emitter (held until the client has the id).
	s := newSession(srv, req.Cwd, trusted)
	o := srv.startOptions(cfg, s)
	reg, err := srv.checkModel(ctx, o)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	o.Registry = reg
	a, err := agent.Start(o)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, &RPCError{Code: codeInternal, Message: err.Error()}
	}
	if err := ctx.Err(); err != nil {
		// The session file was already created and its header written; a
		// cancelled session/new must not leave that header-only transcript
		// behind (it would list as an empty session and be resumable).
		discardStarted(a)
		return nil, err
	}
	s.attach(a)
	srv.add(s)
	slog.Info("acp session", "session", s.id, "trusted", s.trusted)
	s.reloadCommands()
	return Deferred{Result: NewSessionResponse{SessionID: s.id, Modes: s.modeState(), ConfigOptions: s.configOptions()}, Then: func() {
		s.markReady()
		if srv.opts.testEmit != nil {
			srv.opts.testEmit(s)
		}
		s.sendCommands()
	}}, nil
}

func (srv *Server) prompt(ctx context.Context, params json.RawMessage) (any, error) {
	req, err := decode[PromptRequest](params)
	if err != nil {
		return nil, err
	}
	s, err := srv.lookup(req.SessionID)
	if err != nil {
		return nil, err
	}
	runCtx, err := s.begin(ctx)
	if err != nil {
		return nil, err
	}
	defer s.end()
	text, err := flatten(s.cwd, req.Prompt)
	if err != nil {
		return nil, err
	}
	// The typed text is the prompt's `text` blocks only: flatten inlines
	// `resource` blocks as fenced text, so the joined string cannot serve
	// (Decision 15).
	typedSrc := textBlocks(req.Prompt)
	exp := s.expand(text, typedSrc)
	switch exp.kind {
	case cmdFold:
		return s.foldPrompt()
	case cmdCompact:
		// Focus comes from the typed text blocks only: an embedded resource
		// must never supply compaction instructions (Decision 15).
		args := ""
		if typed := strings.TrimSpace(typedSrc); strings.HasPrefix(typed, "/") && !strings.HasPrefix(typed, "//") {
			if name, a := skills.SplitCommand(typed); name == "compact" {
				args = a
			}
		}
		return s.compactPrompt(runCtx, agent.ParseCompactArgs(args))
	}
	expanded, rem := exp.text, exp.kind == cmdRemember
	var out agent.Outcome
	if rem {
		// "/remember <args>" — the rule is the user's own text blocks, split the
		// way expand split it; an attachment never supplies it, so text blocks
		// holding only "/remember" leave nothing to record (Agent.Remember refuses).
		_, args := skills.SplitCommand(strings.TrimSpace(typedSrc))
		expanded = agent.RememberRequest(args)
		out, err = s.agent.Remember(runCtx, args) // the run STARTS here; the signal is structural (C4)
	} else {
		typed := strings.TrimSpace(typedSrc)
		if strings.HasPrefix(typed, "/") && !strings.HasPrefix(typed, "//") && expanded != text {
			_, typed = skills.SplitCommand(typed) // a template/skill expansion: only its args were typed (a `//` escape is plain text)
		}
		out, err = s.agent.RunWith(runCtx, expanded, agent.RunOpts{Typed: typed})
	}
	if s.reloadCommands() {
		s.sendCommands()
	}
	if err == nil {
		s.sendInfo(expanded)
	}
	s.reportConfig()
	return s.stopReason(runCtx, out, err)
}

// foldPrompt runs the reserved /fold command: fold completed earlier turns'
// intermediate tool results to spill-pointer stubs at $0 (§14.2). Refusals
// and no-ops are a message and a normal end_turn, never an internal error;
// sendInfo is skipped so an untitled session is not named "/fold".
func (s *session) foldPrompt() (any, error) {
	n, saved, err := s.agent.FoldCompletedTurns(1)
	switch {
	case errors.Is(err, agent.ErrFoldHistoryBound):
		s.send(s.chunk(updAgentMessage, err.Error()))
		s.nextMessage()
		return PromptResponse{StopReason: stopEndTurn}, nil
	case err != nil:
		slog.Info("acp fold failed", "session", s.id)
		return nil, &RPCError{Code: codeInternal, Message: err.Error()}
	case n == 0:
		s.send(s.chunk(updAgentMessage, "nothing to fold"))
		s.nextMessage()
		return PromptResponse{StopReason: stopEndTurn}, nil
	}
	s.send(s.chunk(updAgentMessage, fmt.Sprintf("folded %d tool results (~%s tokens saved)", n, fmtWindowACP(saved))))
	s.nextMessage()
	s.sendUsage()
	s.reportConfig()
	return PromptResponse{StopReason: stopEndTurn}, nil
}

// compactPrompt runs the reserved /compact [--all] [focus] command: a manual
// compaction off the run loop, cancellable through session/cancel. The
// Compacted event already streamed the summary/update (or a fallback line);
// the UsageUpdate is sent again so the editor's context meter drops at once.
func (s *session) compactPrompt(ctx context.Context, opts agent.CompactOpts) (any, error) {
	err := s.agent.CompactWithOptions(ctx, opts)
	if ctx.Err() != nil || errors.Is(err, context.Canceled) {
		return PromptResponse{StopReason: stopCancelled}, nil
	}
	if errors.Is(err, agent.ErrNothingToCompact) {
		s.send(s.chunk(updAgentMessage, "nothing to compact"))
		s.nextMessage()
		return PromptResponse{StopReason: stopEndTurn}, nil
	}
	if err != nil {
		slog.Info("acp compact failed", "session", s.id)
		return nil, &RPCError{Code: codeInternal, Message: err.Error()}
	}
	s.sendUsage()
	s.reportConfig()
	return PromptResponse{StopReason: stopEndTurn}, nil
}
