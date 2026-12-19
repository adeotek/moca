package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/tools"
)

const (
	subdirHintMaxBytes = 16_384
	// subdirHintMaxRead caps how much of an instruction file is ever read into
	// memory (the digest and truncation source); an oversized file cannot
	// exhaust the process.
	subdirHintMaxRead = 1 << 20
)

var subdirSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".venv": true,
	"venv": true, "dist": true, "build": true, "target": true, "__pycache__": true,
}

var subdirNames = []string{"AGENTS.override.md", "AGENTS.md", "CLAUDE.md"}

var subdirHintHeaderRe = regexp.MustCompile(`^\[subdir instructions: (.+)\]$`)

// subdirHintTracker delivers nested AGENTS/CLAUDE instructions on first touch
// of a subdirectory, without ever touching the (cached) system prompt.
type subdirHintTracker struct {
	root     string
	disabled bool
	seenDirs map[string]bool
	digests  map[string]bool
	mu       sync.Mutex
}

func newSubdirHintTracker(workdir string) *subdirHintTracker {
	t := &subdirHintTracker{
		seenDirs: map[string]bool{},
		digests:  map[string]bool{},
	}
	if workdir == "" {
		t.disabled = true
		return t
	}
	root := workdir
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if eval, err := filepath.EvalSymlinks(root); err == nil {
		root = eval
	}
	t.root = filepath.Clean(root)
	// Security containment: home is not a project, and no filesystem root
	// (/ on Unix, a drive or UNC root on Windows) is one.
	if home, err := os.UserHomeDir(); err == nil {
		if eval, err := filepath.EvalSymlinks(home); err == nil {
			home = eval
		}
		if t.root == filepath.Clean(home) || isRootDir(t.root) {
			t.disabled = true
			return t
		}
	}
	if isRootDir(t.root) {
		t.disabled = true
		return t
	}
	t.seenDirs[t.root] = true // root instructions were loaded at startup
	// Seed the digest with the instruction file LoadInstructions actually
	// loads at the root — AGENTS.md when it exists, else CLAUDE.md; the root
	// loader never reads AGENTS.override.md, so its digest must not suppress a
	// subdirectory copy.
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		p := filepath.Join(t.root, name)
		if info, err := os.Stat(p); err != nil || !info.Mode().IsRegular() {
			continue
		}
		if b, ok := readHintFile(p); ok {
			t.digests[digestHex(b)] = true
		}
		break
	}
	return t
}

// isRootDir reports whether path is a filesystem root: `/` on Unix, `C:\` or
// a UNC root on Windows. A root's directory is itself, which is true of no
// other cleaned path.
func isRootDir(path string) bool {
	return filepath.Dir(path) == path
}

func digestHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// readHintFile reads a regular, non-empty instruction file, capped at
// subdirHintMaxRead bytes: a FIFO or a huge file never blocks or inflates a
// start.
func readHintFile(path string) ([]byte, bool) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, subdirHintMaxRead))
	if err != nil || len(b) == 0 {
		return nil, false
	}
	return b, true
}

// seedPrior marks directories and content digests already delivered by an
// earlier session (the [subdir instructions: …] notices persisted in its tool
// results), so a resumed session does not repeat a hint. Only the live window
// counts (entries the latest compaction summarized away are no longer in the
// model's context), and a notice is recognized structurally: it follows the
// tool's own status line and names an instruction file, so command output or
// a file that merely prints a matching line cannot suppress a directory (L-3).
func (t *subdirHintTracker) seedPrior(prior []session.Entry) {
	if t.disabled {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	start := 0
	if c, idx := session.LatestCompaction(prior); c != nil {
		start = idx
		for i, e := range prior {
			if e.ID == c.FirstKeptEntryID {
				start = i
				break
			}
		}
	}
	for _, e := range prior[start:] {
		if e.Type != session.TypeToolResult || e.ToolResult == nil || e.ToolResult.IsError {
			continue
		}
		lines := strings.Split(e.ToolResult.Content, "\n")
		scanFrom := 0
		for i, line := range lines {
			if exitSuffixRe.MatchString(line) || timeoutSuffixRe.MatchString(line) {
				scanFrom = i + 1
			}
		}
		for _, line := range lines[scanFrom:] {
			m := subdirHintHeaderRe.FindStringSubmatch(strings.TrimRight(line, "\r"))
			if m == nil {
				continue
			}
			rel := filepath.Clean(filepath.FromSlash(strings.TrimSpace(m[1])))
			if rel == "." || filepath.IsAbs(rel) || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
				continue
			}
			if !slices.Contains(subdirNames, filepath.Base(rel)) {
				continue
			}
			if dir := filepath.Dir(filepath.Join(t.root, rel)); dir != t.root {
				t.seenDirs[dir] = true
			}
			// Seed the digest too, matching the in-session dedupe: an
			// identical file in another directory stays silent.
			if resolved, err := filepath.EvalSymlinks(filepath.Join(t.root, rel)); err == nil {
				if rr, err := filepath.Rel(t.root, resolved); err == nil && rr != ".." &&
					!strings.HasPrefix(rr, ".."+string(filepath.Separator)) && !filepath.IsAbs(rr) {
					if b, ok := readHintFile(resolved); ok {
						t.digests[digestHex(b)] = true
					}
				}
			}
		}
	}
}

