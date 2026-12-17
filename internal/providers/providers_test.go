package providers

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/time/rate"
)

const testUA = "Shelfie/0.1(+https://example.test; test@example.test)"

func fast() *rate.Limiter { return rate.NewLimiter(rate.Inf, 1) }

func serve(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	return s
}

func TestOpenLibrarySearchAndDetails(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") != testUA {
			t.Errorf("missing identifying User-Agent, got %q", r.Header.Get("User-Agent"))
		}
		switch r.URL.Path {
		case "/search.json":
			if got := r.URL.Query().Get("q"); got != "isbn:9780441172719" {
				t.Errorf("ISBN with dashes should be normalised, got q=%q", got)
			}
			fmt.Fprint(w, `{"docs":[
				{"key":"/works/OL893415W","title":"Dune","author_name":["Frank Herbert"],"first_publish_year":1965,"cover_i":8231856},
				{"key":"/works/bogus","title":"Skipped"}]}`)
		case "/works/OL893415W.json":
			fmt.Fprint(w, `{"title":"Dune","description":{"type":"/type/text","value":"Epic desert planet saga."},
				"subjects":["Science fiction"],"covers":[-1,8231856],"first_publish_date":"1965",
				"authors":[{"author":{"key":"/authors/OL79034A"}}]}`)
		case "/authors/OL79034A.json":
			fmt.Fprint(w, `{"name":"Frank Herbert"}`)
		default:
			http.NotFound(w, r)
		}
	})
	o := NewOpenLibrary(NewClient(testUA))
	o.base, o.coversBase, o.lim = srv.URL, "https://covers.example", fast()

	res, err := o.Search(context.Background(), "978-0-441-17271-9")
	if err != nil {
		t.Fatal(err)
	}
	if len(res) != 1 {
		t.Fatalf("want 1 valid result (bogus key skipped), got %d", len(res))
	}
	r := res[0]
	if r.ID != "OL893415W" || r.Title != "Dune" || r.Creator != "Frank Herbert" || *r.Year != 1965 ||
		r.CoverURL != "https://covers.example/b/id/8231856-L.jpg" || r.Provider != "openlibrary" || r.Type != "book" {
		t.Errorf("unexpected result: %+v", r)
	}

	d, err := o.Details(context.Background(), "OL893415W")
	if err != nil {
		t.Fatal(err)
	}
	if d.Creator != "Frank Herbert" || d.Metadata["description"] != "Epic desert planet saga." ||
		d.FullCoverURL != "https://covers.example/b/id/8231856-L.jpg" { // -1 (deleted cover) skipped
		t.Errorf("unexpected details: %+v", d)
	}
	if _, err := o.Details(context.Background(), "../etc/passwd"); err == nil {
		t.Error("malformed ids must be rejected before any request is made")
	}
}

func TestOpenLibraryDetailsFallsBackToSearchCover(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/search.json":
			if got := r.URL.Query().Get("q"); got != "key:/works/OL262758W" {
				t.Errorf("unexpected fallback query %q", got)
			}
			fmt.Fprint(w, `{"docs":[{"key":"/works/OL262758W","cover_i":4242}]}`)
		case "/works/OL262758W.json":
			fmt.Fprint(w, `{"title":"No Covers List"}`)
		default:
			http.NotFound(w, r)
		}
	})
	o := NewOpenLibrary(NewClient(testUA))
	o.base, o.coversBase, o.lim = srv.URL, "https://covers.example", fast()
	d, err := o.Details(context.Background(), "OL262758W")
	if err != nil {
		t.Fatal(err)
	}
	if d.FullCoverURL != "https://covers.example/b/id/4242-L.jpg" {
		t.Errorf("want search-cover fallback, got %q", d.FullCoverURL)
	}
}

