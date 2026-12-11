package tui

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/adeotek/moca/internal/llm"
)

func trimZero(s string) string { return strings.TrimSuffix(s, ".0") }

// FmtTokens renders a token count compactly: 999 · 1.2k · 24k · 999k · 1.3M.
func FmtTokens(n int) string {
	switch {
	case n < 1000:
		return fmt.Sprint(n)
	case n < 10_000:
		return trimZero(fmt.Sprintf("%.1f", float64(n)/1000)) + "k"
	case n < 1_000_000:
		return fmt.Sprintf("%dk", n/1000)
	default:
		return trimZero(fmt.Sprintf("%.1f", float64(n)/1_000_000)) + "M"
	}
}

// FmtWindow renders a context window: exact decimal millions/thousands keep
// their decimal name (1050000 → 1.05M, 128000 → 128k), exact binary multiples
// read binary (131072 → 128k), and anything else is rounded to k.
func FmtWindow(n int) string {
	switch {
	case n <= 0:
		return "0"
	case n%1_000_000 == 0:
		return strconv.Itoa(n/1_000_000) + "M"
	case n%1000 == 0:
		// Decimal first: a context window is advertised in decimal units
		// (128000 is "128k", not "125k"; 1050000 is "1.05M", not "1050k").
		if n >= 1_000_000 {
			return decimalM(n)
		}
		return strconv.Itoa(n/1000) + "k"
	case n%1_048_576 == 0:
		return strconv.Itoa(n/1_048_576) + "M"
	case n%1024 == 0:
		return strconv.Itoa(n/1024) + "k"
	}
	k := (n + 500) / 1000 // rounded, not truncated
	if k >= 1000 {
		return decimalM(k * 1000)
	}
	return strconv.Itoa(k) + "k"
}

// decimalM renders a multiple of 1000 at or above 1M with up to three decimal
// places, trailing zeros dropped: 1050000 → 1.05M, 1500000 → 1.5M.
func decimalM(n int) string {
	q, r := n/1_000_000, n%1_000_000
	if r == 0 {
		return strconv.Itoa(q) + "M"
	}
	return strconv.Itoa(q) + "." + strings.TrimRight(fmt.Sprintf("%03d", r/1000), "0") + "M"
}

var effortAbbrev = map[llm.Effort]string{llm.EffortOff: "off", llm.EffortMinimal: "min", llm.EffortLow: "low",
	llm.EffortMedium: "med", llm.EffortHigh: "high", llm.EffortXHigh: "xhigh", llm.EffortMax: "max"}

func AbbrevEffort(e llm.Effort) string { return effortAbbrev[e] }

// AbbrevHome shortens a path under home to its ~ form. The separator is taken
// from the strings, not from the host: a Windows home (`C:\Users\bob`) must
// abbreviate on every build, and mixed separators (git-bash, WSL) work too.
func AbbrevHome(p, home string) string {
	if home == "" {
		return p
	}
	if p == home {
		return "~"
	}
	for _, sep := range []string{"/", `\`} {
		if strings.HasPrefix(p, home+sep) {
			return "~" + p[len(home):]
		}
	}
	return p
}

// gitStatusArgs: --no-optional-locks keeps the status bar's refresh from
// taking index.lock while the agent's own git commands run.
func gitStatusArgs(dir string) []string {
	return []string{"--no-optional-locks", "-C", dir, "status", "--porcelain"}
}

// GitBranch reports the branch, dirty flag and whether dir is a git repo.
// The git calls are bounded: a hanging git (credential prompt, stalled NFS)
// must not leave the status bar stale forever.
func GitBranch(dir string) (string, bool, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	b, err := exec.CommandContext(ctx, "git", "-C", dir, "rev-parse", "--abbrev-ref", "HEAD").Output()
	if err != nil {
		// A fresh `git init` has no commit for HEAD to resolve to, but HEAD
		// still names the (unborn) branch.
		if b, err = exec.CommandContext(ctx, "git", "-C", dir, "symbolic-ref", "--short", "HEAD").Output(); err != nil {
			return "", false, false
		}
	}
	st, _ := exec.CommandContext(ctx, "git", gitStatusArgs(dir)...).Output()
	return strings.TrimSpace(string(b)), len(strings.TrimSpace(string(st))) > 0, true
}
