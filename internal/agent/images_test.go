package agent

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/compact"
	"github.com/adeotek/moca/internal/llm"
	"github.com/adeotek/moca/internal/session"
)

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 100, 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// A vision read attaches the image on the wire; switching to a text-only model
// (the /model path) strips it from history without corrupting the text header.
func TestImageModelSwitchStripsForTextOnly(t *testing.T) {
	s := newScript(t, toolTurn([2]string{"read", `{"path":"shot.png"}`}), textTurn("done"))
	a, work, _ := startTestWith(t, s, "", `"m2":{"contextWindow":65536}`)
	a.model.SupportsVision = true
	a.syncToolCaps()
	if !a.opts.Env.SupportsVision {
		t.Fatal("syncToolCaps must expose SupportsVision to the tools Env")
	}
	if err := os.WriteFile(filepath.Join(work, "shot.png"), testPNG(t, 8, 8), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := a.Run(context.Background(), "look at shot.png"); err != nil {
		t.Fatal(err)
	}
	// Persisted tool result keeps the spill metadata (Path), never inline Data.
	entries, err := session.ReadFile(a.Session().Path())
	if err != nil {
		t.Fatal(err)
	}
	var persisted *llm.Image
	for _, e := range entries {
		if e.Type == session.TypeToolResult && e.ToolResult != nil && len(e.ToolResult.Images) == 1 {
			persisted = &e.ToolResult.Images[0]
			if !strings.HasPrefix(e.ToolResult.Content, "[image: shot.png,") {
				t.Fatalf("result header: %q", e.ToolResult.Content)
			}
		}
	}
	if persisted == nil || persisted.Path == "" || persisted.Data != "" || persisted.Width != 8 || persisted.Height != 8 {
		var dump []string
		for _, e := range entries {
			if e.Type == session.TypeToolResult && e.ToolResult != nil {
				dump = append(dump, e.ToolResult.Content)
			}
		}
		t.Fatalf("persisted image metadata = %+v; results=%q", persisted, dump)
	}
	if fi, err := os.Stat(persisted.Path); err != nil || fi.Size() != int64(persisted.Bytes) {
		t.Fatalf("spill blob missing: %v %v", persisted, err)
	}
	// The second request on the vision route carried the image: tool message
	// with the synthetic-user note, then a synthetic user image_url message.
	raw, _ := json.Marshal(s.bodies[1])
	body := string(raw)
	for _, want := range []string{
		`image attached in the following user message`,
		`"image_url"`,
		`data:image/png;base64,`,
		`[images from read tool results above]`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("vision request body missing %q: %s", want, body)
		}
	}
	// Request view on the vision route hydrates base64 from the spill blob and
	// clears the spilled Path (no double payload).
	req := a.request(llm.ToolChoiceAuto)
	found := false
	for _, m := range req.Messages {
		for _, b := range m.Content {
			if b.Type == llm.BlockToolResult && b.ToolResult != nil && len(b.ToolResult.Images) == 1 {
				found = true
				img := b.ToolResult.Images[0]
				if img.Data == "" || img.Path != "" || img.Width != 8 {
					t.Fatalf("hydrated image = %+v", img)
				}
				if !strings.HasPrefix(b.ToolResult.Content, "[image: shot.png,") {
					t.Fatalf("hydrated header = %q", b.ToolResult.Content)
				}
			}
		}
	}
	if !found {
		t.Fatal("vision request has no tool-result image")
	}
	// Switching the active model to a text-only route (/model does this via
	// setModel → syncToolCaps) drops every image block, preserving its header.
	if err := a.SetModel("fake/m2", a.Effort()); err != nil {
		t.Fatal(err)
	}
	if a.model.SupportsVision || a.opts.Env.SupportsVision {
		t.Fatal("fake/m2 must be text-only")
	}
	req = a.request(llm.ToolChoiceAuto)
	for _, m := range req.Messages {
		for _, b := range m.Content {
			if b.Type == llm.BlockToolResult && b.ToolResult != nil {
				if len(b.ToolResult.Images) != 0 {
					t.Fatalf("text-only request leaked an image: %+v", b.ToolResult.Images)
				}
				if !strings.Contains(b.ToolResult.Content, "[image: shot.png,") {
					t.Fatalf("text-only strip damaged the header: %q", b.ToolResult.Content)
				}
			}
		}
	}
}

