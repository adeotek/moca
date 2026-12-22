// Package acpc is a reusable ACP (Agent Client Protocol) client over stdio.
//
// It is the driver half of the ACP rehearsal gate (`test/evals/acpc`): a child
// `moca acp` process on pipes, JSON-RPC 2.0 on newline-delimited stdin/stdout,
// a decision callback for session/request_permission, a JSONL transcript of
// every frame, and a deadline on every call. It is deliberately not
// testing.T-based: a campaign driver, a rehearsal gate and a one-off probe all
// use the same client, and no code path abandons (leaks) the child: Close
// reaps it on every exit.
package acpc

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Options configures Start.
type Options struct {
	// Bin is the path to the moca binary (required).
	Bin string
	// Config is passed as `--config <Config>` before the `acp` subcommand;
	// empty leaves the binary's own config resolution alone.
	Config string
	// Workdir is the child's working directory and the session cwd the
	// driver passes to session/new.
	Workdir string
	// ExtraArgs are the `moca acp` flags; nil means ["--mode", "ask"].
	ExtraArgs []string
	// Deadline bounds each Call (zero: two minutes). A call over it returns
	// a deadline error; Close still reaps the child.
	Deadline time.Duration
	// Policy answers session/request_permission. nil denies everything.
	Policy func(PermissionRequest) Decision
	// TranscriptPath, when set, receives one JSON object per line for every
	// frame in either direction: {ts, direction, method, id, ...}.
	TranscriptPath string
}

// PermissionRequest is one session/request_permission, flattened.
type PermissionRequest struct {
	// Title is the wire's toolCall.title ("<kind>: <subject>").
	Title string
	// Subject is the title's part after "<kind>: " (the command's
	// constituent list, or the absolute path of a write).
	Subject string
	// Detail is toolCall.rawInput.detail (the untouched command, or the
	// refusal prose of an outside-the-workdir write).
	Detail string
	// Options are the offered optionIds, in wire order.
	Options []string
}

// Decision is a policy's answer. Option=="" denies: the client sends
// {"outcome":{"outcome":"cancelled"}}. Any other value must be an optionId the
// request offered; "allow-once" must carry kind "allow_once" when the wire
// states a kind.
type Decision struct {
	Option string
	Reason string
}

// Client is one `moca acp` child and its ACP connection.
type Client struct {
	opts Options
	cmd  *exec.Cmd
	in   io.WriteCloser

	stderr *lockedBuffer

	transcript *os.File
	trMu       sync.Mutex

	sendMu sync.Mutex
	callMu sync.Mutex
	nextID float64

	readErrMu sync.Mutex
	readErr   error
	lines     chan map[string]any
	readDone  chan struct{}
	stopCh    chan struct{}

	stateMu sync.Mutex
	text    strings.Builder
	perms   []map[string]any
	cells   []map[string]any
	cellIdx map[string]int

	closeOnce sync.Once
	closeErr  error
}

// lockedBuffer is an io.Writer safe to read while the child still writes.
type lockedBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (w *lockedBuffer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.Write(p)
}

func (w *lockedBuffer) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.b.String()
}

// Start launches `moca [--config C] acp <ExtraArgs...>` and its line reader.
func Start(o Options) (*Client, error) {
	if o.Bin == "" {
		return nil, errors.New("acpc: Options.Bin is required")
	}
	extra := o.ExtraArgs
	if len(extra) == 0 {
		extra = []string{"--mode", "ask"}
	}
	args := make([]string, 0, 4+len(extra))
	if o.Config != "" {
		args = append(args, "--config", o.Config)
	}
	args = append(args, "acp")
	args = append(args, extra...)

	c := &Client{
		opts:     o,
		stderr:   &lockedBuffer{},
		lines:    make(chan map[string]any, 4096),
		readDone: make(chan struct{}),
		stopCh:   make(chan struct{}),
		cellIdx:  map[string]int{},
	}
	// The client runs with Dir set to the session's workdir, and a relative
	// program path is resolved by the child after that chdir: ./bin/moca would
	// mean <workdir>/bin/moca. Absolutize here, at the caller's cwd, so the
	// usage example works.
	bin := o.Bin
	if !filepath.IsAbs(bin) {
		abs, err := filepath.Abs(bin)
		if err != nil {
			return nil, fmt.Errorf("acpc: bin: %w", err)
		}
		bin = abs
	}
	c.cmd = exec.Command(bin, args...)
	if o.Workdir != "" {
		abs, err := filepath.Abs(o.Workdir)
		if err != nil {
			return nil, fmt.Errorf("acpc: workdir: %w", err)
		}
		c.cmd.Dir = abs
	}
	c.cmd.Env = os.Environ()
	c.cmd.Stderr = c.stderr

	stdin, err := c.cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("acpc: stdin: %w", err)
	}
	c.in = stdin
	stdout, err := c.cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("acpc: stdout: %w", err)
	}
	if o.TranscriptPath != "" {
		if dir := filepath.Dir(o.TranscriptPath); dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("acpc: transcript dir: %w", err)
			}
		}
		f, err := os.OpenFile(o.TranscriptPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return nil, fmt.Errorf("acpc: transcript: %w", err)
		}
		c.transcript = f
	}
	if err := c.cmd.Start(); err != nil {
		if c.transcript != nil {
			c.transcript.Close()
		}
		return nil, fmt.Errorf("acpc: start %s: %w", o.Bin, err)
	}
	go c.readLoop(stdout)
	return c, nil
}

