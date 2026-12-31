package tui

import (
	"fmt"
	"math"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/adeotek/moca/internal/agent"
	"github.com/adeotek/moca/internal/llm"
)

// StatusInfo is the plain-text status bar content (§11); each field carries a
// role (styled per theme by status_style.go). Line 1: version · cwd · branch.
// Line 2: model · effort · ctx W [· cap C] [· tgt T] · P% · in/out · cost —
// the caller opens line 2 with the permission-mode badge, before the model.
// W is the model's advertised window; cap C appears only when
// context.maxWindowTokens lowers the working window; tgt T appears when the
// balanced profile's soft target is active; P% is of the active divisor (the
// target when shown, else the effective window).
type StatusInfo struct {
	Version      string
	Cwd, Branch  string
	Git, Dirty   bool
	Model        string
	Effort       llm.Effort
	Window, Used int
	// Effective is the working window the percent and the pressure colors are
	// measured against (min(Window, context.maxWindowTokens)); 0 means the
	// advertised window itself.
	Effective int
	In, Out   int
	Cost      float64
	Sub       bool
	// CostUnknown marks a model whose provider publishes no price (a
	// discovered row outside the catalog): the bar says `—`, never $0.0000.
	CostUnknown bool
	Transient   string
	// Trigger is the context size at which auto-compaction fires (the
	// window minus the reserve); the percent field turns red from there.
	Trigger int
	// Target is the active soft working-set target (context.profile balanced
	// with a targetTokens below the trigger); 0 means no target.
	Target int
	// TargetDeferred marks an active soft target the warm high-discount route
	// is holding off (the soft target is a working-set preference, not the
	// compaction trigger): it renders as `tgt T (warm)` and the percent and
	// pressure are measured against the effective window and trigger.
	TargetDeferred bool
}

// Context pressure levels of the percent field.
const (
	pressureOK   = iota
	pressureWarn // ≥ 70% of the window
	pressureHot  // at or past the auto-compaction trigger
)

// effectiveWindow is the window the percent and pressure are measured against:
// the effective one when a cap lowered it, else the advertised window.
func (s StatusInfo) effectiveWindow() int {
	if s.Effective > 0 {
		return s.Effective
	}
	return s.Window
}

// targetShown reports whether a soft target is configured below the effective
// window (whether or not the warm deferral is holding it off).
func (s StatusInfo) targetShown() bool {
	return s.Target > 0 && s.Target < s.effectiveWindow()
}

// targetActive reports whether the soft target is in force: shown and not
// deferred, so it is the percent's divisor and the hot threshold.
func (s StatusInfo) targetActive() bool {
	return s.targetShown() && !s.TargetDeferred
}

// percentDivisor is the divisor the context percent and the warn pressure are
// measured against: the active soft target when one is shown, else the
// effective window.
func (s StatusInfo) percentDivisor() int {
	if s.targetActive() {
		return s.Target
	}
	return s.effectiveWindow()
}

// pressure rates how full the context is: hot at the auto-compaction trigger
// (or at the soft target, whichever is lower, when a target is active), warn
// from 70% of the active divisor.
func (s StatusInfo) pressure() int {
	w := s.effectiveWindow()
	if w <= 0 || s.Used <= 0 {
		return pressureOK
	}
	hot := s.Trigger
	if s.targetActive() && (hot <= 0 || s.Target < hot) {
		hot = s.Target
	}
	if hot > 0 && s.Used >= hot {
		return pressureHot
	}
	if s.Used*100 >= s.percentDivisor()*70 {
		return pressureWarn
	}
	return pressureOK
}

// role is what a status-bar segment is — the styling key (status_style.go
// maps role → color per theme, importance-ranked: mode and the context
// percent must never be missed; separators and tier-4 text recede).
type role int

const (
	roleSep role = iota
	roleMode
	roleModel
	roleEffort
	rolePct
	roleHint
	roleCwd
	roleBranch
	roleCost
	roleMuted
)

