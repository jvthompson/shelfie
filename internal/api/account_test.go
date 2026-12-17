package api

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/jvthompson/shelfie/internal/db"
	"github.com/jvthompson/shelfie/internal/images"
	"github.com/jvthompson/shelfie/internal/providers"
)

// accountEnv is a test server with an image store, which avatars need.
func newAccountEnv(t *testing.T) string {
	t.Helper()
	store, err := images.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return newTestServerWith(t, providers.NewRegistry(), store, nil).URL
}

func login(t *testing.T, base, who, password string) (*client, int) {
	t.Helper()
	c := newClient(t, base)
	code, _ := c.do("POST", "/auth/login", map[string]string{"username": who, "password": password})
	return c, code
}

// ---- display name ----

func TestDisplayName(t *testing.T) {
	base := newAccountEnv(t)
	alice := signup(t, base, "alice")
	anon := newClient(t, base)

	if code, _ := anon.do("PATCH", "/account", map[string]string{"displayName": "x"}); code != http.StatusUnauthorized {
		t.Errorf("anonymous: got %d, want 401", code)
	}
	if code, out := alice.do("GET", "/auth/me", nil); code != 200 || out["displayName"] != "" || out["avatarUrl"] != nil {
		t.Errorf("a new account has no name or avatar: %d %v", code, out)
	}

	code, out := alice.do("PATCH", "/account", map[string]string{"displayName": "  Alice Liddell  "})
	if code != 200 || out["displayName"] != "Alice Liddell" { // trimmed
		t.Fatalf("set name: %d %v", code, out)
	}
	if _, me := alice.do("GET", "/auth/me", nil); me["displayName"] != "Alice Liddell" {
		t.Errorf("not saved: %v", me)
	}
	// Public pages show the name, and never the email address.
	_, prof := anon.do("GET", "/u/alice", nil)
	pu := prof["user"].(map[string]any)
	if pu["displayName"] != "Alice Liddell" || pu["username"] != "alice" {
		t.Errorf("public profile: %v", pu)
	}
	for _, leak := range []string{"email", "isAdmin"} {
		if _, has := pu[leak]; has {
			t.Errorf("public profile leaks %q: %v", leak, pu)
		}
	}
	cid := alice.mustCreateCollection("Shelf", "book", "public")
	_ = cid
	if _, coll := anon.do("GET", "/u/alice/collections/shelf", nil); coll["user"].(map[string]any)["displayName"] != "Alice Liddell" {
		t.Errorf("public collection lacks the name: %v", coll["user"])
	}

	// Validation.
	for name, v := range map[string]string{
		"too long":          strings.Repeat("x", 61),
		"newline":           "Alice\nLiddell",
		"escape character":  "Ali\x1bce",
		"zero-width nonces": "Al\x00ice",
	} {
		if code, _ := alice.do("PATCH", "/account", map[string]string{"displayName": v}); code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, code)
		}
	}
	// Exactly 60 characters (counting characters, not bytes) is fine, and so is a non-Latin name.
	if code, _ := alice.do("PATCH", "/account", map[string]string{"displayName": strings.Repeat("é", 60)}); code != 200 {
		t.Errorf("60 multi-byte characters should be allowed, got %d", code)
	}
	if code, out := alice.do("PATCH", "/account", map[string]string{"displayName": "アリス"}); code != 200 || out["displayName"] != "アリス" {
		t.Errorf("unicode name: %d %v", code, out)
	}
	// Clearing it goes back to showing the username.
	if code, out := alice.do("PATCH", "/account", map[string]string{"displayName": "   "}); code != 200 || out["displayName"] != "" {
		t.Errorf("clear: %d %v", code, out)
	}
	if code, _ := alice.do("PATCH", "/account", map[string]any{}); code != http.StatusBadRequest {
		t.Errorf("empty update: got %d, want 400", code)
	}
	// Unknown fields (like trying to set isAdmin) are refused outright.
	if code, _ := alice.do("PATCH", "/account", map[string]any{"displayName": "x", "isAdmin": true}); code != http.StatusBadRequest {
		t.Errorf("unknown field: got %d, want 400", code)
	}
}

// ---- email ----

