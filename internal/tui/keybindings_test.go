package tui

// The key catalog's coverage fixture: what the TUI routes and what the widgets
// bind, listed independently of the renderer. The catalog must cover exactly
// this, so a made-up key and a dropped key both fail across the whole tree —
// the /help suffix, the Ctrl+/ overlay and the printed listing all read one
// list (Task 4 Step 1).

import (
	"reflect"
	"strings"
	"testing"

	bkey "charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/adeotek/moca/internal/tools"
)

// routedActions is what the dispatch code actually routes, read off the
// switches that consume a key: handleKey (app.go), dropdownKey (dropdown.go),
// approvalKey (approval.go), pickKey (picker.go), loginKey (login.go),
// pagerModel.update (pager.go) and the two alt-screen views' own keys. Every
// entry is a row id; the app rows of a context must come first, in this order,
// and the widget-derived rows follow (see widgetRows).
var routedActions = []struct {
	context string
	ids     []string
}{
	{"composer", []string{"send", "newline", "paste", "help", "pagerLast", "pagerThinking", "cycleMode", "cycleEffort", "histSearch", "chips"}},
	{"run & quit", []string{"interrupt", "quit"}},
	{"command & file completion", []string{"slash", "mention", "move", "complete", "enter", "dismiss"}},
	{"pickers", []string{"move", "page", "firstLast", "choose", "cancel", "deleteAsk", "delete", "deleteBack"}},
	{"approvals", []string{"allowOnce", "allowSession", "allowAlways", "deny", "denyEsc", "move", "confirm"}},
	{"login & setup", []string{"move", "enter", "back", "backspace", "switchAuth", "keepAuth"}},
	{"numbered pager", []string{"item", "search", "match", "topBottom", "close", "closeHard"}},
	{"help overlay", []string{"toggle", "search", "match", "topBottom", "close", "closeHard"}},
}

// contextNames is the render order of the groups.
var contextNames = []string{"composer", "run & quit", "command & file completion", "pickers", "approvals", "login & setup", "numbered pager", "help overlay"}

// excludedWidgets are the live bindings the catalog may not list, with the
// reason: a key the app's own dispatch consumes first never reaches the
// widget, and a widget whose answer the app cannot receive is not an effective
// entry either.
var excludedWidgets = map[string]map[string]string{
	"composer": {
		"InsertNewline":              "enter is the app's send before the widget sees it; the ctrl+m alias is in the newline row",
		"TransposeCharacterBackward": "ctrl+t is the app's effort cycle",
		"Paste":                      "ctrl+v is the app's clipboard paste before the widget sees it; the widget's own paste reply never reaches the app",
	},
	"numbered pager": {"Left": "the body view soft-wraps, so a horizontal scroll moves nothing visible", "Right": "the body view soft-wraps, so a horizontal scroll moves nothing visible"},
	"help overlay":   {"Left": "the body view soft-wraps, so a horizontal scroll moves nothing visible", "Right": "the body view soft-wraps, so a horizontal scroll moves nothing visible"},
}

// widgetRows is the effective widget bindings of a context, read by reflection
// off the live keymap: the field names, in declaration order.
func widgetRows(t *testing.T, ctx string, km keyMaps) []string {
	t.Helper()
	v := reflect.ValueOf(km.textarea)
	if ctx == "numbered pager" || ctx == "help overlay" {
		v = reflect.ValueOf(km.viewport)
	}
	if ctx != "composer" && ctx != "numbered pager" && ctx != "help overlay" {
		return nil
	}
	var out []string
	for i := 0; i < v.NumField(); i++ {
		name := v.Type().Field(i).Name
		b, ok := v.Field(i).Interface().(bkey.Binding)
		if !ok {
			t.Fatalf("%s.%s is not a key.Binding", ctx, name)
		}
		if b.Keys() == nil || !b.Enabled() {
			continue
		}
		if excludedWidgets[ctx][name] != "" {
			continue
		}
		out = append(out, name)
	}
	return out
}

