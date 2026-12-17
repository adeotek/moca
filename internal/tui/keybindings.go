package tui

// The one key catalog behind both help surfaces (Task 4). Every key the TUI
// routes, in the context it works in, with the effect and the condition — and
// the composer/body widget entries read off the live keymaps rather than
// copied from their defaults, so a rebound key cannot drift away from the two
// listings that show it.
//
// `/help` appends the whole catalog as its "Key bindings" section, wrapped at
// the terminal width; Ctrl+/ shows the same content alone on the alt screen,
// unwrapped — its body viewport soft-wraps it there (the overlay itself lives
// in app.go beside the other modal state). The numbered pager's own keys are
// a switch in pagerModel.update, not a keymap (V4-8), so its rows name the
// constants that switch reads (keyItemPrev/keyItemNext) and the header's hint
// is worded from them; the parity test drives every row through Update.

import (
	"reflect"
	"strings"

	bkey "charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/textarea"
	"charm.land/bubbles/v2/viewport"
	"charm.land/lipgloss/v2"
)

// The numbered pager's item keys. They are a switch in pagerModel.update
// (V4-8), so they live here — next to the catalog row and the header hint that
// spell them — instead of being retyped in three places.
const (
	keyItemPrev = "["
	keyItemNext = "]"
)

// keyRow is one line of the catalog: the keys a context accepts, what they do
// there, and when. Keys are the spellings the decoder produces (the exact
// strings key.String() returns, which is what every widget matches on),
// canonical first; a row with no keys describes a typed trigger (typed).
type keyRow struct {
	id     string   // stable action identity: the parity test's key, never rendered
	keys   []string // accepted key spellings, canonical first
	typed  string   // the typed trigger when keys is empty ("/", "@")
	action string   // the effect, imperative
	when   string   // the condition; "" = always in this context
}

// keysText is the row's key column: the spellings joined on one line, or the
// typed trigger.
func (r keyRow) keysText() string {
	if len(r.keys) == 0 {
		return "type " + r.typed
	}
	return strings.Join(r.keys, " / ")
}

// keyContext is one group of rows, rendered under its own heading.
type keyContext struct {
	name string
	rows []keyRow
}

// keyMaps are the live widget keymaps the catalog's effective rows are read
// from: the composer's textarea and the body viewport that the pager and the
// help overlay both build.
type keyMaps struct {
	textarea textarea.KeyMap
	viewport viewport.KeyMap
}

// keyMaps snapshots the widgets the model is showing: the composer's textarea
// keymap, and the open pager's viewport keymap (or, with no pager up, the one
// a body view is built with — the same constructor).
func (m *model) keyMaps() keyMaps {
	return keyMaps{textarea: m.ta.KeyMap, viewport: m.bodyKeyMap()}
}

// bodyKeyMap is the viewport keymap the alt-screen body views use: an open
// pager's own viewport is the live widget, and otherwise the constructor both
// views share supplies it — never a literal copy of the bubbles defaults.
func (m *model) bodyKeyMap() viewport.KeyMap {
	if m.pager != nil {
		return m.pager.vp.KeyMap
	}
	return newBodyViewport(1, 1).KeyMap
}

// defaultKeyMaps is the catalog's source when no live model exists (the
// setup path and unit tests): the same constructors newModel and the body
// views install, so the fallback cannot drift from them.
func defaultKeyMaps() keyMaps {
	return keyMaps{textarea: textarea.DefaultKeyMap(), viewport: newBodyViewport(1, 1).KeyMap}
}

// newBodyViewport builds the viewport the pager and the help overlay page with:
// soft-wrapped prose, reverse-video matches.
func newBodyViewport(w, h int) viewport.Model {
	vp := viewport.New(viewport.WithWidth(w), viewport.WithHeight(max(3, h-1)))
	vp.SoftWrap = true
	return vp
}

// newBodyView is the whole alt-screen body view: newBodyViewport plus the
// match styling both views share (reverse video, the selected match bold in
// the accent colour). One constructor, so the pager and the key list cannot
// drift apart.
func newBodyView(w, h int, accent string) viewport.Model {
	vp := newBodyViewport(w, h)
	vp.HighlightStyle = lipgloss.NewStyle().Reverse(true)
	vp.SelectedHighlightStyle = lipgloss.NewStyle().Reverse(true).Bold(true).Foreground(lipgloss.Color(accent))
	return vp
}

