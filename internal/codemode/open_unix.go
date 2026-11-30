//go:build unix

package codemode

import (
	"os"
	"syscall"
)

// openRegularFile opens p read-only without blocking on the open itself. On
// Unix a FIFO on the path makes a plain os.Open wait for a writer forever, and
// that wait would sit inside the moca.invoke import where the wasm deadline
// cannot interrupt it. O_NONBLOCK makes the open return immediately; the caller
// then verifies the descriptor is a regular file whose identity matches the
// stat it admitted, so a path swapped for a FIFO between the two calls is
// refused instead of read (plan v10, §6; V6-09).
func openRegularFile(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}

// OpenRegularFile is openRegularFile for the stage lane's preimage read: a FIFO
// swapped onto the path must not block a host call either.
func OpenRegularFile(p string) (*os.File, error) { return openRegularFile(p) }