// TestKeyCatalogCoverage: every context and every routed action is in the
// catalog exactly once, app rows first in the order the list documents them
// (the reader's order, not dispatch order), then the effective widget rows;
// nothing extra is invented.
func TestKeyCatalogCoverage(t *testing.T) {
	km := defaultKeyMaps()
	cat := keyCatalog(km)
	if len(cat) != len(contextNames) {
		t.Fatalf("%d contexts, want %d: %+v", len(cat), len(contextNames), cat)
	}
	for i, want := range contextNames {
		if cat[i].name != want {
			t.Fatalf("context %d = %q, want %q", i, cat[i].name, want)
		}
		wantIDs := append([]string{}, routedActions[i].ids...)
		if got := cat[i].name; got != routedActions[i].context {
			t.Fatalf("context %q heads %q's fixture", got, routedActions[i].context)
		}
		for _, f := range widgetRows(t, want, km) {
			wantIDs = append(wantIDs, want+"."+f)
		}
		var gotIDs []string
		for _, r := range cat[i].rows {
			gotIDs = append(gotIDs, r.id)
		}
		if strings.Join(gotIDs, ",") != strings.Join(wantIDs, ",") {
			t.Fatalf("%s rows:\n got %v\nwant %v", want, gotIDs, wantIDs)
		}
	}
}

// TestKeyCatalogWidgetRowsUseLiveKeyMaps: the widget rows' keys come from the
// live widgets, not from a copy of their defaults — a rebound spelling follows
// the catalog and an unbound binding leaves it.
func TestKeyCatalogWidgetRowsUseLiveKeyMaps(t *testing.T) {
	km := defaultKeyMaps()
	check := func(t *testing.T, maps keyMaps, ctx, field string, wantKeys []string) {
		t.Helper()
		row, ok := catalogRow(keyCatalog(maps), ctx, ctx+"."+field)
		if !ok {
			t.Fatalf("%s.%s missing from the catalog", ctx, field)
		}
		if strings.Join(row.keys, " / ") != strings.Join(wantKeys, " / ") {
			t.Fatalf("%s.%s keys = %v, want %v", ctx, field, row.keys, wantKeys)
		}
		if row.action == "" || strings.TrimSpace(row.action) == "" {
			t.Fatalf("%s.%s has no action label", ctx, field)
		}
	}
	ref := reflect.ValueOf(km.textarea)
	for i := 0; i < ref.NumField(); i++ {
		name := ref.Type().Field(i).Name
		b := ref.Field(i).Interface().(bkey.Binding)
		if excludedWidgets["composer"][name] != "" {
			if _, ok := catalogRow(keyCatalog(km), "composer", "composer."+name); ok {
				t.Errorf("composer.%s is excluded but listed", name)
			}
			continue
		}
		check(t, km, "composer", name, b.Keys())
	}
	// A rebound key is picked up live, in both the catalog and the rendered
	// text.
	rebound := km
	rebound.textarea.CharacterForward.SetKeys("ctrl+f2")
	check(t, rebound, "composer", "CharacterForward", []string{"ctrl+f2"})
	text := keyBindingsText(keyCatalog(rebound))
	if !strings.Contains(text, "ctrl+f2") || strings.Contains(text, "ctrl+f ") {
		t.Errorf("the rendered list does not follow the live binding:\n%s", text)
	}
	// An effective, listed binding — not one that is already excluded — leaves
	// the catalog and the rendered text when it is unbound. (Unbinding Paste
	// would prove nothing: it is never a row, so its absence is the exclusion
	// table's doing, not the liveness path's.)
	dropped := km
	dropped.textarea.CharacterForward.Unbind()
	if row, ok := catalogRow(keyCatalog(dropped), "composer", "composer.CharacterForward"); ok {
		t.Fatalf("an unbound binding is still listed: %+v", row)
	}
	if text := keyBindingsText(keyCatalog(dropped)); strings.Contains(text, "move one character right") {
		t.Errorf("the rendered list still shows the unbound row:\n%s", text)
	}
}

