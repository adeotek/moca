//go:build !(linux || darwin || freebsd || netbsd || openbsd || windows)

package session

import "os"

// lockSupported is false where flock is unavailable: concurrent writers to one
// session file are then not detected.
const lockSupported = false

// lockRemoveNeedsClose is true here: without a lock the file is closed before
// the unlink, which is also what a platform refusing to delete an open file
// needs.
const lockRemoveNeedsClose = true

func lockFile(*os.File) error { return nil }