// segment is one status-bar field: its text, its role (what it is → how
// styleLine styles it) and its shrink rank — drop 1 drops first, 0 never
// drops. Badge segments (roleMode lead badges) carry their exact
// mode/plan state so the tier-1 badge hue is per state, not per role.
type segment struct {
	text string
	role role
	drop int
	// badge state (roleMode lead badges only): badgeMode colors the badge
	// for its mode, and badgePlan switches to the plan blue (the standalone
	// Plan badge; plan rides only on default, so plan and mode never
	// combine).
	badgeMode agent.PermMode
	badgePlan bool
}

// plainLine joins the segments' text with " · " — the plain spec of the bar.
// Styling must never change this text; the width math reads it.
func plainLine(segs []segment) string {
	var parts []string
	for _, seg := range segs {
		if seg.text != "" {
			parts = append(parts, seg.text)
		}
	}
	return strings.Join(parts, " · ")
}

// RenderStatus renders the two-line bar as segment lists (plain text =
// plainLine of each). Neither line's plain text is ever wider than width
// terminal cells (wide runes count 2) and neither wraps. The line-2 caller
// prepends the permission-mode badge (before the model) and reserves its
// width; nothing here is badge-aware.
// Line 1 shrink order: drop cwd, then branch, then truncate the version.
// Line 2 shrink order: drop in/out and the /compact hint, then the cap (the
// percent's divisor must outlive the telemetry it explains), then truncate
// the model.
func RenderStatus(s StatusInfo, width int) (l1, l2 []segment) {
	branch := "-"
	if s.Git {
		branch = s.Branch
		if s.Dirty {
			branch += "*"
		}
	}
	// Nothing has been sent yet: 0/0 and $0.0000 read as measurements rather
	// than as "no request yet" (Task 5 row 17).
	unstarted := s.In == 0 && s.Out == 0 && s.Cost == 0
	cost := fmt.Sprintf("$%.4f", s.Cost)
	switch {
	case s.Sub:
		cost = "sub"
	case s.CostUnknown:
		cost = "—"
	case unstarted:
		cost = "—"
	}
	if s.Transient != "" {
		cost = s.Transient
	}
	l1 = renderLine([]segment{{text: s.Version, role: roleMuted}, {text: s.Cwd, role: roleCwd, drop: 1}, {text: branch, role: roleBranch, drop: 2}}, width, 0)
	if s.Model == "" {
		// No session yet (moca started without a model, §3.5): the bar
		// carries the state instead of an empty model/effort pair.
		return l1, renderLine([]segment{{text: "no provider configured — /login", role: roleMuted}}, width, 0)
	}
	hint := ""
	if s.pressure() == pressureHot {
		hint = "/compact" // the bar says what to do about a full context
	}
	window := s.Window
	if window <= 0 {
		window = s.effectiveWindow()
	}
	usage := FmtTokens(s.In) + "/" + FmtTokens(s.Out)
	if unstarted {
		usage = "—"
	}
	l2 = renderLine([]segment{
		{text: s.Model, role: roleModel}, {text: string(AbbrevEffort(s.Effort)), role: roleEffort},
		{text: "ctx " + FmtWindow(window), role: roleMuted}, {text: capSegment(s), role: roleMuted, drop: 3},
		{text: targetSegment(s), role: roleMuted, drop: 3},
		{text: FmtPercent(s.Used, s.percentDivisor()), role: rolePct}, {text: hint, role: roleHint, drop: 2},
		{text: usage, role: roleMuted, drop: 2}, {text: cost, role: roleCost},
	}, width, 0)
	return l1, l2
}