func TestGoogleBooks(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("key") != "gb-key" {
			t.Errorf("API key not sent")
		}
		if strings.HasSuffix(r.URL.Path, "/volumes") {
			fmt.Fprint(w, `{"items":[{"id":"abcd1234","volumeInfo":{"title":"Neuromancer","authors":["William Gibson"],
				"publishedDate":"1984-07-01","description":"<p>Cyberspace <b>cowboy</b> &amp; AI.</p>",
				"imageLinks":{"thumbnail":"http://books.google.com/books/content?id=abcd1234&zoom=1&edge=curl"}}}]}`)
			return
		}
		fmt.Fprint(w, `{"id":"abcd1234","volumeInfo":{"title":"Neuromancer","authors":["William Gibson"],"publishedDate":"1984",
			"pageCount":271,"publisher":"Ace","categories":["Fiction"],
			"industryIdentifiers":[{"type":"ISBN_13","identifier":"9780441569595"}],
			"imageLinks":{"thumbnail":"http://x/t","large":"http://books.google.com/large?edge=curl&a=1"}}}`)
	})
	g := NewGoogleBooks(NewClient(testUA), "gb-key")
	g.base, g.lim = srv.URL, fast()

	res, err := g.Search(context.Background(), "neuromancer")
	if err != nil || len(res) != 1 {
		t.Fatalf("search: %v %v", res, err)
	}
	if res[0].CoverURL != "https://books.google.com/books/content?id=abcd1234&zoom=1" {
		t.Errorf("cover should be https without curl: %q", res[0].CoverURL)
	}
	if res[0].Summary != "Cyberspace cowboy & AI." {
		t.Errorf("html not stripped: %q", res[0].Summary)
	}
	d, err := g.Details(context.Background(), "abcd1234")
	if err != nil {
		t.Fatal(err)
	}
	if d.FullCoverURL != "https://books.google.com/large?a=1" || d.Metadata["isbn13"] != "9780441569595" ||
		d.Metadata["pageCount"] != 271 || *d.Year != 1984 {
		t.Errorf("unexpected details: %+v", d)
	}
}

