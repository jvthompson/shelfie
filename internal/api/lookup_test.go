package api

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"net/url"
	"strings"
	"testing"

	"github.com/jvthompson/shelfie/internal/images"
	"github.com/jvthompson/shelfie/internal/providers"
)

var testPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNkYPhfDwAChwGA60e6kgAAAABJRU5ErkJggg==")

// fakeProvider serves canned results and lets tests control Details failures.
type fakeProvider struct {
	name, typ string
	cover     string // FullCoverURL returned by Details
	fail      bool
}

func (f *fakeProvider) Name() string  { return f.name }
func (f *fakeProvider) Label() string { return "Fake " + f.name }
func (f *fakeProvider) Type() string  { return f.typ }
func (f *fakeProvider) Search(_ context.Context, q string) ([]providers.Result, error) {
	if f.fail {
		return nil, errors.New("upstream exploded with secret details")
	}
	y := 1965
	return []providers.Result{{Provider: f.name, ID: "OL1W", Type: f.typ, Title: "Result for " + q, Year: &y, Creator: "An Author"}}, nil
}
func (f *fakeProvider) Details(_ context.Context, id string) (*providers.Result, error) {
	if f.fail {
		return nil, errors.New("boom")
	}
	y := 1965
	return &providers.Result{
		Provider: f.name, ID: id, Type: f.typ, Title: "Provider Title", Year: &y, Creator: "Provider Author",
		FullCoverURL: f.cover,
		Metadata:     map[string]any{"description": "From provider", "pageCount": 412},
		ExternalIDs:  map[string]any{f.name: id},
	}, nil
}

// lookupEnv is a test server with a fake book provider, an image store and a cover host.
type lookupEnv struct {
	srv      *httptest.Server
	prov     *fakeProvider
	coverSrv *httptest.Server
}

func newLookupEnv(t *testing.T) *lookupEnv {
	t.Helper()
	coverSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/missing.png" {
			http.NotFound(w, r)
			return
		}
		w.Write(testPNG)
	}))
	t.Cleanup(coverSrv.Close)
	prov := &fakeProvider{name: "fakebooks", typ: "book", cover: coverSrv.URL + "/cover.png"}
	store, err := images.NewStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	dl := images.NewDownloader("test")
	dl.Allow = func(u *url.URL) bool { return u.Host == strings.TrimPrefix(coverSrv.URL, "http://") }
	srv := newTestServerWith(t, providers.NewRegistry(prov), store, dl)
	return &lookupEnv{srv: srv, prov: prov, coverSrv: coverSrv}
}

// getRaw performs a GET and returns the status, headers and body (for binary responses).
func (c *client) getRaw(path string) (int, http.Header, []byte) {
	c.t.Helper()
	resp, err := c.c.Get(c.base + path)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, b
}