// The composer's newline row and the textarea's insert-newline binding are one
// fact seen twice: the row must carry the alias the widget actually receives
// on the keyboard mode this TUI asks for. Ctrl+M is base 'm' with ctrl
// (ESC[109;5u) — only a legacy terminal turns it into the CR that sends — so
// the row documents it under that condition. The binding's *enter* alias stays
// out of the row because the app sends before the widget sees it, and the
// exclusion table has to name that alias split instead of calling ctrl+m
// ineffective.
func TestKeyCatalogComposerNewlineCarriesTheTextareaAlias(t *testing.T) {
	km := defaultKeyMaps()
	row, ok := catalogRow(keyCatalog(km), "composer", "newline")
	if !ok {
		t.Fatal("the composer has no newline row")
	}
	if got := km.textarea.InsertNewline.Keys(); !hasKey(got, "ctrl+m") {
		t.Fatalf("the textarea's insert-newline binding no longer carries ctrl+m: %v", got)
	}
	if !hasKey(row.keys, "ctrl+m") {
		t.Fatalf("the newline row omits the textarea's effective ctrl+m alias: %v", row.keys)
	}
	if !strings.Contains(row.when, "reports all keys") {
		t.Fatalf("ctrl+m only reaches the widget on a terminal that reports all keys; the row's condition is %q", row.when)
	}
	// The exclusion carries the enter alias only, says so, and points at the
	// row that documents the other alias; it may not call ctrl+m ineffective.
	reason := composerExcluded["InsertNewline"]
	if reason == "" {
		t.Fatal("the textarea's InsertNewline binding is no longer excluded")
	}
	if strings.Contains(reason, "same carriage return") {
		t.Fatalf("the exclusion still calls ctrl+m the same carriage return: %q", reason)
	}
	if !strings.Contains(reason, "ctrl+m") || !strings.Contains(reason, "newline") {
		t.Fatalf("the exclusion must name the enter alias and where ctrl+m is documented: %q", reason)
	}
	fixtureReason := excludedWidgets["composer"]["InsertNewline"]
	if fixtureReason == "" {
		t.Fatal("the fixture no longer mirrors the InsertNewline exclusion")
	}
	if strings.Contains(fixtureReason, "same carriage return") {
		t.Fatalf("the fixture repeats the false reason: %q", fixtureReason)
	}
	if !strings.Contains(fixtureReason, "ctrl+m") || !strings.Contains(fixtureReason, "newline") {
		t.Fatalf("the fixture's reason must name the enter alias and where ctrl+m is documented: %q", fixtureReason)
	}
}

// The composer's ctrl+v is the app's own clipboard read (Task 5 row 4): the
// catalog must carry it as an effective composer row, and the textarea's own
// Paste binding must stay excluded for the true reason — the app consumes the
// key before the widget sees it, so the widget's paste reply never reaches the
// app — not the old "nothing reaches the draft" claim that the row made false.
func TestKeyCatalogCarriesTheComposerPaste(t *testing.T) {
	km := defaultKeyMaps()
	row, ok := catalogRow(keyCatalog(km), "composer", "paste")
	if !ok {
		t.Fatal("the composer catalog has no paste row: ctrl+v is routed but documented nowhere")
	}
	if !hasKey(row.keys, "ctrl+v") {
		t.Fatalf("the paste row's keys = %v, want ctrl+v", row.keys)
	}
	if action := strings.ToLower(row.action); !strings.Contains(action, "clipboard") || !strings.Contains(action, "cursor") {
		t.Fatalf("the paste row must name the clipboard and the cursor: %q", row.action)
	}
	section := keyContextText(keyBindingsText(keyCatalog(km)), "composer")
	if !strings.Contains(section, "ctrl+v") {
		t.Fatalf("the rendered composer section omits ctrl+v:\n%s", section)
	}
	// The widget's binding is still unreachable — the app owns the key — and
	// the exclusion has to say that instead of the pre-fix reason; the
	// fixture's own copy has to agree.
	if !hasKey(km.textarea.Paste.Keys(), "ctrl+v") {
		t.Fatalf("the textarea no longer binds Paste — this pin is stale: %v", km.textarea.Paste.Keys())
	}
	for _, reason := range []string{composerExcluded["Paste"], excludedWidgets["composer"]["Paste"]} {
		if reason == "" {
			t.Fatal("the textarea's Paste binding is no longer excluded")
		}
		if !strings.Contains(reason, "ctrl+v") || !strings.Contains(reason, "before the widget") {
			t.Fatalf("the exclusion must say the app consumes ctrl+v before the widget sees it: %q", reason)
		}
	}
}

