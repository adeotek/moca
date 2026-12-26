package main

import (
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/adeotek/moca/internal/config"
	"github.com/adeotek/moca/internal/session"
	"github.com/adeotek/moca/internal/skills"
)

// runPrune implements `moca prune [--empty-sessions] [--dry-run]`: it removes
// what previous versions left in the data dir — the built-in skill
// extractions (each binary version extracts to its own content-hashed
// directory and keeps the older ones so a still-running moca can finish
// reading its own, plus the legacy version-keyed layout and crashed
// extractions). Plain `moca prune` leaves sessions, snapshots, history, trust
// and everything under the config dir untouched; `--empty-sessions` adds
// zero-turn session files older than 24h that hold no journal. Like `update`
// it needs no config.
func runPrune(o Options, stdout, stderr io.Writer) int {
	dry, emptySessions := false, false
	for _, a := range o.Sub[1:] {
		switch a {
		case "--dry-run":
			dry = true
		case "--empty-sessions":
			emptySessions = true
		default:
			fmt.Fprintln(stderr, "moca: usage: moca prune [--empty-sessions] [--dry-run]")
			return exitUsage
		}
	}
	type item struct {
		path  string
		bytes int64
	}
	var items []item
	removed, err := skills.PruneBuiltins(config.DataDir(), dry)
	for _, p := range removed {
		items = append(items, item{p.Path, p.Bytes})
	}
	if emptySessions {
		sessions, serr := session.PruneEmpty(filepath.Join(config.DataDir(), "sessions"), 24*time.Hour, dry)
		for _, p := range sessions {
			items = append(items, item{p.Path, p.Bytes})
		}
		err = errors.Join(err, serr)
	}
	verb, done := "removed", "pruned"
	if dry {
		verb, done = "would remove", "would remove"
	}
	var total int64
	for _, p := range items {
		fmt.Fprintf(stdout, "%s %s (%s)\n", verb, p.path, formatBytes(p.bytes))
		total += p.bytes
	}
	switch {
	case len(items) == 0 && err == nil:
		fmt.Fprintln(stdout, "nothing to prune")
	case len(items) > 0:
		noun := "entries"
		if len(items) == 1 {
			noun = "entry"
		}
		fmt.Fprintf(stdout, "%s %d %s (%s)", done, len(items), noun, formatBytes(total))
		if dry {
			fmt.Fprint(stdout, " — run without --dry-run to delete")
		}
		fmt.Fprintln(stdout)
	}
	if err != nil {
		fmt.Fprintln(stderr, "moca: prune:", err)
		return exitRuntime
	}
	return exitOK
}

// formatBytes renders a size for humans: 1023 B, 1.5 KiB, 5.0 MiB, 2.0 GiB.
func formatBytes(n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/(1<<10))
	case n < 1<<30:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
	}
	return fmt.Sprintf("%.1f GiB", float64(n)/(1<<30))
}