// upload posts a multipart "file" field.
func (c *client) upload(path, filename string, data []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := textproto.MIMEHeader{}
	h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="file"; filename=%q`, filename))
	h.Set("Content-Type", "image/png") // a lying client; the server must sniff the bytes
	part, _ := mw.CreatePart(h)
	part.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", c.base+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := c.c.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = jsonDecode(resp.Body, &out)
	return resp.StatusCode, out
}

func TestLookupEndpoints(t *testing.T) {
	env := newLookupEnv(t)
	alice := signup(t, env.srv.URL, "alice")
	anon := newClient(t, env.srv.URL)

	if code, _ := anon.do("GET", "/lookup?type=book&q=dune", nil); code != http.StatusUnauthorized {
		t.Errorf("anonymous lookup: got %d, want 401", code)
	}
	code, out := alice.do("GET", "/lookup/config", nil)
	books := out["book"].([]any)
	if code != 200 || len(books) != 1 || books[0].(map[string]any)["name"] != "fakebooks" ||
		len(out["movie"].([]any)) != 0 || len(out["game"].([]any)) != 0 {
		t.Errorf("config: %d %v", code, out)
	}

	code, out = alice.do("GET", "/lookup?type=book&q=dune", nil)
	res := out["results"].([]any)
	if code != 200 || len(res) != 1 || res[0].(map[string]any)["title"] != "Result for dune" {
		t.Fatalf("lookup: %d %v", code, out)
	}
	if len(out["errors"].([]any)) != 0 {
		t.Errorf("errors should be an empty array: %v", out["errors"])
	}

	for name, path := range map[string]string{
		"no providers for type": "/lookup?type=game&q=celeste",
		"custom type":           "/lookup?type=custom&q=anything",
		"bad type":              "/lookup?type=vinyl&q=anything",
		"short query":           "/lookup?type=book&q=a",
		"missing query":         "/lookup?type=book",
		"unknown provider":      "/lookup?type=book&q=dune&provider=nope",
		"too long":              "/lookup?type=book&q=" + strings.Repeat("x", 201),
	} {
		if code, _ := alice.do("GET", path, nil); code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, code)
		}
	}

	// A failing provider is reported generically, without leaking upstream details.
	env.prov.fail = true
	code, out = alice.do("GET", "/lookup?type=book&q=dune", nil)
	errs := out["errors"].([]any)
	if code != 200 || len(errs) != 1 || strings.Contains(fmt.Sprint(errs), "secret") || len(out["results"].([]any)) != 0 {
		t.Errorf("failing provider: %d %v", code, out)
	}
}

func TestCreateItemFromLookup(t *testing.T) {
	env := newLookupEnv(t)
	alice := signup(t, env.srv.URL, "alice")
	books := alice.mustCreateCollection("Books", "book", "private")
	movies := alice.mustCreateCollection("Movies", "movie", "private")
	path := fmt.Sprintf("/collections/%d/items", books)

	// Provider fills what the user left blank: creator, year, metadata, external ids, cover.
	code, out := alice.do("POST", path, map[string]any{
		"title": "Dune", "lookup": map[string]string{"provider": "fakebooks", "id": "OL1W"}})
	if code != http.StatusCreated {
		t.Fatalf("create: %d %v", code, out)
	}
	if out["creator"] != "Provider Author" || out["year"] != 1965.0 || out["title"] != "Dune" {
		t.Errorf("blanks should be filled, typed title kept: %v", out)
	}
	if out["metadata"].(map[string]any)["description"] != "From provider" ||
		out["externalIds"].(map[string]any)["fakebooks"] != "OL1W" {
		t.Errorf("metadata/ids: %v", out)
	}
	cover, _ := out["coverUrl"].(string)
	if !strings.HasPrefix(cover, fmt.Sprintf("/api/items/%d/cover?v=", int64(out["id"].(float64)))) {
		t.Fatalf("coverUrl: %v", out["coverUrl"])
	}
	// The cover is served from our own storage, to the owner.
	code, hdr, body := alice.getRaw(strings.TrimPrefix(cover, "/api"))
	if code != 200 || !bytes.Equal(body, testPNG) || hdr.Get("Content-Type") != "image/png" ||
		hdr.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(hdr.Get("Cache-Control"), "private") {
		t.Errorf("cover: %d %v", code, hdr)
	}

	// Values the user typed win over the provider's.
	_, out = alice.do("POST", path, map[string]any{
		"title": "Mine", "creator": "Me", "year": 2001, "metadata": map[string]any{"description": "Mine"},
		"lookup": map[string]string{"provider": "fakebooks", "id": "OL1W"}})
	if out["creator"] != "Me" || out["year"] != 2001.0 ||
		out["metadata"].(map[string]any)["description"] != "Mine" ||
		out["metadata"].(map[string]any)["pageCount"] != 412.0 { // provider extras still merged in
		t.Errorf("user values should win: %v", out)
	}

	// A broken cover download does not block the item.
	env.prov.cover = env.coverSrv.URL + "/missing.png"
	code, out = alice.do("POST", path, map[string]any{
		"title": "No cover", "lookup": map[string]string{"provider": "fakebooks", "id": "OL1W"}})
	if code != http.StatusCreated || out["coverUrl"] != nil {
		t.Errorf("cover failure should be non-fatal: %d %v", code, out)
	}
	// A cover host that is not allowed is never contacted.
	env.prov.cover = "http://127.0.0.1:1/x.png"
	code, out = alice.do("POST", path, map[string]any{
		"title": "Blocked host", "lookup": map[string]string{"provider": "fakebooks", "id": "OL1W"}})
	if code != http.StatusCreated || out["coverUrl"] != nil {
		t.Errorf("disallowed cover host: %d %v", code, out)
	}

	// Validation: wrong collection type, unknown provider, lookup on update.
	if code, _ := alice.do("POST", fmt.Sprintf("/collections/%d/items", movies), map[string]any{
		"title": "x", "lookup": map[string]string{"provider": "fakebooks", "id": "OL1W"}}); code != http.StatusBadRequest {
		t.Errorf("provider/type mismatch: got %d, want 400", code)
	}
	if code, _ := alice.do("POST", path, map[string]any{
		"title": "x", "lookup": map[string]string{"provider": "nope", "id": "1"}}); code != http.StatusBadRequest {
		t.Errorf("unknown provider: got %d, want 400", code)
	}
	id := int64(out["id"].(float64))
	if code, _ := alice.do("PATCH", fmt.Sprintf("/items/%d", id), map[string]any{
		"lookup": map[string]string{"provider": "fakebooks", "id": "OL1W"}}); code != http.StatusBadRequest {
		t.Errorf("lookup on update: got %d, want 400", code)
	}

	// If the provider is down, nothing is created and the user gets a clear 502.
	env.prov.fail = true
	before := countItems(t, alice, books)
	code, out = alice.do("POST", path, map[string]any{
		"title": "Offline", "lookup": map[string]string{"provider": "fakebooks", "id": "OL1W"}})
	if code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(out["error"]), "Fake fakebooks") {
		t.Errorf("provider down: %d %v", code, out)
	}
	if countItems(t, alice, books) != before {
		t.Error("a failed lookup must not create an item")
	}
}

func countItems(t *testing.T, c *client, cid int64) int {
	t.Helper()
	_, out := c.do("GET", fmt.Sprintf("/collections/%d", cid), nil)
	return int(out["itemCount"].(float64))
}

func TestCoverAccessControl(t *testing.T) {
	env := newLookupEnv(t)
	alice := signup(t, env.srv.URL, "alice")
	bob := signup(t, env.srv.URL, "bob")
	anon := newClient(t, env.srv.URL)

	pub := alice.mustCreateCollection("Public", "book", "public")
	priv := alice.mustCreateCollection("Private", "book", "private")
	mk := func(cid int64, vis string) string {
		_, out := alice.do("POST", fmt.Sprintf("/collections/%d/items", cid), map[string]any{
			"title": "t", "visibility": vis,
			"lookup": map[string]string{"provider": "fakebooks", "id": "OL1W"}})
		c, _ := out["coverUrl"].(string)
		if c == "" {
			t.Fatalf("no cover: %v", out)
		}
		return strings.TrimPrefix(c, "/api")
	}
	cases := []struct {
		name, url string
		anon, bob bool // can they fetch it?
	}{
		{"inherit-public", mk(pub, "inherit"), true, true},
		{"explicit-public in private collection", mk(priv, "public"), true, true},
		{"explicit-private in public collection", mk(pub, "private"), false, false},
		{"inherit-private", mk(priv, "inherit"), false, false},
	}
	for _, tc := range cases {
		for who, c := range map[string]*client{"owner": alice, "anonymous": anon, "other user": bob} {
			want := who == "owner" || (who == "anonymous" && tc.anon) || (who == "other user" && tc.bob)
			code, _, _ := c.getRaw(tc.url)
			if (code == 200) != want {
				t.Errorf("%s / %s: got %d, want allowed=%v", tc.name, who, code, want)
			}
			if !want && code != http.StatusNotFound {
				t.Errorf("%s / %s: denial must be 404, got %d", tc.name, who, code)
			}
		}
	}
	// Public item JSON from the public API exposes the cover URL but never the storage name.
	_, out := anon.do("GET", fmt.Sprintf("/u/alice/collections/%s", "public"), nil)
	for _, it := range out["items"].([]any) {
		m := it.(map[string]any)
		if _, leaked := m["coverPath"]; leaked || strings.Contains(fmt.Sprint(m["coverUrl"]), ".png") {
			t.Errorf("storage name leaked: %v", m)
		}
	}
	if code, _, _ := anon.getRaw("/items/999999/cover"); code != http.StatusNotFound {
		t.Errorf("missing item cover: %d", code)
	}
}

func TestCoverUploadAndDelete(t *testing.T) {
	env := newLookupEnv(t)
	alice := signup(t, env.srv.URL, "alice")
	bob := signup(t, env.srv.URL, "bob")
	cid := alice.mustCreateCollection("Stuff", "custom", "public")
	iid := alice.mustCreateItem(cid, "Thing", "")
	path := fmt.Sprintf("/items/%d/cover", iid)

	code, out := alice.upload(path, "cover.png", testPNG)
	if code != 200 || out["coverUrl"] == nil {
		t.Fatalf("upload: %d %v", code, out)
	}
	// The upload is re-encoded (see TestCoverUploadStripsLocationMetadata), but is still the same picture.
	code, _, uploaded := alice.getRaw(path)
	if _, _, err := image.Decode(bytes.NewReader(uploaded)); code != 200 || err != nil {
		t.Errorf("serve uploaded cover: %d, decode error %v", code, err)
	}

	// The server sniffs content: HTML or SVG with an image name/content-type is refused.
	for name, data := range map[string][]byte{
		"evil.png":  []byte("<html><script>alert(1)</script></html>"),
		"evil.svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg" onload="alert(1)"/>`),
		"empty.png": {},
	} {
		if code, _ := alice.upload(path, name, data); code != http.StatusUnsupportedMediaType {
			t.Errorf("%s: got %d, want 415", name, code)
		}
	}
	if code, _ := alice.upload(path, "big.png", append(append([]byte{}, testPNG...), make([]byte, images.MaxBytes+10)...)); code != http.StatusRequestEntityTooLarge {
		t.Errorf("oversize: got %d, want 413", code)
	}
	// Failed uploads leave the existing cover alone.
	if code, _, body := alice.getRaw(path); code != 200 || !bytes.Equal(body, uploaded) {
		t.Errorf("cover changed by a rejected upload: %d", code)
	}

	// Other users cannot replace or remove it.
	if code, _ := bob.upload(path, "cover.png", testPNG); code != http.StatusNotFound {
		t.Errorf("non-owner upload: got %d, want 404", code)
	}
	if code, _ := bob.do("DELETE", path, nil); code != http.StatusNotFound {
		t.Errorf("non-owner delete: got %d, want 404", code)
	}
	if code, _ := newClient(t, env.srv.URL).upload(path, "cover.png", testPNG); code != http.StatusUnauthorized {
		t.Errorf("anonymous upload: got %d, want 401", code)
	}

	if code, out := alice.do("DELETE", path, nil); code != 200 || out["coverUrl"] != nil {
		t.Errorf("delete: %d %v", code, out)
	}
	if code, _, _ := alice.getRaw(path); code != http.StatusNotFound {
		t.Errorf("cover should be gone: %d", code)
	}
}

