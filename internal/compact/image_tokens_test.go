package compact

import (
	"strings"
	"testing"

	"github.com/adeotek/moca/internal/llm"
)

func TestImageTokensAndChars(t *testing.T) {
	cases := []struct {
		img  llm.Image
		want int
	}{
		{llm.Image{Width: 1000, Height: 1000}, 1333},
		{llm.Image{Width: 10, Height: 10}, 256},      // floor
		{llm.Image{Width: 4000, Height: 4000}, 2048}, // ceiling
		{llm.Image{}, 1200},                          // unknown dimensions
		{llm.Image{Width: 1568, Height: 784}, 1639},  // the normalized max-edge size
	}
	for _, tc := range cases {
		if got := ImageTokens(tc.img); got != tc.want {
			t.Errorf("ImageTokens(%dx%d) = %d, want %d", tc.img.Width, tc.img.Height, got, tc.want)
		}
	}
	tr := &llm.ToolResult{Content: "12345678", Images: []llm.Image{{Width: 1000, Height: 1000}}}
	wantChars := 8 + 1333*4
	if got := ResultChars(tr); got != wantChars {
		t.Fatalf("ResultChars = %d, want %d", got, wantChars)
	}
	msg := llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: tr}}}
	if got := MessageChars(msg); got != wantChars {
		t.Fatalf("MessageChars = %d, want %d", got, wantChars)
	}
	if got := Tokens(MessageChars(msg)); got != Tokens(wantChars) {
		t.Fatalf("tokens = %d, want %d (not 15x the text estimate)", got, Tokens(wantChars))
	}
	e := Entry{Kind: KindToolResult, Result: tr}
	if got := EntryTokens(e); got != Tokens(wantChars) {
		t.Fatalf("EntryTokens = %d, want %d tokens", got, Tokens(wantChars))
	}
	// Non-replay wire accounting must include image tokens too.
	if got := MessageCharsOnWire(msg, false); got != wantChars {
		t.Fatalf("MessageCharsOnWire(false) = %d, want %d", got, wantChars)
	}
}

// M-3: image tokens are a fixed per-image cost — independent of the session's
// calibrated text ratio and 0 on a text-only route (whose adapter strips them).
func TestImageTokensIgnoreCPTAndTextOnlyRoutes(t *testing.T) {
	tr := &llm.ToolResult{Content: strings.Repeat("a", 400), Images: []llm.Image{{Width: 1568, Height: 784}}}
	img := ImageTokens(tr.Images[0]) // 1639
	if img != 1639 {
		t.Fatalf("setup: ImageTokens = %d, want 1639", img)
	}
	for _, cpt := range []float64{2.0, 4.0} {
		if got, want := ResultTokensAt(tr, cpt, true), TokensAt(400, cpt)+img; got != want {
			t.Errorf("ResultTokensAt(cpt=%.1f, vision) = %d, want %d", cpt, got, want)
		}
		if got := ResultTokensAt(tr, cpt, false); got != TokensAt(400, cpt) {
			t.Errorf("ResultTokensAt(cpt=%.1f, text-only) = %d, want text alone %d", cpt, got, TokensAt(400, cpt))
		}
	}
	if got := ResultTokensAt(&llm.ToolResult{Images: tr.Images}, 2.0, true); got != img {
		t.Fatalf("image-only result at cpt=2.0 = %d, want fixed %d (not 2x)", got, img)
	}
	msg := llm.Message{Role: llm.RoleUser, Content: []llm.ContentBlock{{Type: llm.BlockToolResult, ToolResult: tr}}}
	if got, want := MessageTokensOnWire(msg, 2.0, false, false, true), TokensAt(400, 2.0)+img; got != want {
		t.Fatalf("MessageTokensOnWire at cpt=2.0 = %d, want %d", got, want)
	}
	if got := MessageTokensOnWire(msg, 2.0, false, false, false); got != TokensAt(400, 2.0) {
		t.Fatalf("MessageTokensOnWire text-only = %d, want %d", got, TokensAt(400, 2.0))
	}
	if got, want := RequestTokensOnWire("sys", nil, []llm.Message{msg}, 2.0, false, false, true), TokensAt(3+400, 2.0)+img; got != want {
		t.Fatalf("RequestTokensOnWire at cpt=2.0 = %d, want %d", got, want)
	}
	if got, want := MessagesImageTokens([]llm.Message{msg}, true), img; got != want {
		t.Fatalf("MessagesImageTokens(vision) = %d, want %d", got, want)
	}
	if got := MessagesImageTokens([]llm.Message{msg}, false); got != 0 {
		t.Fatalf("MessagesImageTokens(text-only) = %d, want 0", got)
	}
	if got, want := MessageTextCharsOnWire(msg, false, false), 400; got != want {
		t.Fatalf("MessageTextCharsOnWire = %d, want text only %d", got, want)
	}
}