// Hydration refuses missing/corrupt spill copies with a factual re-read notice
// instead of failing the turn.
func TestImageHydrationMissingSpillDropsWithNotice(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", "")
	a.model.SupportsVision = true
	a.syncToolCaps()
	tr := &llm.ToolResult{
		CallID:  "c1",
		Content: "[image: shot.png, 8x8, image/png, 1 KB]",
		Images: []llm.Image{{
			MediaType: "image/png", Path: filepath.Join(a.opts.Env.SpillDir, "gone.png"),
			SHA256: "deadbeef", Width: 8, Height: 8, Bytes: 10,
		}},
	}
	msgs := []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{
		Type: llm.BlockToolResult, ToolResult: tr,
	}}}}
	out := a.prepareImages(msgs)
	r := out[0].Content[0].ToolResult
	if len(r.Images) != 0 {
		t.Fatalf("missing blob must be dropped: %+v", r.Images)
	}
	if !strings.Contains(r.Content, "[image unavailable: cached copy missing — re-read shot.png]") {
		t.Fatalf("missing notice = %q", r.Content)
	}
	// A text-only model simply strips; no notice is appended.
	tr2 := &llm.ToolResult{Content: "[image: shot.png, 8x8, image/png, 1 KB]",
		Images: []llm.Image{{MediaType: "image/png", Data: "QUJD", Width: 8, Height: 8}}}
	msgs2 := []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{
		Type: llm.BlockToolResult, ToolResult: tr2,
	}}}}
	a.model.SupportsVision = false
	out = a.prepareImages(msgs2)
	r = out[0].Content[0].ToolResult
	if len(r.Images) != 0 || r.Content != "[image: shot.png, 8x8, image/png, 1 KB]" {
		t.Fatalf("text-only strip changed content: %+v", r)
	}
	// L-4: an image with no media type is dropped here (the adapters' usable
	// check would otherwise discard it silently) with the factual notice.
	a.model.SupportsVision = true
	tr3 := &llm.ToolResult{Content: "[image: shot.png, 8x8, image/png, 1 KB]",
		Images: []llm.Image{{Data: "QUJD", Width: 8, Height: 8}}}
	msgs3 := []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{
		Type: llm.BlockToolResult, ToolResult: tr3,
	}}}}
	out = a.prepareImages(msgs3)
	r = out[0].Content[0].ToolResult
	if len(r.Images) != 0 {
		t.Fatalf("an image with empty MediaType must be dropped: %+v", r.Images)
	}
	if !strings.Contains(r.Content, "[image unavailable: cached copy missing — re-read shot.png]") {
		t.Fatalf("empty-MediaType drop notice = %q", r.Content)
	}
}

// L-4: an image stub with unknown dimensions names the mime type alone
// instead of printing 0x0.
func TestPrunedImageStubOmitsUnknownDims(t *testing.T) {
	got := prunedImageStub(json.RawMessage(`{"path":"shot.webp"}`), []llm.Image{{MediaType: "image/webp"}})
	if want := "[pruned image: shot.webp (image/webp) — re-read to view]"; got != want {
		t.Fatalf("unknown-dims stub = %q, want %q", got, want)
	}
	got = prunedImageStub(json.RawMessage(`{"path":"shot.png"}`),
		[]llm.Image{{MediaType: "image/png", Width: 4000, Height: 4000}})
	if want := "[pruned image: shot.png (4000x4000, image/png) — re-read to view]"; got != want {
		t.Fatalf("known-dims stub = %q, want %q", got, want)
	}
}

func appendImageTurn(t *testing.T, a *Agent, callID, path string, img llm.Image, final string) session.Entry {
	t.Helper()
	input := json.RawMessage(`{}`)
	if path != "" {
		input = json.RawMessage(fmt.Sprintf(`{"path":%q}`, path))
	}
	call := llm.ToolCall{ID: callID, Name: "read", Input: input}
	if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
		Content: []llm.ContentBlock{{Type: llm.BlockText, Text: "reading"}, {Type: llm.BlockToolUse, ToolCall: &call}}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: "m", Call: call}}); err != nil {
		t.Fatal(err)
	}
	shown := path
	if shown == "" {
		shown = "shot.png"
	}
	e, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
		CallID: callID, Content: fmt.Sprintf("[image: %s, 4000x4000, image/png, 1 KB]", shown), Images: []llm.Image{img},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if final != "" {
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant,
			Content: []llm.ContentBlock{{Type: llm.BlockText, Text: final}}}}); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

// Folding an image result emits the image stub without a text spill, credits
// the image tokens, and clears Images on every replacement view.
func TestImageFoldStubAndTokenCredit(t *testing.T) {
	a, _ := foldAgent(t, "", "")
	a.model.SupportsVision = true
	a.syncToolCaps()
	appendUser(t, a, "look")
	img := llm.Image{MediaType: "image/png", Width: 4000, Height: 4000, Bytes: 1024, SHA256: "s"}
	r := appendImageTurn(t, a, "imgcall-1", "shot.png", img, "done")
	n, saved, err := a.FoldCompletedTurns(1)
	if err != nil || n != 1 {
		t.Fatalf("FoldCompletedTurns = %d, %v", n, err)
	}
	wantStub := "[pruned image: shot.png (4000x4000, image/png) — re-read to view]"
	if saved < compact.ImageTokens(img)-100 || saved > compact.ImageTokens(img) {
		t.Fatalf("fold saved = %d, want ≈%d image tokens", saved, compact.ImageTokens(img))
	}
	stubs := foldStubs(a)
	if stubs[r.ID] != wantStub {
		t.Fatalf("stub = %q, want %q", stubs[r.ID], wantStub)
	}
	// Request view: stub replaces content and Images is nil.
	msgs := a.request(llm.ToolChoiceAuto).Messages
	var found bool
	for _, m := range msgs {
		for _, b := range m.Content {
			if b.Type == llm.BlockToolResult && b.ToolResult != nil && b.ToolResult.CallID == "imgcall-1" {
				found = true
				if b.ToolResult.Content != wantStub || len(b.ToolResult.Images) != 0 {
					t.Fatalf("request view: %+v", b.ToolResult)
				}
			}
		}
	}
	if !found {
		t.Fatal("folded image tool result missing from request")
	}
	// The original transcript entry keeps its image metadata for resume/audit.
	entries, _ := session.ReadFile(a.Session().Path())
	kept := false
	for _, e := range entries {
		if e.Type == session.TypeToolResult && e.ToolResult != nil && e.ToolResult.CallID == "imgcall-1" && len(e.ToolResult.Images) == 1 {
			kept = true
		}
	}
	if !kept {
		t.Fatal("persisted image metadata was deleted instead of stubbed")
	}
}

