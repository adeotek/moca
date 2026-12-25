package tools

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	_ "image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	"github.com/adeotek/moca/internal/llm"
)

// Image read limits (SPECS §10): a raw file ceiling checked before any pixel
// allocation, a 64 MP decompression-bomb guard, a 3.5 MiB normalized wire cap
// (base64 ×4/3 stays under provider per-image limits), and the 1568 px native
// optimal max edge.
const (
	readImageMaxRawBytes  = 20 << 20
	readImageMaxWireBytes = 3_670_016 // 3.5 MiB
	readImageMaxPixels    = 64_000_000
	readImageMaxDim       = 1568
	readImageWebPMaxDim   = 4096
)

// imageMimeOf detects the supported image formats by magic bytes.
func imageMimeOf(head []byte) string {
	switch {
	case len(head) >= 8 && bytes.Equal(head[:8], []byte("\x89PNG\r\n\x1a\n")):
		return "image/png"
	case len(head) >= 3 && head[0] == 0xff && head[1] == 0xd8 && head[2] == 0xff:
		return "image/jpeg"
	case len(head) >= 6 && (string(head[:6]) == "GIF87a" || string(head[:6]) == "GIF89a"):
		return "image/gif"
	case len(head) >= 12 && string(head[:4]) == "RIFF" && string(head[8:12]) == "WEBP":
		return "image/webp"
	}
	return ""
}

// webpDims parses a WebP RIFF header (VP8, VP8L or VP8X) for (W, H) without
// allocating pixels; unparseable or truncated files report ok=false.
func webpDims(b []byte) (int, int, bool) {
	if len(b) < 20 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
		return 0, 0, false
	}
	for off := 12; off+8 <= len(b); {
		id := string(b[off : off+4])
		size := int(binary.LittleEndian.Uint32(b[off+4 : off+8]))
		data := off + 8
		if size < 0 || data+size > len(b) {
			size = len(b) - data
		}
		switch id {
		case "VP8X":
			if size >= 10 && data+10 <= len(b) {
				w := 1 + (int(b[data+4]) | int(b[data+5])<<8 | int(b[data+6])<<16)
				h := 1 + (int(b[data+7]) | int(b[data+8])<<8 | int(b[data+9])<<16)
				return w, h, true
			}
		case "VP8 ":
			if size >= 10 && data+10 <= len(b) &&
				b[data+3] == 0x9d && b[data+4] == 0x01 && b[data+5] == 0x2a {
				w := int(binary.LittleEndian.Uint16(b[data+6:data+8]) & 0x3fff)
				h := int(binary.LittleEndian.Uint16(b[data+8:data+10]) & 0x3fff)
				if w > 0 && h > 0 {
					return w, h, true
				}
			}
		case "VP8L":
			if size >= 5 && data+5 <= len(b) && b[data] == 0x2f {
				bits := binary.LittleEndian.Uint32(b[data+1 : data+5])
				return int(bits&0x3fff) + 1, int((bits>>14)&0x3fff) + 1, true
			}
		}
		next := data + size + (size & 1)
		if size <= 0 || next <= off || next > len(b) {
			break
		}
		off = next
	}
	return 0, 0, false
}

// imageDims obtains the pixel dimensions without allocating pixel buffers:
// DecodeConfig for PNG/JPEG/GIF, the small RIFF header parser for WebP.
func imageDims(raw []byte, mime string) (int, int, bool) {
	if len(raw) > readImageMaxRawBytes {
		return 0, 0, false
	}
	if mime == "image/webp" {
		return webpDims(raw)
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false
	}
	return cfg.Width, cfg.Height, true
}

