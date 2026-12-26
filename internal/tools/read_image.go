package tools

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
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
		if size < 0 || next <= off || next > len(b) {
			break
		}
		off = next
	}
	return 0, 0, false
}

// readImageMaxDecodedBytes caps the decoded heap footprint (M-9): 16-bit PNGs
// can allocate 8 bytes per pixel, so the 64 MP cap alone would allow 512 MiB.
const readImageMaxDecodedBytes = 256 << 20

// imageBytesPerPixel bounds the decoded allocation per pixel from the stream
// bytes: PNG non-paletted rows decode to 16-bit image types at depth > 8
// (8 bytes/px; gray-with-tRNS also promotes), and to at most 4 bytes/px
// (NRGBA/image.RGBA) at depth ≤ 8; palette PNG/GIF frames hold 1-byte
// indices (GIF sub-frame compositing adds a 4-byte RGBA canvas); JPEG decodes
// YCbCr/CMYK plus an RGBA orientation copy when EXIF rotates it (M-9).
func imageBytesPerPixel(mime string, head []byte) int64 {
	switch mime {
	case "image/png":
		if len(head) >= 26 && string(head[12:16]) == "IHDR" {
			depth := int64(head[24])
			if head[25] == 3 { // palette indices
				return 1
			}
			if depth > 8 {
				return 8
			}
			return 4
		}
	case "image/gif":
		return 5
	case "image/jpeg":
		if jpegOrientation(head) > 1 {
			return 8
		}
		return 4
	}
	return 4
}

// decodedImageOverCap reports whether w×h at the format's decoded bytes per
// pixel exceeds the decoded-memory ceiling (overflow-safe).
func decodedImageOverCap(mime string, head []byte, w, h int) bool {
	if w <= 0 || h <= 0 {
		return false
	}
	bpp := imageBytesPerPixel(mime, head)
	if bpp <= 0 {
		return false
	}
	return int64(w) > (readImageMaxDecodedBytes/int64(h))/bpp
}

// imageStreamDims obtains the pixel dimensions WITHOUT buffering the file:
// DecodeConfig reads only the header from a 64 KiB-capped (and 20 MiB-bounded)
// stream for PNG/JPEG/GIF, and a bounded 64 KiB prefix feeds the pure-Go WebP
// RIFF parser. It leaves the file offset unspecified (callers seek before the
// real read). The fourth return reports decoded-memory over-cap (M-9).
func imageStreamDims(f *os.File, mime string) (int, int, bool, bool) {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return 0, 0, false, false
	}
	if mime == "image/webp" {
		prefix := make([]byte, 64<<10)
		n, err := io.ReadFull(f, prefix)
		if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
			return 0, 0, false, false
		}
		w, h, ok := webpDims(prefix[:n])
		return w, h, ok, false
	}
	head := make([]byte, 64)
	n, rerr := io.ReadFull(f, head)
	if rerr != nil && rerr != io.ErrUnexpectedEOF && rerr != io.EOF {
		return 0, 0, false, false
	}
	head = head[:n]
	lim := int64(readImageMaxRawBytes - n)
	if lim < 0 {
		lim = 0
	}
	cfg, _, err := image.DecodeConfig(io.MultiReader(bytes.NewReader(head), io.LimitReader(f, lim)))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false, false
	}
	return cfg.Width, cfg.Height, true, decodedImageOverCap(mime, head, cfg.Width, cfg.Height)
}

// imageBytesDims derives pixel dimensions from already-buffered bytes: the
// readImage post-ReadAll recheck (L-2), mirroring imageStreamDims.
func imageBytesDims(b []byte, mime string) (int, int, bool, bool) {
	if mime == "image/webp" {
		w, h, ok := webpDims(b)
		return w, h, ok, false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(b))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return 0, 0, false, false
	}
	return cfg.Width, cfg.Height, true, decodedImageOverCap(mime, b, cfg.Width, cfg.Height)
}

// flattenForJPEG composites a non-opaque image onto a white background so
// transparent PNG/GIF pixels do not turn solid black in JPEG output (M-6).
func flattenForJPEG(src image.Image) image.Image {
	if o, ok := src.(interface{ Opaque() bool }); ok && o.Opaque() {
		return src
	}
	bg := image.NewRGBA(src.Bounds())
	draw.Draw(bg, bg.Bounds(), image.White, image.Point{}, draw.Src)
	draw.Draw(bg, bg.Bounds(), src, src.Bounds().Min, draw.Over)
	return bg
}

