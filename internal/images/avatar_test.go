package images

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"math/rand"
	"strings"
	"testing"
)

// ---- helpers ----

// grid builds an image from rows of letters, each letter a distinct color.
func grid(rows ...string) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, len(rows[0]), len(rows)))
	for y, row := range rows {
		for x, ch := range row {
			img.Set(x, y, letterColor(byte(ch)))
		}
	}
	return img
}

func letterColor(ch byte) color.NRGBA {
	return color.NRGBA{R: ch * 37, G: ch * 91, B: ch * 13, A: 255}
}

// letters reads an image back into rows of letters (the inverse of grid).
func letters(img image.Image) []string {
	b := img.Bounds()
	var rows []string
	for y := b.Min.Y; y < b.Max.Y; y++ {
		var sb strings.Builder
		for x := b.Min.X; x < b.Max.X; x++ {
			c := color.NRGBAModel.Convert(img.At(x, y)).(color.NRGBA)
			found := byte('?')
			for ch := byte('A'); ch <= 'Z'; ch++ {
				if letterColor(ch) == c {
					found = ch
					break
				}
			}
			sb.WriteByte(found)
		}
		rows = append(rows, sb.String())
	}
	return rows
}

func equalRows(a, b []string) bool { return strings.Join(a, "/") == strings.Join(b, "/") }

// exifSegment builds a JPEG APP1 segment holding an orientation tag. extra is appended inside
// the segment (to stand in for GPS data and the like).
func exifSegment(orientation int, bigEndian bool, extra string) []byte {
	var bo binary.ByteOrder = binary.LittleEndian
	mark := "II"
	if bigEndian {
		bo, mark = binary.BigEndian, "MM"
	}
	var tiff bytes.Buffer
	tiff.WriteString(mark)
	_ = binary.Write(&tiff, bo, uint16(42))
	_ = binary.Write(&tiff, bo, uint32(8)) // IFD0 right after the header
	_ = binary.Write(&tiff, bo, uint16(1)) // one entry
	_ = binary.Write(&tiff, bo, uint16(0x0112))
	_ = binary.Write(&tiff, bo, uint16(3)) // SHORT
	_ = binary.Write(&tiff, bo, uint32(1))
	_ = binary.Write(&tiff, bo, uint16(orientation))
	_ = binary.Write(&tiff, bo, uint16(0)) // value padding
	_ = binary.Write(&tiff, bo, uint32(0)) // no next IFD
	tiff.WriteString(extra)

	payload := append([]byte("Exif\x00\x00"), tiff.Bytes()...)
	seg := []byte{0xFF, 0xE1}
	seg = binary.BigEndian.AppendUint16(seg, uint16(len(payload)+2))
	return append(seg, payload...)
}

// withEXIF inserts an EXIF segment right after the JPEG start marker.
func withEXIF(jpg []byte, orientation int, bigEndian bool, extra string) []byte {
	seg := exifSegment(orientation, bigEndian, extra)
	out := append([]byte{}, jpg[:2]...)
	out = append(out, seg...)
	return append(out, jpg[2:]...)
}

