// Command driver runs one ACP campaign session against a moca binary: it
// starts the client, initializes, opens a session, sends one prompt, and
// writes the run record. It never uses testing.T.
//
//	run = go run ./test/evals/acpc/driver -bin ./bin/moca -config arm.jsonc \
//	  -cwd /tmp/work -prompt-file prompt.txt -scope /tmp/work -out run.json \
//	  [-mode ask] [-approve] [-model provider/model]
//
// -mode, -approve and -model are forwarded as `moca acp` flags (mode defaults
// to ask; --approve trusts project resources; -model overrides the config's
// model pin). The campaign driver uses -mode ask -approve.
//
// The consent policy is deny-by-default: only the offered `allow-once`
// option is ever selected, and only when every path the request names
// (title, subject, detail) resolves inside a -scope root (the workdir when no
// -scope is given). Any unverifiable scope, an unknown question, or an
// unoffered option denies. A denial is data, not a driver error: only
// transport and protocol failures exit non-zero.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/adeotek/moca/test/evals/acpc"
)

// scopeList collects a repeatable -scope flag.
type scopeList []string

func (s *scopeList) String() string { return strings.Join(*s, ",") }
func (s *scopeList) Set(v string) error {
	if v == "" {
		return errors.New("empty scope")
	}
	if !filepath.IsAbs(v) {
		return fmt.Errorf("scope must be an absolute root, got %q", v)
	}
	*s = append(*s, v)
	return nil
}

// record is the run artifact.
type record struct {
	SessionID     string           `json:"sessionId"`
	StopReason    string           `json:"stopReason"`
	AssistantText string           `json:"assistantText"`
	Permissions   []map[string]any `json:"permissions"`
	WallMS        int64            `json:"wallMs"`
	Cells         []map[string]any `json:"cells"`
}

func main() {
	var (
		bin        = flag.String("bin", "", "path to the built moca binary (required)")
		config     = flag.String("config", "", "config file passed as --config before the acp subcommand")
		cwd        = flag.String("cwd", "", "session workdir (default: the current directory)")
		promptFile = flag.String("prompt-file", "", "file holding the prompt text (required)")
		deadline   = flag.Duration("deadline", 2*time.Minute, "per-call deadline")
		transcript = flag.String("transcript", "", "optional JSONL transcript path")
		out        = flag.String("out", "", "run record path (default: stdout)")
		mode       = flag.String("mode", "ask", "permission mode passed to `moca acp --mode`")
		approve    = flag.Bool("approve", false, "pass --approve to `moca acp` (trust project resources)")
		model      = flag.String("model", "", "optional --model passed to `moca acp`")
	)
	var scopes scopeList
	flag.Var(&scopes, "scope", "absolute root a permission may touch (repeatable; default: the workdir)")
	flag.Parse()

	if *bin == "" || *promptFile == "" {
		fmt.Fprintln(os.Stderr, "driver: -bin and -prompt-file are required")
		os.Exit(2)
	}
	work, err := filepath.Abs(*cwd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "driver: cwd:", err)
		os.Exit(2)
	}
	if *cwd == "" {
		work, err = os.Getwd()
		if err != nil {
			fmt.Fprintln(os.Stderr, "driver: cwd:", err)
			os.Exit(2)
		}
	}
	promptBytes, err := os.ReadFile(*promptFile)
	if err != nil {
		fmt.Fprintln(os.Stderr, "driver: prompt:", err)
		os.Exit(2)
	}
	prompt := strings.TrimRight(string(promptBytes), "\n")
	if strings.TrimSpace(prompt) == "" {
		fmt.Fprintln(os.Stderr, "driver: prompt file is empty")
		os.Exit(2)
	}

	pol := newPolicy(work, scopes)
	extra := []string{"--mode", *mode}
	if *model != "" {
		extra = append(extra, "--model", *model)
	}
	if *approve {
		extra = append(extra, "--approve")
	}
	rec, err := run(*bin, *config, work, prompt, *deadline, *transcript, extra, pol)
	if err != nil {
		fmt.Fprintln(os.Stderr, "driver:", err)
		os.Exit(1)
	}
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "driver: encode record:", err)
		os.Exit(1)
	}
	b = append(b, '\n')
	if *out == "" {
		os.Stdout.Write(b)
		return
	}
	if dir := filepath.Dir(*out); dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			fmt.Fprintln(os.Stderr, "driver: out dir:", err)
			os.Exit(1)
		}
	}
	if err := os.WriteFile(*out, b, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "driver: out:", err)
		os.Exit(1)
	}
}

