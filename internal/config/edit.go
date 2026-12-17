package config

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/flock"
)

// span is a JSON value's byte range in the (standardized) document.
type span struct{ start, end int } // end exclusive

type scanner struct {
	b []byte
	i int
}

func (s *scanner) ws() {
	for s.i < len(s.b) && strings.IndexByte(" \t\r\n", s.b[s.i]) >= 0 {
		s.i++
	}
}

func (s *scanner) str() (string, error) {
	start := s.i
	s.i++
	for s.i < len(s.b) {
		switch s.b[s.i] {
		case '\\':
			s.i += 2
			continue
		case '"':
			s.i++
			var v string
			err := json.Unmarshal(s.b[start:s.i], &v)
			return v, err
		}
		s.i++
	}
	return "", errors.New("unterminated string")
}

// value skips one value; if it is an object and path is non-empty it
// descends, returning the span of the deepest existing value on path and
// how many path elements were matched.
func (s *scanner) value(path []string) (span, int, error) {
	s.ws()
	start := s.i
	if s.i >= len(s.b) {
		return span{}, 0, errors.New("unexpected end")
	}
	switch s.b[s.i] {
	case '{':
		s.i++
		best, depth := span{start, -1}, 0
		for {
			s.ws()
			if s.i >= len(s.b) {
				return span{}, 0, errors.New("unexpected end of input")
			}
			if s.b[s.i] == '}' {
				s.i++
				if depth == 0 {
					best.end = s.i
				}
				return best, depth, nil
			}
			if s.b[s.i] == ',' {
				s.i++
				continue
			}
			k, err := s.str()
			if err != nil {
				return span{}, 0, err
			}
			s.ws()
			if s.i >= len(s.b) || s.b[s.i] != ':' {
				return span{}, 0, errors.New("expected ':'")
			}
			s.i++
			if len(path) > 0 && k == path[0] {
				sp, d, err := s.value(path[1:])
				if err != nil {
					return span{}, 0, err
				}
				best, depth = sp, d+1
			} else if _, _, err := s.value(nil); err != nil {
				return span{}, 0, err
			}
		}
	case '[':
		s.i++
		for {
			s.ws()
			if s.i >= len(s.b) {
				return span{}, 0, errors.New("unexpected end of input")
			}
			if s.b[s.i] == ']' {
				s.i++
				return span{start, s.i}, 0, nil
			}
			if s.b[s.i] == ',' {
				s.i++
				continue
			}
			if _, _, err := s.value(nil); err != nil {
				return span{}, 0, err
			}
		}
	case '"':
		_, err := s.str()
		return span{start, s.i}, 0, err
	default:
		for s.i < len(s.b) && strings.IndexByte(",}] \t\r\n", s.b[s.i]) < 0 {
			s.i++
		}
		return span{start, s.i}, 0, nil
	}
}

func nested(keys []string, arr []string) string {
	b, _ := json.Marshal(arr)
	v := strings.ReplaceAll(string(b), `","`, `", "`)
	for i := len(keys) - 1; i >= 1; i-- {
		k, _ := json.Marshal(keys[i])
		v = fmt.Sprintf("{ %s: %s }", k, v)
	}
	k, _ := json.Marshal(keys[0])
	return fmt.Sprintf("%s: %s", k, v)
}

func concat(parts ...[]byte) []byte { return slices.Concat(parts...) }

