package images

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	_ "image/gif" // registers the GIF decoder with image.Decode
	"image/jpeg"
	"image/png"
	"io"
	"net/http"

	xdraw "golang.org/x/image/draw"
	_ "golang.org/x/image/webp" // registers the WebP decoder with image.Decode
)

const (
	// AvatarSize is the largest edge of a stored avatar. It is shown at up to ~128px, so this
	// covers high-density screens.
	AvatarSize = 256
	// maxPixels bounds decoded size. A modest-looking file can expand to gigabytes of pixels
	// (a "decompression bomb"), so the dimensions are checked before the image is decoded.
	// 50 megapixels covers the largest phone cameras.
	maxPixels = 50_000_000
)

var ErrDimensions = errors.New("image dimensions are too large")

// CoverMaxEdge is the longest edge of a stored, user-uploaded cover. Posters are shown at a few
// hundred pixels, so this is generous.
const CoverMaxEdge = 1200

// ProcessAvatar turns an uploaded image into a small square avatar: centered crop, at most
// AvatarSize pixels. See process for what else happens to it.
func ProcessAvatar(r io.Reader) ([]byte, error) {
	return process(r, true, AvatarSize)
}

// ProcessCover prepares a user-uploaded cover image: the aspect ratio is kept and the longest
// edge is limited to CoverMaxEdge. See process for what else happens to it.
func ProcessCover(r io.Reader) ([]byte, error) {
	return process(r, false, CoverMaxEdge)
}

// process is the pipeline for images people upload and others may later see.
//
// The upload is sniffed (never trusted by name or Content-Type), checked for absurd
// dimensions, rotated according to its EXIF orientation (phones store portrait photos
// sideways), optionally center-cropped to a square, scaled down (never up) so the longest
// edge is at most maxEdge, and then re-encoded from raw pixels. Re-encoding discards all
// metadata: EXIF often contains the GPS location where a photo was taken, and none of it
// should be stored or served. The result is a JPEG, or a PNG when the image has transparency.
// Animated images keep only their first frame.
func process(r io.Reader, square bool, maxEdge int) ([]byte, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(data) > MaxBytes {
		return nil, ErrTooLarge
	}
	switch http.DetectContentType(data) {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
	default:
		return nil, ErrNotImage
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width < 1 || cfg.Height < 1 {
		return nil, ErrNotImage
	}
	if cfg.Width > maxPixels/cfg.Height { // avoids overflow, unlike width*height
		return nil, ErrDimensions
	}
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, ErrNotImage
	}
	if format == "jpeg" {
		img = applyOrientation(img, exifOrientation(data))
	}

	src := img.Bounds()
	if square {
		side := min(src.Dx(), src.Dy())
		x0, y0 := src.Min.X+(src.Dx()-side)/2, src.Min.Y+(src.Dy()-side)/2
		src = image.Rect(x0, y0, x0+side, y0+side)
	}
	w, h := src.Dx(), src.Dy()
	if longest := max(w, h); longest > maxEdge { // scale down, preserving the ratio; never up
		w, h = max(1, w*maxEdge/longest), max(1, h*maxEdge/longest)
	}
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, src, xdraw.Src, nil)

	var out bytes.Buffer
	if dst.Opaque() {
		err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: 88})
	} else {
		err = png.Encode(&out, dst)
	}
	if err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// exifOrientation reads the EXIF orientation (1-8) from a JPEG, or 1 (upright) if there is
// none or the data is malformed. It never panics on hostile input.
func exifOrientation(data []byte) int {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 1
	}
	i := 2
	for i+4 <= len(data) {
		if data[i] != 0xFF {
			return 1
		}
		marker := data[i+1]
		if marker == 0xFF { // padding
			i++
			continue
		}
		if marker == 0xDA || marker == 0xD9 { // start of scan / end of image: no more headers
			return 1
		}
		segLen := int(binary.BigEndian.Uint16(data[i+2:]))
		if segLen < 2 || i+2+segLen > len(data) {
			return 1
		}
		if marker == 0xE1 {
			if o := orientationFromAPP1(data[i+4 : i+2+segLen]); o != 0 {
				return o
			}
		}
		i += 2 + segLen
	}
	return 1
}

// orientationFromAPP1 parses an APP1 payload ("Exif\0\0" + a TIFF structure). It returns 0
// if there is no orientation tag.
func orientationFromAPP1(p []byte) int {
	if len(p) < 14 || string(p[:6]) != "Exif\x00\x00" {
		return 0
	}
	t := p[6:] // the TIFF block; all offsets are relative to its start
	var bo binary.ByteOrder
	switch string(t[:2]) {
	case "II":
		bo = binary.LittleEndian
	case "MM":
		bo = binary.BigEndian
	default:
		return 0
	}
	if bo.Uint16(t[2:]) != 42 {
		return 0
	}
	ifd := int(bo.Uint32(t[4:]))
	if ifd < 8 || ifd+2 > len(t) {
		return 0
	}
	n := int(bo.Uint16(t[ifd:]))
	for k := 0; k < n; k++ {
		e := ifd + 2 + k*12
		if e+12 > len(t) {
			return 0
		}
		if bo.Uint16(t[e:]) == 0x0112 { // Orientation
			if v := int(bo.Uint16(t[e+8:])); v >= 1 && v <= 8 {
				return v
			}
			return 0
		}
	}
	return 0
}

// applyOrientation returns img transformed so it displays upright, given an EXIF orientation.
// For orientations 5-8 the width and height swap.
func applyOrientation(img image.Image, o int) image.Image {
	if o < 2 || o > 8 {
		return img
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	ow, oh := w, h
	if o >= 5 {
		ow, oh = h, w
	}
	out := image.NewNRGBA(image.Rect(0, 0, ow, oh))
	for y := 0; y < oh; y++ {
		for x := 0; x < ow; x++ {
			var sx, sy int // the source pixel that lands at (x, y)
			switch o {
			case 2: // mirrored horizontally
				sx, sy = w-1-x, y
			case 3: // rotated 180
				sx, sy = w-1-x, h-1-y
			case 4: // mirrored vertically
				sx, sy = x, h-1-y
			case 5: // transposed
				sx, sy = y, x
			case 6: // rotated 90 clockwise
				sx, sy = y, h-1-x
			case 7: // transversed
				sx, sy = w-1-y, h-1-x
			case 8: // rotated 90 counter-clockwise
				sx, sy = w-1-y, x
			}
			out.Set(x, y, img.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return out
}
