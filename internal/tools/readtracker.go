package tools

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"sync"
	"time"
)

type stamp struct {
	mod  time.Time
	size int64
	sum  [32]byte
}

// ReadTracker remembers the on-disk state of every file read (or written) in
// this session. write/edit refuse existing files that were never read or
// that changed since (§4).
type ReadTracker struct {
	mu sync.Mutex
	m  map[string]stamp
}

func NewReadTracker() *ReadTracker { return &ReadTracker{m: map[string]stamp{}} }

func stampOf(abs string) (stamp, error) {
	f, err := openRegularFile(abs)
	if err != nil {
		return stamp{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return stamp{}, err
	}
	if !fi.Mode().IsRegular() {
		return stamp{}, fmt.Errorf("%s is not a regular file (%s)", abs, fi.Mode().Type())
	}
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return stamp{}, err
	}
	var sum [32]byte
	copy(sum[:], h.Sum(nil))
	return stamp{fi.ModTime(), fi.Size(), sum}, nil
}

func (t *ReadTracker) Record(abs string) error {
	s, err := stampOf(abs)
	if err != nil {
		return err
	}
	t.RecordStamp(abs, s.mod, s.size, s.sum)
	return nil
}

// RecordStamp records a read whose bytes and identity came from one admitted
// descriptor (read.go): no pathname reopen and no second open, so what is
// stamped is what was actually read.
func (t *ReadTracker) RecordStamp(abs string, mod time.Time, size int64, sum [32]byte) {
	t.mu.Lock()
	t.m[abs] = stamp{mod: mod, size: size, sum: sum}
	t.mu.Unlock()
}

// RecordDigest records the persisted digest identity of a read/write/edit
// replayed from a resumed session's readStamp metadata. It leaves mod zero:
// Check() then enforces size and digest strictly and skips the mtime compare
// (a resumed session has no mtime evidence, but the content identity is
// exact).
func (t *ReadTracker) RecordDigest(abs string, size int64, sum [32]byte) {
	t.mu.Lock()
	t.m[abs] = stamp{size: size, sum: sum}
	t.mu.Unlock()
}

// CheckBytes verifies an edit's preimage freshness: the admitted bytes must
// be exactly the version a successful read recorded. It compares size and
// digest against the tracked stamp, so it needs no pathname reopen and the
// preimage read can never grant freshness by itself. It records nothing.
func (t *ReadTracker) CheckBytes(abs string, b []byte) error {
	sum := sha256.Sum256(b)
	t.mu.Lock()
	prev, ok := t.m[abs]
	t.mu.Unlock()
	if !ok {
		return fmt.Errorf("%s exists and has not been read in this session; read it first", abs)
	}
	if prev.size != int64(len(b)) || prev.sum != sum {
		return fmt.Errorf("%s changed on disk since you read it; re-read it before writing", abs)
	}
	return nil
}

// Has reports whether abs has a recorded stamp from a read or write in this
// session (no disk access): the investigation gate lets an edit through when
// the model already read the file it is about to change.
func (t *ReadTracker) Has(abs string) bool {
	t.mu.Lock()
	_, ok := t.m[abs]
	t.mu.Unlock()
	return ok
}

func (t *ReadTracker) Check(abs string) error {
	cur, err := stampOf(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	t.mu.Lock()
	prev, ok := t.m[abs]
	t.mu.Unlock()
	if !ok {
		return fmt.Errorf("%s exists and has not been read in this session; read it first", abs)
	}
	if prev.size != cur.size || prev.sum != cur.sum || (!prev.mod.IsZero() && !prev.mod.Equal(cur.mod)) {
		return fmt.Errorf("%s changed on disk since you read it; re-read it before writing", abs)
	}
	return nil
}