// resolveLinkTarget resolves a symlink target physically, component by
// component: `..` is applied only after the preceding component has been
// resolved through the filesystem, so `sub2/../x` where sub2 is a symlink
// follows the symlink before going up (lexical cleaning would cancel them).
// Existing symlinks are canonicalised with EvalSymlinks; a nonexistent tail is
// kept as-is for the caller to create.
func resolveLinkTarget(base, target string) (string, error) {
	if target == "" {
		return "", errors.New("empty symlink target")
	}
	cur := base
	rest := target
	if filepath.IsAbs(target) {
		vol := filepath.VolumeName(target)
		cur = vol + string(filepath.Separator)
		rest = strings.TrimPrefix(target, vol)
		rest = strings.TrimLeft(rest, `/\`)
	} else if r, err := filepath.EvalSymlinks(base); err == nil {
		cur = r
	}
	parts := strings.FieldsFunc(rest, func(r rune) bool {
		return r == '/' || (os.PathSeparator == '\\' && r == '\\')
	})
	for _, part := range parts {
		switch part {
		case "", ".":
			continue
		case "..":
			if fi, err := os.Stat(cur); err != nil || !fi.IsDir() {
				return "", fmt.Errorf("%s: cannot traverse .. through a non-directory", cur)
			}
			cur = filepath.Dir(cur)
			continue
		}
		next := filepath.Join(cur, part)
		if r, err := filepath.EvalSymlinks(next); err == nil {
			cur = r
			continue
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		cur = next
	}
	return filepath.Clean(cur), nil
}

// prepEdit resolves the edit target: a config managed by a dotfile tool is a
// symlink, so the target is edited (the link survives and the managed copy is
// the one that changes); an existing file's mode is kept. A dangling symlink
// still resolves to its (not yet created) target (resolving its parent
// directory first so relative targets like `../shared/config.jsonc` under a
// symlinked parent dir land in the physical location), so creating a managed
// config writes through the link instead of replacing it with a regular file.
func prepEdit(path string) (string, os.FileMode, error) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	} else if errors.Is(err, fs.ErrNotExist) {
		cur := path
		for hops := 0; hops < 40; hops++ {
			fi, lerr := os.Lstat(cur)
			if lerr != nil || fi.Mode()&os.ModeSymlink == 0 {
				break
			}
			target, rerr := os.Readlink(cur)
			if rerr != nil {
				return "", 0, rerr
			}
			base := ""
			if !filepath.IsAbs(target) {
				base = filepath.Dir(cur)
			}
			resolved, terr := resolveLinkTarget(base, target)
			if terr != nil {
				return "", 0, terr
			}
			cur = resolved
			if resolvedReal, rerr := filepath.EvalSymlinks(cur); rerr == nil {
				cur = resolvedReal
				break
			} else if !errors.Is(rerr, fs.ErrNotExist) {
				break
			}
		}
		if fi, lerr := os.Lstat(cur); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
			return "", 0, fmt.Errorf("%s: too many levels of symbolic links", path)
		}
		path = cur
	}
	mode := os.FileMode(0o600)
	if fi, err := os.Stat(path); err == nil {
		mode = fi.Mode().Perm()
	}
	return path, mode, nil
}

// writeFileAtomic writes out to a sibling temp file, fsyncs, sets mode, and
// atomically renames over path, always removing the temp file on error.
func writeFileAtomic(path string, out []byte, mode os.FileMode) error {
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmp)
		}
	}()
	if _, err := f.Write(out); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil { // CreateTemp uses 0600; keep original mode
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// editUnderLock serialises the entire create-or-modify transaction on
// path+".lock" so two moca processes editing or creating the same config file
// never race across a lock-release gap.
func editUnderLock(
	path string,
	create func() ([]byte, error),
	transform func(p string, src []byte) (out []byte, changed bool, err error),
) (bool, error) {
	p, _, err := prepEdit(path)
	if err != nil {
		return false, err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	unlock, err := flock.Lock(ctx, p+".lock")
	if err != nil {
		return false, fmt.Errorf("%s is busy: %w", p, err)
	}
	defer unlock()

	// Re-resolve after acquiring the lock in case a peer just created the target.
	p2, mode, err := prepEdit(path)
	if err != nil {
		return false, err
	}
	if p2 != p {
		// A common cause is a symlinked temp/config prefix canonicalising once
		// the file exists (e.g. /var vs /private/var); that is the same file and
		// the lock covers it. A different physical target means the symlink was
		// retargeted after we took the lock: refuse rather than write unlocked.
		r1, e1 := filepath.EvalSymlinks(p)
		r2, e2 := filepath.EvalSymlinks(p2)
		if e1 != nil || e2 != nil || r1 != r2 {
			return false, fmt.Errorf("%s changed while acquiring the lock", path)
		}
	}
	p = p2
	src, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		out, cerr := create()
		if cerr != nil {
			return false, cerr
		}
		if err := writeFileAtomic(p, out, 0o600); err != nil {
			return false, err
		}
		return true, nil
	}
	if err != nil {
		return false, err
	}
	out, changed, err := transform(p, src)
	if err != nil || !changed {
		return false, err
	}
	if err := os.WriteFile(p+".bak", src, 0o600); err != nil {
		return false, err
	}
	if err := writeFileAtomic(p, out, mode); err != nil {
		return false, err
	}
	return true, nil
}

func nestedEntry(keys []string, raw string) string {
	v := raw
	for i := len(keys) - 1; i >= 1; i-- {
		k, _ := json.Marshal(keys[i])
		v = fmt.Sprintf("{ %s: %s }", k, v)
	}
	k, _ := json.Marshal(keys[0])
	return fmt.Sprintf("%s: %s", k, v)
}

// objectHasKey reports whether a standardized object's top level contains key.
func objectHasKey(obj []byte, key string) bool {
	sc := &scanner{b: obj}
	sc.i++ // '{'
	for {
		sc.ws()
		if sc.i >= len(sc.b) || sc.b[sc.i] == '}' {
			return false
		}
		if sc.b[sc.i] == ',' {
			sc.i++
			continue
		}
		k, err := sc.str()
		if err != nil {
			return false
		}
		if k == key {
			return true
		}
		sc.ws()
		if sc.i >= len(sc.b) || sc.b[sc.i] != ':' {
			return false
		}
		sc.i++
		if _, _, err := sc.value(nil); err != nil {
			return false
		}
	}
}

// rawComma returns the index of the first ',' in gap that is outside a
// comment, or -1. gap holds only whitespace, comments and commas.
func rawComma(gap []byte) int {
	for i := 0; i < len(gap); i++ {
		switch {
		case gap[i] == ',':
			return i
		case gap[i] == '/' && i+1 < len(gap) && gap[i+1] == '/':
			for i < len(gap) && gap[i] != '\n' {
				i++
			}
		case gap[i] == '/' && i+1 < len(gap) && gap[i+1] == '*':
			end := strings.Index(string(gap[i+2:]), "*/")
			if end < 0 {
				return -1
			}
			i += 2 + end + 1
		}
	}
	return -1
}

// uniqueStrings drops duplicates and empty values, keeping first-seen order.
func uniqueStrings(in []string) []string {
	var out []string
	seen := make(map[string]bool, len(in))
	for _, v := range in {
		if v == "" || seen[v] {
			continue
		}
		seen[v] = true
		out = append(out, v)
	}
	return out
}

// AppendString appends value to the string array at keyPath — the one-value
// wrapper around AppendStrings (allow-always persistence, §7).
func AppendString(path string, keyPath []string, value string, init []string) error {
	return AppendStrings(path, keyPath, []string{value}, init)
}

// AppendStrings appends values to the string array at keyPath in ONE
// read/merge/write transaction (v0.8.0): a composite allow-always teaches
// every constituent at once, so a list of rules either lands whole or not at
// all. Missing files and intermediate objects are created as needed.
// Comments, formatting and everything else stay byte-identical; the file
// (through a symlink, keeping its mode) is written atomically after a .bak
// copy, and values already present are a no-op. An empty values list is a
// no-op — it never creates a file.
func AppendStrings(path string, keyPath, values, init []string) error {
	values = uniqueStrings(values)
	if len(values) == 0 {
		return nil
	}
	_, err := editUnderLock(path,
		func() ([]byte, error) {
			all := slices.Concat(init, values)
			return []byte("{\n  " + nested(keyPath, uniqueStrings(all)) + "\n}\n"), nil
		},
		func(p string, src []byte) ([]byte, bool, error) {
			std, err := Standardize(src)
			if err != nil {
				return nil, false, err
			}
			sc := &scanner{b: std}
			sp, depth, err := sc.value(keyPath)
			if err != nil {
				return nil, false, fmt.Errorf("%s: %w", p, err)
			}
			var out []byte
			if depth == len(keyPath) {
				var cur []string
				if std[sp.start] != '[' || json.Unmarshal(std[sp.start:sp.end], &cur) != nil {
					return nil, false, fmt.Errorf("%s: %s is not a string array", p, strings.Join(keyPath, "."))
				}
				var fresh []string
				for _, v := range values {
					if !slices.Contains(cur, v) {
						fresh = append(fresh, v)
					}
				}
				if len(fresh) == 0 {
					return nil, false, nil
				}
				quoted := make([]string, len(fresh))
				for i, v := range fresh {
					q, _ := json.Marshal(v)
					quoted[i] = string(q)
				}
				joined := strings.Join(quoted, ", ")
				closeAt := sp.end - 1 // index of ']'
				last := closeAt - 1   // last non-space before ']' (comments are spaces in std)
				for last > sp.start && strings.IndexByte(" \t\r\n", std[last]) >= 0 {
					last--
				}
				gapComma := rawComma(src[last+1 : closeAt])
				sep := ""
				if len(cur) > 0 {
					sep = ", "
				}
				switch {
				case len(cur) == 0:
					out = concat(src[:closeAt], []byte(joined), src[closeAt:])
				case gapComma >= 0:
					commaAt := last + 1 + gapComma
					out = concat(src[:commaAt], []byte(sep+joined), src[commaAt+1:])
				default:
					out = concat(src[:last+1], []byte(sep+joined), src[last+1:])
				}
			} else {
				if std[sp.start] != '{' {
					return nil, false, fmt.Errorf("%s: %s is not an object", p, strings.Join(keyPath[:depth], "."))
				}
				ins := "\n  " + nested(keyPath[depth:], uniqueStrings(slices.Concat(init, values)))
				if strings.TrimSpace(string(std[sp.start+1:sp.end-1])) != "" {
					ins += ","
				}
				out = concat(src[:sp.start+1], []byte(ins), src[sp.start+1:])
			}
			return out, true, nil
		},
	)
	return err
}

// objectValueSpan returns the byte range of key's value inside obj (a
// standardized JSON object). Duplicate keys resolve to the last one — the
// same key encoding/json keeps and Parse reads — so an edit lands on the
// value that is actually in effect.
func objectValueSpan(obj []byte, key string) (span, bool) {
	sc := &scanner{b: obj}
	sc.i++ // '{'
	var (
		last span
		ok   bool
	)
	for {
		sc.ws()
		if sc.i >= len(sc.b) || sc.b[sc.i] == '}' {
			return last, ok
		}
		if sc.b[sc.i] == ',' {
			sc.i++
			continue
		}
		k, err := sc.str()
		if err != nil {
			return span{}, false
		}
		sc.ws()
		if sc.i >= len(sc.b) || sc.b[sc.i] != ':' {
			return span{}, false
		}
		sc.i++
		sp, _, err := sc.value(nil)
		if err != nil {
			return span{}, false
		}
		if k == key {
			last, ok = sp, true
		}
	}
}

// SetString sets key to a string value at keyPath, replacing an existing
// value in place (SetObjectEntry only inserts). Missing keys, objects, or
// files are created under the same lock transaction so a concurrent file
// creation never drops the update. Same .bak copy, atomic write, symlink/mode
// and comment-preservation behaviour as AppendString.
func SetString(path string, keyPath []string, key, value string) (bool, error) {
	q, _ := json.Marshal(value)
	rawJSON := string(q)
	return editUnderLock(path,
		func() ([]byte, error) {
			entry := nestedEntry(slices.Concat(keyPath, []string{key}), rawJSON)
			return []byte("{\n  " + entry + "\n}\n"), nil
		},
		func(p string, src []byte) ([]byte, bool, error) {
			std, err := Standardize(src)
			if err != nil {
				return nil, false, err
			}
			sc := &scanner{b: std}
			sp, depth, err := sc.value(keyPath)
			if err != nil {
				return nil, false, fmt.Errorf("%s: %w", p, err)
			}
			if std[sp.start] != '{' {
				at := keyPath
				if depth < len(keyPath) {
					at = keyPath[:depth]
				}
				return nil, false, fmt.Errorf("%s: %s is not an object", p, strings.Join(at, "."))
			}
			if depth == len(keyPath) {
				if vs, ok := objectValueSpan(std[sp.start:sp.end], key); ok {
					var cur string
					if std[sp.start+vs.start] != '"' || json.Unmarshal(std[sp.start+vs.start:sp.start+vs.end], &cur) != nil {
						return nil, false, fmt.Errorf("%s: %s.%s is not a string; fix the config first", p, strings.Join(keyPath, "."), key)
					}
					return concat(src[:sp.start+vs.start], q, src[sp.start+vs.end:]), true, nil
				}
				kq, _ := json.Marshal(key)
				val := rawJSON
				if strings.TrimSpace(string(std[sp.start+1:sp.end-1])) != "" {
					val += ","
				}
				ins := "\n  " + string(kq) + ": " + val
				return concat(src[:sp.start+1], []byte(ins), src[sp.start+1:]), true, nil
			}
			ins := "\n  " + nestedEntry(slices.Concat(keyPath[depth:], []string{key}), rawJSON)
			if strings.TrimSpace(string(std[sp.start+1:sp.end-1])) != "" {
				ins += ","
			}
			return concat(src[:sp.start+1], []byte(ins), src[sp.start+1:]), true, nil
		},
	)
}

// SetObjectEntry inserts "key": rawJSON into the object at keyPath, creating
// missing intermediate objects like AppendString (and the file itself when
// absent). An existing key is left untouched (added=false). Same .bak, atomic
// write, comment and formatting preservation.
func SetObjectEntry(path string, keyPath []string, key string, rawJSON string) (bool, error) {
	if !json.Valid([]byte(rawJSON)) {
		return false, fmt.Errorf("%s: value for %q is not valid JSON", path, key)
	}
	return editUnderLock(path,
		func() ([]byte, error) {
			entry := nestedEntry(slices.Concat(keyPath, []string{key}), rawJSON)
			return []byte("{\n  " + entry + "\n}\n"), nil
		},
		func(p string, src []byte) ([]byte, bool, error) {
			std, err := Standardize(src)
			if err != nil {
				return nil, false, err
			}
			sc := &scanner{b: std}
			sp, depth, err := sc.value(keyPath)
			if err != nil {
				return nil, false, fmt.Errorf("%s: %w", p, err)
			}
			if std[sp.start] != '{' {
				at := keyPath
				if depth < len(keyPath) {
					at = keyPath[:depth]
				}
				return nil, false, fmt.Errorf("%s: %s is not an object", p, strings.Join(at, "."))
			}
			if depth == len(keyPath) {
				if objectHasKey(std[sp.start:sp.end], key) {
					return nil, false, nil
				}
				q, _ := json.Marshal(key)
				val := rawJSON
				if strings.TrimSpace(string(std[sp.start+1:sp.end-1])) != "" {
					val += ","
				}
				ins := "\n  " + string(q) + ": " + val
				return concat(src[:sp.start+1], []byte(ins), src[sp.start+1:]), true, nil
			}
			ins := "\n  " + nestedEntry(slices.Concat(keyPath[depth:], []string{key}), rawJSON)
			if strings.TrimSpace(string(std[sp.start+1:sp.end-1])) != "" {
				ins += ","
			}
			return concat(src[:sp.start+1], []byte(ins), src[sp.start+1:]), true, nil
		},
	)
}
