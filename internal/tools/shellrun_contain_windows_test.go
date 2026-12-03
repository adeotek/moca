//go:build windows

package tools

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
	"unsafe"
)

// These tests exercise the Windows job-object containment with a real
// process tree: a PowerShell parent spawns a detached PowerShell grandchild
// that sleeps for five minutes, so a tree that survives the job close is
// unmistakable (and is killed by the test's cleanup, never leaked).

// spawner is the command a test shell runs: start a detached sleeper, record
// its pid, and (for the direct test) keep the parent alive too.
func spawner(pidFile string, stayAlive bool) string {
	script := fmt.Sprintf(
		"$p = Start-Process powershell -ArgumentList '-NoProfile','-Command','Start-Sleep -Seconds 300' -WindowStyle Hidden -PassThru; "+
			"if ($p.HasExited) { throw 'the grandchild exited before its pid was recorded' }; "+
			"Set-Content -LiteralPath '%s' -Value $p.Id -Encoding ascii", pidFile)
	if stayAlive {
		script += "; Start-Sleep -Seconds 300"
	}
	return script
}

// windowsPowerShell resolves the shell the test drives. windows-latest always
// has Windows PowerShell; a host without it cannot run this test.
func windowsPowerShell(t *testing.T) string {
	t.Helper()
	p, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Skip("powershell.exe not on PATH")
	}
	return p
}

// waitPID polls for the pid file the grandchild's parent writes.
func waitPID(t *testing.T, path string) string {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if b, err := os.ReadFile(path); err == nil {
			pid := strings.TrimSpace(string(b))
			if _, err := strconv.Atoi(pid); err == nil && pid != "0" {
				return pid
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s never held a grandchild pid", path)
	return ""
}

// processAlive reports whether pid names a process tasklist can see. The
// filter is exact by pid, so a reused pid would read as alive; the fixture's
// sleepers live for 300 s, far longer than any poll here.
func processAlive(t *testing.T, pid string) bool {
	t.Helper()
	out, err := exec.Command("tasklist", "/FI", "PID eq "+pid, "/NH", "/FO", "CSV").Output()
	if err != nil {
		t.Fatalf("tasklist: %v", err)
	}
	return strings.Contains(string(out), `"`+pid+`"`)
}

// waitGone asserts pid disappears within ten seconds of the job close.
func waitGone(t *testing.T, pid string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(t, pid) {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("process %s is still running 10 s after the job closed — containment leaked", pid)
}

// killOnCleanup makes sure a failing assertion cannot leave a 300 s sleeper
// behind on the runner.
func killOnCleanup(t *testing.T, pid string) {
	t.Helper()
	t.Cleanup(func() { _ = exec.Command("taskkill", "/F", "/PID", pid).Run() })
}

// TestShellContainJobCloseKillsTheGrandchild is the unit pin: the parent is
// in the job, the grandchild inherits it, and release() takes both down.
func TestShellContainJobCloseKillsTheGrandchild(t *testing.T) {
	sh := windowsPowerShell(t)
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	cmd := exec.Command(sh, "-NoProfile", "-Command", spawner(pidFile, true))
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the parent: %v", err)
	}
	// Assign before anyone calls Wait: Wait releases the process handle, after
	// which OpenProcess can no longer find the object.
	release, err := containProcess(cmd)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("containProcess: %v — the job object is the whole point of this test", err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	gpid := waitPID(t, pidFile)
	killOnCleanup(t, gpid)
	if !processAlive(t, gpid) {
		t.Fatalf("grandchild %s was never running — the fixture did not spawn it", gpid)
	}
	release()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("the parent survived the job close")
	}
	waitGone(t, gpid)
}

// TestShellContainRunShellKillsALingeringGrandchild is the wiring pin: the
// command exits right after spawning the sleeper, so only RunShell's deferred
// release can take the tree down when the call returns.
func TestShellContainRunShellKillsALingeringGrandchild(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "grandchild.pid")
	out, err := RunShell(context.Background(), dir, os.Environ(), spawner(pidFile, false), 30*time.Second)
	if err != nil {
		t.Fatalf("RunShell: %v (%+v)", err, out)
	}
	if !out.Started || out.ExitCode != 0 || out.TimedOut {
		t.Fatalf("the spawning command did not complete normally: %+v", out)
	}
	gpid := waitPID(t, pidFile)
	killOnCleanup(t, gpid)
	waitGone(t, gpid)
}

// TestShellContainJobStructMatchesTheHeader pins the raw buffer handed to
// SetInformationJobObject: JOBOBJECT_EXTENDED_LIMIT_INFORMATION is 144 bytes
// on every 64-bit Windows target, and a Go field drifting would silently hand
// the kernel a truncated or misaligned limit.
func TestShellContainJobStructMatchesTheHeader(t *testing.T) {
	if got := unsafe.Sizeof(jobObjectExtendedLimitInformation{}); got != 144 {
		t.Fatalf("JOBOBJECT_EXTENDED_LIMIT_INFORMATION is %d bytes; the Windows header says 144", got)
	}
	if unsafe.Sizeof(jobObjectBasicLimitInformation{}) != 64 || unsafe.Sizeof(ioCounters{}) != 48 {
		t.Fatalf("JOBOBJECT_BASIC_LIMIT_INFORMATION/IO_COUNTERS are %d/%d bytes; the header says 64/48",
			unsafe.Sizeof(jobObjectBasicLimitInformation{}), unsafe.Sizeof(ioCounters{}))
	}
}
