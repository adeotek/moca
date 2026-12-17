//go:build !windows

package tools

import (
	"fmt"
	"os/exec"
	"syscall"
)

// containProcess captures the child's process group (SetProcessGroup placed it
// in its own group) and returns a release that SIGKILLs any surviving members
// of that group when RunShell returns — whether the command exited normally,
// hit WaitDelay, was cancelled, or timed out.
//
// It is not a crash guarantee: a SIGKILL of moca itself orphans the group,
// and nothing portable can prevent that. The Windows job object is a kernel
// object the kernel closes when the process dies; Unix has no unprivileged
// equivalent that survives the owner (a cgroup would need a privileged
// manager, and PR_SET_CHILD_SUBREAPER still dies with the process). Do not
// claim otherwise here.
func containProcess(cmd *exec.Cmd) (func(), error) {
	if cmd.Process == nil {
		return nil, fmt.Errorf("containProcess: the command has not started")
	}
	pgid := cmd.Process.Pid
	return func() {
		// Check the group exists before signalling: after Wait reaps the leader,
		// an empty group is gone and its pgid could in principle be recycled;
		// a surviving descendant keeps the group alive and still gets SIGKILL.
		if err := syscall.Kill(-pgid, 0); err == nil {
			_ = syscall.Kill(-pgid, syscall.SIGKILL)
		}
	}, nil
}
