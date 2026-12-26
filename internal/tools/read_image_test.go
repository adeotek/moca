package tools

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func solidImage(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{uint8(x), uint8(y), 90, 255})
		}
	}
	return img
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodeGIF(t *testing.T, img image.Image) []byte {
	t.Helper()
	pal := image.NewPaletted(image.Rect(0, 0, img.Bounds().Dx(), img.Bounds().Dy()),
		color.Palette{color.Black, color.White, color.RGBA{90, 120, 200, 255}})
	var b bytes.Buffer
	if err := gif.Encode(&b, pal, nil); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// webpVP8X builds a minimal RIFF/VP8X header that declares w×h; the payload is
// opaque (read passes WebP bytes through without decoding).
func webpVP8X(w, h int, padTo int) []byte {
	size := 30
	if padTo > size {
		size = padTo
	}
	b := make([]byte, size)
	copy(b[0:4], "RIFF")
	binary.LittleEndian.PutUint32(b[4:8], uint32(size-8))
	copy(b[8:12], "WEBP")
	copy(b[12:16], "VP8X")
	binary.LittleEndian.PutUint32(b[16:20], 10)
	put24 := func(dst []byte, v int) {
		dst[0] = byte(v)
		dst[1] = byte(v >> 8)
		dst[2] = byte(v >> 16)
	}
	put24(b[24:27], w-1)
	put24(b[27:30], h-1)
	return b
}

// pngHeaderOnly declares w×h in a valid IHDR without pixel data — enough for
// DecodeConfig to report the dimensions of a decompression bomb.
func pngHeaderOnly(w, h int) []byte {
	var b bytes.Buffer
	b.Write([]byte("\x89PNG\r\n\x1a\n"))
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(h))
	ihdr[8], ihdr[9] = 8, 2
	chunk := append([]byte("IHDR"), ihdr...)
	binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

func TestReadImageVisionAndTextOnly(t *testing.T) {
	type testCase struct {
		name     string
		file     string
		raw      []byte
		wantMime string
		wantW    int
		wantH    int
		resized  bool
	}
	pngSmall := encodePNG(t, solidImage(10, 10))
	large := solidImage(2000, 1000)
	cases := []testCase{
		{"png passthrough", "small.png", pngSmall, "image/png", 10, 10, false},
		{"png resize", "large.png", encodePNG(t, large), "image/png", 1568, 784, true},
		{"jpeg resize", "large.jpg", encodeJPEG(t, large), "image/jpeg", 1568, 784, true},
		{"gif resize", "large.gif", encodeGIF(t, large), "image/png", 1568, 784, true},
		{"webp passthrough", "pic.webp", webpVP8X(800, 600, 30), "image/webp", 800, 600, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			env, root := testEnv(t)
			env.SupportsVision = true
			env.SpillDir = t.TempDir()
			if err := os.WriteFile(filepath.Join(root, tc.file), tc.raw, 0o644); err != nil {
				t.Fatal(err)
			}
			r := run(t, readTool{}, env, map[string]any{"path": tc.file})
			if r.IsError {
				t.Fatalf("read image failed: %s", r.Content)
			}
			if len(r.Images) != 1 {
				t.Fatalf("images = %d, want 1", len(r.Images))
			}
			img := r.Images[0]
			if img.MediaType != tc.wantMime || img.Width != tc.wantW || img.Height != tc.wantH {
				t.Fatalf("image = %+v, want %s %dx%d", img, tc.wantMime, tc.wantW, tc.wantH)
			}
			if img.Bytes <= 0 || img.Bytes > readImageMaxWireBytes || img.SHA256 == "" {
				t.Fatalf("bytes/sha: %+v", img)
			}
			if img.Data != "" || img.Path == "" {
				t.Fatalf("spilled image must carry Path and empty Data: %+v", img)
			}
			fi, err := os.Stat(img.Path)
			if err != nil {
				t.Fatalf("spill file: %v", err)
			}
			if fi.Mode().Perm() != 0o600 || fi.Size() != int64(img.Bytes) {
				t.Fatalf("spill file mode=%v size=%d, want 0600/%d", fi.Mode().Perm(), fi.Size(), img.Bytes)
			}
			if !strings.Contains(r.Content, "[image: "+tc.file+", ") ||
				!strings.Contains(r.Content, tc.wantMime) ||
				!strings.Contains(r.Content, itoa(tc.wantW)+"x"+itoa(tc.wantH)) {
				t.Fatalf("header = %q", r.Content)
			}
			if tc.resized {
				if !strings.Contains(r.Content, "(resized from 2000x1000)") {
					t.Fatalf("resize note missing: %q", r.Content)
				}
			} else if strings.Contains(r.Content, "resized from") {
				t.Fatalf("unexpected resize note: %q", r.Content)
			}
			if !strings.Contains(r.Summary, "×"+itoa(tc.wantH)) {
				t.Fatalf("summary = %q", r.Summary)
			}
			if !env.Reads.Has(filepath.Join(root, tc.file)) {
				t.Fatal("a successful image read must record the admitted file's ReadTracker stamp")
			}
			if r.ReadStamp == nil || r.ReadStamp.AbsPath != filepath.Join(root, tc.file) || r.ReadStamp.Size != int64(len(tc.raw)) {
				t.Fatalf("image read must return the raw file's ReadStamp: %+v", r.ReadStamp)
			}
			if err := env.Reads.Check(filepath.Join(root, tc.file)); err != nil {
				t.Fatalf("recorded image stamp must verify unchanged on disk: %v", err)
			}
			if ents, err := os.ReadDir(env.SpillDir); err != nil || len(ents) == 0 {
				t.Fatalf("spill dir unreadable/empty: %v", err)
			} else {
				for _, de := range ents {
					if strings.Contains(de.Name(), ".tmp-") {
						t.Fatalf("atomic spill left a temp file behind: %s", de.Name())
					}
				}
			}
		})
	}

	// Hand-built environments without a SpillDir carry inline base64.
	t.Run("inline base64", func(t *testing.T) {
		env, root := testEnv(t)
		env.SupportsVision = true
		env.SpillDir = ""
		os.WriteFile(filepath.Join(root, "inline.png"), pngSmall, 0o644)
		r := run(t, readTool{}, env, map[string]any{"path": "inline.png"})
		if r.IsError || len(r.Images) != 1 {
			t.Fatalf("inline image read: %+v", r)
		}
		img := r.Images[0]
		if img.Path != "" || img.Data == "" {
			t.Fatalf("inline image must carry Data and no Path: %+v", img)
		}
		raw, err := base64.StdEncoding.DecodeString(img.Data)
		if err != nil || len(raw) != img.Bytes || len(raw) != len(pngSmall) {
			t.Fatalf("inline base64: err=%v len=%d bytes=%d raw=%d", err, len(raw), img.Bytes, len(pngSmall))
		}
	})

	// A 64 MP declaration is refused before any pixel decode.
	t.Run("64MP bomb", func(t *testing.T) {
		env, root := testEnv(t)
		env.SupportsVision = true
		env.SpillDir = t.TempDir()
		os.WriteFile(filepath.Join(root, "bomb.png"), pngHeaderOnly(9000, 8000), 0o644)
		r := run(t, readTool{}, env, map[string]any{"path": "bomb.png"})
		if !r.IsError || !strings.Contains(r.Content, "64 MP") || len(r.Images) != 0 {
			t.Fatalf("bomb must refuse before decode: %+v", r)
		}
	})

	// Oversized WebP is refused cleanly; text-only models refuse any image
	// preserving the binary diagnostic shape.
	t.Run("webp over cap", func(t *testing.T) {
		env, root := testEnv(t)
		env.SupportsVision = true
		env.SpillDir = t.TempDir()
		big := webpVP8X(800, 600, readImageMaxWireBytes+128)
		os.WriteFile(filepath.Join(root, "big.webp"), big, 0o644)
		r := run(t, readTool{}, env, map[string]any{"path": "big.webp"})
		if !r.IsError || !strings.Contains(r.Content, "3.5 MB") || len(r.Images) != 0 {
			t.Fatalf("oversized webp: %+v", r)
		}
	})
	t.Run("webp unknown header passes through", func(t *testing.T) {
		env, root := testEnv(t)
		env.SupportsVision = true
		env.SpillDir = t.TempDir()
		// RIFF/WEBP magic with no decodable chunk: passthrough at unknown dims.
		raw := append([]byte("RIFF\x10\x00\x00\x00WEBP"), make([]byte, 8)...)
		os.WriteFile(filepath.Join(root, "bare.webp"), raw, 0o644)
		r := run(t, readTool{}, env, map[string]any{"path": "bare.webp"})
		if r.IsError || len(r.Images) != 1 || r.Images[0].MediaType != "image/webp" || r.Images[0].Width != 0 {
			t.Fatalf("bare webp passthrough: %+v", r)
		}
		if !strings.Contains(r.Content, ", image/webp,") {
			t.Fatalf("bare webp header = %q", r.Content)
		}
	})
	t.Run("read then write allowed", func(t *testing.T) {
		env, root := testEnv(t)
		env.SupportsVision = true
		env.SpillDir = t.TempDir()
		os.WriteFile(filepath.Join(root, "pic.png"), pngSmall, 0o644)
		if r := run(t, readTool{}, env, map[string]any{"path": "pic.png"}); r.IsError {
			t.Fatalf("image read: %+v", r)
		}
		// A successful image read satisfies the read-before-write guard, so
		// replacing the image with text does not loop "read it first".
		if r := run(t, writeTool{}, env, map[string]any{"path": "pic.png", "content": "replaced\n"}); r.IsError {
			t.Fatalf("write after a successful image read was refused: %+v", r)
		}
	})
	t.Run("truncated body refused", func(t *testing.T) {
		env, root := testEnv(t)
		env.SupportsVision = true
		env.SpillDir = t.TempDir()
		raw := encodePNG(t, solidImage(64, 64))
		os.WriteFile(filepath.Join(root, "cut.png"), raw[:33], 0o644) // signature + IHDR only
		r := run(t, readTool{}, env, map[string]any{"path": "cut.png"})
		if !r.IsError || !strings.Contains(r.Content, "could not be decoded") || len(r.Images) != 0 {
			t.Fatalf("header-only PNG must be refused at the body decode: %+v", r)
		}
	})
	t.Run("text-only refusal", func(t *testing.T) {
		env, root := testEnv(t)
		env.SupportsVision = false
		os.WriteFile(filepath.Join(root, "shot.png"), pngSmall, 0o644)
		r := run(t, readTool{}, env, map[string]any{"path": "shot.png"})
		if !r.IsError || len(r.Images) != 0 ||
			!strings.Contains(r.Content, "binary image") ||
			!strings.Contains(r.Content, "image/png") ||
			!strings.Contains(r.Content, "does not accept image inputs") ||
			!strings.Contains(r.Content, "10x10") {
			t.Fatalf("text-only refusal: %+v", r)
		}
	})
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// L-1: a text-only refusal uses the streamed header and file size, never
// buffering a multi-megabyte image body just to format the error.
func TestReadImageTextOnlyRefusalAvoidsFullRead(t *testing.T) {
	env, root := testEnv(t)
	env.SupportsVision = false
	raw := append(pngHeaderOnly(1600, 1200), make([]byte, 5<<20)...)
	if err := os.WriteFile(filepath.Join(root, "huge.png"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, readTool{}, env, map[string]any{"path": "huge.png"})
	if !r.IsError || !strings.Contains(r.Content, "binary image") ||
		!strings.Contains(r.Content, "1600x1200") || !strings.Contains(r.Content, "5.0 MB") {
		t.Fatalf("text-only huge refusal = %+v", r)
	}
	if len(r.Images) != 0 {
		t.Fatal("text-only refusal must not attach images")
	}
}

// writeImageAtomic replaces an existing content-addressed blob cleanly and
// leaves no temp file behind.
func TestWriteImageAtomicReplacesAndCleansUp(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "img-test.png")
	data := []byte("first-bytes")
	if err := writeImageAtomic(p, data); err != nil {
		t.Fatal(err)
	}
	if err := writeImageAtomic(p, data); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(p)
	if err != nil || fi.Size() != int64(len(data)) || fi.Mode().Perm() != 0o600 {
		t.Fatalf("blob = %v, %v", fi, err)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("atomic write left temp files: %v", ents)
	}
}

// L-2: the writeImageAtomic rename-failure fallback only treats an existing
// regular file with identical bytes as an idempotent hit; a same-size corrupt
// blob or a symlink is replaced instead of silently kept.
func TestWriteImageAtomicFallbackKeepsOnlyIdenticalBlobs(t *testing.T) {
	dir := t.TempDir()
	data := []byte("12345678")
	p := filepath.Join(dir, "blob.png")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if !sameImageBlob(p, data) {
		t.Fatal("identical regular blob must be an idempotent hit")
	}
	corrupt := []byte("87654321") // same size, different bytes
	if err := os.WriteFile(p, corrupt, 0o600); err != nil {
		t.Fatal(err)
	}
	if sameImageBlob(p, data) {
		t.Fatal("same-size corrupt blob must not be kept")
	}
	link := filepath.Join(dir, "link.png")
	if err := os.WriteFile(link, data, 0o600); err != nil {
		t.Fatal(err)
	}
	sym := filepath.Join(dir, "sym.png")
	if err := os.Symlink(link, sym); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if sameImageBlob(sym, data) {
		t.Fatal("a symlink must never count as the content-addressed regular file")
	}
}

// L-2: readImage re-derives the dimensions from the bytes actually read, so an
// over-cap WebP whose VP8X header sits past the 64 KiB stream probe is still
// refused (the header probe cannot see it).
func TestReadImageRechecksBufferedDims(t *testing.T) {
	env, root := testEnv(t)
	env.SupportsVision = true
	env.SpillDir = t.TempDir()
	raw := webpFarVP8X(5000, 40)
	if err := os.WriteFile(filepath.Join(root, "far.webp"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, readTool{}, env, map[string]any{"path": "far.webp"})
	if !r.IsError || !strings.Contains(r.Content, "over the 4096 px passthrough limit") {
		t.Fatalf("far-header WebP with 5000 px must be refused after the buffered recheck: %+v", r)
	}
	raw2 := webpFarVP8X(800, 600)
	if err := os.WriteFile(filepath.Join(root, "ok.webp"), raw2, 0o644); err != nil {
		t.Fatal(err)
	}
	r = run(t, readTool{}, env, map[string]any{"path": "ok.webp"})
	if r.IsError || len(r.Images) != 1 || r.Images[0].Width != 800 || r.Images[0].Height != 600 {
		t.Fatalf("far-header WebP under the cap must report the buffered dims: %+v", r)
	}
}

// webpFarVP8X puts a >64 KiB JUNK chunk before the VP8X header: the stream
// probe (a 64 KiB prefix) cannot see the dimensions, while the post-read
// full-buffer recheck can (L-2).
func webpFarVP8X(w, h int) []byte {
	junk := 70_000
	vp8x := webpVP8X(w, h, 30)
	var b bytes.Buffer
	b.WriteString("RIFF")
	binary.Write(&b, binary.LittleEndian, uint32(0)) // patched below
	b.WriteString("WEBP")
	b.WriteString("JUNK")
	binary.Write(&b, binary.LittleEndian, uint32(junk))
	b.Write(make([]byte, junk))
	b.Write(vp8x[12:]) // VP8X chunk onwards
	raw := b.Bytes()
	binary.LittleEndian.PutUint32(raw[4:8], uint32(len(raw)-8))
	return raw
}

func pngHeaderOnlyWith(w, h int, depth, colorType byte) []byte {
	var b bytes.Buffer
	b.Write([]byte("\x89PNG\r\n\x1a\n"))
	ihdr := make([]byte, 13)
	binary.BigEndian.PutUint32(ihdr[0:4], uint32(w))
	binary.BigEndian.PutUint32(ihdr[4:8], uint32(h))
	ihdr[8], ihdr[9] = depth, colorType
	chunk := append([]byte("IHDR"), ihdr...)
	binary.Write(&b, binary.BigEndian, uint32(13))
	b.Write(chunk)
	binary.Write(&b, binary.BigEndian, crc32.ChecksumIEEE(chunk))
	return b.Bytes()
}

// M-9: a 16-bit PNG under the 64 MP pixel cap still decodes to 8 bytes per
// pixel, so 36 MP (288 MB) must be refused on decoded memory before decoding.
// The estimate must cover every Go decoder allocation: 16-bit RGB and
// gray+alpha both decode to 8-byte images, not their on-disk channel count.
func TestReadImageDecodedMemoryCap(t *testing.T) {
	env, root := testEnv(t)
	env.SupportsVision = true
	env.SpillDir = t.TempDir()
	raw := pngHeaderOnlyWith(6000, 6000, 16, 6)
	if err := os.WriteFile(filepath.Join(root, "deep.png"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, readTool{}, env, map[string]any{"path": "deep.png"})
	if !r.IsError || !strings.Contains(r.Content, "decoded image memory exceeds") {
		t.Fatalf("16-bit 36 MP PNG must be refused on decoded memory: %+v", r)
	}
	if w, h, ok, over := imageBytesDims(raw, "image/png"); !ok || w != 6000 || h != 6000 || !over {
		t.Fatalf("imageBytesDims = %d %d ok=%v over=%v", w, h, ok, over)
	}
	if _, _, ok, over := imageBytesDims(pngHeaderOnlyWith(1000, 1000, 8, 2), "image/png"); !ok || over {
		t.Fatalf("8-bit RGB 1000 px must stay under the decoded cap (ok=%v over=%v)", ok, over)
	}
	for _, tc := range []struct {
		name string
		raw  []byte
		over bool
	}{
		{"16-bit RGB 42 MP", pngHeaderOnlyWith(7000, 6000, 16, 2), true},
		{"16-bit gray+alpha 42 MP", pngHeaderOnlyWith(7000, 6000, 16, 4), true},
		{"8-bit RGB 42 MP", pngHeaderOnlyWith(7000, 6000, 8, 2), false},
		{"8-bit gray 42 MP", pngHeaderOnlyWith(7000, 6000, 8, 0), false},
	} {
		if _, _, ok, over := imageBytesDims(tc.raw, "image/png"); !ok || over != tc.over {
			t.Errorf("%s: imageBytesDims ok=%v over=%v, want over=%v", tc.name, ok, over, tc.over)
		}
	}
	rawRGB := pngHeaderOnlyWith(7000, 6000, 16, 2)
	if err := os.WriteFile(filepath.Join(root, "deep-rgb.png"), rawRGB, 0o644); err != nil {
		t.Fatal(err)
	}
	if r := run(t, readTool{}, env, map[string]any{"path": "deep-rgb.png"}); !r.IsError || !strings.Contains(r.Content, "decoded image memory exceeds") {
		t.Fatalf("16-bit RGB 42 MP PNG must be refused on decoded memory: %+v", r)
	}
}

// M-6: transparent pixels composited into JPEG output turn white, never black.
func TestEncodeImageFlattensAlphaForJPEG(t *testing.T) {
	transparent := image.NewNRGBA(image.Rect(0, 0, 4, 4))
	out, mime, err := encodeImageBytes(transparent, true)
	if err != nil || mime != "image/jpeg" {
		t.Fatalf("encode = %q %v", mime, err)
	}
	img, err := jpeg.Decode(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	rr, gg, bb, _ := img.At(0, 0).RGBA()
	if rr < 0xC000 || gg < 0xC000 || bb < 0xC000 {
		t.Fatalf("transparent pixel encoded as %04x/%04x/%04x, want near-white", rr, gg, bb)
	}
}

// M-8: EXIF Orientation is parsed and applied to re-encoded JPEG pixels.
func TestJPEGOrientationAndEXIFTransform(t *testing.T) {
	app1 := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x01\x00\x12\x01\x03\x00\x01\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00\x00")
	raw := []byte{0xff, 0xd8, 0xff, 0xe1}
	raw = binary.BigEndian.AppendUint16(raw, uint16(len(app1)+2))
	raw = append(raw, app1...)
	raw = append(raw, 0xff, 0xd9)
	if got := jpegOrientation(raw); got != 6 {
		t.Fatalf("orientation = %d, want 6", got)
	}
	if got := jpegOrientation([]byte{0xff, 0xd8, 0xff, 0xd9}); got != 1 {
		t.Fatalf("absent EXIF orientation = %d, want 1", got)
	}
	if got := imageBytesPerPixel("image/jpeg", raw); got != 8 {
		t.Fatalf("oriented JPEG decoded estimate = %d B/px, want 8 (decode + orientation copy)", got)
	}
	if got := imageBytesPerPixel("image/jpeg", []byte{0xff, 0xd8, 0xff, 0xd9}); got != 4 {
		t.Fatalf("unoriented JPEG decoded estimate = %d B/px, want 4", got)
	}
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.Set(0, 0, color.RGBA{255, 0, 0, 255})
	src.Set(1, 0, color.RGBA{0, 0, 255, 255})
	dst := orientImage(src, 6) // 90° CW: 2x1 becomes 1x2, red on top, blue below
	if dst.Bounds().Dx() != 1 || dst.Bounds().Dy() != 2 {
		t.Fatalf("oriented dims = %dx%d, want 1x2", dst.Bounds().Dx(), dst.Bounds().Dy())
	}
	if r, _, b, _ := dst.At(0, 0).RGBA(); r < 0xC000 || b > 0x4000 {
		t.Fatalf("top pixel = r %04x b %04x, want red", r, b)
	}
	if r, _, b, _ := dst.At(0, 1).RGBA(); b < 0xC000 || r > 0x4000 {
		t.Fatalf("bottom pixel = r %04x b %04x, want blue", r, b)
	}
}

// L-9: a GIF whose frame 0 is a sub-rectangle of the logical screen is
// composited onto the full screen before resizing (the offset survives).
func TestReadImageGIFSubframeComposited(t *testing.T) {
	env, root := testEnv(t)
	env.SupportsVision = true
	env.SpillDir = t.TempDir()
	pal := color.Palette{color.RGBA{255, 0, 0, 255}, color.White}
	frame := image.NewPaletted(image.Rect(100, 0, 300, 20), pal)
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, &gif.GIF{
		Image: []*image.Paletted{frame}, Delay: []int{0},
		Config: image.Config{ColorModel: pal, Width: 2000, Height: 20},
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub.gif"), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	r := run(t, readTool{}, env, map[string]any{"path": "sub.gif"})
	if r.IsError || len(r.Images) != 1 {
		t.Fatalf("sub-frame GIF read: %+v", r)
	}
	img := r.Images[0]
	if img.Width != 1568 || img.Height < 5 {
		t.Fatalf("resized dims = %dx%d", img.Width, img.Height)
	}
	data, err := os.ReadFile(img.Path)
	if err != nil {
		t.Fatal(err)
	}
	dec, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, a := dec.At(0, dec.Bounds().Dy()/2).RGBA(); a != 0 {
		t.Fatalf("left margin alpha = %d, want transparent (frame offset lost)", a)
	}
	if rr, _, _, _ := dec.At(dec.Bounds().Dx()/10, dec.Bounds().Dy()/2).RGBA(); rr < 0xC000 {
		t.Fatalf("frame red = %04x, want red", rr)
	}
}

// L-11: sameImageBlob never follows a symlink and rejects changed bytes.
func TestSameImageBlobRejectsSymlinkAndDifference(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "real.bin")
	data := []byte("abc123")
	if err := os.WriteFile(p, data, 0o600); err != nil {
		t.Fatal(err)
	}
	if !sameImageBlob(p, data) {
		t.Fatal("identical regular file must match")
	}
	if sameImageBlob(p, []byte("abc124")) {
		t.Fatal("different bytes must not match")
	}
	link := filepath.Join(dir, "link.bin")
	if err := os.Symlink(p, link); err != nil {
		t.Skipf("symlink unsupported: %v", err)
	}
	if sameImageBlob(link, data) {
		t.Fatal("symlink must be rejected even when its target matches")
	}
}

// M-5: a zero-length WebP chunk is skipped (not treated as a corrupt break),
// so a later valid VP8X header is still found.
func TestWebpDimsSkipsZeroLengthChunk(t *testing.T) {
	var b []byte
	b = append(b, "RIFF"...)
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = append(b, "WEBP"...)
	b = append(b, "VP8X"...)
	b = binary.LittleEndian.AppendUint32(b, 0)
	b = append(b, webpVP8X(20, 10, 30)[12:]...)
	binary.LittleEndian.PutUint32(b[4:8], uint32(len(b)-8))
	if w, h, ok := webpDims(b); !ok || w != 20 || h != 10 {
		t.Fatalf("webpDims = %v %dx%d, want 20x10", ok, w, h)
	}
}
