//go:build !windows

package tools

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func TestRunShellBasics(t *testing.T) {
	dir := t.TempDir()
	out, err := RunShell(context.Background(), dir, os.Environ(), "pwd; echo err >&2; printf noeol; exit 3", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Output, dir) || !strings.Contains(out.Output, "err") || !strings.HasSuffix(out.Output, "noeol") || out.ExitCode != 3 {
		t.Fatalf("%+v", out)
	}
}

func TestRunShellStdinIsDevNull(t *testing.T) {
	out, _ := RunShell(context.Background(), t.TempDir(), os.Environ(), "cat; echo done", 5*time.Second)
	if strings.TrimSpace(out.Output) != "done" {
		t.Fatalf("stdin must be /dev/null, got %q", out.Output)
	}
}

func TestRunShellTimeoutKillsGroup(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "sleeper.pid")
	start := time.Now()
	out, _ := RunShell(context.Background(), dir, os.Environ(), "sleep 30 & echo $! > '"+pidFile+"'; sleep 30; echo never", 500*time.Millisecond)
	if !out.TimedOut || time.Since(start) > 5*time.Second || strings.Contains(out.Output, "never") {
		t.Fatalf("%+v after %v", out, time.Since(start))
	}
	// The foreground sleep and the background sleeper share the call's process
	// group: the timeout must take both, not only the one the shell waited on.
	pid := readSleeperPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) }) // a failing assertion must not leak the sleeper
	if !waitSleeperGone(t, pid) {
		t.Fatalf("the background sleeper (pid %d) survived the timeout — the process group was not killed", pid)
	}
}

// TestRunShellCancelKillsTheBackgroundSleeper pins the other arm of the same
// select: a parent cancellation (esc / Ctrl-C) kills the whole group and is
// reported as context.Canceled, not as a timeout.
func TestRunShellCancelKillsTheBackgroundSleeper(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "sleeper.pid")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	// Cancel only once the sleeper exists, so the assertion is about the kill
	// and not about a race with bash's own start-up.
	go func() {
		for range 500 { // up to 10 s; the pid file lands in milliseconds
			if _, err := os.Stat(pidFile); err == nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		cancel()
	}()
	start := time.Now()
	out, err := RunShell(ctx, dir, os.Environ(), "sleep 30 & echo $! > '"+pidFile+"'; sleep 30; echo never", 30*time.Second)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("a cancelled run must report the cancellation: err=%v out=%+v", err, out)
	}
	if out.TimedOut || strings.Contains(out.Output, "never") {
		t.Fatalf("%+v", out)
	}
	if time.Since(start) > 5*time.Second {
		t.Fatalf("RunShell took %v after the cancellation — the kill did not end the call promptly", time.Since(start))
	}
	pid := readSleeperPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) }) // a failing assertion must not leak the sleeper
	if !waitSleeperGone(t, pid) {
		t.Fatalf("the background sleeper (pid %d) survived the cancellation — the process group was not killed", pid)
	}
}

// readSleeperPID reads the pid a test shell wrote with `echo $!`.
func readSleeperPID(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("the background sleeper never wrote its pid: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil {
		t.Fatalf("pid file %q: %v", b, err)
	}
	return pid
}

// sleeperGone reports whether pid no longer runs. A zombie counts as gone:
// kill(pid, 0) still succeeds on one, and the shell that would reap it died
// with the group (procfs gives the state where it exists; elsewhere the poll
// waits for the reaper).
func sleeperGone(pid int) bool {
	err := syscall.Kill(pid, 0)
	if errors.Is(err, syscall.ESRCH) {
		return true
	}
	if err != nil {
		return false
	}
	b, err := os.ReadFile(filepath.Join("/proc", strconv.Itoa(pid), "stat"))
	if err != nil {
		return false // alive, and no procfs to refine the answer
	}
	// "pid (comm) S …" — comm may hold spaces and parentheses, so the state
	// is the field after the last ')'.
	i := strings.LastIndexByte(string(b), ')')
	return i >= 0 && i+2 < len(b) && b[i+2] == 'Z'
}