func encodeJPEG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func encodePNG(t *testing.T, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func fill(img *image.NRGBA, r image.Rectangle, c color.NRGBA) {
	for y := r.Min.Y; y < r.Max.Y; y++ {
		for x := r.Min.X; x < r.Max.X; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
}

// near reports whether a color is close to want (JPEG is lossy).
func near(c color.Color, want color.NRGBA) bool {
	g := color.NRGBAModel.Convert(c).(color.NRGBA)
	d := func(a, b uint8) int {
		if a > b {
			return int(a - b)
		}
		return int(b - a)
	}
	return d(g.R, want.R) < 40 && d(g.G, want.G) < 40 && d(g.B, want.B) < 40
}

var (
	red   = color.NRGBA{R: 220, G: 30, B: 30, A: 255}
	green = color.NRGBA{R: 30, G: 200, B: 30, A: 255}
	blue  = color.NRGBA{R: 30, G: 30, B: 220, A: 255}
)

// ---- orientation ----

func TestApplyOrientation(t *testing.T) {
	src := grid("ABC", "DEF")
	for o, want := range map[int][]string{
		1: {"ABC", "DEF"},
		2: {"CBA", "FED"},     // mirrored horizontally
		3: {"FED", "CBA"},     // rotated 180
		4: {"DEF", "ABC"},     // mirrored vertically
		5: {"AD", "BE", "CF"}, // transposed
		6: {"DA", "EB", "FC"}, // rotated 90 clockwise
		7: {"FC", "EB", "DA"}, // transversed
		8: {"CF", "BE", "AD"}, // rotated 90 counter-clockwise
		0: {"ABC", "DEF"},     // out-of-range values leave the image alone
		9: {"ABC", "DEF"},
	} {
		if got := letters(applyOrientation(src, o)); !equalRows(got, want) {
			t.Errorf("orientation %d: got %v, want %v", o, got, want)
		}
	}
}

func TestApplyOrientationHonoursNonZeroBounds(t *testing.T) {
	// Sub-images (e.g. from a decoder) may not start at 0,0.
	full := grid("XXXX", "XABX", "XCDX", "XXXX")
	sub := full.SubImage(image.Rect(1, 1, 3, 3))
	if got := letters(applyOrientation(sub, 6)); !equalRows(got, []string{"CA", "DB"}) {
		t.Errorf("got %v", got)
	}
}

func TestExifOrientationParsing(t *testing.T) {
	base := encodeJPEG(t, grid("AB", "CD"))
	for o := 1; o <= 8; o++ {
		for _, big := range []bool{false, true} {
			if got := exifOrientation(withEXIF(base, o, big, "")); got != o {
				t.Errorf("orientation %d (bigEndian=%v): got %d", o, big, got)
			}
		}
	}
	// No EXIF, not a JPEG, or out-of-range values all mean "upright".
	for name, data := range map[string][]byte{
		"plain jpeg":   base,
		"empty":        nil,
		"png":          encodePNG(t, grid("AB")),
		"zero value":   withEXIF(base, 0, false, ""),
		"nine":         withEXIF(base, 9, false, ""),
		"only marker":  {0xFF, 0xD8},
		"truncated":    withEXIF(base, 6, false, "")[:14],
		"lying length": append([]byte{0xFF, 0xD8, 0xFF, 0xE1, 0xFF, 0xFF}, make([]byte, 20)...),
	} {
		if got := exifOrientation(data); got != 1 {
			t.Errorf("%s: got %d, want 1", name, got)
		}
	}
}

func TestExifParserNeverPanicsOnGarbage(t *testing.T) {
	// Hostile input must not crash the server. Mutate valid EXIF data and feed random bytes.
	rng := rand.New(rand.NewSource(1))
	valid := withEXIF(encodeJPEG(t, grid("AB", "CD")), 6, false, "extra data here")
	for i := 0; i < 5000; i++ {
		d := append([]byte{}, valid...)
		for k := 0; k < 1+rng.Intn(6); k++ {
			d[rng.Intn(len(d))] = byte(rng.Intn(256))
		}
		if rng.Intn(3) == 0 {
			d = d[:rng.Intn(len(d))]
		}
		_ = exifOrientation(d) // only checking that it returns
	}
	for i := 0; i < 2000; i++ {
		d := make([]byte, rng.Intn(200))
		rng.Read(d)
		if len(d) > 2 && rng.Intn(2) == 0 {
			d[0], d[1] = 0xFF, 0xD8
		}
		_ = exifOrientation(d)
	}
}

// ---- processing ----

func decode(t *testing.T, data []byte) image.Image {
	t.Helper()
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("output is not a valid image: %v", err)
	}
	return img
}

func TestProcessAvatarCropsToACenteredSquare(t *testing.T) {
	// 600x300: left third red, middle third green, right third blue. The centered 300x300
	// square keeps a sliver of red and blue at the sides and mostly green in the middle.
	src := image.NewNRGBA(image.Rect(0, 0, 600, 300))
	fill(src, image.Rect(0, 0, 200, 300), red)
	fill(src, image.Rect(200, 0, 400, 300), green)
	fill(src, image.Rect(400, 0, 600, 300), blue)

	out, err := ProcessAvatar(bytes.NewReader(encodePNG(t, src)))
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, out)
	if b := img.Bounds(); b.Dx() != AvatarSize || b.Dy() != AvatarSize {
		t.Fatalf("avatar should be %dx%d, got %dx%d", AvatarSize, AvatarSize, b.Dx(), b.Dy())
	}
	if !near(img.At(128, 128), green) || !near(img.At(5, 128), red) || !near(img.At(250, 128), blue) {
		t.Errorf("not a centered crop: left=%v centre=%v right=%v", img.At(5, 128), img.At(128, 128), img.At(250, 128))
	}
	if !bytes.HasPrefix(out, []byte{0xFF, 0xD8}) {
		t.Error("an opaque image should come out as a JPEG")
	}
}

