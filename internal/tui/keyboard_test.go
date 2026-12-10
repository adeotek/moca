package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	uv "github.com/charmbracelet/ultraviolet"
)

// moca asks the terminal for *all* keys as escape codes — that is what makes
// shift+enter distinguishable — and for alternate keys on top of it: with the
// first flag set the terminal reports the *unshifted* codepoint plus a shift
// modifier, so without the second one a shifted symbol loses its shift
// (shift+/ arrives as "/").
func TestViewRequestsAlternateKeys(t *testing.T) {
	m := newTestModel()
	ke := m.View().KeyboardEnhancements
	if !ke.ReportAllKeysAsEscapeCodes || !ke.ReportAlternateKeys {
		t.Fatalf("keyboard enhancements = %+v, want all-keys + alternate keys", ke)
	}
	// Every alt-screen view carries the same flags (Task 5 row 6b): leaving
	// the alt screen must not drop shift+enter disambiguation or focus
	// reports on the way back.
	check := func(name string, v tea.View) {
		t.Helper()
		if !v.AltScreen || !v.KeyboardEnhancements.ReportAllKeysAsEscapeCodes || !v.KeyboardEnhancements.ReportAlternateKeys || !v.ReportFocus {
			t.Fatalf("%s view: alt=%v ke=%+v focus=%v", name, v.AltScreen, v.KeyboardEnhancements, v.ReportFocus)
		}
	}
	m.openPager(Item{N: 1, Kind: "tool", Line: "▸ #1 x", Body: "body"})
	check("pager", m.View())
	m.pager = nil
	m.toggleHelp()
	check("help", m.View())
}

// decodeKey is one raw byte sequence through the decoder Bubble Tea itself
// uses, so the test covers the wire form rather than a hand-built message.
func decodeKey(t *testing.T, seq string) tea.KeyPressMsg {
	t.Helper()
	var d uv.EventDecoder
	n, ev := d.Decode([]byte(seq))
	if n != len(seq) {
		t.Fatalf("%q: decoded %d of %d bytes (%T)", seq, n, len(seq), ev)
	}
	kp, ok := ev.(uv.KeyPressEvent)
	if !ok {
		t.Fatalf("%q: %T, want a key press", seq, ev)
	}
	return tea.KeyPressMsg(kp)
}

// A shifted symbol reaches the draft with its shift applied, for both wire
// forms a terminal may send. The alternate-key form (`CSI 47:63;2u`) is what a
// terminal answering rev 28's request sends; the plain form (`CSI 47;2u`) is
// the degradation the request exists to avoid, kept here so the difference is
// pinned rather than rediscovered.
func TestShiftedSymbolReachesTheDraft(t *testing.T) {
	for _, tc := range []struct {
		name, seq, want string
	}{
		{"alternate keys", "\x1b[47:63;2u", "?"},
		{"plain csi-u (no alternate keys)", "\x1b[47;2u", "/"},
		{"shift+a", "\x1b[97:65;2u", "A"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel()
			k := decodeKey(t, tc.seq)
			m.Update(k)
			got := m.input.Buffer()
			if got != tc.want {
				t.Fatalf("%q → buffer %q, want %q (key %+v)", tc.seq, got, tc.want, k)
			}
			if strings.Contains(got, "\x1b") {
				t.Fatalf("escape bytes leaked into the draft: %q", got)
			}
		})
	}
}

// The pager's alt-screen view carries the composer's keyboard flags: without
// them the terminal stops reporting all keys (and their shifted forms) for as
// long as the pager is up, and a shifted symbol loses its shift on the way out.
func TestPagerViewRequestsAlternateKeys(t *testing.T) {
	m := newTestModel()
	openPager(m)
	v := m.View()
	if !v.AltScreen {
		t.Fatal("the pager draws on the alt screen")
	}
	if ke := v.KeyboardEnhancements; !ke.ReportAllKeysAsEscapeCodes || !ke.ReportAlternateKeys || !v.ReportFocus {
		t.Fatalf("pager view flags = %+v, focus=%v", ke, v.ReportFocus)
	}
}