// The delete confirmation's enter backs out (Task 5 row 1): the pickers
// context includes that panel, so the enter row may not promise a choose
// there, and the confirmation's own keys (y/Y delete; n/N/enter/esc/ctrl+c
// back out) must be documented by condition — the same set
// TestSessionsDeleteFlow pins in code.
func TestKeyCatalogDeleteConfirmTellsTheTruth(t *testing.T) {
	cat := keyCatalog(defaultKeyMaps())
	choose, ok := catalogRow(cat, "pickers", "choose")
	if !ok || !hasKey(choose.keys, "enter") {
		t.Fatalf("the pickers context has no enter choose row: %+v", choose)
	}
	when := strings.ToLower(choose.when)
	if !strings.Contains(when, "delete confirmation") {
		t.Fatalf("the enter row must exclude the delete confirmation: %q", choose.when)
	}
	if !strings.Contains(when, "back") {
		t.Fatalf("the enter row must say enter backs out in the confirmation: %q", choose.when)
	}
	// Every key of the confirmation is owned by a conditioned row: y/Y
	// delete, n/N back out, and esc/ctrl+c/enter all cancel.
	if r, _ := catalogRow(cat, "pickers", "delete"); !strings.Contains(strings.ToLower(r.when), "delete confirmation") {
		t.Fatalf("the delete row is not conditioned on the confirmation: %q", r.when)
	}
	if r, _ := catalogRow(cat, "pickers", "deleteBack"); !strings.Contains(strings.ToLower(r.when), "delete confirmation") {
		t.Fatalf("the n/N row is not conditioned on the confirmation: %q", r.when)
	}
	cancel, ok := catalogRow(cat, "pickers", "cancel")
	if !ok || !strings.Contains(strings.ToLower(cancel.when), "delete confirmation") {
		t.Fatalf("the cancel row must cover the confirmation: %+v", cancel)
	}
	if !strings.Contains(strings.ToLower(cancel.when), "enter") {
		t.Fatalf("the cancel row must name the enter alias the confirmation accepts: %q", cancel.when)
	}
	// The rendered list carries the condition on the enter line, not just
	// the row.
	section := keyContextText(keyBindingsText(cat), "pickers")
	var enterLine string
	for _, ln := range strings.Split(section, "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "enter") {
			enterLine = ln
			break
		}
	}
	if enterLine == "" || !strings.Contains(enterLine, "delete confirmation") {
		t.Fatalf("the rendered enter row still promises a choose in the delete confirmation: %q\n%s", enterLine, section)
	}
}

// keyContextText returns one rendered catalog block: the lines between the
// context's heading and the next blank line.
func keyContextText(text, name string) string {
	i := strings.Index(text, "\n"+name+"\n")
	if i < 0 {
		return ""
	}
	rest := text[i+len(name)+2:]
	if j := strings.Index(rest, "\n\n"); j >= 0 {
		return rest[:j]
	}
	return strings.TrimSuffix(rest, "\n")
}