func TestChangeEmail(t *testing.T) {
	base := newAccountEnv(t)
	alice := signup(t, base, "alice")
	signup(t, base, "bob") // alice@example.com and bob@example.com

	// Changing the email needs the current password.
	for name, pw := range map[string]string{"no password": "", "wrong password": "not-it"} {
		if code, _ := alice.do("PATCH", "/account", map[string]string{"email": "new@example.com", "currentPassword": pw}); code != http.StatusForbidden {
			t.Errorf("%s: got %d, want 403", name, code)
		}
	}
	if _, me := alice.do("GET", "/auth/me", nil); me["email"] != "alice@example.com" {
		t.Errorf("email changed without a password: %v", me)
	}

	for name, em := range map[string]string{"not an email": "nope", "no domain": "a@b", "empty": "", "huge": strings.Repeat("a", 250) + "@example.com"} {
		if code, _ := alice.do("PATCH", "/account", map[string]string{"email": em, "currentPassword": "password123"}); code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, code)
		}
	}
	if code, _ := alice.do("PATCH", "/account", map[string]string{"email": "bob@example.com", "currentPassword": "password123"}); code != http.StatusConflict {
		t.Errorf("taken email: got %d, want 409", code)
	}

	code, out := alice.do("PATCH", "/account", map[string]string{"email": "  Alice.New@Example.COM ", "currentPassword": "password123"})
	if code != 200 || out["email"] != "alice.new@example.com" { // trimmed and lower-cased
		t.Fatalf("change: %d %v", code, out)
	}
	if _, code := login(t, base, "alice.new@example.com", "password123"); code != 200 {
		t.Errorf("should be able to sign in with the new email, got %d", code)
	}
	if _, code := login(t, base, "alice@example.com", "password123"); code != http.StatusUnauthorized {
		t.Errorf("the old email should no longer work, got %d", code)
	}
	// Re-submitting the current email is harmless and needs no password.
	if code, _ := alice.do("PATCH", "/account", map[string]string{"email": "alice.new@example.com"}); code != 200 {
		t.Errorf("unchanged email: got %d, want 200", code)
	}
	// The old address is free for someone else now.
	carol := newClient(t, base)
	if code, _ := carol.do("POST", "/auth/register", map[string]string{"username": "carol", "email": "alice@example.com", "password": "password123"}); code != http.StatusCreated {
		t.Errorf("released email should be reusable, got %d", code)
	}
}

// ---- password ----

func TestChangePassword(t *testing.T) {
	base := newAccountEnv(t)
	laptop := signup(t, base, "alice")
	phone, code := login(t, base, "alice", "password123")
	if code != 200 {
		t.Fatalf("second session: %d", code)
	}

	body := func(cur, next string) map[string]string {
		return map[string]string{"currentPassword": cur, "newPassword": next}
	}
	if code, _ := laptop.do("PUT", "/account/password", body("wrong", "brand-new-pass")); code != http.StatusForbidden {
		t.Errorf("wrong current password: got %d, want 403", code)
	}
	for name, pw := range map[string]string{"short": "short", "empty": "", "huge": strings.Repeat("x", 129)} {
		if code, _ := laptop.do("PUT", "/account/password", body("password123", pw)); code != http.StatusBadRequest {
			t.Errorf("%s new password: got %d, want 400", name, code)
		}
	}
	// Failed attempts changed nothing.
	if _, code := login(t, base, "alice", "password123"); code != 200 {
		t.Fatalf("password was changed by a failed attempt (login: %d)", code)
	}

	if code, _ := laptop.do("PUT", "/account/password", body("password123", "brand-new-pass")); code != http.StatusNoContent {
		t.Fatalf("change: got %d, want 204", code)
	}
	if _, code := login(t, base, "alice", "password123"); code != http.StatusUnauthorized {
		t.Errorf("the old password must stop working, got %d", code)
	}
	if _, code := login(t, base, "alice", "brand-new-pass"); code != 200 {
		t.Errorf("the new password must work, got %d", code)
	}
	// The session that made the change stays signed in; every other session is ended.
	if code, _ := laptop.do("GET", "/auth/me", nil); code != 200 {
		t.Errorf("current session should survive, got %d", code)
	}
	if code, _ := phone.do("GET", "/auth/me", nil); code != http.StatusUnauthorized {
		t.Errorf("other sessions must be signed out, got %d", code)
	}
	// Anonymous callers can't use it at all.
	if code, _ := newClient(t, base).do("PUT", "/account/password", body("x", "brand-new-pass")); code != http.StatusUnauthorized {
		t.Errorf("anonymous: got %d, want 401", code)
	}
}

