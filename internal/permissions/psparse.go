// Package permissions: the Windows shell analyser's PowerShell parse (Layer D).
//
// The word model in shell_windows_rules.go guesses at quoting, parameter binding
// and redirection. PowerShell's own parser knows all three, so on Windows the
// analyser asks it: one long-lived child process per run reads a base64 script on
// stdin and answers one JSON line describing every command, its parameters and
// values, and every file redirection.
//
// The parse never executes anything: the wrapper only calls Parser::ParseInput
// (proven by the Task 13 spike, see testdata/psparse/README.md). The script text is
// base64 on stdin and never interpolated into a command line, so a command cannot
// break out into the wrapper.
//
// Every failure path returns an error, and the caller falls back to the word model.
// Nothing here decides a permission.
package permissions

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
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
	"unicode/utf16"
)

//go:embed psparse.ps1
var psWrapper string

const (
	// psMaxResponse caps one response. A 200-line script with 400 commands is 25 KiB,
	// so 1 MiB is four orders of magnitude of headroom for a script the analyser
	// should refuse to reason about anyway.
	psMaxResponse = 1 << 20
)

var (
	// psTimeout bounds one request. The spike measured 41-67 ms on a warm sidecar
	// and ~400 ms for a 200-line script through a fresh child; 5 s is a wedge, not
	// a slow parse.
	psTimeout = 5 * time.Second
	// psKillGrace bounds the join of the stdout reader after a timed-out child
	// is killed and, if it still lingers, after closing the stdout pipe.
	psKillGrace        = time.Second
	errPSNoInterpreter = errors.New("powershell parse: no pwsh or powershell.exe")
	errPSTooLarge      = errors.New("powershell parse: response over 1 MiB")
	errPSTimeout       = errors.New("powershell parse: timed out")
)

// psArg is one command element, as the wrapper emits it: a parameter (with a value
// only for `-Param:value`), a plain value, or an element whose value is unknowable.
type psArg struct {
	Param   string  `json:"p"`             // parameter name without the leading `-`
	Value   *string `json:"v"`             // value, for a parameter and for a bare word
	Quoted  bool    `json:"q"`             // not a bareword: the user quoted it
	Numeric bool    `json:"n"`             // a numeric constant
	Dynamic string  `json:"d"`             // the AST node kind whose value cannot be known
	Arr     []psArg `json:"arr,omitempty"` // constant elements of an ArrayLiteralAst
}

// psWrite is a file redirection target: `>` and `>>` only. A stream merge (`2>&1`)
// is not a write and does not appear here.
type psWrite struct {
	Target  string `json:"t"`
	Append  bool   `json:"a"`
	Literal *bool  `json:"lit,omitempty"` // true iff Location was a StringConstantExpressionAst
}

// psCmd is one parsed command. Static is the mapper's gate: false means at least one
// element was not a plain parameter or plain constant, so the command must never be
// judged from its values.
type psCmd struct {
	Name   string  `json:"n"`
	Static bool    `json:"k"`
	Args   []psArg `json:"a"`
	Op     string  `json:"op,omitempty"` // "&" or "." when invoked via call/dot-source operator
}

// psPayload is the wrapper's reply.
type psPayload struct {
	Errors  []string  `json:"e"`
	Dynamic bool      `json:"dyn"`
	Exec    bool      `json:"x"`
	Assign  bool      `json:"asgn"`
	Writes  []psWrite `json:"w"`
	Cmds    []psCmd   `json:"c"`
}

// parsedScript is the analyser's view of one shell command string.
type parsedScript struct {
	Cmds    []psCmd
	Writes  []psWrite
	Dynamic bool // some scriptblock/subexpression/array/variable/member-invoke exists
	Exec    bool // non-CommandAst executable/control-flow node (InvokeMember, Type, loops, scriptblock, subexpr)
	Assign  bool // AssignmentStatementAst present: taints subsequent commands
}

// psParseError is the wrapper answering "I read this and it is broken". It is
// deterministic — the same script parses to the same errors — so the cache may keep
// it. A transport failure (no interpreter, a dead child, a timeout) is not, and is
// never cached: a wedged child must not poison a run.
type psParseError struct{ Msgs []string }

func (e psParseError) Error() string { return "powershell parse: " + strings.Join(e.Msgs, "; ") }

// psTransport is the sidecar call, a variable so tests can count it.
var psTransport = func(script string) (parsedScript, error) {
	return psDefault.parse(script)
}

// winParseDefault is the real helper: one cache lookup, then the long-lived child (or
// a child per call when that is impossible).
var winParseDefault = func(script string) (parsedScript, error) {
	if e, ok := psParseCache.get(script); ok {
		return e.ps, e.err
	}
	ps, err := psTransport(script)
	if _, isParse := err.(psParseError); err == nil || isParse {
		psParseCache.put(script, psCacheEntry{ps: ps, err: err})
	}
	return ps, err
}