// The composer's copy binding is bubbles' textarea CopySelection: its handler
// shells out to the platform clipboard helper (github.com/atotto/clipboard —
// xsel/xclip/wl-copy/pbcopy/clip.exe). OSC 52 is moca's own /copy
// (tea.SetClipboard), a different mechanism behind a different key, so the
// catalog may not bill this binding for it — on a headless session the claim
// is exactly backwards (the widget copy silently does nothing there).
func TestKeyCatalogClaimsNoClipboardProtocolOfItsOwn(t *testing.T) {
	km := defaultKeyMaps()
	if len(km.textarea.CopySelection.Keys()) == 0 {
		t.Fatal("the textarea no longer binds CopySelection — this pin is stale")
	}
	for _, ctx := range keyCatalog(km) {
		for _, r := range ctx.rows {
			if strings.Contains(strings.ToUpper(r.action+" "+r.when), "OSC") {
				t.Fatalf("%s/%s bills itself for a terminal protocol it does not use: %q — %q", ctx.name, r.id, r.action, r.when)
			}
		}
	}
	row, ok := catalogRow(keyCatalog(km), "composer", "composer.CopySelection")
	if !ok {
		t.Fatal("the composer has no copy row")
	}
	if !strings.Contains(row.action, "clipboard") {
		t.Fatalf("the copy row must name what it actually writes, the system clipboard: %q", row.action)
	}
}

// hasKey reports whether a row's key list or a live binding's keys carry s.
func hasKey(keys []string, s string) bool {
	for _, k := range keys {
		if k == s {
			return true
		}
	}
	return false
}

// TestKeyCatalogActionMapsCarryNoDeadLabels: the action maps hold labels only
// for rows that can render. widgetKeyRows skips an excluded field before it
// reads composerActions/pagerActions, so a label left on an excluded field can
// never appear — it reads as a live promise to the next editor.
func TestKeyCatalogActionMapsCarryNoDeadLabels(t *testing.T) {
	for name := range composerExcluded {
		if label, ok := composerActions[name]; ok {
			t.Errorf("composerActions[%q] = %q, but composerExcluded skips the field", name, label)
		}
	}
	for name := range pagerExcluded {
		if label, ok := pagerActions[name]; ok {
			t.Errorf("pagerActions[%q] = %q, but pagerExcluded skips the field", name, label)
		}
	}
}

// TestKeyCatalogRowsAreWellFormed: a row names keys or a typed trigger, never
// both and never neither; one key means one thing inside a context; every
// action is named.
func TestKeyCatalogRowsAreWellFormed(t *testing.T) {
	for _, ctx := range keyCatalog(defaultKeyMaps()) {
		seen := map[string]string{}
		for _, r := range ctx.rows {
			if r.id == "" {
				t.Fatalf("%s: a row has no id", ctx.name)
			}
			if r.action == "" {
				t.Fatalf("%s/%s: no action label", ctx.name, r.id)
			}
			if len(r.keys) == 0 && r.typed == "" || len(r.keys) > 0 && r.typed != "" {
				t.Fatalf("%s/%s: rows name keys or a typed trigger, not both/neither: %+v", ctx.name, r.id, r)
			}
			local := map[string]bool{}
			for _, k := range r.keys {
				if k == "" || strings.TrimSpace(k) != k {
					t.Fatalf("%s/%s: malformed key %q", ctx.name, r.id, k)
				}
				if local[k] {
					t.Fatalf("%s/%s: key %q twice in one row", ctx.name, r.id, k)
				}
				local[k] = true
				if owner, dup := seen[k]; dup {
					t.Fatalf("%s: %q means both %s and %s", ctx.name, k, owner, r.id)
				}
				seen[k] = r.id
			}
		}
	}
}

// TestKeyCatalogIsStatic: the catalog carries binding data only. A draft, a
// pending approval and a half-typed login key are all live on the model, and
// none of them reaches the list — the same text a clean model renders.
func TestKeyCatalogIsStatic(t *testing.T) {
	m := newTestModel()
	clean := keyBindingsText(keyCatalog(m.keyMaps()))
	m.input.SetBuffer("SECRET-DRAFT")
	m.syncTextarea()
	m.approval = &approvalState{approvalMsg: approvalMsg{
		q:     tools.Question{Kind: "shell", Subject: "SECRET-APPROVAL", Detail: "SECRET-APPROVAL --run"},
		reply: make(chan tools.Answer, 1),
	}}
	m.login = &loginState{step: loginEnterKey, provider: "openai", key: []rune("SECRET-KEY")}
	if got := keyBindingsText(keyCatalog(m.keyMaps())); got != clean {
		t.Fatalf("the catalog changed with live state:\n%q\n---\n%q", got, clean)
	}
	for _, secret := range []string{"SECRET-DRAFT", "SECRET-KEY"} {
		if strings.Contains(clean, secret) {
			t.Fatalf("the catalog carries %q:\n%s", secret, clean)
		}
	}
}