// resizeImage bilinearly rescales src to w×h (aspect already computed by the
// caller). An unchanged size returns src.
func resizeImage(src image.Image, w, h int) image.Image {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	if sw == 0 || sh == 0 || (sw == w && sh == h) {
		return src
	}
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	sx, sy := float64(sw)/float64(w), float64(sh)/float64(h)
	for y := 0; y < h; y++ {
		fy := (float64(y)+0.5)*sy - 0.5
		y0 := int(math.Floor(fy))
		ty := fy - float64(y0)
		if y0 < 0 {
			y0, ty = 0, 0
		}
		if y0 >= sh-1 {
			y0, ty = sh-1, 0
		}
		y1 := min(y0+1, sh-1)
		for x := 0; x < w; x++ {
			fx := (float64(x)+0.5)*sx - 0.5
			x0 := int(math.Floor(fx))
			tx := fx - float64(x0)
			if x0 < 0 {
				x0, tx = 0, 0
			}
			if x0 >= sw-1 {
				x0, tx = sw-1, 0
			}
			x1 := min(x0+1, sw-1)
			r00, g00, b00, a00 := src.At(sb.Min.X+x0, sb.Min.Y+y0).RGBA()
			r10, g10, b10, a10 := src.At(sb.Min.X+x1, sb.Min.Y+y0).RGBA()
			r01, g01, b01, a01 := src.At(sb.Min.X+x0, sb.Min.Y+y1).RGBA()
			r11, g11, b11, a11 := src.At(sb.Min.X+x1, sb.Min.Y+y1).RGBA()
			w00, w10 := (1-tx)*(1-ty), tx*(1-ty)
			w01, w11 := (1-tx)*ty, tx*ty
			r := uint8((float64(r00)*w00 + float64(r10)*w10 + float64(r01)*w01 + float64(r11)*w11) / 257)
			g := uint8((float64(g00)*w00 + float64(g10)*w10 + float64(g01)*w01 + float64(g11)*w11) / 257)
			b := uint8((float64(b00)*w00 + float64(b10)*w10 + float64(b01)*w01 + float64(b11)*w11) / 257)
			a := uint8((float64(a00)*w00 + float64(a10)*w10 + float64(a01)*w01 + float64(a11)*w11) / 257)
			dst.SetRGBA(x, y, color.RGBA{R: r, G: g, B: b, A: a})
		}
	}
	return dst
}

// encodeImageBytes re-encodes an image: JPEG as JPEG q85, PNG/GIF as PNG,
// falling back to JPEG q85 when the PNG still exceeds the 3.5 MiB wire cap.
func encodeImageBytes(src image.Image, outMimeIsJPEG bool) ([]byte, string, error) {
	var buf bytes.Buffer
	if outMimeIsJPEG {
		if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 85}); err != nil {
			return nil, "", err
		}
		return buf.Bytes(), "image/jpeg", nil
	}
	if err := png.Encode(&buf, src); err != nil {
		return nil, "", err
	}
	if buf.Len() <= readImageMaxWireBytes {
		return buf.Bytes(), "image/png", nil
	}
	buf.Reset()
	if err := jpeg.Encode(&buf, src, &jpeg.Options{Quality: 85}); err != nil {
		return nil, "", err
	}
	return buf.Bytes(), "image/jpeg", nil
}

func imageExt(mime string) string {
	switch mime {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/gif":
		return ".gif"
	case "image/webp":
		return ".webp"
	}
	return ".img"
}

func imageShortMime(mime string) string {
	return strings.ToUpper(strings.TrimPrefix(mime, "image/"))
}

