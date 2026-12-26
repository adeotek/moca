// Package release tracks the Go toolchain's patch releases.
package release

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// Patch is one Go patch release: its version ("go1.21.0") and release date
// ("2023-08-08").
type Patch struct {
	Version string
	Date    string
}

// patches holds published patch releases per Go minor series, oldest first.
// It is the package's source of truth: the TODO placeholders must be filled
// from the official release history at https://go.dev/doc/devel/release —
// never from memory.
var patches = map[string][]Patch{
	"go1.21": {
		{Version: "go1.21.0", Date: "2023-08-08"},
		{Version: "go1.21.9", Date: "2024-04-03"},
		{Version: "go1.21.10", Date: "2024-05-07"},
		{Version: "go1.21.11", Date: "2024-06-04"},
		{Version: "go1.21.12", Date: "2024-07-02"},
		{Version: "go1.21.13", Date: "2024-08-06"},
	},
	"go1.22": {
		{Version: "go1.22.0", Date: "2024-02-06"},
		{Version: "go1.22.9", Date: "2024-11-06"},
		{Version: "go1.22.10", Date: "2024-12-03"},
		{Version: "go1.22.11", Date: "2025-01-16"},
		{Version: "go1.22.12", Date: "2025-02-04"},
	},
}

// PatchNumber returns the numeric patch component of a Go version: "go1.21.13"
// → 13.
func PatchNumber(version string) (int, error) {
	parts := strings.Split(version, ".")
	if len(parts) != 3 || !strings.HasPrefix(parts[0], "go") {
		return 0, fmt.Errorf("not a Go patch version: %q", version)
	}
	n, err := strconv.Atoi(parts[2])
	if err != nil {
		return 0, fmt.Errorf("not a Go patch version: %q", version)
	}
	return n, nil
}

// comparePatch orders two patch versions: negative when a is older than b,
// zero when they are the same release, positive when a is newer.
func comparePatch(a, b string) int {
	na, erra := PatchNumber(a)
	nb, errb := PatchNumber(b)
	if erra != nil || errb != nil {
		return strings.Compare(a, b)
	}
	switch {
	case na < nb:
		return -1
	case na > nb:
		return 1
	}
	return 0
}

// LatestPatchFor returns the final patch release of a Go minor series
// ("go1.21") as "<version> <YYYY-MM-DD>", e.g. "go1.21.0 2023-08-08".
func LatestPatchFor(minor string) (string, error) {
	rows, ok := patches[minor]
	if !ok || len(rows) == 0 {
		return "", fmt.Errorf("unknown Go minor series %q", minor)
	}
	sorted := make([]Patch, len(rows))
	copy(sorted, rows)
	sort.Slice(sorted, func(i, j int) bool {
		return comparePatch(sorted[i].Version, sorted[j].Version) < 0
	})
	last := sorted[len(sorted)-1]
	return last.Version + " " + last.Date, nil
}
