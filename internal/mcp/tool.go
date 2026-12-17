package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

// cutRunes returns s shortened to at most n bytes on a rune boundary.
func cutRunes(s string, n int) string {
	if n >= len(s) {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// ProxyTool is the `mcp` tool (§10.5): a fixed ~200-token schema in front of
// every configured server's tools, which are never injected into the prompt.
type ProxyTool struct {
	m       *Manager
	approve map[string][]string
	mu      sync.Mutex
	session map[string]bool // allow-always in this session: "server/tool"
}

func NewTool(m *Manager, servers map[string]config.MCPServer) *ProxyTool {
	p := &ProxyTool{m: m, approve: map[string][]string{}, session: map[string]bool{}}
	for n, s := range servers {
		p.approve[n] = s.Approve
	}
	return p
}

// Spec returns the frozen phase-2 schema, byte-identical.
func (p *ProxyTool) Spec() llm.ToolSpec { return tools.MCPSpec() }

func isTrue(b *bool) bool { return b != nil && *b }

// Allowed: a read-only, non-destructive tool runs freely; everything else
// needs the server's approve list (or "*") or an allow-always from this
// session. No name-pattern heuristics.
func (p *ProxyTool) Allowed(server, tool string, a Annotations) bool {
	if isTrue(a.ReadOnlyHint) && !isTrue(a.DestructiveHint) {
		return true
	}
	if l := p.approve[server]; slices.Contains(l, "*") || slices.Contains(l, tool) {
		return true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.session[server+"/"+tool]
}

func errResult(format string, a ...any) tools.Result {
	return tools.Result{Content: fmt.Sprintf(format, a...), IsError: true}
}

// mcpCallFact maps an error from the manager's Call to the host fact a nested
// caller needs. A failure before the request was sent (a start failure, a
// not-sent write, a rejected expired session) is not_started; a sent request
// stopped on its deadline, cancelled, or lost with a dead transport may have
// executed and is outcome_unknown; a server that answered with its own JSON-RPC
// error completed the invocation (with an error result); anything else is
// ambiguous, never assumed not to have run.
func mcpCallFact(err error) tools.MCPFact {
	var ns *notStartedError
	var te *callTimeoutError
	var rpc *rpcError
	switch {
	case errors.As(err, &ns), errors.Is(err, errNotSent), errors.Is(err, errSessionExpired):
		return tools.MCPFact{Outcome: tools.EffectNotStarted}
	case errors.As(err, &te):
		return tools.MCPFact{Outcome: tools.EffectUnknown, Cause: "timeout"}
	case errors.Is(err, context.DeadlineExceeded):
		return tools.MCPFact{Outcome: tools.EffectUnknown, Cause: "timeout"}
	case errors.Is(err, context.Canceled):
		return tools.MCPFact{Outcome: tools.EffectUnknown, Cause: "cancelled"}
	case errors.Is(err, errTransportDead):
		return tools.MCPFact{Outcome: tools.EffectUnknown, Cause: "transport"}
	case errors.As(err, &rpc):
		return tools.MCPFact{Outcome: tools.EffectCompleted}
	}
	return tools.MCPFact{Outcome: tools.EffectUnknown, Cause: "host"}
}

// mcpMaxOutput is the model-facing cap of a call result; the rest spills
// to an overflow file (tools.Spill).
const mcpMaxOutput = 12_000

func (p *ProxyTool) Run(ctx context.Context, env *tools.Env, input json.RawMessage) tools.Result {
	var a struct {
		Action string          `json:"action"`
		Server string          `json:"server"`
		Tool   string          `json:"tool"`
		Args   json.RawMessage `json:"args"`
		Query  string          `json:"query"`
	}
	// T-8: strict on the outer object. A misspelled field ("arguments" for
	// "args") was silently dropped and the server was called with {} — a write
	// tool ran with no arguments instead of telling the model it guessed wrong.
	dec := json.NewDecoder(bytes.NewReader(input))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&a); err != nil {
		return errResult("invalid arguments: %v", err)
	}
	switch a.Action {
	case "search":
		hits, notes, err := p.m.Search(ctx, a.Query, a.Server)
		if err != nil {
			return errResult("%v", err)
		}
		var sb strings.Builder
		if len(hits) == 0 {
			sb.WriteString("[no matching MCP tools]")
			for _, n := range notes {
				sb.WriteString("\n[" + n + "]")
			}
			return tools.Result{Content: sb.String(), Summary: "search " + a.Query}
		}
		for _, h := range hits {
			d := h.Description
			if len(d) > 160 {
				d = cutRunes(d, 157) + "..."
			}
			fmt.Fprintf(&sb, "%s/%s — %s\n", h.Server, h.Tool, strings.Join(strings.Fields(d), " "))
		}
		for _, n := range notes {
			sb.WriteString("[" + n + "]\n")
		}
		sb.WriteString("[describe before calling]")
		return tools.Result{Content: sb.String(), Summary: fmt.Sprintf("search %q (%d)", a.Query, len(hits))}
	case "describe":
		if a.Server == "" || a.Tool == "" {
			return errResult("action=describe needs server and tool")
		}
		t, err := p.m.Describe(ctx, a.Server, a.Tool)
		if err != nil {
			return errResult("%v", err)
		}
		var schema []byte
		if len(t.InputSchema) > 0 {
			var v any
			json.Unmarshal(t.InputSchema, &v)
			schema, _ = json.MarshalIndent(v, "", "  ")
		}
		return tools.Result{Content: fmt.Sprintf("%s/%s\n%s\nannotations: readOnly=%v destructive=%v\ninput schema:\n%s",
			a.Server, t.Name, t.Description, isTrue(t.Annotations.ReadOnlyHint), isTrue(t.Annotations.DestructiveHint), schema),
			Summary: "describe " + a.Server + "/" + a.Tool}
	case "call":
		// The codemode live lane listens for the host fact the model-facing
		// text cannot carry: did the invocation reach the server? A direct
		// call has no sink, so this changes nothing for it.
		fact := tools.MCPFact{Outcome: tools.EffectNotStarted}
		defer func() { tools.ReportMCPFact(ctx, fact) }()
		if a.Server == "" || a.Tool == "" {
			return errResult("action=call needs server and tool")
		}
		t, err := p.m.Describe(ctx, a.Server, a.Tool) // starts the server, gives fresh annotations
		if err != nil {
			return errResult("%v", err) // no tools/call was sent: not_started
		}
		if !p.Allowed(a.Server, a.Tool, t.Annotations) {
			ans := tools.Deny
			if env.Ask != nil {
				// The approval shows the whole call as the model sent it: the
				// arguments alone hid which server and tool would run (T-8).
				ans = env.Ask(ctx, tools.Question{Kind: "mcp", Subject: a.Server + "/" + a.Tool, Detail: string(input), CanAlways: true})
			}
			if !ans.Allows() { // Deny, and any answer this build does not know
				fact.Outcome = tools.EffectRefused
				return errResult("refused: %s/%s is not marked read-only and is not in mcp.servers.%s.approve; the user did not approve it",
					a.Server, a.Tool, a.Server)
			}
			if ans == tools.AllowAlways || ans == tools.AllowSession {
				p.mu.Lock()
				p.session[a.Server+"/"+a.Tool] = true
				p.mu.Unlock()
			}
		}
		// A direct MCP call is an external, unverifiable effect (P6b): it gets
		// the same content-free journal intent before dispatch and outcome
		// after that a live-lane call gets. An index read (search/describe)
		// is not an effect and never reaches this branch. The live lane has
		// already journaled around its proxy call, so it clears Journal on the
		// copy it passes and the two never record the same effect twice.
		var effect *tools.JournalEffect
		if env.Journal != nil || env.JournalRequired {
			if env.Journal == nil {
				fact.Outcome = tools.EffectRefused
				return errResult("refused: the crash journal could not be opened with verified exclusive ownership; the %s/%s call was not made (%s)", a.Server, a.Tool, tools.JournalRemedy)
			}
			id, ok := env.NextEffect()
			if !ok {
				fact.Outcome = tools.EffectRefused
				return errResult("refused: this call has no persistence identity (no journal-anchored outer tool_use entry), so the %s/%s call was not made unrecorded", a.Server, a.Tool)
			}
			if err := env.Journal.BeginLive(); err != nil {
				fact.Outcome = tools.EffectRefused
				return errResult("refused: the crash journal could not record this MCP call before it was made (%v); it was not made (%s)", err, tools.JournalRemedy)
			}
			e := tools.JournalEffect{Seq: id.Seq, Op: "mcp"}
			if err := env.Journal.EffectIntent(e); err != nil {
				_ = env.Journal.Abort("the MCP call's journal intent could not be recorded")
				fact.Outcome = tools.EffectRefused
				return errResult("refused: the crash journal could not record this MCP call's intent (%v); it was not made (%s)", err, tools.JournalRemedy)
			}
			effect = &e
			defer func() {
				if err := env.Journal.EffectOutcome(*effect, fact.Outcome, fact.Cause); err != nil {
					slog.Debug("mcp: effect outcome could not be journaled; a resume reports it unknown", "seq", effect.Seq, "err", err)
				}
			}()
		}
		if err := tools.MCPBeforeDispatch(ctx); err != nil {
			fact.Outcome = tools.EffectRefused
			return errResult("%v", err)
		}
		res, _, err := p.m.Call(ctx, a.Server, a.Tool, a.Args)
		if err != nil {
			fact = mcpCallFact(err)
			return errResult("%v", err)
		}
		fact.Outcome = tools.EffectCompleted
		var parts []string
		for _, c := range res.Content {
			if c.Type == "text" {
				parts = append(parts, c.Text)
			} else {
				parts = append(parts, fmt.Sprintf("[%s omitted]", c.Type))
			}
		}
		full := strings.Join(parts, "\n")
		out := tools.Truncate(full, mcpMaxOutput)
		if len(full) > mcpMaxOutput {
			if note, _ := tools.Spill(env, "mcp", full); note != "" {
				out += "\n" + note
			}
		}
		return tools.Result{Content: out, IsError: res.IsError, Summary: a.Server + "/" + a.Tool}
	}
	return errResult("action must be search, describe or call")
}

// SearchIndex answers the codemode guest's tools.mcp.search through the same
// index read action=search performs: no approval question belongs to an index
// read, and a cold start is the manager's own ensure→start handshake (which
// pauses the active clock itself through tools.PauseActiveClock).
func (p *ProxyTool) SearchIndex(ctx context.Context, server, query string) ([]tools.MCPHit, error) {
	hits, _, err := p.m.Search(ctx, query, server)
	if err != nil {
		return nil, mcpIndexError(err)
	}
	out := make([]tools.MCPHit, 0, len(hits))
	for _, h := range hits {
		out = append(out, tools.MCPHit{Server: h.Server, Tool: h.Tool, Description: h.Description})
	}
	return out, nil
}

// DescribeIndex answers tools.mcp.describe through the same manager lookup
// action=describe performs.
func (p *ProxyTool) DescribeIndex(ctx context.Context, server, tool string) (tools.MCPToolInfo, error) {
	t, err := p.m.Describe(ctx, server, tool)
	if err != nil {
		return tools.MCPToolInfo{}, mcpIndexError(err)
	}
	schema := t.InputSchema
	if len(schema) > 0 && !json.Valid(schema) {
		schema = nil
	}
	return tools.MCPToolInfo{Server: server, Tool: t.Name, Description: t.Description, InputSchema: schema}, nil
}

// mcpIndexError types an index read's failure for the codemode lane: the two
// lookup misses are the guest's invalid arguments, the run's own context keeps
// its cause, and everything else (a start failure, a transport error) is the
// host's. The manager's text is carried unchanged.
func mcpIndexError(err error) error {
	var us *unknownServerError
	var ut *unknownToolError
	switch {
	case errors.As(err, &us), errors.As(err, &ut):
		return &tools.MCPIndexError{Class: "invalid_args", Message: err.Error()}
	case errors.Is(err, context.Canceled):
		return &tools.MCPIndexError{Class: "cancelled", Message: err.Error()}
	case errors.Is(err, context.DeadlineExceeded):
		return &tools.MCPIndexError{Class: "timeout", Message: err.Error()}
	}
	return &tools.MCPIndexError{Class: "host", Message: err.Error()}
}