// composerExcluded are the composer bindings the catalog does not list as
// widget rows, with the reason. Either the app consumes the key first — so the
// widget never sees it and its own reply never reaches the app (ctrl+t, ctrl+v)
// — or, InsertNewline, one alias is the app's own key and the other is
// documented in the app's newline row: either way the widget's row is not an
// *effective* entry, which is what the list documents. The fixture keeps its
// own copy of this table on purpose: a change here has to be justified there
// too.
var composerExcluded = map[string]string{
	// enter is the app's send, before the textarea sees it; ctrl+m is a
	// different key on the mode this TUI requests (ESC[109;5u) and is listed
	// in the newline row, so only the enter alias is shadowed here.
	"InsertNewline": "enter is the app's send before the widget sees it; the ctrl+m alias is in the newline row",
	// ctrl+t cycles the effort level in handleKey before the textarea sees it.
	"TransposeCharacterBackward": "ctrl+t is the app's effort cycle",
	// ctrl+v is the app's clipboard paste (Task 5 row 4), read in handleKey
	// before the textarea sees the key: the widget's own paste binding and
	// its private answer never reach the app, and the paste row documents
	// the key that does.
	"Paste": "ctrl+v is the app's clipboard paste before the widget sees it; the widget's own paste reply never reaches the app",
}

// pagerExcluded are the body view's bindings the catalog does not list: the
// views soft-wrap their prose, so a horizontal scroll moves nothing a user can
// see.
var pagerExcluded = map[string]string{
	"Left":  "the body view soft-wraps: no horizontal scroll is visible",
	"Right": "the body view soft-wraps: no horizontal scroll is visible",
}

// composerActions are the action labels of the composer's effective textarea
// bindings, by field name. A widget field without a label is a catalog gap —
// TestKeyCatalogWidgetRowsUseLiveKeyMaps fails on it — and the renderer falls
// back to the widget's own help text so the list is never empty. The excluded
// fields (composerExcluded) carry no label: widgetKeyRows skips them before
// this map is read, so a label there could only read as a live promise.
var composerActions = map[string]string{
	"CharacterForward":        "move one character right",
	"CharacterBackward":       "move one character left",
	"WordForward":             "move one word right",
	"WordBackward":            "move one word left",
	"LineNext":                "move one line down",
	"LinePrevious":            "move one line up",
	"DeleteWordBackward":      "delete the word before the cursor",
	"DeleteWordForward":       "delete the word after the cursor",
	"DeleteAfterCursor":       "delete to the end of the line",
	"DeleteBeforeCursor":      "delete to the start of the line",
	"DeleteCharacterBackward": "delete the character before the cursor",
	"DeleteCharacterForward":  "delete the character under the cursor",
	"LineStart":               "jump to the start of the line",
	"LineEnd":                 "jump to the end of the line",
	"PageUp":                  "scroll the box up a page",
	"PageDown":                "scroll the box down a page",
	"InputBegin":              "jump to the start of the draft",
	"InputEnd":                "jump to the end of the draft",
	"CapitalizeWordForward":   "capitalize the next word",
	"LowercaseWordForward":    "lowercase the next word",
	"UppercaseWordForward":    "uppercase the next word",
	"SelectCharacterForward":  "extend the selection one character right",
	"SelectCharacterBackward": "extend the selection one character left",
	"SelectWordForward":       "extend the selection one word right",
	"SelectWordBackward":      "extend the selection one word left",
	"SelectLineUp":            "extend the selection one line up",
	"SelectLineDown":          "extend the selection one line down",
	"SelectAll":               "select the whole draft",
	// The widget copy (bubbles' textarea handler) shells out to the platform
	// clipboard helper; OSC 52 belongs to moca's own /copy, not to this key.
	"CopySelection": "copy the selection to the system clipboard",
}

// composerWhen are the conditions of the composer's widget rows, where the
// plain action would be misleading (the arrows double as prompt history).
var composerWhen = map[string]string{
	"LineNext":     "a single-line draft: the next prompt from history",
	"LinePrevious": "a single-line draft: the previous prompt from history",
}

// pagerActions are the action labels of the body view's effective viewport
// bindings, by field name. The excluded Left/Right (pagerExcluded) carry no
// label: the views soft-wrap, so their rows can never render.
var pagerActions = map[string]string{
	"PageDown":     "scroll down a page",
	"PageUp":       "scroll up a page",
	"HalfPageUp":   "scroll up half a page",
	"HalfPageDown": "scroll down half a page",
	"Up":           "scroll up one line",
	"Down":         "scroll down one line",
}

