package images

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// 1x1 PNG and GIF.
var (
	pngBytes, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")
	gifBytes, _ = base64.StdEncoding.DecodeString("R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7")
)

func TestSaveSniffsContentAndDeduplicates(t *testing.T) {
	s, err := NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a, err := s.Save(bytes.NewReader(pngBytes))
	if err != nil || !strings.HasSuffix(a, ".png") || !ValidName(a) {
		t.Fatalf("png: %q %v", a, err)
	}
	b, _ := s.Save(bytes.NewReader(pngBytes))
	if a != b {
		t.Errorf("identical images should share a name: %q vs %q", a, b)
	}
	g, err := s.Save(bytes.NewReader(gifBytes))
	if err != nil || !strings.HasSuffix(g, ".gif") {
		t.Fatalf("gif: %q %v", g, err)
	}
	f, err := s.Open(a)
	if err != nil {
		t.Fatal(err)
	}
	f.Close()
	if ContentType(a) != "image/png" || ContentType(g) != "image/gif" {
		t.Error("content type from extension")
	}

	for name, data := range map[string][]byte{
		"html":  []byte("<html><script>alert(1)</script></html>"),
		"svg":   []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"text":  []byte("hello"),
		"empty": nil,
	} {
		if _, err := s.Save(bytes.NewReader(data)); !errors.Is(err, ErrNotImage) {
			t.Errorf("%s should be rejected as not an image, got %v", name, err)
		}
	}
	big := append(append([]byte{}, pngBytes...), make([]byte, MaxBytes)...)
	if _, err := s.Save(bytes.NewReader(big)); !errors.Is(err, ErrTooLarge) {
		t.Errorf("oversize image: got %v", err)
	}
}

func TestOpenRejectsTraversal(t *testing.T) {
	dir := t.TempDir()
	s, _ := NewStore(dir)
	_ = os.WriteFile(filepath.Join(dir, "secret.txt"), []byte("x"), 0o600)
	for _, n := range []string{"../secret.txt", "..\\secret.txt", "secret.txt", "", strings.Repeat("a", 64) + ".exe", "/etc/passwd"} {
		if _, err := s.Open(n); err == nil {
			t.Errorf("Open(%q) should fail", n)
		}
	}
}

func TestSweepRemovesOnlyOldUnreferencedFiles(t *testing.T) {
	s, _ := NewStore(t.TempDir())
	keep, _ := s.Save(bytes.NewReader(pngBytes))
	drop, _ := s.Save(bytes.NewReader(gifBytes))
	fresh := strings.Repeat("b", 64) + ".png"
	_ = os.WriteFile(filepath.Join(s.dir, fresh), pngBytes, 0o644)
	old := time.Now().Add(-2 * time.Hour)
	for _, n := range []string{keep, drop} {
		_ = os.Chtimes(filepath.Join(s.dir, n), old, old)
	}
	// An unrelated file in the directory must never be touched.
	other := filepath.Join(s.dir, "notes.txt")
	_ = os.WriteFile(other, []byte("x"), 0o644)
	_ = os.Chtimes(other, old, old)

	n, err := s.Sweep(context.Background(), func(context.Context) (map[string]bool, error) {
		return map[string]bool{keep: true}, nil
	}, time.Hour)
	if err != nil || n != 1 {
		t.Fatalf("removed %d, err %v", n, err)
	}
	for name, want := range map[string]bool{keep: true, drop: false, fresh: true, "notes.txt": true} {
		_, err := os.Stat(filepath.Join(s.dir, name))
		if (err == nil) != want {
			t.Errorf("%s exists=%v, want %v", name, err == nil, want)
		}
	}
}

func TestDefaultAllow(t *testing.T) {
	ok := []string{
		"https://covers.openlibrary.org/b/id/1-L.jpg", "https://ia800000.us.archive.org/x.jpg",
		"https://image.tmdb.org/t/p/w780/a.jpg", "https://images.igdb.com/igdb/image/upload/t_720p/x.jpg",
		"https://books.google.com/books/content?id=x",
	}
	bad := []string{
		"http://covers.openlibrary.org/x.jpg",    // not https
		"https://evil.com/x.jpg",                 // unknown host
		"https://openlibrary.org.evil.com/x.jpg", // suffix trick
		"https://notarchive.org/x.jpg",           // not a subdomain
		"https://user:pw@image.tmdb.org/x.jpg",   // credentials in URL
		"https://127.0.0.1/x.jpg", "https://localhost/x.jpg", "https://169.254.169.254/latest/meta-data",
		"file:///etc/passwd", "ftp://image.tmdb.org/x",
	}
	for _, s := range ok {
		u, _ := url.Parse(s)
		if !DefaultAllow(u) {
			t.Errorf("should allow %s", s)
		}
	}
	for _, s := range bad {
		u, _ := url.Parse(s)
		if DefaultAllow(u) {
			t.Errorf("should block %s", s)
		}
	}
}

func TestDownloaderGuards(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != "ua-test" {
			t.Errorf("User-Agent not sent")
		}
		switch r.URL.Path {
		case "/ok":
			w.Write(pngBytes)
		case "/redirect-out":
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data", http.StatusFound)
		case "/missing":
			http.NotFound(w, r)
		}
	}))
	defer target.Close()

	d := NewDownloader("ua-test")
	d.Allow = func(u *url.URL) bool { return u.Hostname() == "127.0.0.1" && u.Path != "/blocked" }

	body, err := d.Fetch(context.Background(), target.URL+"/ok")
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(body)
	body.Close()
	if !bytes.Equal(got, pngBytes) {
		t.Error("body mismatch")
	}
	if _, err := d.Fetch(context.Background(), target.URL+"/redirect-out"); err == nil || !strings.Contains(err.Error(), "disallowed") {
		t.Errorf("redirect to a disallowed host must fail, got %v", err)
	}
	if _, err := d.Fetch(context.Background(), target.URL+"/missing"); err == nil {
		t.Error("404 should fail")
	}
	if _, err := d.Fetch(context.Background(), "https://evil.example/x.png"); err == nil {
		t.Error("disallowed host should fail before any request")
	}
}
