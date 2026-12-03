//go:build !windows

package tools

import "os/exec"

// containProcess is a no-op on Unix. SetProcessGroup already puts the call in
// its own process group and KillProcessGroup kills that group on cancellation
// or timeout, so a call that ends — normally, cancelled, or timed out — takes
// its tree with it.
//
// It is not a crash guarantee: a SIGKILL of moca itself orphans the group,
// and nothing portable can prevent that. The Windows job object is a kernel
// object the kernel closes when the process dies; Unix has no unprivileged
// equivalent that survives the owner (a cgroup would need a privileged
// manager, and PR_SET_CHILD_SUBREAPER still dies with the process). Do not
// claim otherwise here.
func containProcess(*exec.Cmd) (func(), error) { return func() {}, nil }