// run drives one session and always reaps the child.
func run(bin, config, work, prompt string, deadline time.Duration, transcript string, extra []string, pol *policy) (*record, error) {
	started := time.Now()
	c, err := acpc.Start(acpc.Options{
		Bin:            bin,
		Config:         config,
		Workdir:        work,
		ExtraArgs:      extra,
		Deadline:       deadline,
		Policy:         pol.decide,
		TranscriptPath: transcript,
	})
	if err != nil {
		return nil, err
	}
	closed := false
	closeClient := func() error {
		if closed {
			return nil
		}
		closed = true
		return c.Close()
	}
	defer closeClient()

	ctx := context.Background()
	if _, _, err := c.Call(ctx, "initialize", map[string]any{"protocolVersion": 1}); err != nil {
		return nil, err
	}
	resp, _, err := c.Call(ctx, "session/new", map[string]any{"cwd": work, "mcpServers": []any{}})
	if err != nil {
		return nil, err
	}
	result, _ := resp["result"].(map[string]any)
	sid, _ := result["sessionId"].(string)
	if sid == "" {
		return nil, fmt.Errorf("session/new returned no sessionId: %v", resp)
	}
	resp, _, err = c.Call(ctx, "session/prompt", map[string]any{
		"sessionId": sid,
		"prompt":    []any{map[string]any{"type": "text", "text": prompt}},
	})
	if err != nil {
		return nil, err
	}
	rec := &record{
		SessionID:     sid,
		StopReason:    c.StopReason(resp),
		AssistantText: c.AssistantText(),
		Permissions:   c.Permissions(),
		WallMS:        time.Since(started).Milliseconds(),
		Cells:         c.Cells(),
	}
	if err := closeClient(); err != nil {
		return nil, fmt.Errorf("close: %w", err)
	}
	return rec, nil
}

// policy is the predeclared consent rule: allow-once only, inside scope.
type policy struct {
	cwd   string
	roots []string
}

func newPolicy(cwd string, scopes []string) *policy {
	p := &policy{cwd: canonical(cwd)}
	if len(scopes) == 0 {
		p.roots = []string{p.cwd}
		return p
	}
	for _, s := range scopes {
		p.roots = append(p.roots, canonical(s))
	}
	return p
}

// decide answers one request. Scope doubt denies.
func (p *policy) decide(r acpc.PermissionRequest) acpc.Decision {
	if !offered(r.Options, "allow-once") {
		return acpc.Decision{Reason: "allow-once was not offered"}
	}
	for _, field := range []string{r.Title, r.Subject, r.Detail} {
		if bad := p.outside(field); bad != "" {
			return acpc.Decision{Reason: "path outside the allowed roots: " + bad}
		}
	}
	return acpc.Decision{Option: "allow-once", Reason: "in-scope request"}
}

// outside returns the first path-looking token in text that resolves outside
// every root, or "" when all of them are in scope.
func (p *policy) outside(text string) string {
	for _, raw := range strings.FieldsFunc(text, func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', ';', '|', '&', '(', ')', '<', '>', '`', '"', '\'':
			return true
		}
		return false
	}) {
		tok := strings.Trim(raw, ",[]{}")
		if tok == "" || strings.Contains(tok, "://") {
			continue
		}
		if i := strings.LastIndex(tok, "="); i >= 0 {
			tok = tok[i+1:]
		}
		if tok == "" || strings.HasPrefix(tok, "-") {
			continue
		}
		if !strings.Contains(tok, "/") && !strings.HasPrefix(tok, ".") && !strings.HasPrefix(tok, "~") {
			continue // a bare word is not a path
		}
		if strings.HasPrefix(tok, "~/") {
			home, err := os.UserHomeDir()
			if err != nil {
				return tok
			}
			tok = filepath.Join(home, strings.TrimPrefix(tok, "~/"))
		}
		abs := tok
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(p.cwd, abs)
		}
		abs = canonical(abs)
		if !p.within(abs) {
			return tok
		}
	}
	return ""
}

func (p *policy) within(abs string) bool {
	for _, root := range p.roots {
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			continue
		}
		if rel == "." || (rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))) {
			return true
		}
	}
	return false
}

// canonical resolves symlinks when the path exists and cleans otherwise.
func canonical(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return filepath.Clean(p)
	}
	if res, err := filepath.EvalSymlinks(abs); err == nil {
		return res
	}
	return filepath.Clean(abs)
}

func offered(options []string, id string) bool {
	for _, o := range options {
		if o == id {
			return true
		}
	}
	return false
}