func TestTMDBSearchDetailsAndAuthModes(t *testing.T) {
	var lastAuth, lastKey string
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		lastAuth, lastKey = r.Header.Get("Authorization"), r.URL.Query().Get("api_key")
		switch r.URL.Path {
		case "/search/multi":
			fmt.Fprint(w, `{"results":[
				{"id":348,"media_type":"movie","title":"Alien","release_date":"1979-05-25","overview":"In space...","poster_path":"/a.jpg"},
				{"id":1,"media_type":"person","name":"Someone"},
				{"id":1396,"media_type":"tv","name":"Breaking Bad","first_air_date":"2008-01-20"}]}`)
		case "/movie/348":
			fmt.Fprint(w, `{"title":"Alien","release_date":"1979-05-25","overview":"In space...","runtime":117,
				"genres":[{"name":"Horror"}],"poster_path":"/a.jpg","external_ids":{"imdb_id":"tt0078748"},
				"credits":{"crew":[{"job":"Director","name":"Ridley Scott"},{"job":"Writer","name":"Dan O'Bannon"}]}}`)
		case "/tv/1396":
			fmt.Fprint(w, `{"name":"Breaking Bad","first_air_date":"2008-01-20","number_of_seasons":5,
				"created_by":[{"name":"Vince Gilligan"}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	tm := NewTMDB(NewClient(testUA), "v3key")
	tm.base, tm.imgBase, tm.lim = srv.URL, "https://img.example/t/p", fast()

	res, err := tm.Search(context.Background(), "alien")
	if err != nil {
		t.Fatal(err)
	}
	if lastKey != "v3key" || lastAuth != "" {
		t.Errorf("v3 key should go in the query: key=%q auth=%q", lastKey, lastAuth)
	}
	if len(res) != 2 || res[0].ID != "movie:348" || res[1].ID != "tv:1396" { // person filtered out
		t.Fatalf("unexpected results: %+v", res)
	}
	if res[0].CoverURL != "https://img.example/t/p/w342/a.jpg" || *res[0].Year != 1979 || res[0].Type != "movie" {
		t.Errorf("unexpected movie result: %+v", res[0])
	}

	d, err := tm.Details(context.Background(), "movie:348")
	if err != nil {
		t.Fatal(err)
	}
	if d.Creator != "Ridley Scott" || d.Metadata["runtime"] != 117 || d.ExternalIDs["imdb"] != "tt0078748" ||
		d.FullCoverURL != "https://img.example/t/p/w780/a.jpg" {
		t.Errorf("unexpected movie details: %+v", d)
	}
	tv, err := tm.Details(context.Background(), "tv:1396")
	if err != nil {
		t.Fatal(err)
	}
	if tv.Title != "Breaking Bad" || tv.Creator != "Vince Gilligan" || tv.Metadata["seasons"] != 5 || tv.Metadata["kind"] != "tv" {
		t.Errorf("unexpected tv details: %+v", tv)
	}
	if _, err := tm.Details(context.Background(), "person:1"); err == nil {
		t.Error("only movie:/tv: ids are valid")
	}

	// A v4 read-access token (JWT) is sent as a Bearer header instead.
	tm.key = "eyJhbGciOi.payload.sig"
	if _, err := tm.Search(context.Background(), "alien2"); err != nil {
		t.Fatal(err)
	}
	if lastAuth != "Bearer eyJhbGciOi.payload.sig" || lastKey != "" {
		t.Errorf("v4 token should use Authorization header: auth=%q key=%q", lastAuth, lastKey)
	}
}

func TestIGDBTokenCachingRefreshAndEscaping(t *testing.T) {
	var tokenCalls, queryCalls atomic.Int32
	var lastBody string
	revokeFirst := true
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/token":
			n := tokenCalls.Add(1)
			if r.URL.Query().Get("client_id") != "cid" || r.URL.Query().Get("client_secret") != "sec" ||
				r.URL.Query().Get("grant_type") != "client_credentials" {
				t.Errorf("bad token request: %s", r.URL.RawQuery)
			}
			fmt.Fprintf(w, `{"access_token":"tok%d","expires_in":3600}`, n)
		case "/games":
			queryCalls.Add(1)
			b, _ := io.ReadAll(r.Body)
			lastBody = string(b)
			if r.Header.Get("Client-ID") != "cid" {
				t.Errorf("Client-ID header missing")
			}
			if revokeFirst && r.Header.Get("Authorization") == "Bearer tok1" {
				revokeFirst = false
				http.Error(w, "revoked", http.StatusUnauthorized)
				return
			}
			if r.Header.Get("Authorization") != "Bearer tok2" && !strings.Contains(lastBody, "where id") {
				// after the forced refresh every call must use the new token
				t.Errorf("unexpected auth %q", r.Header.Get("Authorization"))
			}
			if strings.Contains(lastBody, "where id") {
				fmt.Fprint(w, `[{"id":1942,"name":"The Witcher 3","first_release_date":1431993600,"summary":"RPG",
					"cover":{"image_id":"co1wyy"},"genres":[{"name":"RPG"}],"platforms":[{"name":"PC"}],
					"url":"https://www.igdb.com/games/the-witcher-3","involved_companies":[
					{"developer":false,"company":{"name":"Publisher Co"}},{"developer":true,"company":{"name":"CD Projekt RED"}}]}]`)
				return
			}
			fmt.Fprint(w, `[{"id":1942,"name":"The Witcher 3","first_release_date":1431993600,"cover":{"image_id":"co1wyy"},
				"involved_companies":[{"developer":false,"company":{"name":"Publisher Co"}},{"developer":true,"company":{"name":"CD Projekt RED"}}]}]`)
		}
	})
	g := NewIGDB(NewClient(testUA), "cid", "sec")
	g.base, g.tokenURL, g.imgBase, g.lim = srv.URL, srv.URL+"/token", "https://img.example/igdb", fast()

	res, err := g.Search(context.Background(), `Say "hi" \ there`)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(lastBody, `search "Say \"hi\" \\ there";`) {
		t.Errorf("query not escaped: %q", lastBody)
	}
	if tokenCalls.Load() != 2 || queryCalls.Load() != 2 {
		t.Errorf("a 401 should trigger exactly one token refresh and retry: tokens=%d queries=%d", tokenCalls.Load(), queryCalls.Load())
	}
	if len(res) != 1 || res[0].Title != "The Witcher 3" || res[0].Creator != "CD Projekt RED" || *res[0].Year != 2015 ||
		res[0].CoverURL != "https://img.example/igdb/t_cover_big/co1wyy.jpg" {
		t.Errorf("unexpected result: %+v", res)
	}

	// The token is cached for subsequent calls.
	if _, err := g.Details(context.Background(), "1942"); err != nil {
		t.Fatal(err)
	}
	if tokenCalls.Load() != 2 {
		t.Errorf("token should be cached, got %d token requests", tokenCalls.Load())
	}
	d, _ := g.Details(context.Background(), "1942")
	if d.Metadata["platforms"].([]string)[0] != "PC" || d.FullCoverURL != "https://img.example/igdb/t_720p/co1wyy.jpg" ||
		d.Metadata["igdbUrl"] != "https://www.igdb.com/games/the-witcher-3" {
		t.Errorf("unexpected details: %+v", d)
	}
	if _, err := g.Details(context.Background(), "1; drop"); err == nil {
		t.Error("non-numeric ids must be rejected (they are interpolated into the query)")
	}
}

func TestErrorsNeverLeakAPIKeys(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {})
	url := srv.URL
	srv.Close() // connection refused: Go's error text would normally include the full URL
	tm := NewTMDB(NewClient(testUA), "SUPERSECRETKEY")
	tm.base, tm.lim = url, fast()
	_, err := tm.Search(context.Background(), "x")
	if err == nil {
		t.Fatal("expected an error")
	}
	if strings.Contains(err.Error(), "SUPERSECRETKEY") || strings.Contains(err.Error(), "api_key") {
		t.Errorf("error leaks the API key: %v", err)
	}

	bad := serve(t, func(w http.ResponseWriter, r *http.Request) { http.Error(w, "nope", 500) })
	tm.base = bad.URL
	_, err = tm.Search(context.Background(), "y")
	var se *StatusError
	if !errors.As(err, &se) || se.Code != 500 || strings.Contains(err.Error(), "SUPERSECRETKEY") {
		t.Errorf("want StatusError 500 without the key, got %v", err)
	}
}

type fakeProvider struct {
	name, typ string
	res       []Result
	err       error
	delay     time.Duration
}

func (f fakeProvider) Name() string  { return f.name }
func (f fakeProvider) Label() string { return strings.ToUpper(f.name) }
func (f fakeProvider) Type() string  { return f.typ }
func (f fakeProvider) Search(ctx context.Context, q string) ([]Result, error) {
	select {
	case <-time.After(f.delay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return f.res, f.err
}
func (f fakeProvider) Details(context.Context, string) (*Result, error) {
	return nil, errors.New("n/a")
}

func TestRegistrySearchAll(t *testing.T) {
	mk := func(p string, titles ...string) []Result {
		var out []Result
		for _, ti := range titles {
			out = append(out, Result{Provider: p, Title: ti})
		}
		return out
	}
	reg := NewRegistry(
		fakeProvider{name: "a", typ: "book", res: mk("a", "a1", "a2", "a3")},
		fakeProvider{name: "b", typ: "book", res: mk("b", "b1")},
		fakeProvider{name: "c", typ: "book", err: errors.New("boom secret detail")},
		fakeProvider{name: "m", typ: "movie", res: mk("m", "m1")},
	)
	var logged []string
	reg.OnError = func(p string, err error) { logged = append(logged, p+": "+err.Error()) }
	res, errs := reg.SearchAll(context.Background(), "book", "q", "")
	if len(logged) != 1 || logged[0] != "c: boom secret detail" {
		t.Errorf("operators should get the real error in logs: %v", logged)
	}
	var titles []string
	for _, r := range res {
		titles = append(titles, r.Title)
	}
	if strings.Join(titles, ",") != "a1,b1,a2,a3" { // interleaved, movie provider excluded
		t.Errorf("unexpected merge order: %v", titles)
	}
	if len(errs) != 1 || errs[0].Provider != "c" || strings.Contains(errs[0].Message, "secret") {
		t.Errorf("failing provider should be reported generically: %+v", errs)
	}
	if res, _ := reg.SearchAll(context.Background(), "book", "q", "b"); len(res) != 1 || res[0].Title != "b1" {
		t.Errorf("provider filter: %+v", res)
	}
	if res, _ := reg.SearchAll(context.Background(), "book", "q", "m"); len(res) != 0 {
		t.Errorf("a provider of another type must not run: %+v", res)
	}
	if res, errs := reg.SearchAll(context.Background(), "custom", "q", ""); len(res) != 0 || len(errs) != 0 {
		t.Errorf("custom collections have no providers")
	}
}

func TestFromOptionsEnablesOnlyConfiguredProviders(t *testing.T) {
	names := func(r *Registry, typ string) string {
		var n []string
		for _, p := range r.ForType(typ) {
			n = append(n, p.Name())
		}
		return strings.Join(n, ",")
	}
	none := FromOptions(Options{UserAgent: testUA})
	if names(none, "book") != "openlibrary" || names(none, "movie") != "" || names(none, "game") != "" {
		t.Errorf("no keys: Open Library only, got book=%q movie=%q game=%q", names(none, "book"), names(none, "movie"), names(none, "game"))
	}
	all := FromOptions(Options{UserAgent: testUA, TMDBAPIKey: "k", IGDBClientID: "i", IGDBClientSecret: "s", GoogleBooksAPIKey: "g"})
	if names(all, "book") != "openlibrary,googlebooks" || names(all, "movie") != "tmdb" || names(all, "game") != "igdb" {
		t.Errorf("all keys: every provider expected, got %q %q %q", names(all, "book"), names(all, "movie"), names(all, "game"))
	}
	if FromOptions(Options{IGDBClientID: "i"}).ForType("game") != nil {
		t.Error("IGDB needs both id and secret")
	}
}
