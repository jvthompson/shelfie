package api

import (
	"io/fs"
	"mime"
	"net/http"
	"path"
	"strings"
)

func init() {
	// Not in Go's built-in table, and minimal container images have no /etc/mime.types.
	_ = mime.AddExtensionType(".webmanifest", "application/manifest+json")
}

// csp restricts what the app may load. Search-result thumbnails come straight from the
// metadata providers' image hosts (Open Library redirects to archive.org mirrors); images
// the user saves are served from this origin. Inline styles are needed for the dynamically
// sized star icons.
const csp = "default-src 'self'; " +
	"script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; " +
	"img-src 'self' data: blob: https://covers.openlibrary.org https://archive.org https://*.archive.org https://image.tmdb.org https://images.igdb.com https://books.google.com https://books.googleusercontent.com; " +
	"connect-src 'self'; font-src 'self'; manifest-src 'self'; worker-src 'self'; " +
	"object-src 'none'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"

// SecurityHeaders adds browser hardening headers to every response. HSTS is only sent when
// the site is served over https.
func SecurityHeaders(https bool) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			h := w.Header()
			h.Set("Content-Security-Policy", csp)
			h.Set("X-Content-Type-Options", "nosniff")
			h.Set("X-Frame-Options", "DENY")
			h.Set("Referrer-Policy", "same-origin")
			h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=()")
			if https {
				h.Set("Strict-Transport-Security", "max-age=15552000")
			}
			next.ServeHTTP(w, r)
		})
	}
}

// noStore keeps API responses (which can contain private data) out of browser and
// service-worker caches. Individual handlers, such as cover images, may override it.
func noStore(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

// SPAHandler serves the built frontend. Unknown paths without a file extension fall back to
// index.html so client-side routes work on refresh; missing files (a stale script, an icon)
// get a real 404 instead of HTML. Hashed build assets are cached forever; everything else
// (the app shell, service worker, manifest) must revalidate so updates roll out.
func SPAHandler(fsys fs.FS) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		for _, seg := range strings.Split(p, "/") {
			if strings.HasPrefix(seg, ".") { // .gitkeep and friends
				http.NotFound(w, r)
				return
			}
		}
		info, err := fs.Stat(fsys, p)
		switch {
		case err == nil && !info.IsDir():
			// a real file
		case p == "index.html" || path.Ext(p) == "": // the app shell itself, or a client-side route
			if _, err := fs.Stat(fsys, "index.html"); err != nil {
				http.Error(w, "The web interface hasn't been built. Run `npm run build` in web/ (or use the Docker image).", http.StatusNotFound)
				return
			}
			r.URL.Path = "/" // serve the app shell
			p = "index.html"
		default: // a missing file (stale script, icon...): a real 404, not HTML
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}
