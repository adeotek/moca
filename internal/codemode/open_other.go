//go:build !unix

package codemode

import "os"

// openRegularFile opens p read-only. Unix is the platform where a FIFO at a
// path can block the open itself; elsewhere the descriptor check the caller
// performs is the guard, and a named pipe lives in its own namespace rather
// than at a path a guest can name.
func openRegularFile(p string) (*os.File, error) {
	return os.Open(p)
}

// OpenRegularFile is openRegularFile for the stage lane's preimage read.
func OpenRegularFile(p string) (*os.File, error) { return openRegularFile(p) }