// jpegOrientation parses EXIF APP1 IFD0 tag 0x0112 (Orientation); 1 is the
// identity and unparseable/absent data reports 1 (M-8).
func jpegOrientation(raw []byte) int {
	if len(raw) < 4 || raw[0] != 0xff || raw[1] != 0xd8 {
		return 1
	}
	for off := 2; off+4 <= len(raw); {
		if raw[off] != 0xff {
			return 1
		}
		marker := raw[off+1]
		if marker == 0xd8 || marker == 0x01 || (marker >= 0xd0 && marker <= 0xd7) {
			off += 2
			continue
		}
		if marker == 0xda || marker == 0xd9 {
			return 1 // scan data / end of image
		}
		segLen := int(binary.BigEndian.Uint16(raw[off+2 : off+4]))
		if segLen < 2 || off+2+segLen > len(raw) {
			return 1
		}
		seg := raw[off+4 : off+2+segLen]
		if marker == 0xe1 && len(seg) >= 14 && string(seg[:6]) == "Exif\x00\x00" {
			if o := exifOrientation(seg[6:]); o >= 1 && o <= 8 {
				return o
			}
			return 1
		}
		off += 2 + segLen
	}
	return 1
}

// exifOrientation reads Orientation (tag 0x0112) from the IFD0 of a TIFF
// payload (either byte order).
func exifOrientation(tiff []byte) int {
	if len(tiff) < 8 {
		return 1
	}
	var bo binary.ByteOrder
	switch string(tiff[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 1
	}
	if bo.Uint16(tiff[2:4]) != 0x002a {
		return 1
	}
	ifd := int64(bo.Uint32(tiff[4:8]))
	if ifd < 8 || ifd+2 > int64(len(tiff)) {
		return 1
	}
	n := int(bo.Uint16(tiff[ifd : ifd+2]))
	for i := 0; i < n; i++ {
		at := int(ifd) + 2 + i*12
		if at+12 > len(tiff) {
			return 1
		}
		if bo.Uint16(tiff[at:at+2]) != 0x0112 {
			continue
		}
		if bo.Uint16(tiff[at+2:at+4]) != 3 { // SHORT
			return 1
		}
		v := int(bo.Uint16(tiff[at+8 : at+10]))
		if v >= 1 && v <= 8 {
			return v
		}
		return 1
	}
	return 1
}

// orientImage applies an EXIF Orientation (2..8) to decoded pixels (M-8).
func orientImage(src image.Image, orient int) image.Image {
	sb := src.Bounds()
	sw, sh := sb.Dx(), sb.Dy()
	dw, dh := sw, sh
	if orient >= 5 {
		dw, dh = sh, sw
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < sh; y++ {
		for x := 0; x < sw; x++ {
			var dx, dy int
			switch orient {
			case 2:
				dx, dy = sw-1-x, y
			case 3:
				dx, dy = sw-1-x, sh-1-y
			case 4:
				dx, dy = x, sh-1-y
			case 5:
				dx, dy = y, x
			case 6:
				dx, dy = sh-1-y, x
			case 7:
				dx, dy = sh-1-y, sw-1-x
			case 8:
				dx, dy = y, sw-1-x
			default:
				dx, dy = x, y
			}
			dst.Set(dx, dy, src.At(sb.Min.X+x, sb.Min.Y+y))
		}
	}
	return dst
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
		if err := jpeg.Encode(&buf, flattenForJPEG(src), &jpeg.Options{Quality: 85}); err != nil {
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
	if err := jpeg.Encode(&buf, flattenForJPEG(src), &jpeg.Options{Quality: 85}); err != nil {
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
// factual refusal preserving the binary-diagnostic shape without buffering the
// file; vision models get the normalized bytes (resized/re-encoded to the
// caps, WebP passed through) plus the short text header, and a ReadStamp
// recording the admitted file's identity so `write` may replace it without a
// re-read loop (§10). Dimensions are parsed from the stream BEFORE the full
// read (L-1), so a text-only model or a 64 MP decompression bomb is refused
// before any large allocation; spill blobs are written atomically (temp file +
// chmod 0600 + rename).
func readImage(env *Env, f *os.File, abs, shown, mime string, dfi os.FileInfo) Result {
	if dfi.Size() > readImageMaxRawBytes {
		return errorf("%s is an image (%s) over the %d MB raw limit; not shown", shown, mime, readImageMaxRawBytes>>20)
	}
	w, h, dimsOK, memOver := imageStreamDims(f, mime)
	if !env.SupportsVision {
		dim := ""
		if dimsOK {
			dim = fmt.Sprintf(", %dx%d", w, h)
		}
		return errorf("%s is a binary image (%s, %s%s — active model does not accept image inputs); not shown",
			shown, webSize(int(dfi.Size())), mime, dim)
	}
	if !dimsOK && mime != "image/webp" {
		return errorf("%s is an image (%s) whose header could not be decoded; not shown", shown, mime)
	}
	if dimsOK && int64(w)*int64(h) > readImageMaxPixels {
		return errorf("%s is %dx%d (%.1f MP) — over the 64 MP image limit; not shown",
			shown, w, h, float64(w)*float64(h)/1e6)
	}
	if dimsOK && memOver {
		return errorf("%s is %dx%d — decoded image memory exceeds the 256 MB limit; not shown", shown, w, h)
	}
	if mime == "image/webp" {
		// WebP passes through untouched: an unknown header still travels (the
		// image token estimate falls back to 1200), while an over-cap size or
		// an over-4096 px parsed edge is refused cleanly before the full read.
		if dfi.Size() > readImageMaxWireBytes {
			dims := "(" + webSize(int(dfi.Size())) + ") "
			if dimsOK {
				dims = fmt.Sprintf("(%dx%d, %s) ", w, h, webSize(int(dfi.Size())))
			}
			return errorf("%s is a WebP image %sover the 3.5 MB limit — convert to PNG/JPEG or resize under 3.5 MB; not shown",
				shown, dims)
		}
		if dimsOK && max(w, h) > readImageWebPMaxDim {
			return errorf("%s is a WebP image (%dx%d) over the %d px passthrough limit — convert to PNG/JPEG or resize; not shown",
				shown, w, h, readImageWebPMaxDim)
		}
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
	// Re-detect the format from the bytes actually read: the file could have
	// been replaced with another format between the head probe and ReadAll, so
	// the MIME label, the 64 MP / WebP caps and the resize decision must all
	// judge the buffered data (L-2).
	if got := imageMimeOf(raw); got != mime {
		if got == "" {
			return errorf("%s is no longer an image (%s); re-read it", shown, mime)
		}
		mime = got
	}
	w, h, dimsOK, memOver = imageBytesDims(raw, mime)
	if !dimsOK && mime != "image/webp" {
		return errorf("%s is an image (%s) whose header could not be decoded; not shown", shown, mime)
	}
	if dimsOK && int64(w)*int64(h) > readImageMaxPixels {
		return errorf("%s is %dx%d (%.1f MP) — over the 64 MP image limit; not shown",
			shown, w, h, float64(w)*float64(h)/1e6)
	}
	if dimsOK && memOver {
		return errorf("%s is %dx%d — decoded image memory exceeds the 256 MB limit; not shown", shown, w, h)
	}
	if mime == "image/webp" && dimsOK && max(w, h) > readImageWebPMaxDim {
		return errorf("%s is a WebP image (%dx%d) over the %d px passthrough limit — convert to PNG/JPEG or resize; not shown",
			shown, w, h, readImageWebPMaxDim)
	}
	outBytes, outMime, outW, outH := raw, mime, w, h
	downscaled := false
	if mime == "image/webp" {
		if len(raw) > readImageMaxWireBytes {
			dims := "(" + webSize(len(raw)) + ") "
			if dimsOK {
				dims = fmt.Sprintf("(%dx%d, %s) ", w, h, webSize(len(raw)))
			}
			return errorf("%s is a WebP image %sover the 3.5 MB limit — convert to PNG/JPEG or resize under 3.5 MB; not shown",
				shown, dims)
		}
		outW, outH = w, h
	} else if max(w, h) > readImageMaxDim || len(raw) > readImageMaxWireBytes {
		decoded, _, derr := image.Decode(bytes.NewReader(raw))
		if derr != nil {
			return errorf("%s is an image (%s) that could not be decoded: %v; not shown", shown, mime, derr)
		}
		if decoded.Bounds().Empty() {
			return errorf("%s is an image (%s) with an empty frame; not shown", shown, mime)
		}
		if mime == "image/gif" {
			// gif.Decode returns frame 0's descriptor rectangle, which may be a
			// sub-frame of the logical screen (L-9): composite it at its offset
			// onto a w×h canvas before resizing.
			if b := decoded.Bounds(); b.Min.X != 0 || b.Min.Y != 0 || b.Dx() != w || b.Dy() != h {
				canvas := image.NewRGBA(image.Rect(0, 0, w, h))
				draw.Draw(canvas, decoded.Bounds().Intersect(canvas.Bounds()), decoded, decoded.Bounds().Min, draw.Src)
				decoded = canvas
			}
		}
		if mime == "image/jpeg" {
			// Re-encoding drops APP1 EXIF, so apply the Orientation transform to
			// the pixels first (M-8).
			if ori := jpegOrientation(raw); ori >= 2 && ori <= 8 {
				decoded = orientImage(decoded, ori)
				w, h = decoded.Bounds().Dx(), decoded.Bounds().Dy()
			}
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
	} else if img, _, derr := image.Decode(bytes.NewReader(raw)); derr != nil {
		// Passthrough (≤ 1568 px, ≤ 3.5 MiB): a valid header is not a valid
		// body — a truncated or corrupt pixel stream must fail here instead of
		// attaching an undecodable image that 400s every later request.
		return errorf("%s is an image (%s) that could not be decoded: %v; not shown", shown, mime, derr)
	} else if img.Bounds().Empty() {
		return errorf("%s is an image (%s) with an empty frame; not shown", shown, mime)
	}
	sum := sha256.Sum256(outBytes)
	hexSum := hex.EncodeToString(sum[:])
	img := llm.Image{MediaType: outMime, SHA256: hexSum, Width: outW, Height: outH, Bytes: len(outBytes)}
	if env.SpillDir != "" {
		if err := os.MkdirAll(env.SpillDir, 0o700); err != nil {
			return errorf("could not create the spill directory: %v", err)
		}
		path := filepath.Join(env.SpillDir, fmt.Sprintf("%simg-%s%s", env.SpillPrefix, hexSum[:16], imageExt(outMime)))
		if err := writeImageAtomic(path, outBytes); err != nil {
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
	// A successful image read records the admitted file's identity (the raw
	// bytes' size + digest) so write may replace the file without an
	// unsatisfiable "read it first" loop; edit still refuses non-UTF-8 content.
	var stamp *ReadStamp
	if env.Reads != nil {
		rawSum := sha256.Sum256(raw)
		if now, serr := os.Stat(abs); serr == nil && os.SameFile(dfi, now) && now.Size() == int64(len(raw)) {
			env.Reads.RecordStamp(abs, now.ModTime(), int64(len(raw)), rawSum)
			stamp = &ReadStamp{AbsPath: abs, Size: int64(len(raw)), SHA256: rawSum}
		}
	}
	return Result{
		Content:   header,
		Summary:   summary,
		Images:    []llm.Image{img},
		ReadStamp: stamp,
	}
}

// writeImageAtomic writes an image blob via a 0600 temp file in the target
// directory and a rename, so a crash or concurrent reader never sees a
// partial blob. The target is content-addressed; if it already exists with
// identical bytes (Windows refuses rename onto an existing file), it is kept.
func writeImageAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := func() { _ = os.Remove(tmpName) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		cleanup()
		return err
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return err
	}
	if err := os.Rename(tmpName, path); err == nil {
		return nil
	}
	// Rename can fail on Windows while another reader holds the target open.
	// Treat the existing target as an idempotent hit only when it is a regular
	// file whose bytes equal data — a same-size corrupt or foreign blob, or a
	// symlink, must be replaced (L-2).
	if sameImageBlob(path, data) {
		cleanup()
		return nil
	}
	if rerr := os.Remove(path); rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		cleanup()
		return rerr
	}
	if rerr := os.Rename(tmpName, path); rerr != nil {
		cleanup()
		return rerr
	}
	return nil
}

// sameImageBlob reports whether path is an existing regular file (Lstat, so a
// symlink is never followed or kept) whose bytes equal data — the
// writeImageAtomic rename-failure idempotent-hit test (L-2).
func sameImageBlob(path string, data []byte) bool {
	lfi, err := os.Lstat(path)
	if err != nil || !lfi.Mode().IsRegular() || lfi.Size() != int64(len(data)) {
		return false
	}
	// Open and read without ever following a path swapped after Lstat (L-11):
	// verify the descriptor is the same regular inode and bound the read.
	f, err := openRegularFile(path)
	if err != nil {
		return false
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !os.SameFile(lfi, fi) || fi.Size() != int64(len(data)) {
		return false
	}
	old, err := io.ReadAll(io.LimitReader(f, int64(len(data))+1))
	return err == nil && len(old) == len(data) && bytes.Equal(old, data)
}