func TestProcessAvatarNeverUpscales(t *testing.T) {
	out, err := ProcessAvatar(bytes.NewReader(encodePNG(t, image.NewNRGBA(image.Rect(0, 0, 40, 30)))))
	if err != nil {
		t.Fatal(err)
	}
	if b := decode(t, out).Bounds(); b.Dx() != 30 || b.Dy() != 30 {
		t.Errorf("a 40x30 image should become 30x30, got %dx%d", b.Dx(), b.Dy())
	}
}

func TestProcessAvatarKeepsTransparency(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 64, 64))
	fill(src, image.Rect(16, 16, 48, 48), red) // opaque square, transparent surround
	out, err := ProcessAvatar(bytes.NewReader(encodePNG(t, src)))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(out, []byte("\x89PNG")) {
		t.Fatal("a transparent image should stay a PNG")
	}
	img := decode(t, out)
	if _, _, _, a := img.At(1, 1).RGBA(); a != 0 {
		t.Errorf("transparent corner became opaque (alpha %d)", a)
	}
	if _, _, _, a := img.At(32, 32).RGBA(); a == 0 {
		t.Error("opaque centre became transparent")
	}
}

func TestProcessAvatarAppliesEXIFRotation(t *testing.T) {
	// A phone photo stored 80x40 with orientation 6 (rotate 90 CW) is really a portrait.
	// Left half red, right half blue; after rotating, red must be on top and blue below.
	src := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	fill(src, image.Rect(0, 0, 40, 40), red)
	fill(src, image.Rect(40, 0, 80, 40), blue)
	out, err := ProcessAvatar(bytes.NewReader(withEXIF(encodeJPEG(t, src), 6, false, "")))
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, out)
	b := img.Bounds()
	if b.Dx() != b.Dy() {
		t.Fatalf("not square: %v", b)
	}
	if !near(img.At(b.Dx()/2, b.Dy()/5), red) || !near(img.At(b.Dx()/2, b.Dy()*4/5), blue) {
		t.Errorf("rotation not applied: top=%v bottom=%v", img.At(b.Dx()/2, b.Dy()/5), img.At(b.Dx()/2, b.Dy()*4/5))
	}
}

func TestProcessAvatarStripsMetadata(t *testing.T) {
	secret := "GPSLatitude=40.7128 GPSLongitude=-74.0060 Make=Acme Camera"
	in := withEXIF(encodeJPEG(t, grid("AB", "CD")), 1, false, secret)
	if !bytes.Contains(in, []byte("GPSLatitude")) {
		t.Fatal("test setup: the input should contain location data")
	}
	out, err := ProcessAvatar(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"GPS", "Exif", "Acme", "40.7128", "74.0060"} {
		if bytes.Contains(out, []byte(leak)) {
			t.Errorf("output still contains %q: metadata was not stripped", leak)
		}
	}
}

func TestProcessAvatarAcceptsGIF(t *testing.T) {
	var b bytes.Buffer
	p := image.NewPaletted(image.Rect(0, 0, 20, 20), color.Palette{color.White, color.Black})
	if err := gif.Encode(&b, p, nil); err != nil {
		t.Fatal(err)
	}
	out, err := ProcessAvatar(&b)
	if err != nil {
		t.Fatal(err)
	}
	if bb := decode(t, out).Bounds(); bb.Dx() != 20 {
		t.Errorf("got %v", bb)
	}
}

// pngHeader builds just a PNG signature and IHDR claiming the given size: enough for
// image.DecodeConfig, with no pixel data. A tiny file that would expand to gigabytes.
func pngHeader(w, h uint32) []byte {
	var ihdr bytes.Buffer
	_ = binary.Write(&ihdr, binary.BigEndian, w)
	_ = binary.Write(&ihdr, binary.BigEndian, h)
	ihdr.Write([]byte{8, 2, 0, 0, 0}) // 8-bit RGB
	chunk := func(kind string, data []byte) []byte {
		var c bytes.Buffer
		_ = binary.Write(&c, binary.BigEndian, uint32(len(data)))
		body := append([]byte(kind), data...)
		c.Write(body)
		_ = binary.Write(&c, binary.BigEndian, crc32.ChecksumIEEE(body))
		return c.Bytes()
	}
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, chunk("IHDR", ihdr.Bytes())...)
	return append(out, chunk("IEND", nil)...)
}