func TestLookupDetails(t *testing.T) {
	env := newLookupEnv(t)
	alice := signup(t, env.srv.URL, "alice")
	anon := newClient(t, env.srv.URL)

	if code, _ := anon.do("GET", "/lookup/details?provider=fakebooks&id=OL1W", nil); code != http.StatusUnauthorized {
		t.Errorf("anonymous: got %d, want 401", code)
	}

	code, out := alice.do("GET", "/lookup/details?provider=fakebooks&id=OL1W", nil)
	if code != 200 {
		t.Fatalf("details: %d %v", code, out)
	}
	meta, _ := out["metadata"].(map[string]any)
	if out["title"] != "Provider Title" || out["creator"] != "Provider Author" || out["year"] != 1965.0 ||
		out["provider"] != "fakebooks" || out["id"] != "OL1W" ||
		meta["description"] != "From provider" || meta["pageCount"] != 412.0 {
		t.Errorf("unexpected details: %v", out)
	}
	// The browser never gets image URLs from this endpoint: the server downloads covers itself.
	for k := range out {
		if strings.Contains(strings.ToLower(k), "cover") || strings.Contains(strings.ToLower(k), "image") {
			t.Errorf("details must not expose image fields, found %q", k)
		}
	}
	if strings.Contains(fmt.Sprint(out), env.coverSrv.URL) {
		t.Errorf("cover URL leaked into the response: %v", out)
	}

	for name, path := range map[string]string{
		"unknown provider": "/lookup/details?provider=nope&id=1",
		"missing provider": "/lookup/details?id=1",
		"missing id":       "/lookup/details?provider=fakebooks",
		"huge id":          "/lookup/details?provider=fakebooks&id=" + strings.Repeat("x", 65),
	} {
		if code, _ := alice.do("GET", path, nil); code != http.StatusBadRequest {
			t.Errorf("%s: got %d, want 400", name, code)
		}
	}

	// A failing provider yields a clear 502 without upstream details.
	env.prov.fail = true
	code, out = alice.do("GET", "/lookup/details?provider=fakebooks&id=OL1W", nil)
	if code != http.StatusBadGateway || strings.Contains(fmt.Sprint(out), "boom") || !strings.Contains(fmt.Sprint(out["error"]), "Fake fakebooks") {
		t.Errorf("provider down: %d %v", code, out)
	}
}
