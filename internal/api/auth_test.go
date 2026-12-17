package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/jvthompson/shelfie/internal/config"
	"github.com/jvthompson/shelfie/internal/db"
	"github.com/jvthompson/shelfie/internal/images"
	"github.com/jvthompson/shelfie/internal/providers"
)

// newTestServer needs a real Postgres: set TEST_DATABASE_URL to run these tests.
// The target database is wiped, so point it at a throwaway database.
func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	return newTestServerWith(t, nil, nil, nil)
}

// tweaks adjust the server before it starts, e.g. to restore a real rate limit for one test.
func newTestServerWith(t *testing.T, reg *providers.Registry, store *images.Store, dl *images.Downloader, tweaks ...func(*Server)) *httptest.Server {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if _, err := pool.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	if err := db.Migrate(pool); err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{PublicURL: "http://localhost"}
	s := New(cfg, pool, slog.New(slog.NewTextHandler(io.Discard, nil)), reg, store, dl)
	s.limiter = newRateLimiter(1000, 1000)
	s.accountLim = newRateLimiter(1000, 1000) // most tests make many account changes
	for _, tweak := range tweaks {
		tweak(s)
	}
	srv := httptest.NewServer(s.Routes())
	t.Cleanup(srv.Close)
	return srv
}

type client struct {
	t    *testing.T
	base string
	c    *http.Client
}

func newClient(t *testing.T, base string) *client {
	jar := newJar()
	return &client{t: t, base: base, c: &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
	c.t.Helper()
	var rdr io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rdr = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.base+path, rdr)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestFirstUserIsAdminAndRegistrationToggle(t *testing.T) {
	srv := newTestServer(t)
	admin := newClient(t, srv.URL)

	code, out := admin.do("POST", "/auth/register", map[string]string{
		"username": "alice", "email": "alice@example.com", "password": "password123"})
	if code != http.StatusCreated || out["isAdmin"] != true {
		t.Fatalf("first user should be admin: %d %v", code, out)
	}
	if code, out = admin.do("GET", "/auth/me", nil); code != 200 || out["username"] != "alice" {
		t.Fatalf("me: %d %v", code, out)
	}

	other := newClient(t, srv.URL)
	code, out = other.do("POST", "/auth/register", map[string]string{
		"username": "bob", "email": "bob@example.com", "password": "password123"})
	if code != http.StatusCreated || out["isAdmin"] != false {
		t.Fatalf("second user should not be admin: %d %v", code, out)
	}
	if code, _ = other.do("GET", "/admin/users", nil); code != http.StatusForbidden {
		t.Errorf("non-admin should be forbidden, got %d", code)
	}

	// Admin closes registration.
	if code, _ = admin.do("PUT", "/admin/settings", map[string]bool{"registrationOpen": false}); code != 200 {
		t.Fatalf("settings update: %d", code)
	}
	third := newClient(t, srv.URL)
	if code, _ = third.do("POST", "/auth/register", map[string]string{
		"username": "carol", "email": "carol@example.com", "password": "password123"}); code != http.StatusForbidden {
		t.Errorf("registration should be closed, got %d", code)
	}
}

func TestLoginLogoutAndValidation(t *testing.T) {
	srv := newTestServer(t)
	c := newClient(t, srv.URL)
	c.do("POST", "/auth/register", map[string]string{
		"username": "alice", "email": "alice@example.com", "password": "password123"})
	c.do("POST", "/auth/logout", nil)
	if code, _ := c.do("GET", "/auth/me", nil); code != http.StatusUnauthorized {
		t.Errorf("expected 401 after logout, got %d", code)
	}
	if code, _ := c.do("POST", "/auth/login", map[string]string{"username": "alice", "password": "nope"}); code != http.StatusUnauthorized {
		t.Errorf("bad password should be 401, got %d", code)
	}
	if code, _ := c.do("POST", "/auth/login", map[string]string{"username": "ghost", "password": "password123"}); code != http.StatusUnauthorized {
		t.Errorf("unknown user should be 401, got %d", code)
	}
	if code, _ := c.do("POST", "/auth/login", map[string]string{"username": "ALICE", "password": "password123"}); code != 200 {
		t.Errorf("login should be case-insensitive on username, got %d", code)
	}
	if code, _ := c.do("POST", "/auth/register", map[string]string{
		"username": "x", "email": "bad", "password": "short"}); code != http.StatusBadRequest {
		t.Errorf("invalid input should be 400, got %d", code)
	}
	if code, _ := c.do("POST", "/auth/register", map[string]string{
		"username": "alice", "email": "other@example.com", "password": "password123"}); code != http.StatusConflict {
		t.Errorf("duplicate username should be 409, got %d", code)
	}
}

func TestCrossOriginMutationBlocked(t *testing.T) {
	srv := newTestServer(t)
	req, _ := http.NewRequest("POST", srv.URL+"/auth/login", bytes.NewReader([]byte(`{}`)))
	req.Header.Set("Origin", "http://evil.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusForbidden {
		t.Errorf("expected 403, got %d", resp.StatusCode)
	}
}
