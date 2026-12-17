package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func TestSPAHandler(t *testing.T) {
	fsys := fstest.MapFS{
		"index.html":      {Data: []byte("<html>app shell</html>")},
		"sw.js":           {Data: []byte("// service worker")},
		"icon.svg":        {Data: []byte("<svg/>")},
		"assets/app-1.js": {Data: []byte("console.log(1)")},
		".gitkeep":        {Data: nil},
	}
	h := SPAHandler(fsys)
	get := func(p string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		return w
	}

	for _, tc := range []struct {
		path, body, cache string
		code              int
	}{
		{"/", "app shell", "no-cache", 200},
		{"/u/alice/c/films", "app shell", "no-cache", 200}, // client-side route
		{"/collections/12", "app shell", "no-cache", 200},
		{"/sw.js", "service worker", "no-cache", 200}, // must revalidate so updates roll out
		{"/icon.svg", "<svg/>", "no-cache", 200},
		{"/assets/app-1.js", "console.log", "public, max-age=31536000, immutable", 200},
		{"/assets/app-2.js", "", "", 404}, // stale hashed asset: a real 404, not HTML
		{"/missing.png", "", "", 404},
		{"/.gitkeep", "", "", 404},
		{"/assets/../.gitkeep", "", "", 404},
	} {
		w := get(tc.path)
		if w.Code != tc.code {
			t.Errorf("%s: got %d, want %d", tc.path, w.Code, tc.code)
			continue
		}
		if tc.code == 200 {
			if !strings.Contains(w.Body.String(), tc.body) {
				t.Errorf("%s: body %q does not contain %q", tc.path, w.Body.String(), tc.body)
			}
			if got := w.Header().Get("Cache-Control"); got != tc.cache {
				t.Errorf("%s: Cache-Control %q, want %q", tc.path, got, tc.cache)
			}
		}
	}
}

func TestSPAHandlerWithoutBuiltFrontend(t *testing.T) {
	// A dev checkout has only the .gitkeep placeholder: say so instead of listing the directory.
	h := SPAHandler(fstest.MapFS{".gitkeep": {}})
	for _, p := range []string{"/", "/u/alice"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", p, nil))
		if w.Code != 404 || !strings.Contains(w.Body.String(), "hasn't been built") || strings.Contains(w.Body.String(), "gitkeep") {
			t.Errorf("%s: got %d %q", p, w.Code, w.Body.String())
		}
	}
}

func TestSecurityHeaders(t *testing.T) {
	next := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})
	for _, https := range []bool{false, true} {
		w := httptest.NewRecorder()
		SecurityHeaders(https)(next).ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		h := w.Header()
		for k, want := range map[string]string{
			"X-Content-Type-Options": "nosniff",
			"X-Frame-Options":        "DENY",
			"Referrer-Policy":        "same-origin",
		} {
			if h.Get(k) != want {
				t.Errorf("%s = %q, want %q", k, h.Get(k), want)
			}
		}
		policy := h.Get("Content-Security-Policy")
		for _, must := range []string{"default-src 'self'", "script-src 'self'", "object-src 'none'", "frame-ancestors 'none'",
			"https://image.tmdb.org", "https://images.igdb.com", "https://covers.openlibrary.org", "https://archive.org", "https://*.archive.org"} {
			if !strings.Contains(policy, must) {
				t.Errorf("CSP missing %q: %s", must, policy)
			}
		}
		if strings.Contains(policy, "script-src 'self' 'unsafe") || strings.Contains(policy, "unsafe-eval") {
			t.Errorf("scripts must not allow inline/eval: %s", policy)
		}
		if hsts := h.Get("Strict-Transport-Security"); (hsts != "") != https {
			t.Errorf("https=%v but HSTS=%q (only send it over https)", https, hsts)
		}
	}
}

func TestNoStoreOnAPIButCoversMayOverride(t *testing.T) {
	var covers http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, max-age=31536000, immutable")
	})
	plain := httptest.NewRecorder()
	noStore(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(plain, httptest.NewRequest("GET", "/", nil))
	if plain.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("API default should be no-store, got %q", plain.Header().Get("Cache-Control"))
	}
	over := httptest.NewRecorder()
	noStore(covers).ServeHTTP(over, httptest.NewRequest("GET", "/", nil))
	if !strings.Contains(over.Header().Get("Cache-Control"), "immutable") {
		t.Errorf("a handler must be able to override no-store, got %q", over.Header().Get("Cache-Control"))
	}
}

func TestClientIP(t *testing.T) {
	req := func(remote, xff string) *http.Request {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = remote
		if xff != "" {
			r.Header.Set("X-Forwarded-For", xff)
		}
		return r
	}
	direct := &Server{}
	if got := direct.clientIP(req("203.0.113.9:5555", "6.6.6.6")); got != "203.0.113.9" {
		t.Errorf("without TRUST_PROXY the header must be ignored (spoofable), got %q", got)
	}
	proxied := &Server{trustProxy: true}
	for _, tc := range []struct{ remote, xff, want string }{
		{"10.0.0.2:1", "198.51.100.7", "198.51.100.7"},
		// a client-supplied prefix is ignored; the proxy appended the address it really saw
		{"10.0.0.2:1", "6.6.6.6, 198.51.100.7", "198.51.100.7"},
		{"10.0.0.2:1", "", "10.0.0.2"},
		{"10.0.0.2:1", " ", "10.0.0.2"},
	} {
		if got := proxied.clientIP(req(tc.remote, tc.xff)); got != tc.want {
			t.Errorf("xff=%q: got %q, want %q", tc.xff, got, tc.want)
		}
	}
}

func TestSameOriginAcceptsPublicURLHost(t *testing.T) {
	s := &Server{publicHost: "shelfie.example.com"}
	h := s.sameOrigin(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	do := func(method, host, origin string) int {
		r := httptest.NewRequest(method, "/api/x", nil)
		r.Host = host
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w.Code
	}
	for _, tc := range []struct {
		name, method, host, origin string
		want                       int
	}{
		{"same host", "POST", "shelfie.example.com", "https://shelfie.example.com", 204},
		// a proxy that rewrites Host to the upstream (nginx's default) must not break logins
		{"proxy rewrote Host", "POST", "app:8080", "https://shelfie.example.com", 204},
		{"foreign origin", "POST", "shelfie.example.com", "https://evil.example", 403},
		{"foreign origin even with look-alike", "POST", "app:8080", "https://shelfie.example.com.evil.example", 403},
		{"no Origin header (non-browser client)", "POST", "app:8080", "", 204},
		{"GET is never blocked", "GET", "app:8080", "https://evil.example", 204},
		{"DELETE is checked", "DELETE", "app:8080", "https://evil.example", 403},
	} {
		if got := do(tc.method, tc.host, tc.origin); got != tc.want {
			t.Errorf("%s: got %d, want %d", tc.name, got, tc.want)
		}
	}
}
