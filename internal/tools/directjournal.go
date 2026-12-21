package tools

// Direct-tool journaling (P6b): every mutating direct call — write, edit,
// shell, mcp — is journaled in every mode, while a read-only call opens
// nothing. write/edit record a one-target manifest (begin before the effect,
// a content-free intent before the commit, a record after the postimage
// verifies); shell/mcp record a content-free effect intent before dispatch and
// the host's outcome after. JournalRequired is the agent's per-call switch for
// a session that could not prove verified exclusive ownership: the call then
// refuses before its effect instead of running unjournaled.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"strings"
)

// IsMutatingTool reports whether a direct tool call can change state outside
// the transcript and must therefore be journaled. read, search, ls and web
// cannot: there is no effect to reconcile.
func IsMutatingTool(name string) bool {
	switch name {
	case "write", "edit", "shell", "mcp":
		return true
	}
	return false
}

// journalDisplay renders a target the way the human sees it: relative to the
// workdir when inside it, absolute otherwise — the same shape a staged
// target's manifest carries.
func journalDisplay(env *Env, abs string) string {
	if env.Root != "" {
		if rel, err := filepath.Rel(env.Root, abs); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
	}
	return filepath.ToSlash(abs)
}

// sumHex is a whole image's digest for the journal.
func sumHex(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// fileDigest returns the whole-image digest of the existing file at path, or
// absent=true when there is nothing there. It streams, so a large preimage
// costs memory only in the hash.
func fileDigest(path string) (digest string, absent bool, err error) {
	// Non-blocking open: a FIFO planted at the target must not hang the write
	// before its regular-file check runs (H-16 class).
	f, err := openRegularFile(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", true, nil
		}
		return "", false, err
	}
	defer f.Close()
	if fi, err := f.Stat(); err != nil {
		return "", false, err
	} else if !fi.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s is not a regular file", path)
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", false, err
	}
	return hex.EncodeToString(h.Sum(nil)), false, nil
}

// beginDirectFile records a direct write/edit's begin manifest and its
// content-free intent before the commit. An empty op derives create/replace
// from the absence marker, so the manifest and the commit cannot disagree
// about which effect it is. It returns a nil target (and nil result) only when
// the Env carries no journal and does not require one — a hand-built Env;
// every agent-wired mutating call either owns its journal or refuses here.
// Nothing has been written when a refusal is returned.
func beginDirectFile(env *Env, op, display, abs string, post []byte) (*JournalTarget, *Result) {
	if env.Journal == nil {
		return beginDirectFileWith(env, op, display, post, "", false)
	}
	pre, absent, err := fileDigest(abs)
	if err != nil {
		r := errorf("refused: %s could not be read for the crash journal's preimage (%v); nothing was written (%s)", display, err, JournalRemedy)
		return nil, &r
	}
	return beginDirectFileWith(env, op, display, post, pre, absent)
}

// beginDirectFileWith is beginDirectFile from a preimage digest the caller
// already holds: edit reads the file once and passes sumHex of those bytes, so
// the journal does not reopen and re-hash it (§14). absent reports that the
// target did not exist (preDigest is ignored then).
func beginDirectFileWith(env *Env, op, display string, post []byte, preDigest string, absent bool) (*JournalTarget, *Result) {
	if env.Journal == nil {
		if !env.JournalRequired {
			return nil, nil
		}
		r := errorf("refused: the crash journal could not be opened with verified exclusive ownership; nothing was written and no write will be retried unjournaled (%s)", JournalRemedy)
		return nil, &r
	}
	if op == "" {
		if absent {
			op = "create"
		} else {
			op = "replace"
		}
	}
	t := JournalTarget{Op: op, Path: display, Absent: absent, Bytes: len(post), SHA256: sumHex(post)}
	if !absent {
		t.Pre = preDigest
	}
	if err := env.Journal.Begin(JournalBatch{Targets: []JournalTarget{t}}); err != nil {
		r := errorf("refused: the crash journal could not record this %s before it changed anything (%v); nothing was written (%s)", op, err, journalRefusalRemedy(err))
		return nil, &r
	}
	if err := env.Journal.Intent(JournalTarget{Op: op, Path: display, Absent: absent}); err != nil {
		_ = env.Journal.Abort("intent failed")
		r := errorf("refused: the crash journal could not record this %s's intent (%v); nothing was written (%s)", op, err, JournalRemedy)
		return nil, &r
	}
	return &t, nil
}

// verifyDirectPost is the postimage check: the file on disk is exactly the
// bytes the tool wrote. Hashing the buffer is not verification.
func verifyDirectPost(abs string, want []byte) error {
	got, err := readRegularPrefix(abs, int64(len(want)))
	if err != nil {
		return err
	}
	if len(got) != len(want) || !bytes.Equal(got, want) {
		return errors.New("the file on disk is not the image that was written")
	}
	return nil
}
