package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/tools"
)

const subdirHintMaxBytes = 16_384

var subdirSkipDirs = map[string]bool{
	".git": true, "node_modules": true, "vendor": true, ".venv": true,
	"venv": true, "dist": true, "build": true, "target": true, "__pycache__": true,
}

var subdirNames = []string{"AGENTS.override.md", "AGENTS.md", "CLAUDE.md"}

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
	// Security containment: home is not a project, and / is never one.
	if home, err := os.UserHomeDir(); err == nil {
		if eval, err := filepath.EvalSymlinks(home); err == nil {
			home = eval
		}
		if t.root == filepath.Clean(home) || t.root == string(filepath.Separator) {
			t.disabled = true
			return t
		}
	}
	if t.root == string(filepath.Separator) {
		t.disabled = true
		return t
	}
	t.seenDirs[t.root] = true // root instructions were loaded at startup
	for _, name := range subdirNames {
		if b, err := os.ReadFile(filepath.Join(t.root, name)); err == nil && len(b) > 0 {
			t.digests[digestHex(b)] = true
		}
	}
	return t
}

func digestHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Check returns the first subdirectories' instruction hint for a tool call, or
// "" when the call touches nothing new.
func (t *subdirHintTracker) Check(call llm.ToolCall) string {
	if t.disabled {
		return ""
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, dir := range subdirCandidateDirs(t.root, call) {
		if hint := t.checkDir(dir); hint != "" {
			return hint
		}
	}
	return ""
}

func (t *subdirHintTracker) checkDir(dir string) string {
	walk := filepath.Clean(dir)
	levels := 0
	for levels < 5 {
		if walk == t.root {
			return ""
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
		for _, name := range subdirNames {
			cand := filepath.Join(walk, name)
			resolved, err := filepath.EvalSymlinks(cand)
			if err != nil {
				continue
			}
			rrel, err := filepath.Rel(t.root, resolved)
			if err != nil || rrel == ".." || strings.HasPrefix(rrel, ".."+string(filepath.Separator)) || filepath.IsAbs(rrel) {
				// A symlink target outside the workdir: refuse this dir.
				return ""
			}
			info, err := os.Stat(resolved)
			if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
				continue
			}
			b, err := os.ReadFile(resolved)
			if err != nil || len(b) == 0 {
				continue
			}
			d := digestHex(b)
			if t.digests[d] {
				return ""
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
		walk = filepath.Dir(walk)
		levels++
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
		return []string{abs}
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

// shellCDDirs scans simple `cd <dir>` segments (ignoring `-` and flags) and
// returns each resolved directory the command changes into.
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
	var out []string
	for _, part := range parts {
		fields := strings.Fields(strings.TrimSpace(part))
		if len(fields) == 0 || fields[0] != "cd" {
			continue
		}
		target := ""
		for _, f := range fields[1:] {
			if f == "-" || strings.HasPrefix(f, "-") {
				continue
			}
			target = strings.Trim(f, `"'`)
			break
		}
		if target == "" {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(cwd, target)
		}
		cwd = filepath.Clean(target)
		out = append(out, cwd)
	}
	return out
}
