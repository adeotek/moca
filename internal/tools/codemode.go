package tools

// The codemode tool: one JavaScript program, run in the sandboxed QuickJS
// reactor, whose host calls are served through the session's own root. It is
// declared only in mode "on" (§2, SPECS §4/§10) — the eight frozen builtins and
// their golden are untouched.
//
// The engine (internal/codemode) owns the guest ABI, the call budget, the
// output budget and the batch; this file owns the capability table: read,
// search and ls through codemode.Local rooted at Env.Root, and the two web
// operations through the existing web tool with the SAME env but a
// fail-closed asker — a script-originated fetch that would need a prompt is
// refused, never answered silently.

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/codemode"
	"github.com/adeotek/moca/internal/llm"
)

// codemodeDescription is frozen by internal/tools/codemode_spec_test.go and
// must stay under 768 UTF-8 bytes (§2). It states the synchronous contract, the
// whole guest surface this build wires, and what is absent, so the model
// neither invents Promise.all overlap nor looks for a write or shell op.
const codemodeDescription = "Run JavaScript in a sandboxed QuickJS reactor: the JSON-serializable value the program returns becomes this result, " +
	"and anything the user should see goes through text(). Await every host call: calls run in order and never overlap, so gather independent " +
	"reads in one tools.batchRead (never Promise.all). API: tools.read({path,offset?,limit?}); tools.search({pattern,path?,glob?}); " +
	"tools.ls({path}); tools.batchRead({requests:[{tool:\"read\"|\"search\"|\"ls\",args:{...}}]}) runs 1-16 local calls serially, in order; " +
	"tools.web.search({query}) and tools.web.fetch({url,format?}) use the session's web authority and a fetch needing approval is refused. " +
	"log(s) is diagnostics. Writes and shell are not available in this build."

// codemodeSchema is the outer tool's input: the whole program, plus an optional
// deadline. No other field exists — the engine's ABI rejects what it does not
// know, and this schema says so to the model on the wire.
const codemodeSchema = `{"type":"object","properties":{` +
	`"program":{"type":"string","description":"the whole JavaScript program body"},` +
	`"timeout_ms":{"type":"integer","description":"optional active deadline in milliseconds (1-30000, default 10000)"}},` +
	`"required":["program"],"additionalProperties":false}`

type codemodeTool struct{}

// CodemodeSurface is the mode-on declaration, in order: the codemode tool
// first, then the frozen web tool. Nothing else is declared in mode "on" —
// no builtin, no MCP proxy — so the outer dispatch allowlist is exactly this
// pair (§2).
func CodemodeSurface() []Tool { return []Tool{codemodeTool{}, webTool{}} }

func (codemodeTool) Spec() llm.ToolSpec {
	return llm.ToolSpec{Name: "codemode", Description: codemodeDescription, Schema: json.RawMessage(codemodeSchema)}
}

func (codemodeTool) Run(ctx context.Context, env *Env, input json.RawMessage) Result {
	var a struct {
		Program   string `json:"program"`
		TimeoutMS *int   `json:"timeout_ms"`
	}
	if r := decode(input, &a); r != nil {
		return *r
	}
	if strings.TrimSpace(a.Program) == "" {
		return errorf("invalid arguments: program is required and holds the whole script")
	}
	local, err := codemode.NewLocal(env.Root)
	if err != nil {
		return errorf("codemode: %v", err)
	}
	opts := codemode.Options{}
	if a.TimeoutMS != nil {
		opts.Timeout = time.Duration(*a.TimeoutMS) * time.Millisecond
	}
	start := time.Now()
	res, cerr := codemode.DefaultEngine().Execute(ctx, a.Program, codemodeDispatcher(env, local), opts)
	ms := time.Since(start).Milliseconds()
	if cerr != nil {
		b, _ := json.Marshal(cerr)
		return Result{Content: string(b), IsError: true, Summary: "codemode: " + cerr.Class}
	}
	value := res.Value
	if len(value) == 0 {
		value = json.RawMessage("null")
	}
	texts := res.Texts
	if texts == nil {
		texts = []string{}
	}
	b, err := json.Marshal(struct {
		Value json.RawMessage `json:"value"`
		Text  []string        `json:"text"`
		Log   []string        `json:"log,omitempty"`
		Calls int             `json:"calls"`
		MS    int64           `json:"ms"`
	}{Value: value, Text: texts, Log: res.Logs, Calls: res.Calls, MS: ms})
	if err != nil {
		return errorf("codemode: the result could not be encoded: %v", err)
	}
	return Result{Content: string(b), Summary: fmt.Sprintf("codemode: program ok (%d calls, %dms)", res.Calls, ms)}
}