// The Ctrl+/ chord arrives in three wire spellings through the decoder Bubble
// Tea itself uses: `ESC[47;5u` is ctrl+/, `ESC[95;5u` and the legacy 0x1f byte
// are ctrl+_; bare `/`, `?` and `_` are ordinary typing (F9). Both spellings
// toggle the key list; none of the bare keys opens or closes it.
func TestHelpChordWireSpellings(t *testing.T) {
	for _, tc := range []struct {
		name, seq, want string
		chord           bool
	}{
		{"alternate ctrl+/", "\x1b[47;5u", "ctrl+/", true},
		{"csi-u ctrl+_", "\x1b[95;5u", "ctrl+_", true},
		{"legacy 0x1f", "\x1f", "ctrl+_", true},
		{"bare slash", "/", "/", false},
		{"bare question mark", "?", "?", false},
		{"bare underscore", "_", "_", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := newTestModel()
			k := decodeKey(t, tc.seq)
			if got := k.String(); got != tc.want {
				t.Fatalf("%q decodes to %q, want %q", tc.seq, got, tc.want)
			}
			m.Update(k)
			if opened := m.help != nil; opened != tc.chord {
				t.Fatalf("%q (chord=%v) opened the key list: %v", tc.want, tc.chord, opened)
			}
			if !tc.chord {
				// The bare character is typed like any other: the chord
				// interception steals nothing.
				if got := m.input.Buffer(); got != tc.want {
					t.Fatalf("%q typed %q into the draft", tc.want, got)
				}
			}
		})
	}
}

// Both spellings toggle: the same key closes what the other opened, and the
// legacy byte does either. ctrl+o is never the chord.
func TestHelpChordToggles(t *testing.T) {
	m := newTestModel()
	m.Update(decodeKey(t, "\x1b[47;5u")) // ctrl+/ opens
	if m.help == nil {
		t.Fatal("ctrl+/ must open the key list")
	}
	m.Update(decodeKey(t, "\x1b[95;5u")) // ctrl+_ closes
	if m.help != nil {
		t.Fatal("ctrl+_ must close the key list")
	}
	m.Update(decodeKey(t, "\x1f")) // legacy ctrl+_ opens
	if m.help == nil {
		t.Fatal("the legacy byte must open the key list too")
	}
	m.Update(decodeKey(t, "\x1b[47;5u"))
	if m.help != nil {
		t.Fatal("ctrl+/ must close it again")
	}
	// ctrl+o opens the pager, never the list.
	m.items.AddThinking("x", 0)
	m.Update(keyMsg("ctrl+o"))
	if m.help != nil || m.pager == nil {
		t.Fatalf("ctrl+o must stay the pager key: help=%v pager=%v", m.help != nil, m.pager != nil)
	}
}

// The key list's alt-screen view carries the composer's keyboard flags — every
// alt-screen view does (row 6b's pairing) — so the terminal keeps reporting
// all keys and focus while the list is up.
func TestHelpViewRequestsAlternateKeys(t *testing.T) {
	m := newTestModel()
	m.Update(keyMsg("ctrl+/"))
	v := m.View()
	if !v.AltScreen {
		t.Fatal("the key list draws on the alt screen")
	}
	if ke := v.KeyboardEnhancements; !ke.ReportAllKeysAsEscapeCodes || !ke.ReportAlternateKeys || !v.ReportFocus {
		t.Fatalf("key-list view flags = %+v, focus=%v", ke, v.ReportFocus)
	}
}

// Ctrl+M is a composer newline key in the keyboard mode this TUI requests:
// with ReportAllKeysAsEscapeCodes the terminal reports base 'm' plus ctrl —
// ESC[109;5u, or the alternate-key form ESC[109:109;5u — and the decoder
// yields "ctrl+m", which the textarea's insert-newline binding matches. The
// legacy CR byte is enter (the send), and ESC[13;5u is "ctrl+enter", neither
// of which is the ctrl+m spelling; the catalog lists ctrl+m and this pins that
// the wire spelling produces the documented action.
func TestCtrlMReachesTheDocumentedNewline(t *testing.T) {
	row, ok := catalogRow(keyCatalog(defaultKeyMaps()), "composer", "newline")
	if !ok {
		t.Fatal("the composer has no newline row")
	}
	if !hasKey(row.keys, "ctrl+m") {
		t.Fatalf("the newline row does not list ctrl+m: %v", row.keys)
	}
	for _, seq := range []string{"\x1b[109;5u", "\x1b[109:109;5u"} {
		m := drafter("a", true)
		k := decodeKey(t, seq)
		if got := k.String(); got != "ctrl+m" {
			t.Fatalf("%q decodes to %q, want ctrl+m", seq, got)
		}
		m.Update(k)
		if got := m.input.Buffer(); got != "a\n" {
			t.Fatalf("%q (%s) must insert a newline, buffer %q", seq, k.String(), got)
		}
	}
	// The spelling the old exclusion confused with the carriage return is a
	// different key: ctrl+enter matches no newline binding.
	m := drafter("a", true)
	k := decodeKey(t, "\x1b[13;5u")
	if got := k.String(); got != "ctrl+enter" {
		t.Fatalf("\\x1b[13;5u decodes to %q, want ctrl+enter", got)
	}
	m.Update(k)
	if got := m.input.Buffer(); got != "a" {
		t.Fatalf("%s must not insert a newline, buffer %q", k.String(), got)
	}
}