// A text-only active route strips images in the adapter, so folding an image
// result claims no image tokens: the wire saving is the header text alone.
func TestImageFoldTextOnlyCreditsNoImageTokens(t *testing.T) {
	a, _ := foldAgent(t, "", "")
	if a.model.SupportsVision {
		t.Fatal("setup: default fake/m must be text-only")
	}
	appendUser(t, a, "look")
	img := llm.Image{MediaType: "image/png", Width: 4000, Height: 4000, Bytes: 1024, SHA256: "s"}
	appendImageTurn(t, a, "imgcall-textonly", "shot.png", img, "done")
	n, saved, err := a.FoldCompletedTurns(1)
	if err != nil {
		t.Fatal(err)
	}
	if saved >= compact.ImageTokens(img) {
		t.Fatalf("text-only fold credited phantom image tokens: saved=%d (image=%d, n=%d)", saved, compact.ImageTokens(img), n)
	}
	if n != 0 || saved != 0 {
		t.Fatalf("text-only image fold saved=%d n=%d, want no fold (header-only saving is below the floor)", saved, n)
	}
}

// Aged image results produce image stubs with no Spill, the elision accounts
// the image tokens, and liveEntries clears Images for stubbed results.
func TestImageElisionClearsImagesAndAccountsTokens(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", "")
	a.model.SupportsVision = true
	a.syncToolCaps()
	pol := a.Policy()
	if pol.Name != "compact" {
		t.Fatalf("setup: policy %q, want compact for the 65K test window", pol.Name)
	}
	appendUser(t, a, "many images")
	img := llm.Image{MediaType: "image/png", Width: 4000, Height: 4000, Bytes: 2048, SHA256: "s"}
	const n = 12
	for i := 0; i < n; i++ {
		appendImageTurn(t, a, fmt.Sprintf("aged-%d", i), fmt.Sprintf("img%d.png", i), img, "")
	}
	live, _ := a.liveEntries()
	cands, saved := agedResults(live, pol)
	if len(cands) == 0 || saved == 0 {
		t.Fatalf("agedResults: cands=%d saved=%d", len(cands), saved)
	}
	for _, c := range cands {
		if len(c.images) != 1 || c.images[0].Width != 4000 {
			t.Fatalf("aged candidate lost image metadata: %+v", c)
		}
		if c.tokens < compact.ImageTokens(img) {
			t.Fatalf("aged candidate tokens = %d, want >= %d", c.tokens, compact.ImageTokens(img))
		}
	}
	if err := a.elide(true); err != nil {
		t.Fatal(err)
	}
	var el *session.Elision
	for _, e := range a.entries {
		if e.Type == session.TypeElision && e.Elision != nil {
			el = e.Elision
		}
	}
	if el == nil || el.Tokens < compact.ImageTokens(img) {
		t.Fatalf("elision = %+v, want image tokens credited", el)
	}
	var stub string
	for _, s := range el.Stubs {
		if strings.HasPrefix(s, "[pruned image: ") {
			stub = s
			break
		}
	}
	if !strings.HasPrefix(stub, "[pruned image: img") ||
		!strings.HasSuffix(stub, "(4000x4000, image/png) — re-read to view]") {
		t.Fatalf("image stub = %q", stub)
	}
	// Elision must not need a text spill for image-only results: every stubbed
	// result was produced from metadata alone (no Spill note in the stub).
	live, _ = a.liveEntries()
	cleared := 0
	for _, e := range live {
		if e.Kind == compact.KindToolResult && e.Result != nil &&
			strings.HasPrefix(e.Result.Content, "[pruned image: ") {
			if len(e.Result.Images) != 0 {
				t.Fatalf("stubbed result still carries images: %+v", e.Result)
			}
			cleared++
		}
	}
	if cleared == 0 {
		t.Fatal("no live entry showed the image stub")
	}
	// Request view also strips the image payloads.
	for _, m := range a.request(llm.ToolChoiceAuto).Messages {
		for _, b := range m.Content {
			if b.Type == llm.BlockToolResult && b.ToolResult != nil &&
				strings.HasPrefix(b.ToolResult.Content, "[pruned image: ") && len(b.ToolResult.Images) != 0 {
				t.Fatalf("request view leaked stubbed images: %+v", b.ToolResult)
			}
		}
	}
}