// ---- avatar ----

func pngOf(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: uint8(x), G: uint8(y), B: 120, A: 255})
		}
	}
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// jpegWithGPS is a JPEG whose EXIF segment carries a location.
func jpegWithGPS(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := jpeg.Encode(&b, image.NewNRGBA(image.Rect(0, 0, 64, 64)), nil); err != nil {
		t.Fatal(err)
	}
	payload := []byte("Exif\x00\x00II*\x00\x08\x00\x00\x00\x00\x00GPSLatitude=40.7128;GPSLongitude=-74.0060")
	seg := []byte{0xFF, 0xE1}
	seg = binary.BigEndian.AppendUint16(seg, uint16(len(payload)+2))
	seg = append(seg, payload...)
	j := b.Bytes()
	return append(append(append([]byte{}, j[:2]...), seg...), j[2:]...)
}

func TestAvatarUploadServeAndRemove(t *testing.T) {
	base := newAccountEnv(t)
	alice := signup(t, base, "alice")
	anon := newClient(t, base)

	if code, _, _ := anon.getRaw("/u/alice/avatar"); code != http.StatusNotFound {
		t.Errorf("no avatar yet: got %d, want 404", code)
	}
	if code, _ := anon.upload("/account/avatar", "a.png", pngOf(t, 10, 10)); code != http.StatusUnauthorized {
		t.Errorf("anonymous upload: got %d, want 401", code)
	}

	// A wide photo is cropped to a 256x256 square.
	code, out := alice.upload("/account/avatar", "me.png", pngOf(t, 600, 300))
	if code != 200 {
		t.Fatalf("upload: %d %v", code, out)
	}
	url, _ := out["avatarUrl"].(string)
	if !strings.HasPrefix(url, "/api/u/alice/avatar?v=") {
		t.Fatalf("avatarUrl: %v", out["avatarUrl"])
	}

	// Anyone can fetch it, with long-lived caching keyed on the ?v= hash.
	code, hdr, body := anon.getRaw(strings.TrimPrefix(url, "/api"))
	if code != 200 || hdr.Get("Content-Type") != "image/jpeg" || hdr.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.Contains(hdr.Get("Cache-Control"), "immutable") {
		t.Fatalf("serve: %d %v", code, hdr)
	}
	img, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("served avatar is not an image: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 256 || b.Dy() != 256 {
		t.Errorf("avatar should be 256x256, got %v", b)
	}

	// It appears wherever the owner is shown.
	_, prof := anon.do("GET", "/u/alice", nil)
	if prof["user"].(map[string]any)["avatarUrl"] != url {
		t.Errorf("public profile avatarUrl: %v", prof["user"])
	}
	alice.mustCreateCollection("Shelf", "book", "public")
	_, coll := anon.do("GET", "/u/alice/collections/shelf", nil)
	if coll["user"].(map[string]any)["avatarUrl"] != url {
		t.Errorf("public collection avatarUrl: %v", coll["user"])
	}
	if _, me := alice.do("GET", "/auth/me", nil); me["avatarUrl"] != url {
		t.Errorf("/auth/me avatarUrl: %v", me)
	}

	// Replacing it changes the URL (so browsers refetch), and the old image is no longer served.
	code, out = alice.upload("/account/avatar", "new.png", pngOf(t, 200, 200))
	if code != 200 || out["avatarUrl"] == url {
		t.Errorf("a new avatar should get a new URL: %d %v", code, out["avatarUrl"])
	}

	// Removing it returns to no avatar.
	if code, out := alice.do("DELETE", "/account/avatar", nil); code != 200 || out["avatarUrl"] != nil {
		t.Errorf("remove: %d %v", code, out)
	}
	if code, _, _ := anon.getRaw("/u/alice/avatar"); code != http.StatusNotFound {
		t.Errorf("removed avatar should 404, got %d", code)
	}
	if code, _, _ := anon.getRaw("/u/nobody/avatar"); code != http.StatusNotFound {
		t.Errorf("unknown user should 404, got %d", code)
	}
}

