package compact

import (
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