// Workstream 1 (2026-12-30), H-1: the live-image cap bounds concurrent images
// at 3 on every profile — compact (LatestPathLRU 3), balanced (8) and full
// (unbounded) — a screenshot loop keeps only its newest 3 live images, and
// older ones become aged candidates regardless of the token protect window or
// the read/batch half-life, each with its image token credit. Image results
// are excluded from the LatestPathLRU so screenshots never evict pinned
// source files, and the newest <= 3 images age under a short
// min(ShortHalfLifeBatches, 2) half-life once the token protect window is
// exceeded.
func TestAgedImageCapKeepsNewestThreeLive(t *testing.T) {
	img := llm.Image{MediaType: "image/png", Width: 4000, Height: 4000, Bytes: 2048, SHA256: "s"}
	profiles := []struct {
		profile   string
		extraTop  string
		extraMods string
	}{
		{"compact", "", ""},
		{"balanced", `"context":{"profile":"balanced"}`, `"m":{"contextWindow":1000000}`},
		{"full", `"context":{"profile":"full"}`, `"m":{"contextWindow":1000000}`},
	}
	for _, tc := range profiles {
		t.Run(tc.profile, func(t *testing.T) {
			// Two images on a fresh agent: both stay live (inside the cap and
			// the token protect window), so the cap changes nothing below it.
			two, _, _ := startTestWith(t, newScript(t), tc.extraTop, tc.extraMods)
			two.model.SupportsVision = true
			two.syncToolCaps()
			if got := two.Policy().Name; got != tc.profile {
				t.Fatalf("setup: policy %q, want %q", got, tc.profile)
			}
			appendUser(t, two, "screens")
			appendImageTurn(t, two, "cap-a", "shot-a.png", img, "")
			appendImageTurn(t, two, "cap-b", "shot-b.png", img, "")
			live, _ := two.liveEntries()
			cands, saved := agedResults(live, two.Policy())
			if len(cands) != 0 || saved != 0 {
				t.Fatalf("two images: cands=%d saved=%d, want 0/0", len(cands), saved)
			}
			// Six distinct screenshots: the newest 3 stay live, the oldest 3
			// are aged candidates on every profile.
			a, _, _ := startTestWith(t, newScript(t), tc.extraTop, tc.extraMods)
			a.model.SupportsVision = true
			a.syncToolCaps()
			pol := a.Policy()
			appendUser(t, a, "screens")
			const n = 6
			ids := make([]string, 0, n)
			for i := 0; i < n; i++ {
				e := appendImageTurn(t, a, fmt.Sprintf("cap-%d", i), fmt.Sprintf("shot-%d.png", i), img, "")
				ids = append(ids, e.ID)
			}
			live, _ = a.liveEntries()
			cands, saved = agedResults(live, pol)
			if len(cands) != n-liveImages {
				t.Fatalf("six images: cands=%d, want %d (cap %d)", len(cands), n-liveImages, liveImages)
			}
			stubbed := map[string]bool{}
			for _, c := range cands {
				stubbed[c.id] = true
				if len(c.images) != 1 || c.tokens < compact.ImageTokens(img) {
					t.Fatalf("aged image candidate must keep metadata and token credit: %+v", c)
				}
			}
			for _, id := range ids[:n-liveImages] {
				if !stubbed[id] {
					t.Fatalf("older image %s must be an aged candidate under the cap", id)
				}
			}
			for _, id := range ids[n-liveImages:] {
				if stubbed[id] {
					t.Fatalf("newest image %s must stay live under the cap", id)
				}
			}
			if saved < (n-liveImages)*(compact.ImageTokens(img)-80) {
				t.Fatalf("saved = %d, want >= %d", saved, (n-liveImages)*(compact.ImageTokens(img)-80))
			}
		})
	}

	// imageHalfLife: the newest <= 3 images are protected as "latest" no
	// longer; once tokens > protect and more than two batches are live they
	// age under min(ShortHalfLifeBatches, 2).
	t.Run("imageHalfLifeAgesNewest", func(t *testing.T) {
		a, _, _ := startTestWith(t, newScript(t), `"context":{"profile":"balanced","keepRecentTokens":1024,"targetTokens":0}`,
			`"m":{"contextWindow":100000}`)
		a.model.SupportsVision = true
		a.syncToolCaps()
		pol := a.Policy()
		if pol.Name != "balanced" || pol.ProtectTokens > 6000 {
			t.Fatalf("setup: policy %q ProtectTokens = %d, want balanced with a small protect window", pol.Name, pol.ProtectTokens)
		}
		appendUser(t, a, "screens")
		ids := make([]string, 0, 4)
		for i := 0; i < 3; i++ {
			e := appendImageTurn(t, a, fmt.Sprintf("hl-%d", i), fmt.Sprintf("hl-%d.png", i), img, "")
			ids = append(ids, e.ID)
		}
		// Two extra text batches so toolBatches > 2 (imageHalfLife = 2) for
		// every one of the 3 images while only 3 images exist (under the cap).
		appendToolResult(t, a, "tail-1", strings.Repeat("t", 20_000), "")
		appendToolResult(t, a, "tail-2", strings.Repeat("t", 20_000), "")
		live, _ := a.liveEntries()
		cands, _ := agedResults(live, pol)
		stubbed := map[string]bool{}
		for _, c := range cands {
			stubbed[c.id] = true
		}
		for _, id := range ids {
			if !stubbed[id] {
				t.Fatalf("newest image %s must age under imageHalfLife when tokens > protect and batches > 2 (cands=%d)", id, len(cands))
			}
		}
	})

	// Screenshots never consume LatestPathLRU slots: with a balanced 8-slot
	// LRU full of source reads, an image read must not evict one of them.
	t.Run("imagesDoNotEvictPinnedPaths", func(t *testing.T) {
		a, _, _ := startTestWith(t, newScript(t), `"context":{"profile":"balanced","keepRecentTokens":1024,"targetTokens":0}`,
			`"m":{"contextWindow":100000}`)
		a.model.SupportsVision = true
		a.syncToolCaps()
		pol := a.Policy()
		if pol.LatestPathLRU != 8 || pol.ProtectTokens > 6000 {
			t.Fatalf("setup: LatestPathLRU = %d ProtectTokens = %d, want 8 and a small protect window", pol.LatestPathLRU, pol.ProtectTokens)
		}
		appendUser(t, a, "screens")
		// 8 pinned source reads (non-image) fill the LRU exactly. Each is
		// large enough to age if it ever lost its isLatest pin, and every one
		// sits beyond the med half-life (3 batches) by the time the sweep runs.
		pinnedIDs := make(map[string]string, pol.LatestPathLRU)
		for i := 0; i < pol.LatestPathLRU; i++ {
			p := fmt.Sprintf("src_%d.go", i)
			e := appendReadResult(t, a, p, "package x\n"+strings.Repeat("s", 16_000), "")
			pinnedIDs[p] = e.ID
		}
		// Then a batch of distinct screenshots, more recent than every source.
		for i := 0; i < liveImages+1; i++ {
			appendImageTurn(t, a, fmt.Sprintf("evict-%d", i), fmt.Sprintf("screen_%d.png", i), img, "")
		}
		live, _ := a.liveEntries()
		cands, _ := agedResults(live, pol)
		// None of the source reads may appear as an aged candidate: they are
		// still pinned by the LRU even though the screenshots are newer.
		stubbed := map[string]bool{}
		for _, c := range cands {
			stubbed[c.id] = true
		}
		for p, id := range pinnedIDs {
			if stubbed[id] {
				t.Fatalf("source read %s was evicted from LatestPathLRU by screenshots", p)
			}
		}
	})

	// M-2: a forced sweep persists prunedImageStub entries for the excess
	// images end-to-end: the rebuilt request keeps only the newest 3 live
	// images, and the older ones carry their factual stubs.
	t.Run("forcedElideStubsExcessImages", func(t *testing.T) {
		a, _, _ := startTestWith(t, newScript(t), "", "")
		a.model.SupportsVision = true
		a.syncToolCaps()
		if got := a.Policy().Name; got != "compact" {
			t.Fatalf("setup: policy %q, want compact", got)
		}
		appendUser(t, a, "screens")
		const n = 6
		ids := make([]string, 0, n)
		wireImg := img
		wireImg.Data, wireImg.Bytes = "QUJD", 3
		for i := 0; i < n; i++ {
			e := appendImageTurn(t, a, fmt.Sprintf("elide-cap-%d", i), fmt.Sprintf("elide_%d.png", i), wireImg, "")
			ids = append(ids, e.ID)
		}
		if err := a.elide(true); err != nil {
			t.Fatal(err)
		}
		stubs := session.ElidedStubs(a.entries)
		for i, id := range ids {
			stub, pruned := stubs[id]
			if i < n-liveImages {
				if !pruned || !strings.HasPrefix(stub, "[pruned image: ") {
					t.Fatalf("older image %d must persist a prunedImageStub, got %q (ok=%v)", i, stub, pruned)
				}
				continue
			}
			if pruned {
				t.Fatalf("newest image %d must stay live after the sweep, got stub %q", i, stub)
			}
		}
		liveIDs := map[string]bool{}
		liveImgs := 0
		for _, m := range a.request(llm.ToolChoiceAuto).Messages {
			for _, b := range m.Content {
				if b.Type == llm.BlockToolResult && b.ToolResult != nil && len(b.ToolResult.Images) > 0 {
					liveIDs[b.ToolResult.CallID] = true
					liveImgs += len(b.ToolResult.Images)
				}
			}
		}
		if liveImgs != liveImages {
			t.Fatalf("rebuilt request carries %d live images, want %d", liveImgs, liveImages)
		}
		for i := n - liveImages; i < n; i++ {
			if !liveIDs[fmt.Sprintf("elide-cap-%d", i)] {
				t.Fatalf("newest image %d missing from the rebuilt request (live=%v)", i, liveIDs)
			}
		}
	})

	// M-3: the liveImages cap only ages an excess image when more than one
	// tool batch is live: 4 screenshots read in a single batch all stay live
	// (the cap does not force-bust an incomplete turn).
	t.Run("singleBatchLeavesExcessImagesLive", func(t *testing.T) {
		a, _, _ := startTestWith(t, newScript(t), "", "")
		a.model.SupportsVision = true
		a.syncToolCaps()
		pol := a.Policy()
		if pol.Name != "compact" {
			t.Fatalf("setup: policy %q, want compact", pol.Name)
		}
		appendUser(t, a, "screens")
		const n = liveImages + 1
		var calls []llm.ToolCall
		for i := 0; i < n; i++ {
			call := llm.ToolCall{ID: fmt.Sprintf("batch-%d", i), Name: "read",
				Input: json.RawMessage(fmt.Sprintf(`{"path":"batch_%d.png"}`, i))}
			calls = append(calls, call)
		}
		blocks := []llm.ContentBlock{{Type: llm.BlockText, Text: "reading"}}
		for _, call := range calls {
			c := call
			blocks = append(blocks, llm.ContentBlock{Type: llm.BlockToolUse, ToolCall: &c})
		}
		if _, err := a.append(session.Entry{Type: session.TypeMessage, Message: &llm.Message{Role: llm.RoleAssistant, Content: blocks}}); err != nil {
			t.Fatal(err)
		}
		for _, call := range calls {
			if _, err := a.append(session.Entry{Type: session.TypeToolUse, ToolUse: &session.ToolUse{MessageID: "m", Call: call}}); err != nil {
				t.Fatal(err)
			}
		}
		for i, call := range calls {
			if _, err := a.append(session.Entry{Type: session.TypeToolResult, ToolResult: &llm.ToolResult{
				CallID:  call.ID,
				Content: fmt.Sprintf("[image: batch_%d.png, 4000x4000, image/png, 2 KB]", i),
				Images:  []llm.Image{img},
			}}); err != nil {
				t.Fatal(err)
			}
		}
		live, _ := a.liveEntries()
		cands, saved := agedResults(live, pol)
		if len(cands) != 0 || saved != 0 {
			t.Fatalf("single-batch screenshots: cands=%d saved=%d, want 0/0 (toolBatches must exceed 1)", len(cands), saved)
		}
	})
}

