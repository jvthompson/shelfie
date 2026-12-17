// Package images stores cover art on disk and downloads it from approved hosts.
package images

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// MaxBytes is the largest image Shelfie will store.
const MaxBytes = 8 << 20

var (
	ErrNotImage = errors.New("file is not a supported image (JPEG, PNG, WebP or GIF)")
	ErrTooLarge = errors.New("image is too large (8 MB maximum)")

	nameRe = regexp.MustCompile(`^[0-9a-f]{64}\.(jpg|png|webp|gif)$`)
)

// Store keeps images as content-addressed files: <sha256>.<ext>. Identical images are
// stored once, and a name can never contain a path separator.
type Store struct{ dir string }

func NewStore(dataDir string) (*Store, error) {
	dir := filepath.Join(dataDir, "covers")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	return &Store{dir: dir}, nil
}

// ValidName reports whether n looks like a name produced by Save.
func ValidName(n string) bool { return nameRe.MatchString(n) }

// ContentType returns the MIME type for a stored name.
func ContentType(name string) string {
	switch filepath.Ext(name) {
	case ".png":
		return "image/png"
	case ".webp":
		return "image/webp"
	case ".gif":
		return "image/gif"
	default:
		return "image/jpeg"
	}
}

// Save validates the stream as an image (by sniffing its bytes, never trusting a
// filename or Content-Type) and stores it, returning the stored name.
func (s *Store) Save(r io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(r, MaxBytes+1))
	if err != nil {
		return "", err
	}
	if len(data) > MaxBytes {
		return "", ErrTooLarge
	}
	var ext string
	switch http.DetectContentType(data) {
	case "image/jpeg":
		ext = "jpg"
	case "image/png":
		ext = "png"
	case "image/webp":
		ext = "webp"
	case "image/gif":
		ext = "gif"
	default:
		return "", ErrNotImage
	}
	sum := sha256.Sum256(data)
	name := hex.EncodeToString(sum[:]) + "." + ext
	final := filepath.Join(s.dir, name)
	if _, err := os.Stat(final); err == nil {
		// Already stored; refresh the mtime so a concurrent sweep does not remove it.
		now := time.Now()
		_ = os.Chtimes(final, now, now)
		return name, nil
	}
	tmp, err := os.CreateTemp(s.dir, ".upload-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return "", err
	}
	if err := tmp.Close(); err != nil {
		return "", err
	}
	if err := os.Rename(tmp.Name(), final); err != nil {
		return "", err
	}
	return name, nil
}

// Open returns the stored file. Names are validated first, so callers cannot escape the directory.
func (s *Store) Open(name string) (*os.File, error) {
	if !ValidName(name) {
		return nil, os.ErrNotExist
	}
	return os.Open(filepath.Join(s.dir, name))
}

// Sweep deletes stored images that no item references. Files newer than minAge are kept,
// so an image saved moments before its item row is committed is never removed.
func (s *Store) Sweep(ctx context.Context, referenced func(context.Context) (map[string]bool, error), minAge time.Duration) (int, error) {
	used, err := referenced(ctx)
	if err != nil {
		return 0, err
	}
	entries, err := os.ReadDir(s.dir)
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if e.IsDir() || !ValidName(e.Name()) || used[e.Name()] {
			continue
		}
		info, err := e.Info()
		if err != nil || time.Since(info.ModTime()) < minAge {
			continue
		}
		if os.Remove(filepath.Join(s.dir, e.Name())) == nil {
			removed++
		}
	}
	return removed, nil
}

// ---- downloading ----

// allowedHosts are the only hosts cover art is ever fetched from (including redirects).
var allowedHosts = []string{
	"covers.openlibrary.org",
	"openlibrary.org",
	"archive.org", // Open Library covers redirect to archive.org mirrors
	"books.google.com",
	"books.googleusercontent.com",
	"image.tmdb.org",
	"images.igdb.com",
}

// DefaultAllow permits only https URLs on the known cover hosts (and their subdomains).
func DefaultAllow(u *url.URL) bool {
	if u.Scheme != "https" || u.User != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, h := range allowedHosts {
		if host == h || strings.HasSuffix(host, "."+h) {
			return true
		}
	}
	return false
}

// Downloader fetches images from allowed hosts only. This is the SSRF guard: the server
// never requests an arbitrary URL.
type Downloader struct {
	hc    *http.Client
	ua    string
	Allow func(*url.URL) bool
}

func NewDownloader(userAgent string) *Downloader {
	d := &Downloader{ua: userAgent, Allow: DefaultAllow}
	d.hc = &http.Client{
		Timeout: 20 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("too many redirects")
			}
			if !d.Allow(req.URL) {
				return fmt.Errorf("redirect to disallowed host %q", req.URL.Hostname())
			}
			return nil
		},
	}
	return d
}

// Fetch downloads rawURL and returns the response body. The caller must close it.
func (d *Downloader) Fetch(ctx context.Context, rawURL string) (io.ReadCloser, error) {
	u, err := url.Parse(rawURL)
	if err != nil || !d.Allow(u) {
		return nil, errors.New("image host is not allowed")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", d.ua)
	req.Header.Set("Accept", "image/*")
	resp, err := d.hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			return nil, fmt.Errorf("fetching image from %s: %w", u.Hostname(), ue.Err)
		}
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("image host %s returned HTTP %d", u.Hostname(), resp.StatusCode)
	}
	if resp.ContentLength > MaxBytes {
		resp.Body.Close()
		return nil, ErrTooLarge
	}
	return resp.Body, nil
}