// readLoop turns stdout lines into frames, records them, and hands them to the
// current Call. A non-JSON-RPC line is a protocol error: no later call can
// trust the stream.
func (c *Client) readLoop(r io.Reader) {
	defer close(c.readDone)
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	for sc.Scan() {
		line := append([]byte(nil), sc.Bytes()...)
		var m map[string]any
		if err := json.Unmarshal(line, &m); err != nil || m["jsonrpc"] != "2.0" {
			c.setReadErr(fmt.Errorf("stdout carried a non-JSON-RPC line: %q", line))
			close(c.lines)
			return
		}
		c.record("in", m)
		select {
		case c.lines <- m:
		case <-c.stopCh:
			close(c.lines)
			return
		}
	}
	if err := sc.Err(); err != nil {
		c.setReadErr(fmt.Errorf("stdout read: %w", err))
	}
	close(c.lines)
}

func (c *Client) setReadErr(err error) {
	c.readErrMu.Lock()
	c.readErr = err
	c.readErrMu.Unlock()
}

func (c *Client) lastReadErr() error {
	c.readErrMu.Lock()
	defer c.readErrMu.Unlock()
	return c.readErr
}

// record appends one frame to the JSONL transcript.
func (c *Client) record(direction string, m map[string]any) {
	if c.transcript == nil {
		return
	}
	rec := make(map[string]any, len(m)+2)
	for k, v := range m {
		rec[k] = v
	}
	rec["ts"] = time.Now().UTC().Format(time.RFC3339Nano)
	rec["direction"] = direction
	b, err := json.Marshal(rec)
	if err != nil {
		return
	}
	c.trMu.Lock()
	c.transcript.Write(append(b, '\n'))
	c.trMu.Unlock()
}

// send writes one JSON-RPC message and records it. It does not assign an id.
func (c *Client) send(v map[string]any) error {
	v["jsonrpc"] = "2.0"
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("acpc: marshal: %w", err)
	}
	c.sendMu.Lock()
	defer c.sendMu.Unlock()
	c.record("out", v)
	if _, err := c.in.Write(append(b, '\n')); err != nil {
		return fmt.Errorf("acpc: write: %w", err)
	}
	return nil
}

// Notify sends a JSON-RPC notification (no id, no response).
func (c *Client) Notify(method string, params any) error {
	return c.send(map[string]any{"method": method, "params": params})
}