// M-2: images early-pruned by the liveImages cap must not charge their tokens
// against ProtectTokens. With 3 retained screenshots (~6.1K) plus a non-image
// result (~3K) inside a 10K protect window, only the excess screenshots may
// become aged candidates; the non-image result stays protected.
func TestPrunedImagesDoNotConsumeProtectTokens(t *testing.T) {
	img := llm.Image{MediaType: "image/png", Width: 4000, Height: 4000, Bytes: 2048, SHA256: "s"}
	a, _, _ := startTestWith(t, newScript(t), `"context":{"profile":"balanced","keepRecentTokens":10000,"targetTokens":0}`,
		`"m":{"contextWindow":100000}`)
	a.model.SupportsVision = true
	a.syncToolCaps()
	pol := a.Policy()
	if pol.Name != "balanced" || pol.ProtectTokens != 10_000 {
		t.Fatalf("setup: policy %q ProtectTokens = %d, want balanced/10000", pol.Name, pol.ProtectTokens)
	}
	appendUser(t, a, "screens")
	kept := appendToolResult(t, a, "go test ./...", strings.Repeat("x", 12_000), "") // ≈3000 tokens
	const excess = 5
	for i := 0; i < liveImages+excess; i++ {
		appendImageTurn(t, a, fmt.Sprintf("m2-%d", i), fmt.Sprintf("m2_%d.png", i), img, "")
	}
	keptTok := compact.TokensAt(len(kept.ToolResult.Content), 4)
	if want := liveImages*compact.ImageTokens(img) + keptTok; want > pol.ProtectTokens {
		t.Fatalf("setup: retained images + kept text = %d must fit ProtectTokens %d", want, pol.ProtectTokens)
	}
	live, _ := a.liveEntries()
	cands, _ := agedResults(live, pol)
	imageCands := 0
	for _, c := range cands {
		if c.id == kept.ID {
			t.Fatalf("excess images charged phantom tokens against ProtectTokens and aged the non-image result (protect=%d)", pol.ProtectTokens)
		}
		if len(c.images) > 0 {
			imageCands++
		}
	}
	if imageCands != excess {
		t.Fatalf("aged image candidates = %d, want %d excess screenshots", imageCands, excess)
	}
}