// psCacheMax bounds the parse cache. A run touches a few dozen distinct scripts; 256
// is far past that and small enough to be irrelevant in memory.
const psCacheMax = 256

type psCacheEntry struct {
	ps  parsedScript
	err error
}

// psCache is an insertion-ordered map: when it is full the oldest entry goes. A real
// LRU would be a second data structure for no benefit at this size.
type psCache struct {
	mu    sync.Mutex
	m     map[string]psCacheEntry
	order []string
}

func (c *psCache) get(k string) (psCacheEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[k]
	return e, ok
}

func (c *psCache) put(k string, e psCacheEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = make(map[string]psCacheEntry, psCacheMax)
	}
	if _, ok := c.m[k]; ok {
		c.m[k] = e
		return
	}
	if len(c.order) >= psCacheMax {
		oldest := c.order[0]
		c.order = c.order[1:]
		delete(c.m, oldest)
	}
	c.m[k] = e
	c.order = append(c.order, k)
}

func (c *psCache) len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.m)
}

var psParseCache = &psCache{m: make(map[string]psCacheEntry, psCacheMax)}

// winParse parses a PowerShell command string. It is a variable because the test
// binary replaces it (no test may spawn a PowerShell child) and because a Shell can
// carry its own parser.
var winParse = winParseDefault

// CloseWinParser ends the parser child. Call it when a run ends; the child also dies
// on its own when stdin closes with the process, so this is tidiness, not a leak fix.
func CloseWinParser() { psDefault.Close() }

var psDefault = &psSidecar{}

// psSidecar is one long-lived PowerShell child, plus a child-per-call fallback for
// when it cannot be kept alive. The spike says the difference is 293 ms vs 67 ms on
// PowerShell 5.1, which is why the child is kept.
type psSidecar struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	in      io.WriteCloser
	out     *bufio.Reader
	outPipe io.ReadCloser // stdout pipe; closed to unblock a wedged reader
	path    string        // resolved interpreter, "" until the first lookup
	closed  bool
}

// parse answers from the sidecar, restarting it once if it broke, and falls back to a
// fresh child per call rather than failing the analyser.
func (p *psSidecar) parse(script string) (parsedScript, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	var first error
	if !p.closed {
		for attempt := 0; attempt < 2; attempt++ {
			if p.cmd == nil {
				if err := p.start(); err != nil {
					first = err
					break
				}
			}
			raw, err := p.request(script)
			if err == nil {
				return decodePS(raw)
			}
			if first == nil {
				first = err
			}
			p.stop() // a wedged child must not poison the next call
		}
	}

	raw, err := p.once(script)
	if err == nil {
		return decodePS(raw)
	}
	if first != nil {
		return parsedScript{}, first
	}
	return parsedScript{}, err
}

// request writes one base64 line and reads one JSON line, giving up after psTimeout.
// A timeout leaves the child possibly wedged, so the caller stops it.
func (p *psSidecar) request(script string) ([]byte, error) {
	line := base64.StdEncoding.EncodeToString([]byte(script))
	if _, err := io.WriteString(p.in, line+"\n"); err != nil {
		return nil, fmt.Errorf("powershell parse: write: %w", err)
	}
	type reply struct {
		b   []byte
		err error
	}
	ch := make(chan reply, 1)
	go func() {
		b, err := readLineLimited(p.out, psMaxResponse)
		ch <- reply{b, err}
	}()
	select {
	case r := <-ch:
		if r.err != nil {
			if errors.Is(r.err, errPSTooLarge) {
				return nil, errPSTooLarge
			}
			return nil, fmt.Errorf("powershell parse: read: %w", r.err)
		}
		return bytes.TrimSpace(r.b), nil
	case <-time.After(psTimeout):
		// Kill the wedged child and join the reader goroutine before returning
		// so stop()'s cmd.Wait() never races with a live StdoutPipe read. The
		// join is bounded: if the kill fails or a descendant keeps stdout open,
		// close the pipe and wait one more grace instead of blocking forever
		// while holding p.mu (which would wedge every later parse).
		var killErr error
		if p.cmd != nil && p.cmd.Process != nil {
			killErr = p.cmd.Process.Kill()
		}
		select {
		case <-ch:
		case <-time.After(psKillGrace):
			if p.outPipe != nil {
				_ = p.outPipe.Close()
			}
			select {
			case <-ch:
			case <-time.After(psKillGrace):
			}
		}
		if killErr != nil {
			return nil, fmt.Errorf("%w (kill: %v)", errPSTimeout, killErr)
		}
		return nil, errPSTimeout
	}
}

// readLineLimited reads one '\n'-terminated line from r without buffering more
// than max bytes in memory.
func readLineLimited(r *bufio.Reader, max int) ([]byte, error) {
	var buf []byte
	for {
		frag, err := r.ReadSlice('\n')
		if len(buf)+len(frag) > max {
			return nil, errPSTooLarge
		}
		buf = append(buf, frag...)
		if err == nil {
			return buf, nil
		}
		if !errors.Is(err, bufio.ErrBufferFull) {
			return nil, err
		}
	}
}

