//go:build unix

package tools

import (
	"os"
	"syscall"
)

// openRegularFile opens p read-only without blocking on the open itself. On
// Unix a FIFO on the path makes a plain os.Open wait for a writer forever.
// O_NONBLOCK makes the open return immediately; the caller then verifies the
// descriptor is a regular file whose identity matches the stat it admitted, so
// a path swapped for a FIFO between the two calls is refused instead of read
// (H-16 class).
func openRegularFile(p string) (*os.File, error) {
	return os.OpenFile(p, os.O_RDONLY|syscall.O_NONBLOCK, 0)
}