// targetSegment labels the active soft working-set target: "tgt T" when the
// balanced profile's targetTokens is below the effective window (and active),
// empty (never rendered) otherwise. It shares the cap's shrink rank (drop 3):
// the percent is measured against it, so it must outlive the telemetry the
// percent explains.
func targetSegment(s StatusInfo) string {
	if s.targetActive() {
		return "tgt " + FmtWindow(s.Target)
	}
	if s.targetShown() {
		return "tgt " + FmtWindow(s.Target) + " (warm)"
	}
	return ""
}

// capSegment labels the working-window cap: "cap C" when context.maxWindowTokens
// lowered the model's window, empty (never rendered) otherwise. Without it the
// percent would sit next to the advertised window with no visible divisor.
func capSegment(s StatusInfo) string {
	if s.Effective > 0 && s.Window > 0 && s.Effective < s.Window {
		return "cap " + FmtWindow(s.Effective)
	}
	return ""
}

// FmtPercent renders context usage as a percentage of the window: whole
// numbers from 10% up, one decimal below that (a 4k conversation in a 1M
// window is 0.4%, not a stuck "0%"), and "<0.1%" for a sliver.
func FmtPercent(used, window int) string {
	if window <= 0 || used <= 0 {
		return "0%"
	}
	p := float64(used) * 100 / float64(window)
	switch r := math.Round(p*10) / 10; {
	case p < 0.05:
		return "<0.1%"
	case r < 10:
		return fmt.Sprintf("%.1f%%", r)
	}
	return fmt.Sprintf("%d%%", int(math.Round(p)))
}

// renderLine shrinks the segments so their " · " join fits width cells:
// segments drop in rank order 1→3 (skipping what is no longer needed), the
// segment at truncAt gives up what is still over as an ellipsis, and a
// last-resort cut clips the widest shrinkable segment so the line fits.
// Dropping and truncating edit the segment texts — a surviving (possibly
// shortened) segment keeps its role, so styling stays exact.
func renderLine(segs []segment, width, truncAt int) []segment {
	// widthOf is the joined width of the line as it stands.
	widthOf := func() int {
		var w int
		first := true
		for _, seg := range segs {
			if seg.text == "" {
				continue
			}
			if !first {
				w += lipgloss.Width(" · ")
			}
			first = false
			w += lipgloss.Width(seg.text)
		}
		return w
	}
	// Drop ranks 1..3: drop the rank's segments whenever the line is still
	// over width (the old renderer's exact loop — unconditional per rank,
	// with the fit check in the loop condition).
	for drop := 1; drop <= 3 && widthOf() > width; drop++ {
		for i := range segs {
			if segs[i].drop == drop {
				segs[i].text = ""
			}
		}
	}
	// The truncAt segment (rank 0, never dropped) gives up `over` cells plus
	// one for the ellipsis.
	if over := widthOf() - width; over > 0 && truncAt >= 0 {
		segs[truncAt].text = clampCells(segs[truncAt].text, max(1, lipgloss.Width(segs[truncAt].text)-over))
	}
	// Last resort: still over after dropping and truncating (wide runes,
	// many narrow segments). Drop trailing segments (rank order reversed:
	// the tail is context) while the line is over width — deterministic,
	// no per-rune shrink loop.
	for widthOf() > width {
		any := false
		for i := len(segs) - 1; i >= 0; i-- {
			if i == truncAt && truncAt >= 0 {
				continue // the truncated lead: shrunk already above
			}
			if segs[i].text != "" {
				segs[i].text = ""
				any = true
				break
			}
		}
		if !any {
			break
		}
	}
	return segs
}

// clampCells cuts s to at most n terminal cells, ellipsized inside the budget
// (wide runes count 2). It is the one clamp helper for every row, hint and
// status segment: cell budgets, not rune counts, and x/ansi measures exactly
// what the terminal draws (Task 5 row 12).
func clampCells(s string, n int) string {
	if n <= 0 {
		return ""
	}
	if ansi.StringWidth(s) <= n {
		return s
	}
	if n == 1 {
		return "…"
	}
	return ansi.Truncate(s, n-1, "") + "…"
}