// codemodeDeny is the asker a script-originated capability call sees: it
// refuses every question. A program may reach the same host as the direct web
// tool, but a prompt belongs to the interactive turn that started it, not to a
// nested call — so a fetch that would ask is refused instead of answered.
func codemodeDeny(context.Context, Question) Answer { return Deny }

// codemodeDispatcher is the capability table the engine's frames resolve
// against. read/search/ls are the local backend; batch elements arrive here one
// at a time (op=call, Index >= 0) because the harness runs the batch serially in
// order; web.fetch/web.search reuse the direct web tool's implementation and
// env, with the fail-closed asker above.
func codemodeDispatcher(env *Env, local *codemode.Local) codemode.DispatchFunc {
	return func(ctx context.Context, call codemode.Call) (json.RawMessage, *codemode.CallError) {
		switch call.Name {
		case "read", "search", "ls":
			return local.Dispatch(ctx, call)
		case "web.fetch":
			return codemodeWebFetch(ctx, env, call.Args)
		case "web.search":
			return codemodeWebSearch(ctx, env, call.Args)
		}
		return nil, &codemode.CallError{Class: "invalid_args", Message: fmt.Sprintf(
			"%q is not served in this build; the script API is tools.read, tools.search, tools.ls, tools.batchRead, tools.web.search and tools.web.fetch", call.Name)}
	}
}

// codemodeWebDoc is the guest-facing fetch result declared by the ABI
// (abi.json's tools.web.fetch.returns).
type codemodeWebDoc struct {
	URL       string `json:"url"`
	Format    string `json:"format"`
	Content   string `json:"content"`
	Bytes     int    `json:"bytes"`
	Truncated bool   `json:"truncated"`
}

func codemodeWebFetch(ctx context.Context, env *Env, raw json.RawMessage) (json.RawMessage, *codemode.CallError) {
	var a struct {
		URL     string `json:"url"`
		Format  string `json:"format"`
		Timeout *int   `json:"timeout"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.web.fetch: " + err.Error()}
	}
	format := a.Format
	if format == "" {
		format = "markdown"
	}
	req, _ := json.Marshal(map[string]any{"op": "fetch", "url": a.URL, "format": format, "timeout": a.Timeout})
	res := webTool{}.Run(ctx, codemodeEnv(env), req)
	if res.IsError {
		return nil, codemodeWebError(res)
	}
	doc := codemodeWebDoc{URL: a.URL, Format: format, Content: res.Content, Bytes: len(res.Content),
		Truncated: strings.Contains(res.Content, "[… truncated:") || strings.Contains(res.Content, "read cap")}
	return codemodeJSON(doc)
}

func codemodeWebSearch(ctx context.Context, env *Env, raw json.RawMessage) (json.RawMessage, *codemode.CallError) {
	var a struct {
		Query      string `json:"query"`
		MaxResults *int   `json:"maxResults"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return nil, &codemode.CallError{Class: "invalid_args", Message: "tools.web.search: " + err.Error()}
	}
	results, bad := webSearchResults(ctx, codemodeEnv(env), a.Query, a.MaxResults)
	if bad != nil {
		return nil, codemodeWebError(*bad)
	}
	return codemodeJSON(struct {
		Query   string      `json:"query"`
		Results []webResult `json:"results"`
	}{Query: strings.TrimSpace(a.Query), Results: results})
}

// codemodeEnv is the same session env with the fail-closed asker: authority
// (jail, read tracker, spill dir, web provider and key) is shared, the answer
// channel is not.
func codemodeEnv(env *Env) *Env {
	cp := *env
	cp.Ask = codemodeDeny
	return &cp
}

// codemodeWebError turns the web tool's model-facing error into a typed host
// error: a refusal keeps its class, anything else is the host's.
func codemodeWebError(res Result) *codemode.CallError {
	class := "host"
	switch {
	case strings.HasPrefix(res.Content, "refused:"):
		class = "refused"
	case strings.HasPrefix(res.Content, "invalid arguments:"):
		class = "invalid_args"
	}
	return &codemode.CallError{Class: class, Message: res.Content}
}

// codemodeJSON encodes one guest-facing value; a value that cannot be encoded
// is a typed host error, never a nil reply the engine would read as null.
func codemodeJSON(v any) (json.RawMessage, *codemode.CallError) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, &codemode.CallError{Class: "host", Message: err.Error()}
	}
	return b, nil
}
