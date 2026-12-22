package tools

// The shared file-change steps behind the write and edit tools (§4.1 #3):
// resolve under the live policy, prepare the exact bytes that would land,
// commit them under the snapshot guard, then let the caller record the
// outcome.

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
)

// writeTarget resolves one write/edit target under the current file policy:
// the jail, plan confinement and the ask-write roots, in one order.
func writeTarget(ctx context.Context, env *Env, path string) (string, *Result) {
	abs, err := env.Paths.Resolve(path, true)
	if env.Plan && (err != nil || !planAllows(env, abs)) {
		// Plan mode (rev 20): the ask-write roots stay closed too — only
		// docs/plans/*.md may change.
		env.internalRefusal = true
		r := errorf("%s", planWriteRefusal)
		return "", &r
	}
	if err != nil {
		abs, err = askOutsideWrite(ctx, env, path, err)
	}
	if err != nil {
		r := errorf("%v", err)
		return "", &r
	}
	if fi, err := os.Stat(abs); err == nil {
		if fi.IsDir() {
			r := errorf("%s is a directory", path)
			return "", &r
		}
		if !fi.Mode().IsRegular() {
			r := errorf("%s is not a regular file (%s)", path, fi.Mode().Type())
			return "", &r
		}
	}
	return abs, nil
}

// preparedWrite is a change whose policy checks have all passed but whose
// bytes have not landed: the read guard, the skill guard and the mode are
// settled here, so a refusal leaves nothing behind.
type preparedWrite struct {
	abs     string
	data    []byte
	mode    fs.FileMode
	guarded bool // a skill file the guard accepted
	created bool // a skill file that did not exist (counted after it lands)
	// skipRecord skips the post-commit ReadTracker.Record reopen+hash: an edit
	// already holds the written bytes and records its stamp from them (§14).
	skipRecord bool
}

// prepareWrite runs every pre-commit check on the exact bytes that would land:
// an existing target must have been read at this version, and the self-managed
// skill contract (validating or refusing, §12) judges the post image.
func prepareWrite(env *Env, abs string, data []byte) (*preparedWrite, error) {
	return prepareWriteWith(env, abs, data, true)
}

// prepareWriteWith is prepareWrite with the freshness check optional: edit
// already verified the admitted preimage bytes with Reads.CheckBytes, so it
// passes checkFresh=false and avoids a second open+hash of the same file.
func prepareWriteWith(env *Env, abs string, data []byte, checkFresh bool) (*preparedWrite, error) {
	if checkFresh {
		if err := env.Reads.Check(abs); err != nil {
			return nil, err
		}
	}
	w := &preparedWrite{abs: abs, data: data, mode: 0o644}
	// SkillGuard enforces the self-managed skill contract (§12) on the exact
	// bytes that would land — for edit, the post-edit content — and only for
	// paths under SkillDir. Both are unset when the feature is off. Only a
	// validated skill file counts as "the model is recording": a resource file
	// beside a hand-written skill, or a loose file in the skills root, is the
	// user's business and must not consume the one-shot hint.
	if rel, ok := skillRel(env, abs); ok && env.SkillGuard != nil {
		if err := env.SkillGuard(abs, rel, data); err != nil {
			env.skillRefused = true // Registry.Run: the guard's own refusal never arms the hint
			return nil, err
		}
		if isSkillFile(rel) {
			_, serr := os.Stat(abs)
			w.guarded, w.created = true, errors.Is(serr, fs.ErrNotExist)
		}
	}
	if fi, err := os.Stat(abs); err == nil {
		w.mode = fi.Mode().Perm()
	}
	return w, nil
}

// commit snapshots the preimage, writes the bytes and books what actually
// landed. Parent creation is the ordinary write behaviour.
func (w *preparedWrite) commit(env *Env) error {
	do := func() error {
		if err := os.MkdirAll(filepath.Dir(w.abs), 0o755); err != nil {
			return err
		}
		return os.WriteFile(w.abs, w.data, w.mode)
	}
	var err error
	if env.Snap != nil {
		err = env.Snap.Guard(w.abs, do)
	} else {
		err = do()
	}
	if err != nil {
		return err
	}
	if w.guarded {
		env.skillWrote = true // Registry.Run: a landed skill write satisfies the hint
	}
	if w.created {
		env.SkillCreations++ // counted once the file landed, never on a failed write
		// The repo is not cold any more: under the validating guard a created
		// SKILL.md is an auto skill, so later runs of this session must not get
		// the cold-repo nudge again.
		env.SkillCold = false
	}
	if w.skipRecord {
		return nil
	}
	return env.Reads.Record(w.abs)
}