// keyFrom builds the message a terminal sends for a catalog key spelling and
// fails unless that spelling round-trips through the decoder's own form
// (key.String()), which is what every widget and every switch matches on. The
// catalog's rows are therefore proven reachable, not just printable.
func keyFrom(t *testing.T, s string) tea.KeyPressMsg {
	t.Helper()
	var mod tea.KeyMod
	body := s
	for _, p := range []struct {
		prefix string
		mod    tea.KeyMod
	}{{"ctrl+", tea.ModCtrl}, {"alt+", tea.ModAlt}, {"shift+", tea.ModShift}} {
		for strings.HasPrefix(body, p.prefix) {
			mod |= p.mod
			body = strings.TrimPrefix(body, p.prefix)
		}
	}
	named := map[string]rune{
		"enter": tea.KeyEnter, "esc": tea.KeyEscape, "tab": tea.KeyTab,
		"backspace": tea.KeyBackspace, "delete": tea.KeyDelete,
		"up": tea.KeyUp, "down": tea.KeyDown, "left": tea.KeyLeft, "right": tea.KeyRight,
		"pgup": tea.KeyPgUp, "pgdown": tea.KeyPgDown, "home": tea.KeyHome, "end": tea.KeyEnd,
		"space": tea.KeySpace,
	}
	k := tea.Key{Mod: mod}
	if c, ok := named[body]; ok {
		k.Code = c
		if body == "space" {
			k.Text = " "
		}
	} else {
		r := []rune(body)
		if len(r) != 1 {
			t.Fatalf("cannot build a key message for %q", s)
		}
		k.Code = r[0]
		if mod == 0 || mod == tea.ModShift {
			k.Text = string(r[0])
		}
	}
	msg := tea.KeyPressMsg(k)
	if got := msg.String(); got != s {
		t.Fatalf("built %q, the decoder spelling is %q", s, got)
	}
	return msg
}

// The body viewport rows follow the live pager's own viewport: with a pager
// open the catalog reads that widget, so a rebound scroll key reaches the list
// instead of a stale copy of the bubbles defaults.
func TestKeyCatalogFollowsTheLiveBodyViewport(t *testing.T) {
	m := newTestModel()
	m.items.AddThinking("x", 0)
	m.Update(keyMsg("alt+t"))
	if m.pager == nil {
		t.Fatal("the pager must be open")
	}
	m.pager.vp.KeyMap.PageDown.SetKeys("ctrl+f3")
	if got := m.keyMaps().viewport.PageDown.Keys(); len(got) != 1 || got[0] != "ctrl+f3" {
		t.Fatalf("the catalog source must be the open pager's viewport: %v", got)
	}
	if text := keyBindingsText(keyCatalog(m.keyMaps())); !strings.Contains(text, "ctrl+f3") {
		t.Fatal("the catalog did not follow the live pager viewport")
	}
	// With no pager up, the same rows come from the constructor both body
	// views use — never a second literal list.
	m.pager = nil
	if got, want := m.keyMaps().viewport.PageDown.Keys(), newBodyViewport(1, 1).KeyMap.PageDown.Keys(); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Fatalf("the fallback keymap = %v, want the body viewport's %v", got, want)
	}
}

// catalogRow finds a row by context and id, for the fixture's assertions.
func catalogRow(cat []keyContext, ctx, id string) (keyRow, bool) {
	for _, c := range cat {
		if c.name != ctx {
			continue
		}
		for _, r := range c.rows {
			if r.id == id {
				return r, true
			}
		}
	}
	return keyRow{}, false
}

// keyRowCount is the catalog's size: the parity legs refuse to pass vacuously
// on an empty list.
func keyRowCount(cat []keyContext) int {
	n := 0
	for _, c := range cat {
		n += len(c.rows)
	}
	return n
}