// Call sends a request and collects session/update frames until its response.
// session/request_permission requests met on the way are answered through
// Options.Policy. The context and Options.Deadline both bound the wait; on
// expiry a session/prompt in flight is cancelled on the wire, and the error
// wraps context.DeadlineExceeded (or the caller's cancellation).
func (c *Client) Call(ctx context.Context, method string, params any) (map[string]any, []map[string]any, error) {
	c.callMu.Lock()
	defer c.callMu.Unlock()

	limit := c.opts.Deadline
	if limit <= 0 {
		limit = 2 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	c.nextID++
	id := c.nextID
	if err := c.send(map[string]any{"id": id, "method": method, "params": params}); err != nil {
		return nil, nil, err
	}
	var updates []map[string]any
	for {
		select {
		case <-ctx.Done():
			if method == "session/prompt" {
				if p, ok := params.(map[string]any); ok {
					if sid, ok := p["sessionId"].(string); ok && sid != "" {
						// Best effort: let the agent end the wedged turn; Close
						// still kills it if it cannot.
						_ = c.Notify("session/cancel", map[string]any{"sessionId": sid})
					}
				}
			}
			return nil, updates, fmt.Errorf("acpc: %s: %w", method, ctx.Err())
		case m, ok := <-c.lines:
			if !ok {
				err := c.lastReadErr()
				if err == nil {
					err = errors.New("stdout closed")
				}
				return nil, updates, fmt.Errorf("acpc: %s: %w (stderr %q)", method, err, c.stderr.String())
			}
			name, _ := m["method"].(string)
			mid, hasID := m["id"]
			switch {
			case name == "session/update":
				if u := updateOf(m); u != nil {
					updates = append(updates, u)
					c.observe(u)
				}
			case name == "session/request_permission":
				if err := c.answerPermission(m); err != nil {
					return nil, updates, err
				}
			case name != "" && hasID:
				// A server-to-client request this client does not serve.
				_ = c.send(map[string]any{"id": mid, "error": map[string]any{
					"code": -32601, "message": "method not found: " + name}})
			case hasID && sameID(mid, id):
				if e, ok := m["error"]; ok && e != nil {
					return m, updates, fmt.Errorf("acpc: %s: %v", method, e)
				}
				if _, ok := m["result"]; !ok {
					return m, updates, fmt.Errorf("acpc: %s: response has no result: %v", method, m)
				}
				return m, updates, nil
			}
		}
	}
}

func sameID(a, b any) bool {
	af, ok := a.(float64)
	if !ok {
		return false
	}
	bf, ok := b.(float64)
	return ok && af == bf
}

// updateOf returns the session/update payload.
func updateOf(m map[string]any) map[string]any {
	p, ok := m["params"].(map[string]any)
	if !ok {
		return nil
	}
	u, _ := p["update"].(map[string]any)
	return u
}

// observe keeps the assistant text and tool-call cells of the session.
func (c *Client) observe(u map[string]any) {
	kind, _ := u["sessionUpdate"].(string)
	switch kind {
	case "agent_message_chunk":
		content, _ := u["content"].(map[string]any)
		if content == nil {
			return
		}
		if typ, _ := content["type"].(string); typ != "text" {
			return
		}
		text, _ := content["text"].(string)
		if text == "" {
			return
		}
		c.stateMu.Lock()
		c.text.WriteString(text)
		c.stateMu.Unlock()
	case "tool_call", "tool_call_update":
		id, _ := u["toolCallId"].(string)
		if id == "" {
			return
		}
		cell := map[string]any{"toolCallId": id}
		for _, k := range []string{"title", "kind", "status", "name", "content", "rawInput"} {
			if v, ok := u[k]; ok {
				cell[k] = v
			}
		}
		c.stateMu.Lock()
		if i, ok := c.cellIdx[id]; ok {
			for k, v := range cell {
				c.cells[i][k] = v
			}
		} else {
			c.cellIdx[id] = len(c.cells)
			c.cells = append(c.cells, cell)
		}
		c.stateMu.Unlock()
	}
}

// parsePermission flattens a session/request_permission params object.
func parsePermission(params map[string]any) PermissionRequest {
	var pr PermissionRequest
	tc, _ := params["toolCall"].(map[string]any)
	if tc != nil {
		if s, ok := tc["title"].(string); ok {
			pr.Title = s
		}
		if raw, ok := tc["rawInput"].(map[string]any); ok {
			if d, ok := raw["detail"].(string); ok {
				pr.Detail = d
			}
		}
	}
	if pr.Title == "" {
		if s, ok := params["title"].(string); ok {
			pr.Title = s
		}
	}
	if pr.Detail == "" {
		if raw, ok := params["rawInput"].(map[string]any); ok {
			if d, ok := raw["detail"].(string); ok {
				pr.Detail = d
			}
		}
	}
	if i := strings.Index(pr.Title, ": "); i >= 0 {
		pr.Subject = pr.Title[i+2:]
	} else {
		pr.Subject = pr.Title
	}
	if opts, ok := params["options"].([]any); ok {
		for _, o := range opts {
			m, _ := o.(map[string]any)
			if m == nil {
				continue
			}
			if id, ok := m["optionId"].(string); ok && id != "" {
				pr.Options = append(pr.Options, id)
			}
		}
	}
	return pr
}

// optionKinds maps an offered optionId to its kind (absent kinds are omitted).
func optionKinds(params map[string]any) map[string]string {
	out := map[string]string{}
	if opts, ok := params["options"].([]any); ok {
		for _, o := range opts {
			m, _ := o.(map[string]any)
			if m == nil {
				continue
			}
			id, _ := m["optionId"].(string)
			k, _ := m["kind"].(string)
			if id != "" && k != "" {
				out[id] = k
			}
		}
	}
	return out
}

// answerPermission applies the policy and answers one permission request.
func (c *Client) answerPermission(m map[string]any) error {
	params, _ := m["params"].(map[string]any)
	pr := parsePermission(params)
	d := Decision{}
	if c.opts.Policy != nil {
		d = c.opts.Policy(pr)
	}
	option := d.Option
	reason := d.Reason
	if option != "" && !contains(pr.Options, option) {
		option = ""
		reason = strings.TrimSpace(reason + " (option not offered)")
	}
	if option == "allow-once" {
		if k, ok := optionKinds(params)["allow-once"]; ok && k != "allow_once" {
			option = ""
			reason = strings.TrimSpace(reason + " (allow-once offered with kind " + k + ")")
		}
	}
	result := map[string]any{"outcome": map[string]any{"outcome": "cancelled"}}
	if option != "" {
		result = map[string]any{"outcome": map[string]any{"outcome": "selected", "optionId": option}}
	}
	rec := map[string]any{
		"title": pr.Title, "subject": pr.Subject, "detail": pr.Detail,
		"options": pr.Options, "option": option, "reason": reason,
	}
	if v, ok := params["sessionId"]; ok {
		rec["sessionId"] = v
	}
	if tc, ok := params["toolCall"].(map[string]any); ok {
		if id, ok := tc["toolCallId"]; ok {
			rec["toolCallId"] = id
		}
	}
	c.stateMu.Lock()
	c.perms = append(c.perms, rec)
	c.stateMu.Unlock()
	return c.send(map[string]any{"id": m["id"], "result": result})
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// AssistantText is the concatenation of every agent_message_chunk text seen.
func (c *Client) AssistantText() string {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	return c.text.String()
}

// Permissions returns the recorded permission answers, in arrival order:
// title/subject/detail/options plus the chosen option ("" = denied) and the
// policy's reason.
func (c *Client) Permissions() []map[string]any {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	out := make([]map[string]any, len(c.perms))
	for i, p := range c.perms {
		cp := make(map[string]any, len(p))
		for k, v := range p {
			cp[k] = v
		}
		out[i] = cp
	}
	return out
}

// Cells returns the session's tool-call rows (one per toolCallId, last status
// wins): the unit a campaign scores observed mechanism use on.
func (c *Client) Cells() []map[string]any {
	c.stateMu.Lock()
	defer c.stateMu.Unlock()
	out := make([]map[string]any, len(c.cells))
	for i, p := range c.cells {
		cp := make(map[string]any, len(p))
		for k, v := range p {
			cp[k] = v
		}
		out[i] = cp
	}
	return out
}

// StopReason returns resp.result.stopReason ("" when absent).
func (c *Client) StopReason(resp map[string]any) string {
	if resp == nil {
		return ""
	}
	result, _ := resp["result"].(map[string]any)
	if result == nil {
		return ""
	}
	s, _ := result["stopReason"].(string)
	return s
}

// Stderr returns the child's captured stderr so far.
func (c *Client) Stderr() string { return c.stderr.String() }

// PID returns the child's process id (0 before Start).
func (c *Client) PID() int {
	if c.cmd == nil || c.cmd.Process == nil {
		return 0
	}
	return c.cmd.Process.Pid
}

// Exited reports whether the child has been reaped (Wait returned).
func (c *Client) Exited() bool {
	return c.cmd != nil && c.cmd.ProcessState != nil
}

// Close closes stdin, waits for stdout EOF (10s bound), then Wait reaps the
// child (10s bound; a timeout kills it and Wait still runs). It is idempotent.
func (c *Client) Close() error {
	c.closeOnce.Do(func() { c.closeErr = c.close() })
	return c.closeErr
}

func (c *Client) close() error {
	close(c.stopCh)
	if c.in != nil {
		c.in.Close()
	}
	// The child exits on stdin EOF once its in-flight handlers can cancel;
	// stdout EOF is the condition for calling Wait (os/exec).
	if !waitCh(c.readDone, 10*time.Second) {
		c.kill()
		waitCh(c.readDone, 5*time.Second)
	}
	waited := make(chan error, 1)
	go func() { waited <- c.cmd.Wait() }()
	var err error
	select {
	case err = <-waited:
	case <-time.After(10 * time.Second):
		c.kill()
		err = <-waited
	}
	if c.transcript != nil {
		c.transcript.Close()
	}
	return err
}

func (c *Client) kill() {
	if c.cmd != nil && c.cmd.Process != nil {
		_ = c.cmd.Process.Kill()
	}
}

// waitCh waits for ch to close, bounded by d.
func waitCh(ch <-chan struct{}, d time.Duration) bool {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ch:
		return true
	case <-t.C:
		return false
	}
}