func TestAvatarStripsLocationMetadata(t *testing.T) {
	base := newAccountEnv(t)
	alice := signup(t, base, "alice")
	in := jpegWithGPS(t)
	if !bytes.Contains(in, []byte("GPSLatitude")) {
		t.Fatal("test setup: input should contain location data")
	}
	code, out := alice.upload("/account/avatar", "photo.jpg", in)
	if code != 200 {
		t.Fatalf("upload: %d %v", code, out)
	}
	_, _, served := newClient(t, base).getRaw(strings.TrimPrefix(out["avatarUrl"].(string), "/api"))
	for _, leak := range []string{"GPS", "Exif", "40.7128", "74.0060"} {
		if bytes.Contains(served, []byte(leak)) {
			t.Errorf("the served avatar still contains %q", leak)
		}
	}
}

// pngHeaderClaiming is a tiny, valid-looking PNG (signature, IHDR with a correct checksum, IEND)
// that declares the given dimensions but holds no pixels: what a decompression bomb looks like.
func pngHeaderClaiming(w, h uint32) []byte {
	chunk := func(kind string, data []byte) []byte {
		body := append([]byte(kind), data...)
		out := binary.BigEndian.AppendUint32(nil, uint32(len(data)))
		out = append(out, body...)
		return binary.BigEndian.AppendUint32(out, crc32.ChecksumIEEE(body))
	}
	ihdr := binary.BigEndian.AppendUint32(nil, w)
	ihdr = binary.BigEndian.AppendUint32(ihdr, h)
	ihdr = append(ihdr, 8, 2, 0, 0, 0) // 8-bit RGB
	out := []byte("\x89PNG\r\n\x1a\n")
	out = append(out, chunk("IHDR", ihdr)...)
	return append(out, chunk("IEND", nil)...)
}