// keyCatalog builds the complete list. The app rows come first, in the order a
// reader wants them (a reader's grouping beats dispatch order: `help` is
// dispatched before `send` but reads third); then the effective widget rows in
// keymap declaration order. Only the live keymaps are read, so the list is
// static binding data and nothing a user typed can reach it.
func keyCatalog(km keyMaps) []keyContext {
	return []keyContext{
		{name: "composer", rows: concatRows(composerAppRows(), widgetKeyRows("composer", reflect.ValueOf(km.textarea), composerActions, composerWhen, composerExcluded))},
		{name: "run & quit", rows: runAppRows()},
		{name: "command & file completion", rows: dropdownRows()},
		{name: "pickers", rows: pickerRows()},
		{name: "approvals", rows: approvalRows()},
		{name: "login & setup", rows: loginRows()},
		{name: "numbered pager", rows: concatRows(pagerAppRows(), widgetKeyRows("numbered pager", reflect.ValueOf(km.viewport), pagerActions, nil, pagerExcluded))},
		{name: "help overlay", rows: concatRows(helpAppRows(), widgetKeyRows("help overlay", reflect.ValueOf(km.viewport), pagerActions, nil, pagerExcluded))},
	}
}

func concatRows(groups ...[]keyRow) []keyRow {
	var out []keyRow
	for _, g := range groups {
		out = append(out, g...)
	}
	return out
}

// widgetKeyRows derives a context's widget rows from a live keymap: every
// enabled, non-excluded binding becomes a row whose keys are exactly the
// binding's, in its own order.
func widgetKeyRows(ctx string, v reflect.Value, actions, when map[string]string, excluded map[string]string) []keyRow {
	var out []keyRow
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		b, ok := v.Field(i).Interface().(bkey.Binding)
		if !ok || !b.Enabled() || len(b.Keys()) == 0 || excluded[name] != "" {
			continue
		}
		action := actions[name]
		if action == "" {
			action = b.Help().Desc // a field without a label still lists, named by the widget
		}
		out = append(out, keyRow{
			id:     ctx + "." + name,
			keys:   append([]string(nil), b.Keys()...),
			action: action,
			when:   when[name],
		})
	}
	return out
}

// composerAppRows is what handleKey routes in the composer, in the order a
// reader wants them.
func composerAppRows() []keyRow {
	return []keyRow{
		{id: "send", keys: []string{"enter"}, action: "send the message (/command runs it, !cmd runs a shell command)"},
		{id: "newline", keys: []string{"shift+enter", "alt+enter", "ctrl+j", "ctrl+m"}, action: "insert a newline",
			when: "shift+enter and ctrl+m need a terminal that reports all keys; the others always work"},
		{id: "paste", keys: []string{"ctrl+v"}, action: "paste the clipboard at the cursor (a long paste becomes a chip)",
			when: "a terminal with a clipboard helper; a failed read keeps the draft and names the terminal's own paste"},
		{id: "help", keys: []string{"ctrl+/", "ctrl+_"}, action: "open the key list (this section alone)",
			when: "a terminal may eat the chord: /help lists it too"},
		{id: "pagerLast", keys: []string{"ctrl+o"}, action: "open the latest item in the pager",
			when: "an approval is pending: its whole command"},
		{id: "pagerThinking", keys: []string{"alt+t"}, action: "open the latest thinking block in the pager"},
		{id: "cycleMode", keys: []string{"shift+tab"}, action: "cycle the permission mode ask → auto → plan → yolo",
			when: "between runs"},
		{id: "cycleEffort", keys: []string{"ctrl+t"}, action: "cycle the model's effort level",
			when: "between runs, when the model has more than one level"},
		{id: "histSearch", keys: []string{"ctrl+r"}, action: "search the prompt history (the draft is the query)",
			when: "not while moca is busy"},
		{id: "chips", keys: []string{"alt+p"}, action: "expand or collapse paste chips"},
	}
}

// runAppRows is the interrupt/quit lifecycle: esc stops what is running,
// ctrl+c clears a draft or arms the quit.
func runAppRows() []keyRow {
	return []keyRow{
		{id: "interrupt", keys: []string{"esc"}, action: "interrupt the run",
			when: "a run, /compact or ! command is in flight"},
		{id: "quit", keys: []string{"ctrl+c"}, action: "clear the draft; on an empty draft, press twice within a second to quit"},
	}
}