// readImage handles an admitted image file for read: text-only models get a
// factual refusal preserving the binary-diagnostic shape; vision models get
// the normalized bytes (resized/re-encoded to the caps, WebP passed through)
// plus the short text header, with zero extra ReadTracker stamp (images are
// not text edits).
func readImage(env *Env, f *os.File, shown, mime string, dfi os.FileInfo, head []byte) Result {
	if dfi.Size() > readImageMaxRawBytes {
		return errorf("%s is an image (%s) over the %d MB raw limit; not shown", shown, mime, readImageMaxRawBytes>>20)
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return errorf("%v", err)
	}
	raw, err := io.ReadAll(io.LimitReader(f, readImageMaxRawBytes+1))
	if err != nil {
		return errorf("%v", err)
	}
	if len(raw) > readImageMaxRawBytes {
		return errorf("%s is an image over the %d MB raw limit; not shown", shown, readImageMaxRawBytes>>20)
	}
	w, h, dimsOK := imageDims(raw, mime)
	if !env.SupportsVision {
		dim := ""
		if dimsOK {
			dim = fmt.Sprintf(", %dx%d", w, h)
		}
		return errorf("%s is a binary image (%s, %s%s — active model does not accept image inputs); not shown",
			shown, webSize(len(raw)), mime, dim)
	}
	outBytes, outMime, outW, outH := raw, mime, w, h
	downscaled := false
	if mime == "image/webp" {
		// WebP passes through untouched: an unknown header still travels (the
		// image token estimate falls back to 1200), while an over-cap size or
		// an over-4096 px parsed edge is refused cleanly.
		if len(raw) > readImageMaxWireBytes {
			dims := ""
			if dimsOK {
				dims = fmt.Sprintf("(%dx%d, %s) ", w, h, webSize(len(raw)))
			} else {
				dims = "(" + webSize(len(raw)) + ") "
			}
			return errorf("%s is a WebP image %sover the 3.5 MB limit — convert to PNG/JPEG or resize under 3.5 MB; not shown",
				shown, dims)
		}
		if dimsOK && max(w, h) > readImageWebPMaxDim {
			return errorf("%s is a WebP image (%dx%d) over the %d px passthrough limit — convert to PNG/JPEG or resize; not shown",
				shown, w, h, readImageWebPMaxDim)
		}
		outW, outH = w, h
	} else if !dimsOK {
		return errorf("%s is an image (%s) whose header could not be decoded; not shown", shown, mime)
	} else if int64(w)*int64(h) > readImageMaxPixels {
		return errorf("%s is %dx%d (%.1f MP) — over the 64 MP image limit; not shown",
			shown, w, h, float64(w)*float64(h)/1e6)
	} else if max(w, h) > readImageMaxDim || len(raw) > readImageMaxWireBytes {
		decoded, _, derr := image.Decode(bytes.NewReader(raw))
		if derr != nil {
			return errorf("%s is an image (%s) that could not be decoded: %v; not shown", shown, mime, derr)
		}
		tw, th := w, h
		if max(tw, th) > readImageMaxDim {
			scale := float64(readImageMaxDim) / float64(max(tw, th))
			tw = max(1, int(math.Round(float64(tw)*scale)))
			th = max(1, int(math.Round(float64(th)*scale)))
		}
		isJPEG := mime == "image/jpeg"
		for {
			scaled := resizeImage(decoded, tw, th)
			enc, emime, eerr := encodeImageBytes(scaled, isJPEG)
			if eerr != nil {
				return errorf("%s could not be re-encoded: %v; not shown", shown, eerr)
			}
			if len(enc) <= readImageMaxWireBytes {
				outBytes, outMime, outW, outH = enc, emime, tw, th
				downscaled = tw != w || th != h
				break
			}
			if tw <= 64 || th <= 64 {
				return errorf("%s could not be compressed under the 3.5 MB limit; convert it or crop it; not shown", shown)
			}
			tw, th = max(1, tw/2), max(1, th/2)
			isJPEG = true
		}
	}
	sum := sha256.Sum256(outBytes)
	hexSum := hex.EncodeToString(sum[:])
	img := llm.Image{MediaType: outMime, SHA256: hexSum, Width: outW, Height: outH, Bytes: len(outBytes)}
	if env.SpillDir != "" {
		if err := os.MkdirAll(env.SpillDir, 0o700); err != nil {
			return errorf("could not create the spill directory: %v", err)
		}
		path := filepath.Join(env.SpillDir, fmt.Sprintf("%simg-%s%s", env.SpillPrefix, hexSum[:16], imageExt(outMime)))
		if err := os.WriteFile(path, outBytes, 0o600); err != nil {
			return errorf("could not save the image to the spill directory: %v", err)
		}
		img.Path = path
	} else {
		img.Data = base64.StdEncoding.EncodeToString(outBytes)
	}
	size := webSize(len(outBytes))
	var header, summary string
	if outW > 0 && outH > 0 {
		header = fmt.Sprintf("[image: %s, %dx%d, %s, %s", shown, outW, outH, outMime, size)
		summary = fmt.Sprintf("%s (%d×%d %s, %s)", shown, outW, outH, imageShortMime(outMime), size)
	} else {
		header = fmt.Sprintf("[image: %s, %s, %s", shown, outMime, size)
		summary = fmt.Sprintf("%s (%s, %s)", shown, imageShortMime(outMime), size)
	}
	if downscaled {
		header += fmt.Sprintf(" (resized from %dx%d)", w, h)
	}
	header += "]"
	return Result{
		Content: header,
		Summary: summary,
		Images:  []llm.Image{img},
	}
}