// Check returns the instruction hints for every touched subdirectory, joined,
// or "" when the call touches nothing new.
func (t *subdirHintTracker) Check(call llm.ToolCall) string {
	if t.disabled {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	var hints []string
	for _, dir := range subdirCandidateDirs(t.root, call) {
		if hint := t.checkDir(dir); hint != "" {
			hints = append(hints, hint)
		}
	}
	return strings.Join(hints, "\n")
}

// checkDir returns the instruction hints dir needs, walking upward at most 5
// levels and stopping before the workdir root. Every unseen ancestor's file
// joins the same notice, root-first, so one touch of a deep path delivers all
// the rules that apply to it instead of dropping the parents on a single-touch
// read or edit.
func (t *subdirHintTracker) checkDir(dir string) string {
	walk := filepath.Clean(dir)
	var hints []string // leaf-first while walking up
	levels := 0
	for levels < 5 {
		if walk == t.root {
			break
		}
		rel, err := filepath.Rel(t.root, walk)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			return ""
		}
		if skipPath(t.root, walk) {
			return ""
		}
		if t.seenDirs[walk] {
			walk = filepath.Dir(walk)
			levels++
			continue
		}
		t.seenDirs[walk] = true
		if h := t.hintInDir(walk); h != "" {
			hints = append(hints, h)
		}
		walk = filepath.Dir(walk)
		levels++
	}
	if len(hints) == 0 {
		return ""
	}
	slices.Reverse(hints)
	return strings.Join(hints, "\n")
}

// hintInDir returns the first unconsumed instruction file in walk (priority
// order AGENTS.override.md, AGENTS.md, CLAUDE.md), capped and path-pointed.
func (t *subdirHintTracker) hintInDir(walk string) string {
	for _, name := range subdirNames {
		cand := filepath.Join(walk, name)
		resolved, err := filepath.EvalSymlinks(cand)
		if err != nil {
			continue
		}
		rrel, err := filepath.Rel(t.root, resolved)
		if err != nil || rrel == ".." || strings.HasPrefix(rrel, ".."+string(filepath.Separator)) || filepath.IsAbs(rrel) {
			// A symlink target outside the workdir: skip this candidate,
			// not the whole directory/parent walk.
			continue
		}
		b, ok := readHintFile(resolved)
		if !ok {
			continue
		}
		d := digestHex(b)
		if t.digests[d] {
			continue
		}
		t.digests[d] = true
		body := string(b)
		if len(body) > subdirHintMaxBytes {
			body = tools.Truncate(body, subdirHintMaxBytes)
			body += "\n[full file: " + filepath.ToSlash(rrel) + "]"
		}
		// Keep the pointer path relative to the workdir in the header too.
		href := filepath.ToSlash(rrel)
		return fmt.Sprintf("[subdir instructions: %s]\n%s", href, body)
	}
	return ""
}

func skipPath(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	if err != nil {
		return true
	}
	for _, part := range strings.Split(filepath.ToSlash(rel), "/") {
		if subdirSkipDirs[part] {
			return true
		}
	}
	return false
}