// dropdownRows is the `/` command dropdown and the `@` file completion, plus
// the history search's list (it is the same widget with another source).
func dropdownRows() []keyRow {
	return []keyRow{
		{id: "slash", typed: "/", action: "list the commands matching the word (built-ins, templates, skills)"},
		{id: "mention", typed: "@", action: "complete a workdir file path for the word the caret is in"},
		{id: "move", keys: []string{"up", "down"}, action: "move the selection"},
		{id: "complete", keys: []string{"tab"}, action: "complete the selection into the draft",
			when: "a history match: put it in the draft"},
		{id: "enter", keys: []string{"enter"}, action: "complete a partial word; an exact command name sends instead",
			when: "a history match: recall it, never send"},
		{id: "dismiss", keys: []string{"esc"}, action: "dismiss the list until the word changes",
			when: "a history search: cancel it"},
	}
}

// pickerRows is the modal list (/model, /resume, /sessions, /mode) and the
// sessions delete confirmation. Enter chooses in the list but backs out of the
// confirmation — deleting is y/Y only (Task 5 row 1) — which is why the choose
// row is conditioned and the cancel row names its aliases there.
func pickerRows() []keyRow {
	return []keyRow{
		{id: "move", keys: []string{"up", "down"}, action: "move the selection"},
		{id: "page", keys: []string{"pgup", "pgdown"}, action: "move a page"},
		{id: "firstLast", keys: []string{"home", "end"}, action: "first / last row"},
		{id: "choose", keys: []string{"enter"}, action: "choose the highlighted row",
			when: "the modal list only: the delete confirmation backs out on enter (delete is y/Y only)"},
		{id: "cancel", keys: []string{"esc", "ctrl+c"}, action: "cancel the picker",
			when: "esc first clears a filter query; the delete confirmation: back to the list, like enter, n and N"},
		{id: "deleteAsk", keys: []string{"ctrl+d"}, action: "ask to delete the highlighted session",
			when: "a list that can delete (/sessions)"},
		{id: "delete", keys: []string{"y", "Y"}, action: "delete the session",
			when: "the delete confirmation"},
		{id: "deleteBack", keys: []string{"n", "N"}, action: "keep the session",
			when: "the delete confirmation"},
	}
}

// approvalRows is the approval prompt. The letters are gated: they count only
// after a typing pause (a user mid-sentence must not answer), a capital always
// goes to the draft, and a letter the question does not offer is swallowed.
func approvalRows() []keyRow {
	return []keyRow{
		{id: "allowOnce", keys: []string{"o"}, action: "allow once",
			when: "after the typing pause; lowercase only"},
		{id: "allowSession", keys: []string{"s"}, action: "allow for this session",
			when: "after the pause; not offered when the question asks every time"},
		{id: "allowAlways", keys: []string{"a"}, action: "allow always (saved to the project config)",
			when: "after the pause; only when the question can persist"},
		{id: "deny", keys: []string{"d"}, action: "deny",
			when: "after the pause"},
		{id: "denyEsc", keys: []string{"esc"}, action: "deny, always"},
		{id: "move", keys: []string{"up", "down"}, action: "move the selection",
			when: "an empty draft, after the pause"},
		{id: "confirm", keys: []string{"enter"}, action: "confirm the selected answer",
			when: "an empty draft, after the pause"},
	}
}

// loginRows is the /login, /logout and first-run setup wizard.
func loginRows() []keyRow {
	return []keyRow{
		{id: "move", keys: []string{"up", "down"}, action: "move the provider/method selection"},
		{id: "enter", keys: []string{"enter"}, action: "choose the row, store the key, or hand the pasted redirect URL/code to the sign-in flow",
			when: "a list step / key entry / the browser wait"},
		{id: "back", keys: []string{"esc", "ctrl+c"}, action: "back one level; at the first level, cancel"},
		{id: "backspace", keys: []string{"backspace"}, action: "delete the last character of the key being typed",
			when: "key entry"},
		{id: "switchAuth", keys: []string{"y", "Y"}, action: "switch providers.<name>.auth to \"oauth\"",
			when: "after a subscription sign-in"},
		{id: "keepAuth", keys: []string{"n", "N"}, action: "leave the config unchanged",
			when: "after a subscription sign-in"},
	}
}

// pagerAppRows is the numbered pager's own keys (a switch, not a keymap):
// item navigation, search, and the close.
func pagerAppRows() []keyRow {
	return []keyRow{
		{id: "item", keys: []string{keyItemPrev, keyItemNext}, action: "older / newer numbered item",
			when: "not while typing a query; the approval pager has no neighbours"},
		{id: "search", keys: []string{"/"}, action: "search the body"},
		{id: "match", keys: []string{"n", "N"}, action: "next / previous match"},
		{id: "topBottom", keys: []string{"g", "G"}, action: "top / bottom"},
		{id: "close", keys: []string{"q", "esc"}, action: "close; esc first cancels the query being typed"},
		{id: "closeHard", keys: []string{"ctrl+c"}, action: "close — the draft behind is untouched"},
	}
}

