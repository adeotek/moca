package agent

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/adeotek/moca/internal/llm"
)

// maxWireImageBytes mirrors tools' 3.5 MiB normalized wire cap: hydration
// refuses a spill blob that claims or carries more than this.
const maxWireImageBytes = 3_670_016

// prepareImages makes a request's tool-result images wire-ready for the active
// model: a text-only model gets every Images slice stripped (the text header
// stays; switching /model from a vision route never triggers HTTP 400), while
// a vision model gets spilled image blobs hydrated into base64. A missing or
// invalid spill copy drops that image and appends a factual re-read notice to
// the result text instead of failing the turn.
func (a *Agent) prepareImages(msgs []llm.Message) []llm.Message {
	vision := a.model.SupportsVision
	for mi := range msgs {
		for bi := range msgs[mi].Content {
			c := &msgs[mi].Content[bi]
			if c.Type != llm.BlockToolResult || c.ToolResult == nil || len(c.ToolResult.Images) == 0 {
				continue
			}
			r := *c.ToolResult
			if !vision {
				r.Images = nil
				c.ToolResult = &r
				continue
			}
			out := make([]llm.Image, 0, len(r.Images))
			dropped := 0
			for _, img := range r.Images {
				if img.Data != "" {
					if img.Bytes > 0 && img.Bytes > maxWireImageBytes {
						dropped++
						continue
					}
					out = append(out, img)
					continue
				}
				raw, ok := a.loadSpillImage(img)
				if !ok {
					dropped++
					continue
				}
				img.Data = base64.StdEncoding.EncodeToString(raw)
				img.Path = ""
				out = append(out, img)
			}
			r.Images = out
			if dropped > 0 {
				src := imageSourcePath(r.Content)
				for range dropped {
					r.Content = strings.TrimRight(r.Content, "\n") +
						fmt.Sprintf("\n[image unavailable: cached copy missing — re-read %s]", src)
				}
			}
			c.ToolResult = &r
		}
	}
	return msgs
}

// loadSpillImage reads and verifies one persisted image blob from the
// session SpillDir: the path must resolve inside that directory, the byte
// count must stay within the wire cap (and match Bytes when recorded), and a
// recorded SHA256 must match the bytes.
func (a *Agent) loadSpillImage(img llm.Image) ([]byte, bool) {
	if img.Path == "" || a.opts.Env == nil || a.opts.Env.SpillDir == "" {
		return nil, false
	}
	spill := filepath.Clean(a.opts.Env.SpillDir)
	clean := filepath.Clean(img.Path)
	rel, err := filepath.Rel(spill, clean)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return nil, false
	}
	if img.Bytes > maxWireImageBytes {
		return nil, false
	}
	raw, err := os.ReadFile(clean)
	if err != nil || len(raw) > maxWireImageBytes {
		return nil, false
	}
	if img.Bytes > 0 && int64(len(raw)) != int64(img.Bytes) {
		return nil, false
	}
	if img.SHA256 != "" {
		sum := sha256.Sum256(raw)
		if !strings.EqualFold(hex.EncodeToString(sum[:]), img.SHA256) {
			return nil, false
		}
	}
	return raw, true
}

// imageSourcePath extracts the file path a read image header names, for the
// "re-read <path>" notice when a cached copy is gone.
func imageSourcePath(content string) string {
	for _, line := range strings.Split(content, "\n") {
		i := strings.Index(line, "[image: ")
		if i < 0 {
			continue
		}
		rest := line[i+len("[image: "):]
		if j := strings.Index(rest, ", "); j >= 0 {
			return strings.TrimSpace(rest[:j])
		}
		return strings.TrimSpace(strings.TrimSuffix(rest, "]"))
	}
	return "the image"
}