// Re-reading the same image path supersedes the older image result as stale,
// and the saved estimate credits its ImageTokens.
func TestImageStaleReReadElidesOlder(t *testing.T) {
	img := llm.Image{MediaType: "image/png", Width: 4000, Height: 4000, Bytes: 1024, SHA256: "s"}
	input := json.RawMessage(`{"path":"shot.png"}`)
	live := []compact.Entry{
		{ID: "u1", Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: "c1", Name: "read", Input: input}},
		{ID: "r1", Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: "c1",
			Content: "[image: shot.png, 4000x4000, image/png, 1 KB]", Images: []llm.Image{img}}},
		{ID: "u2", Kind: compact.KindToolUse, Call: &llm.ToolCall{ID: "c2", Name: "read", Input: input}},
		{ID: "r2", Kind: compact.KindToolResult, Result: &llm.ToolResult{CallID: "c2",
			Content: "[image: shot.png, 4000x4000, image/png, 1 KB]", Images: []llm.Image{img}}},
	}
	ids, saved := staleResults(live)
	if len(ids) != 1 || ids[0] != "r1" {
		t.Fatalf("stale ids = %v, want [r1]", ids)
	}
	if saved < compact.ImageTokens(img)-100 {
		t.Fatalf("stale saved = %d, want ~%d image tokens", saved, compact.ImageTokens(img))
	}
}

