//go:build windows

package tools

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"
)

// A shell call's process tree never outlives the call on Windows. Each call
// owns a job object limited by JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE and assigned
// to the child immediately after Start; the kernel terminates every process
// still in the job when the last handle closes. That covers both endings: the
// release at the end of RunShell, and moca itself being killed, where the
// kernel closes the handle with no cleanup code of ours ever running.
//
// Closing the job at the end of a call therefore kills any surviving
// grandchild even when the command itself exited normally. That is intended:
// a background process graduated from a tool call has no owner in moca's
// model, and a daemon belongs to a service manager. Do not "fix" it by
// handing the tree to a longer-lived owner.
//
// The immediate cancel path stays taskkill /T /F (KillProcessGroup): it makes
// cmd.Wait return promptly. The job close is the backstop for the crash case.
var (
	jobKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = jobKernel32.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = jobKernel32.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = jobKernel32.NewProc("AssignProcessToJobObject")
)

const (
	jobObjectExtendedLimitInformationClass = 9
	jobObjectLimitKillOnJobClose           = 0x2000
	// processSetQuota is PROCESS_SET_QUOTA, which syscall does not declare on
	// Windows; AssignProcessToJobObject needs it beside PROCESS_TERMINATE.
	processSetQuota = 0x0100
)

// The three structs below mirror the Windows headers field for field on
// 64-bit targets; Go's natural alignment matches the C layout, and the zero
// value is a valid JOBOBJECT_EXTENDED_LIMIT_INFORMATION with no limits set.
type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

// containProcess puts cmd (and every process it goes on to create) in a job
// object whose only limit kills the whole job when the handle closes, and
// returns the release that closes it. Call it immediately after a successful
// Start and defer the release.
//
// The semantic, in one sentence: every process assigned to the job dies with
// the call — not when the call returns, and not when moca is killed. A
// descendant created in the Start→assignment interval is outside the job;
// docs/specs/codemode.md records that gap rather than claiming it away.
// See the package-level comment above for why a grandchild that outlived a
// normally-exiting command is killed on purpose.
//
// Assignment needs a process handle with PROCESS_SET_QUOTA and
// PROCESS_TERMINATE, which os.Process does not expose, so the handle is
// opened from the pid Start just returned. A failure (job creation,
// SetInformationJobObject, OpenProcess or assignment) returns the reason and
// a nil release; RunShell logs `containment: unavailable` and runs the call
// uncontained rather than failing the tool call.
func containProcess(cmd *exec.Cmd) (func(), error) {
	if cmd.Process == nil {
		return nil, fmt.Errorf("containProcess: the command has not started")
	}
	job, _, callErr := procCreateJobObjectW.Call(0, 0)
	if job == 0 {
		return nil, fmt.Errorf("CreateJobObject: %w", callErr)
	}
	info := jobObjectExtendedLimitInformation{}
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	if r, _, err := procSetInformationJobObject.Call(job, jobObjectExtendedLimitInformationClass, uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info)); r == 0 {
		syscall.CloseHandle(syscall.Handle(job))
		return nil, fmt.Errorf("SetInformationJobObject: %w", err)
	}
	h, err := syscall.OpenProcess(processSetQuota|syscall.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		syscall.CloseHandle(syscall.Handle(job))
		return nil, fmt.Errorf("OpenProcess %d: %w", cmd.Process.Pid, err)
	}
	defer syscall.CloseHandle(h) // the job holds what it needs after the assignment
	if r, _, err := procAssignProcessToJobObject.Call(job, uintptr(h)); r == 0 {
		syscall.CloseHandle(syscall.Handle(job))
		return nil, fmt.Errorf("AssignProcessToJobObject %d: %w", cmd.Process.Pid, err)
	}
	return func() { syscall.CloseHandle(syscall.Handle(job)) }, nil
}