func TestProcessAvatarRejectsBadInput(t *testing.T) {
	good := encodePNG(t, grid("AB", "CD"))
	for _, tc := range []struct {
		name string
		data []byte
		want error
	}{
		{"html", []byte("<html><script>alert(1)</script></html>"), ErrNotImage},
		{"svg", []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), ErrNotImage},
		{"text", []byte("hello"), ErrNotImage},
		{"empty", nil, ErrNotImage},
		{"png signature then garbage", append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 64)...), ErrNotImage},
		{"truncated png", good[:len(good)/2], ErrNotImage},
		{"pixel bomb 100000x100000", pngHeader(100000, 100000), ErrDimensions},
		{"pixel bomb 65535x65535", pngHeader(65535, 65535), ErrDimensions},
		{"oversized upload", append(append([]byte{}, good...), make([]byte, MaxBytes)...), ErrTooLarge},
	} {
		if _, err := ProcessAvatar(bytes.NewReader(tc.data)); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, err, tc.want)
		}
	}
	// Just under the pixel limit is accepted as far as the size check goes.
	if _, err := ProcessAvatar(bytes.NewReader(pngHeader(7000, 7000))); errors.Is(err, ErrDimensions) {
		t.Error("49 megapixels should pass the dimension check")
	}
}

func TestProcessAvatarOutputIsStorable(t *testing.T) {
	// The processed bytes must be accepted by the image store, which sniffs content.
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	out, err := ProcessAvatar(bytes.NewReader(encodePNG(t, grid("AB", "CD"))))
	if err != nil {
		t.Fatal(err)
	}
	name, err := s.Save(bytes.NewReader(out))
	if err != nil || !ValidName(name) {
		t.Fatalf("store rejected the avatar: %q %v", name, err)
	}
}

func TestProcessCoverKeepsAspectRatioAndNeverUpscales(t *testing.T) {
	for _, tc := range []struct{ inW, inH, wantW, wantH int }{
		{3000, 1500, 1200, 600},  // wide, scaled down
		{1500, 3000, 600, 1200},  // tall, scaled down
		{2400, 2400, 1200, 1200}, // square
		{500, 750, 500, 750},     // already small: unchanged size
		{1, 1, 1, 1},
	} {
		out, err := ProcessCover(bytes.NewReader(encodePNG(t, image.NewNRGBA(image.Rect(0, 0, tc.inW, tc.inH)))))
		if err != nil {
			t.Fatalf("%dx%d: %v", tc.inW, tc.inH, err)
		}
		if b := decode(t, out).Bounds(); b.Dx() != tc.wantW || b.Dy() != tc.wantH {
			t.Errorf("%dx%d: got %dx%d, want %dx%d", tc.inW, tc.inH, b.Dx(), b.Dy(), tc.wantW, tc.wantH)
		}
	}
}

func TestProcessCoverStripsMetadataAndAppliesRotation(t *testing.T) {
	// A landscape-stored photo with orientation 6 is really a portrait; location data is dropped.
	src := image.NewNRGBA(image.Rect(0, 0, 80, 40))
	fill(src, image.Rect(0, 0, 40, 40), red)
	fill(src, image.Rect(40, 0, 80, 40), blue)
	in := withEXIF(encodeJPEG(t, src), 6, false, "GPSLatitude=40.7128 Make=Acme")
	out, err := ProcessCover(bytes.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"GPS", "Exif", "Acme"} {
		if bytes.Contains(out, []byte(leak)) {
			t.Errorf("output still contains %q", leak)
		}
	}
	img := decode(t, out)
	if b := img.Bounds(); b.Dx() != 40 || b.Dy() != 80 { // rotated to portrait, not cropped
		t.Fatalf("want 40x80 portrait, got %v", b)
	}
	if !near(img.At(20, 10), red) || !near(img.At(20, 70), blue) {
		t.Errorf("rotation not applied: top=%v bottom=%v", img.At(20, 10), img.At(20, 70))
	}
}

func TestProcessCoverRejectsBadInput(t *testing.T) {
	for name, data := range map[string][]byte{
		"html": []byte("<html><script>alert(1)</script></html>"),
		"svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`),
		"bomb": pngHeader(100000, 100000),
	} {
		_, err := ProcessCover(bytes.NewReader(data))
		if err == nil {
			t.Errorf("%s should be rejected", name)
		}
	}
}