// M-3: switching /model from a vision row to a text-only row stops crediting
// the image tokens the adapter now strips (ContextTokens and the stale/aged
// elision estimates drop to the header text), while a calibrated text ratio
// never scales the fixed image-token cost.
func TestImageTokensDropOnTextOnlyModelSwitch(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", `"m2":{"contextWindow":65536}`)
	a.model.SupportsVision = true
	a.syncToolCaps()
	img := llm.Image{MediaType: "image/png", Width: 1000, Height: 1000, Bytes: 2048, SHA256: "s"}
	imgTok := compact.ImageTokens(img)
	appendUser(t, a, "look")
	appendImageTurn(t, a, "img-a", "shot.png", img, "")
	older := appendImageTurn(t, a, "img-b", "shot.png", img, "done")
	_ = older
	live, _ := a.liveEntries()
	visionCtx := a.ContextTokens()

	idsV, staleV := staleResultsAt(live, 4, true)
	idsT, staleT := staleResultsAt(live, 4, false)
	if len(idsT) == 0 || strings.Join(idsV, ",") != strings.Join(idsT, ",") {
		t.Fatalf("stale ids differ by vision gating: vision=%v text-only=%v", idsV, idsT)
	}
	stubTok := compact.TokensAt(len(session.ElidedStub), 4)
	textTok := compact.TokensAt(len(older.ToolResult.Content), 4)
	if want := max(0, textTok+imgTok-stubTok); staleV != want {
		t.Fatalf("vision stale saving = %d, want header text %d + image %d - stub %d = %d", staleV, textTok, imgTok, stubTok, want)
	}
	if want := max(0, textTok-stubTok); staleT != want {
		t.Fatalf("text-only stale saving = %d, want header text %d - stub %d = %d (zero image tokens)", staleT, textTok, stubTok, want)
	}
	agedPol := a.Policy()
	agedPol.ProtectTokens, agedPol.MedHalfLifeBatches, agedPol.LatestPathLRU = 0, 0, 0
	candsV, _ := agedResultsAt(live, agedPol, 4, true)
	candsT, _ := agedResultsAt(live, agedPol, 4, false)
	if len(candsV) == 0 || len(candsV) != len(candsT) {
		t.Fatalf("aged candidates differ by vision gating: vision=%d text-only=%d", len(candsV), len(candsT))
	}
	for i := range candsV {
		if candsV[i].id != candsT[i].id || candsV[i].tokens-candsT[i].tokens != imgTok {
			t.Fatalf("aged candidate %q tokens vision=%d text-only=%d, want a %d-token image delta",
				candsV[i].id, candsV[i].tokens, candsT[i].tokens, imgTok)
		}
	}

	// Switching to a text-only model (the /model path) strips the images on
	// the wire: the estimate must drop by exactly the image tokens (two image
	// results in the live window).
	if err := a.SetModel("fake/m2", a.Effort()); err != nil {
		t.Fatal(err)
	}
	if a.model.SupportsVision {
		t.Fatal("fake/m2 must be text-only")
	}
	if got, want := visionCtx-a.ContextTokens(), 2*imgTok; got != want {
		t.Fatalf("ContextTokens dropped by %d on the text-only switch, want the %d image tokens for two results (vision=%d text=%d)",
			got, want, visionCtx, a.ContextTokens())
	}
	if got := visionCtx - a.historyTokens(); got <= imgTok {
		t.Fatalf("historyTokens must also drop the image tokens on the text-only switch (delta %d)", got)
	}
	if _, textStale := staleResultsAt(live, 4, a.model.SupportsVision); textStale != staleT {
		t.Fatalf("text-only model stale savings = %d, want %d", textStale, staleT)
	}
	// A calibrated ratio never scales a phantom image cost either: at cpt=2.0
	// the text-only estimate is pure text (no image tokens remain).
	a.mu.Lock()
	a.charsPerToken = 2.0
	a.mu.Unlock()
	wantTextOnly := compact.RequestTokensOnWire(a.opts.System, a.opts.Tools.Specs(),
		TransformHistory(session.Messages(a.entries), a.model.Qualified()), 2.0,
		a.model.ReplaysThinkingOnWire(), a.model.Protocol == "openai-responses", false)
	if got := a.ContextTokens(); got != wantTextOnly {
		t.Fatalf("text-only ContextTokens at cpt=2.0 = %d, want pure text estimate %d (no phantom image tokens)", got, wantTextOnly)
	}
}