// resolveHintDir resolves symlinks on a directory path the same way the
// tracker resolved its root, so a tool path through a symlinked workspace
// (/tmp → /private/tmp on macOS) still maps inside the root. A path that does
// not exist yet resolves its deepest existing ancestor.
func resolveHintDir(p string) string {
	clean := filepath.Clean(p)
	if eval, err := filepath.EvalSymlinks(clean); err == nil {
		return eval
	}
	rest := ""
	cur := clean
	for {
		parent := filepath.Dir(cur)
		if parent == cur {
			return clean
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		if eval, err := filepath.EvalSymlinks(parent); err == nil {
			return filepath.Join(eval, rest)
		}
		cur = parent
	}
}

func subdirCandidateDirs(root string, call llm.ToolCall) []string {
	switch call.Name {
	case "read", "edit", "write", "search", "ls":
		var in struct {
			Path string `json:"path"`
		}
		if json.Unmarshal(call.Input, &in) != nil || in.Path == "" {
			return nil
		}
		abs := in.Path
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(root, abs)
		}
		abs = filepath.Clean(abs)
		if info, err := os.Stat(abs); err == nil {
			if !info.IsDir() {
				abs = filepath.Dir(abs)
			}
		} else {
			abs = filepath.Dir(abs) // a new file's parent is the touched dir
		}
		return []string{resolveHintDir(abs)}
	case "shell":
		var in struct {
			Command string `json:"command"`
		}
		if json.Unmarshal(call.Input, &in) != nil {
			return nil
		}
		return shellCDDirs(root, in.Command)
	}
	return nil
}

// splitShellWords splits one simple command segment into words, honouring
// single and double quotes and backslash escapes so `cd "dir with spaces"`
// yields the whole path.
func splitShellWords(s string) []string {
	var words []string
	var cur strings.Builder
	inWord := false
	var quote rune
	escaped := false
	for _, r := range s {
		switch {
		case escaped:
			cur.WriteRune(r)
			escaped = false
			inWord = true
		case r == '\\' && quote != '\'':
			escaped = true
			inWord = true
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote = r
			inWord = true
		case r == ' ' || r == '\t' || r == '\r':
			if inWord {
				words = append(words, cur.String())
				cur.Reset()
				inWord = false
			}
		default:
			cur.WriteRune(r)
			inWord = true
		}
	}
	if inWord {
		words = append(words, cur.String())
	}
	return words
}

// shellCDDirs scans simple `cd <dir>` segments (ignoring `-` and flags) and
// returns each resolved directory the command changes into. A subshell or
// compound opener (`(cd sub && ...)`, `{ cd sub; ... }`) is stripped first.
func shellCDDirs(root, command string) []string {
	segs := strings.FieldsFunc(command, func(r rune) bool {
		return r == ';' || r == '\n'
	})
	// Also split on && and || without breaking quoted arguments for the simple
	// cases the contract covers.
	var parts []string
	for _, s := range segs {
		cur := s
		for {
			i := strings.Index(cur, "&&")
			j := strings.Index(cur, "||")
			idx := -1
			if i >= 0 && (j < 0 || i < j) {
				idx = i
			} else if j >= 0 {
				idx = j
			}
			if idx < 0 {
				parts = append(parts, cur)
				break
			}
			parts = append(parts, cur[:idx])
			cur = cur[idx+2:]
		}
	}
	cwd := root
	var cwdStack []string
	var out []string
	for _, part := range parts {
		trimmed := strings.TrimSpace(part)
		// A subshell opener `(` saves the enclosing cwd: a `cd` inside
		// `( … )` does not leak past the closing paren (M-4). A brace group
		// `{ … }` runs in the current shell, so only its opener is stripped.
		opens := 0
		for strings.HasPrefix(trimmed, "(") {
			opens++
			trimmed = strings.TrimSpace(trimmed[1:])
		}
		for i := 0; i < opens; i++ {
			cwdStack = append(cwdStack, cwd)
		}
		trimmed = strings.TrimSpace(strings.TrimLeft(trimmed, "{"))
		fields := splitShellWords(trimmed)
		if len(fields) > 0 && fields[0] == "cd" {
			target := ""
			for _, f := range fields[1:] {
				if f == "-" || strings.HasPrefix(f, "-") {
					continue
				}
				target = f
				break
			}
			if target != "" {
				if !filepath.IsAbs(target) {
					target = filepath.Join(cwd, target)
				}
				cwd = resolveHintDir(target)
				out = append(out, cwd)
			}
		}
		closes := 0
		rest := strings.TrimSpace(part)
		for strings.HasSuffix(rest, ")") {
			closes++
			rest = strings.TrimSpace(strings.TrimSuffix(rest, ")"))
		}
		for ; closes > 0 && len(cwdStack) > 0; closes-- {
			cwd = cwdStack[len(cwdStack)-1]
			cwdStack = cwdStack[:len(cwdStack)-1]
		}
	}
	return out
}