func waitSleeperGone(t *testing.T, pid int) bool {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if sleeperGone(pid) {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	return false
}

func TestRunShellInvalidUTF8(t *testing.T) {
	out, _ := RunShell(context.Background(), t.TempDir(), os.Environ(), `printf 'a\377b'`, 5*time.Second)
	if out.Output != "a\uFFFDb" {
		t.Fatalf("%q", out.Output)
	}
}

func TestShellEnv(t *testing.T) {
	env := ShellEnv([]string{"PATH=/bin", "OPENAI_API_KEY=sk", "PAGER=less", "HOME=/h"}, []string{"OPENAI_API_KEY"})
	for _, want := range []string{"PATH=/bin", "HOME=/h", "PAGER=cat", "GIT_PAGER=cat", "GIT_EDITOR=true", "GIT_TERMINAL_PROMPT=0"} {
		if !slices.Contains(env, want) {
			t.Errorf("missing %s in %v", want, env)
		}
	}
	for _, e := range env {
		if strings.HasPrefix(e, "OPENAI_API_KEY=") || e == "PAGER=less" {
			t.Errorf("leaked %s", e)
		}
	}
}

func TestTruncate(t *testing.T) {
	var sb strings.Builder
	for i := range 10000 {
		sb.WriteString(strings.Repeat("x", 9) + string(rune('0'+i%10)) + "\n")
	}
	got := Truncate(sb.String(), 30_000)
	if len(got) > 30_100 || !strings.Contains(got, "lines omitted]") {
		t.Fatalf("len %d", len(got))
	}
	if Truncate("short", 30_000) != "short" {
		t.Fatal("no-op under cap")
	}
}

func TestTruncateLongLines(t *testing.T) {
	// One line longer than the whole budget: both ends must still be shown.
	long := strings.Repeat("x", 100_000)
	got := Truncate(long, 30_000)
	if !strings.HasPrefix(got, "xxx") || !strings.HasSuffix(got, "xxx") || !strings.Contains(got, "bytes omitted]") {
		t.Fatalf("len=%d %q…%q", len(got), got[:40], got[len(got)-40:])
	}
	if len(got) > 30_100 {
		t.Fatalf("oversized: %d", len(got))
	}
	// Normal head lines followed by one very long line: the tail must survive.
	mixed := strings.Repeat("short line\n", 40) + strings.Repeat("y", 100_000)
	got = Truncate(mixed, 30_000)
	if !strings.Contains(got, "short line") || !strings.Contains(got, "bytes omitted]") || !strings.HasSuffix(got, "yyy") {
		t.Fatalf("mixed: len=%d tail=%q", len(got), got[len(got)-20:])
	}
}

func TestRunShellBoundsCapture(t *testing.T) {
	out, err := RunShell(context.Background(), t.TempDir(), os.Environ(), "seq 1 200000", 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.Output, "bytes omitted]") || len(out.Output) > shellCaptureMax+100 {
		t.Fatalf("capture must be bounded: %d bytes", len(out.Output))
	}
	if !strings.HasPrefix(out.Output, "1\n") || !strings.HasSuffix(strings.TrimSpace(out.Output), "200000") {
		t.Fatalf("head/tail lost: %q…%q", out.Output[:10], out.Output[len(out.Output)-20:])
	}
}

func TestRunShellSetsidDescendantDoesNotBlock(t *testing.T) {
	if _, err := exec.LookPath("setsid"); err != nil {
		t.Skip("setsid not available")
	}
	start := time.Now()
	out, err := RunShell(context.Background(), t.TempDir(), os.Environ(), "setsid sleep 30 & echo hi", 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if time.Since(start) > 4*time.Second {
		t.Fatalf("Wait blocked on a straggler holding the pipe: %v", time.Since(start))
	}
	if !strings.Contains(out.Output, "hi") || out.TimedOut || out.ExitCode != 0 {
		t.Fatalf("%+v", out)
	}
}

// Regression test for H-17: on Windows, ShellEnv strips secret keys
// case-insensitively.
func TestShellEnvWindowsCaseInsensitiveStrip(t *testing.T) {
	base := []string{"PATH=/bin", "opencode_api_key=sk-secret", "Pager=less", "HOME=/h"}
	win := shellEnvFor("windows", base, []string{"OPENCODE_API_KEY"})
	for _, e := range win {
		if strings.HasPrefix(strings.ToLower(e), "opencode_api_key=") || e == "Pager=less" {
			t.Fatalf("windows ShellEnv leaked %q in %v", e, win)
		}
	}
	// On Unix, case sensitivity is preserved.
	unix := shellEnvFor("linux", base, []string{"OPENCODE_API_KEY"})
	if !slices.Contains(unix, "opencode_api_key=sk-secret") {
		t.Fatalf("unix ShellEnv unexpectedly folded case: %v", unix)
	}
}

// Regression tests for M-11: backgrounded descendants in the call's process
// group are killed when RunShell returns on normal exit and on ErrWaitDelay.
func TestRunShellNormalExitKillsBackgroundDescendant(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "sleeper.pid")
	out, err := RunShell(context.Background(), dir, os.Environ(),
		"sleep 30 >/dev/null 2>&1 & echo $! > '"+pidFile+"'; echo done", 5*time.Second)
	if err != nil {
		t.Fatalf("RunShell: %v (%+v)", err, out)
	}
	if !strings.Contains(out.Output, "done") || out.ExitCode != 0 {
		t.Fatalf("unexpected output: %+v", out)
	}
	pid := readSleeperPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if !waitSleeperGone(t, pid) {
		t.Fatalf("background sleeper (pid %d) survived normal exit", pid)
	}
}

func TestRunShellWaitDelayKillsBackgroundDescendant(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "sleeper.pid")
	out, err := RunShell(context.Background(), dir, os.Environ(),
		"sleep 30 & echo $! > '"+pidFile+"'; echo done", 10*time.Second)
	if err != nil {
		t.Fatalf("RunShell: %v (%+v)", err, out)
	}
	if !strings.Contains(out.Output, "done") || out.ExitCode != 0 {
		t.Fatalf("unexpected output: %+v", out)
	}
	pid := readSleeperPID(t, pidFile)
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if !waitSleeperGone(t, pid) {
		t.Fatalf("background sleeper (pid %d) survived ErrWaitDelay", pid)
	}
}