func TestImageHydrationRejectsUnsafeSpillsAndInlineOversize(t *testing.T) {
	hydrate := func(t *testing.T, path, inline string, bytes int) []llm.Message {
		t.Helper()
		img := llm.Image{MediaType: "image/png", Path: path, Data: inline, Bytes: bytes, Width: 8, Height: 8}
		return []llm.Message{{Role: llm.RoleUser, Content: []llm.ContentBlock{{
			Type: llm.BlockToolResult, ToolResult: &llm.ToolResult{
				CallID: "c1", Content: "[image: shot.png, 8x8, image/png, 1 KB]", Images: []llm.Image{img},
			},
		}}}}
	}
	setup := func(t *testing.T) *Agent {
		t.Helper()
		a, _, _ := startTestWith(t, newScript(t), "", "")
		a.model.SupportsVision = true
		a.syncToolCaps()
		return a
	}

	t.Run("symlink outside SpillDir", func(t *testing.T) {
		a := setup(t)
		spill := t.TempDir()
		a.opts.Env.SpillDir = spill
		outside := filepath.Join(t.TempDir(), "outside.png")
		if err := os.WriteFile(outside, []byte("secret-image-bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(spill, "evil.png")
		if err := os.Symlink(outside, link); err != nil {
			t.Skipf("symlink unavailable: %v", err)
		}
		msgs := hydrate(t, link, "", 18)
		out := a.prepareImages(msgs)
		r := out[0].Content[0].ToolResult
		if len(r.Images) != 0 {
			t.Fatalf("symlink escape was hydrated: %+v", r.Images)
		}
		if !strings.Contains(r.Content, "[image unavailable: cached copy missing — re-read shot.png]") {
			t.Fatalf("symlink escape notice = %q", r.Content)
		}
	})

	t.Run("oversized spill blob", func(t *testing.T) {
		a := setup(t)
		spill := t.TempDir()
		a.opts.Env.SpillDir = spill
		p := filepath.Join(spill, "big.png")
		if err := os.WriteFile(p, make([]byte, maxWireImageBytes+1), 0o600); err != nil {
			t.Fatal(err)
		}
		msgs := hydrate(t, p, "", 0) // Bytes=0: size check must use the file
		out := a.prepareImages(msgs)
		r := out[0].Content[0].ToolResult
		if len(r.Images) != 0 {
			t.Fatalf("oversized spill blob was hydrated")
		}
		if !strings.Contains(r.Content, "[image unavailable: cached copy missing — re-read shot.png]") {
			t.Fatalf("oversized spill notice = %q", r.Content)
		}
	})

	t.Run("inline Data over base64 cap with Bytes=0", func(t *testing.T) {
		a := setup(t)
		big := strings.Repeat("A", maxWireImageBase64Len+1)
		msgs := hydrate(t, "", big, 0)
		out := a.prepareImages(msgs)
		r := out[0].Content[0].ToolResult
		if len(r.Images) != 0 {
			t.Fatalf("oversized inline Data (Bytes=0) was kept (%d chars)", maxWireImageBase64Len+1)
		}
		if !strings.Contains(r.Content, "[image unavailable: cached copy missing — re-read shot.png]") {
			t.Fatalf("inline oversize notice = %q", r.Content)
		}
		// A small inline attachment with Bytes=0 still passes.
		out = a.prepareImages(hydrate(t, "", "QUJD", 0))
		if len(out[0].Content[0].ToolResult.Images) != 1 {
			t.Fatalf("small inline image was dropped: %+v", out[0].Content[0].ToolResult)
		}
	})
}

// L-4: pruneProtected uses the image stub (no text spill) for image results
// even when SpillDir is unusable.
func TestPruneProtectedImageStubNeedsNoSpill(t *testing.T) {
	a, _, _ := startTestWith(t, newScript(t), "", "")
	a.model.SupportsVision = true
	a.syncToolCaps()
	appendUser(t, a, "look")
	img := llm.Image{MediaType: "image/png", Width: 4000, Height: 4000, Bytes: 1024, SHA256: "s"}
	r := appendImageTurn(t, a, "prune-img", "shot.png", img, "done")
	blocker := filepath.Join(t.TempDir(), "blocked")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	a.opts.Env.SpillDir = blocker
	if err := a.pruneProtected(); err != nil {
		t.Fatal(err)
	}
	stubs := session.ElidedStubs(a.entries)
	stub, ok := stubs[r.ID]
	if !ok || stub != "[pruned image: shot.png (4000x4000, image/png) — re-read to view]" {
		t.Fatalf("pruneProtected image stub = %q (ok=%v), want the image stub without a spill", stub, ok)
	}
}