// once runs one child for one parse: the fallback shape the spike measured at
// ~300 ms. It is also what a caller gets after Close.
func (p *psSidecar) once(script string) ([]byte, error) {
	exe, err := p.interpreter()
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), psTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, exe, psArgs()...)
	cmd.Stdin = strings.NewReader(base64.StdEncoding.EncodeToString([]byte(script)))
	out := &limitedBuf{max: psMaxResponse}
	cmd.Stdout = out
	cmd.Stderr = io.Discard // the wrapper reports failures in the payload
	if err := cmd.Run(); err != nil {
		return nil, fmt.Errorf("powershell parse: %w", err)
	}
	if out.over {
		return nil, errPSTooLarge
	}
	return bytes.TrimSpace(out.buf.Bytes()), nil
}

// start launches the sidecar child.
func (p *psSidecar) start() error {
	exe, err := p.interpreter()
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, psArgs()...)
	in, err := cmd.StdinPipe()
	if err != nil {
		return fmt.Errorf("powershell parse: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return fmt.Errorf("powershell parse: %w", err)
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("powershell parse: start: %w", err)
	}
	p.cmd, p.in, p.out, p.outPipe = cmd, in, bufio.NewReaderSize(stdout, 1<<16), stdout
	return nil
}

// stop ends the child. Closing stdin is the tidy path — the wrapper's
// [Console]::In.ReadLine() returns null and the loop ends — with a kill for a child
// that does not take the hint.
func (p *psSidecar) stop() {
	if p.in != nil {
		_ = p.in.Close()
	}
	if p.outPipe != nil {
		_ = p.outPipe.Close()
	}
	if p.cmd != nil {
		done := make(chan struct{})
		go func() {
			_ = p.cmd.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(time.Second):
			if p.cmd.Process != nil {
				_ = p.cmd.Process.Kill()
			}
			<-done
		}
	}
	p.cmd, p.in, p.out, p.outPipe = nil, nil, nil, nil
}

// Close ends the sidecar for good: later parses use a child per call.
func (p *psSidecar) Close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closed = true
	p.stop()
}

// interpreter resolves the PowerShell to run, once. pwsh first (7 runs only what it
// is given), then the in-box 5.1 — and 5.1 by absolute path as a last resort, because
// a Store-installed pwsh is a user-scoped WindowsApps alias that may not resolve for
// another account or session.
func (p *psSidecar) interpreter() (string, error) {
	if p.path != "" {
		return p.path, nil
	}
	for _, name := range []string{"pwsh", "powershell.exe"} {
		if exe, err := exec.LookPath(name); err == nil {
			p.path = exe
			return exe, nil
		}
	}
	if root := os.Getenv("SystemRoot"); root != "" {
		exe := filepath.Join(root, "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
		if st, err := os.Stat(exe); err == nil && !st.IsDir() {
			p.path = exe
			return exe, nil
		}
	}
	return "", errPSNoInterpreter
}

// psArgs is the wrapper invocation: no profile, no interaction, and the script itself
// passed as -EncodedCommand so nothing about the command string can reach its argv.
func psArgs() []string {
	return []string{"-NoProfile", "-NonInteractive", "-EncodedCommand", encodeCommand(psWrapper)}
}

// encodeCommand is -EncodedCommand's expected base64 of UTF-16LE.
func encodeCommand(s string) string {
	u := utf16.Encode([]rune(s))
	b := make([]byte, 2*len(u))
	for i, r := range u {
		binary.LittleEndian.PutUint16(b[2*i:], r)
	}
	return base64.StdEncoding.EncodeToString(b)
}

// decodePS turns a wrapper reply into a parsedScript. An error payload is an error:
// the analyser must fall back rather than judge a script it could only partly read.
func decodePS(raw []byte) (parsedScript, error) {
	if len(raw) == 0 {
		return parsedScript{}, errors.New("powershell parse: empty response")
	}
	var pl psPayload
	if err := json.Unmarshal(raw, &pl); err != nil {
		return parsedScript{}, fmt.Errorf("powershell parse: %w", err)
	}
	if len(pl.Errors) > 0 {
		return parsedScript{}, psParseError{Msgs: pl.Errors}
	}
	return parsedScript{Cmds: pl.Cmds, Writes: pl.Writes, Dynamic: pl.Dynamic, Exec: pl.Exec, Assign: pl.Assign}, nil
}

// limitedBuf stops a runaway reply from being buffered in full.
type limitedBuf struct {
	buf  bytes.Buffer
	max  int
	over bool
}

func (l *limitedBuf) Write(b []byte) (int, error) {
	if l.over || l.buf.Len()+len(b) > l.max {
		l.over = true
		return len(b), nil // satisfy io.Writer without buffering past max
	}
	return l.buf.Write(b)
}