// helpAppRows is the overlay's own keys. The body keys are shared with the
// pager (one pagerModel.update), so they read the same here.
func helpAppRows() []keyRow {
	return []keyRow{
		{id: "toggle", keys: []string{"ctrl+/", "ctrl+_"}, action: "close the list (the chord toggles)"},
		{id: "search", keys: []string{"/"}, action: "search the list"},
		{id: "match", keys: []string{"n", "N"}, action: "next / previous match"},
		{id: "topBottom", keys: []string{"g", "G"}, action: "top / bottom"},
		{id: "close", keys: []string{"q", "esc"}, action: "close; esc first cancels the query being typed"},
		{id: "closeHard", keys: []string{"ctrl+c"}, action: "close — the draft behind is untouched"},
	}
}

// keyHeading is the section's heading, shared by the two surfaces.
const keyHeading = "Key bindings · ctrl+/ opens this list on its own"

// keyColMax is the widest key column: a row whose aliases do not fit puts them
// on their own line, so a three-alias binding cannot push every action half a
// screen right.
const keyColMax = 30

// keyDescMin is the description column a catalog row keeps before the key
// column gives way on a narrow terminal — the same 20 cells the command rows
// keep before they wrap.
const keyDescMin = 20

// keyBindingsText rendering follows the width: the key column is measured but
// never wider than the line leaves for a description, and a key line that is
// still too wide wraps on its own, so the catalog fits any terminal down to
// ~20 cells.

// keyBindingsText renders the catalog: the heading, then one block per
// context. It is the width-agnostic form; /help calls keyBindingsTextAt with
// the terminal width, and the overlay hands this text to the body viewport's
// soft wrap — the same content either way, only the whitespace differs.
func keyBindingsText(cat []keyContext) string {
	return keyBindingsTextAt(cat, 0)
}

// keyBindingsTextAt is keyBindingsText wrapped to width. /help prints plain
// text, so it pre-wraps the catalog to the terminal width; the overlay instead
// hands the unwrapped lines to the body viewport, which soft-wraps them on
// screen — the same content, only the whitespace differs. A width ≤ 0 keeps
// every line whole (the exported helpers' width-agnostic form); a narrow
// width shrinks the key column and wraps an over-column key line rather than
// letting any row run off the screen.
func keyBindingsTextAt(cat []keyContext, width int) string {
	var sb strings.Builder
	writeCatalogLine(&sb, "", keyHeading, width)
	for _, ctx := range cat {
		sb.WriteString("\n")
		writeCatalogLine(&sb, "", Sanitize(ctx.name), width)
		col := 0
		for _, r := range ctx.rows {
			col = max(col, lipgloss.Width(r.keysText()))
		}
		col = min(col, keyColMax)
		if width > 0 {
			// The key column gives way first: it always leaves the
			// description its 20-cell column, and the rows whose keys no
			// longer fit move them to their own line below.
			col = min(col, max(0, width-keyDescMin-2))
		}
		for _, r := range ctx.rows {
			keys, action := Sanitize(r.keysText()), Sanitize(r.action)
			if r.when != "" {
				action += " — " + Sanitize(r.when)
			}
			if lipgloss.Width(keys) > col {
				writeCatalogLine(&sb, "  ", keys, width)
				writeCatalogLine(&sb, "      ", action, width)
				continue
			}
			pad := strings.Repeat(" ", col-lipgloss.Width(keys)+2)
			writeCatalogLine(&sb, "  "+keys+pad, action, width)
		}
	}
	return strings.TrimSuffix(sb.String(), "\n") + "\n"
}

// writeCatalogLine writes prefix+text, wrapped to width with any continuation
// hanging at the prefix's own column — the indent grammar the command rows
// keep. A width ≤ 0 writes the line whole (the width-agnostic form). A
// positive width always wraps: even a prefix that leaves less than the usual
// description column must not let the line run off the screen.
func writeCatalogLine(sb *strings.Builder, prefix, text string, width int) {
	indent := lipgloss.Width(prefix)
	if width <= 0 || width-indent < 1 {
		sb.WriteString(prefix + text + "\n")
		return
	}
	lines := strings.Split(lipgloss.Wrap(text, width-indent, ""), "\n")
	sb.WriteString(prefix + lines[0] + "\n")
	for _, l := range lines[1:] {
		sb.WriteString(strings.Repeat(" ", indent) + l + "\n")
	}
}