func TestAvatarRejectsBadUploads(t *testing.T) {
	base := newAccountEnv(t)
	alice := signup(t, base, "alice")
	// A previous good avatar must survive failed attempts.
	_, good := alice.upload("/account/avatar", "ok.png", pngOf(t, 50, 50))

	bomb := pngHeaderClaiming(100000, 100000)
	for name, tc := range map[string]struct {
		data []byte
		want int
	}{
		"html pretending to be a png": {[]byte("<html><script>alert(1)</script></html>"), http.StatusUnsupportedMediaType},
		"svg":                         {[]byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`), http.StatusUnsupportedMediaType},
		"empty":                       {nil, http.StatusUnsupportedMediaType},
		"corrupt png":                 {append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 40)...), http.StatusUnsupportedMediaType},
		"too many pixels":             {bomb, http.StatusRequestEntityTooLarge},
		"too many bytes":              {append(pngOf(t, 10, 10), make([]byte, images.MaxBytes)...), http.StatusRequestEntityTooLarge},
	} {
		if code, out := alice.upload("/account/avatar", "x.png", tc.data); code != tc.want {
			t.Errorf("%s: got %d (%v), want %d", name, code, out["error"], tc.want)
		}
	}
	if _, me := alice.do("GET", "/auth/me", nil); me["avatarUrl"] != good["avatarUrl"] {
		t.Errorf("failed uploads changed the avatar: %v vs %v", me["avatarUrl"], good["avatarUrl"])
	}
}

func TestReferencedImagesIncludesAvatars(t *testing.T) {
	// The sweep deletes any stored image that isn't listed here. If avatars were missing, every
	// profile picture would silently vanish an hour after it was uploaded.
	base := newAccountEnv(t)
	alice := signup(t, base, "alice")
	cid := alice.mustCreateCollection("Shelf", "book", "private")
	itemID := alice.mustCreateItem(cid, "Book", "")

	_, av := alice.upload("/account/avatar", "a.png", pngOf(t, 40, 40))
	_, itemOut := alice.upload(fmt.Sprintf("/items/%d/cover", itemID), "c.png", pngOf(t, 30, 30))
	if av["avatarUrl"] == nil || itemOut["coverUrl"] == nil {
		t.Fatalf("setup: avatar=%v cover=%v", av["avatarUrl"], itemOut["coverUrl"])
	}

	pool, err := db.Connect(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	used, err := db.ReferencedImages(context.Background(), pool)
	if err != nil {
		t.Fatal(err)
	}
	var avatarFile string
	if err := pool.QueryRow(context.Background(), `SELECT avatar_path FROM users WHERE username='alice'`).Scan(&avatarFile); err != nil {
		t.Fatal(err)
	}
	if !used[avatarFile] {
		t.Error("the avatar file is not counted as referenced and would be swept away")
	}
	if len(used) != 2 {
		t.Errorf("expected the avatar and the cover (2 files), got %d: %v", len(used), used)
	}
}

func TestAccountAttemptsAreRateLimitedPerUser(t *testing.T) {
	store, err := images.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	// Use the real per-user limit for this test.
	base := newTestServerWith(t, providers.NewRegistry(), store, nil, func(s *Server) {
		s.accountLim = newRateLimiter(10, 0.5)
	}).URL
	mallory := signup(t, base, "mallory") // someone holding a stolen session, guessing passwords
	bob := signup(t, base, "bob")

	var denied, limited int
	for i := 0; i < 20; i++ {
		code, _ := mallory.do("PUT", "/account/password", map[string]string{"currentPassword": fmt.Sprintf("guess-%d", i), "newPassword": "brand-new-pass"})
		switch code {
		case http.StatusForbidden:
			denied++
		case http.StatusTooManyRequests:
			limited++
		default:
			t.Fatalf("unexpected status %d", code)
		}
	}
	if denied < 10 || denied > 12 || limited < 8 {
		t.Errorf("guessing should be cut off after the burst: %d wrong-password answers, %d rate-limited", denied, limited)
	}
	// Even the right password is refused while limited, so the limit can't be walked around...
	if code, _ := mallory.do("PUT", "/account/password", map[string]string{"currentPassword": "password123", "newPassword": "brand-new-pass"}); code != http.StatusTooManyRequests {
		t.Errorf("limited user: got %d, want 429", code)
	}
	// ...and one user being limited does not affect anyone else.
	if code, _ := bob.do("PUT", "/account/password", map[string]string{"currentPassword": "password123", "newPassword": "bobs-new-pass"}); code != http.StatusNoContent {
		t.Errorf("another user must be unaffected, got %d", code)
	}
}

func TestCoverUploadStripsLocationMetadata(t *testing.T) {
	// Covers people upload are shown to anyone when the item is public, so a photo's EXIF
	// location must not survive. Provider covers are untouched (they carry no personal data).
	base := newAccountEnv(t)
	alice := signup(t, base, "alice")
	cid := alice.mustCreateCollection("Shelf", "book", "public")
	iid := alice.mustCreateItem(cid, "My own copy", "")

	in := jpegWithGPS(t)
	if !bytes.Contains(in, []byte("GPSLatitude")) {
		t.Fatal("test setup: input should contain location data")
	}
	code, out := alice.upload(fmt.Sprintf("/items/%d/cover", iid), "photo.jpg", in)
	if code != 200 || out["coverUrl"] == nil {
		t.Fatalf("upload: %d %v", code, out)
	}
	// A visitor fetching the public item's cover must not get the location.
	_, _, served := newClient(t, base).getRaw(strings.TrimPrefix(out["coverUrl"].(string), "/api"))
	if len(served) == 0 {
		t.Fatal("cover not served")
	}
	for _, leak := range []string{"GPS", "Exif", "40.7128", "74.0060"} {
		if bytes.Contains(served, []byte(leak)) {
			t.Errorf("the served cover still contains %q", leak)
		}
	}
}

func TestCoverUploadKeepsAspectAndLimitsSize(t *testing.T) {
	base := newAccountEnv(t)
	alice := signup(t, base, "alice")
	cid := alice.mustCreateCollection("Shelf", "book", "private")
	iid := alice.mustCreateItem(cid, "Poster", "")
	path := fmt.Sprintf("/items/%d/cover", iid)

	// 3000x1500 is scaled down to 1200x600: same shape, smaller, not squared off.
	if code, out := alice.upload(path, "big.png", pngOf(t, 3000, 1500)); code != 200 || out["coverUrl"] == nil {
		t.Fatalf("upload: %d %v", code, out)
	}
	_, _, body := alice.getRaw(path)
	img, _, err := image.Decode(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 1200 || b.Dy() != 600 {
		t.Errorf("want 1200x600, got %dx%d", b.Dx(), b.Dy())
	}
	// A small image is not enlarged.
	if code, _ := alice.upload(path, "small.png", pngOf(t, 100, 150)); code != 200 {
		t.Fatalf("upload small: %d", code)
	}
	_, _, body = alice.getRaw(path)
	img, _, _ = image.Decode(bytes.NewReader(body))
	if b := img.Bounds(); b.Dx() != 100 || b.Dy() != 150 {
		t.Errorf("want 100x150, got %dx%d", b.Dx(), b.Dy())
	}
}
