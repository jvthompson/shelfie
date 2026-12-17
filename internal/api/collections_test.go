package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// signup registers a user and returns a signed-in client.
func signup(t *testing.T, base, name string) *client {
	t.Helper()
	c := newClient(t, base)
	code, out := c.do("POST", "/auth/register", map[string]string{
		"username": name, "email": name + "@example.com", "password": "password123"})
	if code != http.StatusCreated {
		t.Fatalf("signup %s: %d %v", name, code, out)
	}
	return c
}

func (c *client) mustCreateCollection(name, typ, vis string) int64 {
	c.t.Helper()
	code, out := c.do("POST", "/collections", map[string]any{"name": name, "type": typ, "visibility": vis})
	if code != http.StatusCreated {
		c.t.Fatalf("create collection %q: %d %v", name, code, out)
	}
	return int64(out["id"].(float64))
}

func (c *client) mustCreateItem(cid int64, title, vis string) int64 {
	c.t.Helper()
	body := map[string]any{"title": title, "notes": "secret notes for " + title}
	if vis != "" {
		body["visibility"] = vis
	}
	code, out := c.do("POST", fmt.Sprintf("/collections/%d/items", cid), body)
	if code != http.StatusCreated {
		c.t.Fatalf("create item %q: %d %v", title, code, out)
	}
	return int64(out["id"].(float64))
}

// itemTitles fetches a public collection page and returns the titles it lists.
func (c *client) publicTitles(user, slug string) (int, []string) {
	c.t.Helper()
	code, out := c.do("GET", fmt.Sprintf("/u/%s/collections/%s", user, slug), nil)
	var titles []string
	if items, ok := out["items"].([]any); ok {
		for _, it := range items {
			m := it.(map[string]any)
			if _, has := m["notes"]; has {
				c.t.Errorf("public response leaked notes: %v", m)
			}
			titles = append(titles, m["title"].(string))
		}
	}
	return code, titles
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// TestVisibilityMatrix covers every collection x item visibility combination as seen by
// an anonymous viewer, another signed-in user, and the owner.
func TestVisibilityMatrix(t *testing.T) {
	srv := newTestServer(t)
	alice := signup(t, srv.URL, "alice")
	pub := alice.mustCreateCollection("Public Shelf", "book", "public")
	priv := alice.mustCreateCollection("Private Shelf", "book", "private")

	ids := map[string]int64{
		"pub-inherit":  alice.mustCreateItem(pub, "pub-inherit", ""),
		"pub-public":   alice.mustCreateItem(pub, "pub-public", "public"),
		"pub-private":  alice.mustCreateItem(pub, "pub-private", "private"),
		"priv-inherit": alice.mustCreateItem(priv, "priv-inherit", ""),
		"priv-public":  alice.mustCreateItem(priv, "priv-public", "public"),
		"priv-private": alice.mustCreateItem(priv, "priv-private", "private"),
	}
	visible := map[string]bool{
		"pub-inherit": true, "pub-public": true, "pub-private": false,
		"priv-inherit": false, "priv-public": true, "priv-private": false,
	}

	bob := signup(t, srv.URL, "bob")
	anon := newClient(t, srv.URL)

	for _, viewer := range []struct {
		name string
		c    *client
	}{{"anonymous", anon}, {"other user", bob}} {
		t.Run(viewer.name, func(t *testing.T) {
			vc := viewer.c
			vc.t = t
			// Public collection lists only its effectively-public items.
			code, titles := vc.publicTitles("alice", "public-shelf")
			if code != 200 {
				t.Fatalf("public collection: %d", code)
			}
			for _, k := range []string{"pub-inherit", "pub-public", "pub-private"} {
				if contains(titles, k) != visible[k] {
					t.Errorf("%s listed=%v, want %v", k, contains(titles, k), visible[k])
				}
			}
			// A private collection page is a 404 even though it holds a public item.
			if code, _ := vc.publicTitles("alice", "private-shelf"); code != http.StatusNotFound {
				t.Errorf("private collection page: got %d, want 404", code)
			}
			// Direct item links follow the item's effective visibility.
			for k, id := range ids {
				code, out := vc.do("GET", fmt.Sprintf("/u/alice/items/%d", id), nil)
				want := http.StatusNotFound
				if visible[k] {
					want = http.StatusOK
				}
				if code != want {
					t.Errorf("item %s: got %d, want %d", k, code, want)
				}
				if code == 200 {
					item := out["item"].(map[string]any)
					if _, has := item["notes"]; has {
						t.Errorf("item %s leaked notes", k)
					}
					if item["collectionId"].(float64) != 0 {
						t.Errorf("item %s leaked collection id", k)
					}
				}
			}
			// Profile: lists only the public collection, and the public item that sits in
			// the private collection without naming that collection.
			code, out := vc.do("GET", "/u/alice", nil)
			if code != 200 {
				t.Fatalf("profile: %d", code)
			}
			cols := out["collections"].([]any)
			if len(cols) != 1 || cols[0].(map[string]any)["name"] != "Public Shelf" {
				t.Errorf("profile collections wrong: %v", cols)
			}
			if cols[0].(map[string]any)["itemCount"].(float64) != 2 {
				t.Errorf("public item count should be 2, got %v", cols[0].(map[string]any)["itemCount"])
			}
			loose := out["items"].([]any)
			if len(loose) != 1 || loose[0].(map[string]any)["title"] != "priv-public" {
				t.Errorf("profile loose items wrong: %v", loose)
			}
			raw, _ := json.Marshal(out)
			if strings.Contains(string(raw), "Private Shelf") || strings.Contains(string(raw), "secret notes") {
				t.Errorf("profile leaked private data: %s", raw)
			}
		})
	}

	t.Run("owner sees everything", func(t *testing.T) {
		alice.t = t
		code, titles := alice.publicTitlesOwner("alice", "private-shelf")
		if code != 200 || len(titles) != 3 {
			t.Errorf("owner should see all 3 items in private shelf: %d %v", code, titles)
		}
		code, out := alice.do("GET", fmt.Sprintf("/items/%d", ids["priv-private"]), nil)
		if code != 200 || out["notes"] == nil || out["effectiveVisibility"] != "private" {
			t.Errorf("owner item view: %d %v", code, out)
		}
	})

	t.Run("flipping the collection flips inherited items only", func(t *testing.T) {
		alice.t = t
		if code, _ := alice.do("PATCH", fmt.Sprintf("/collections/%d", pub), map[string]string{"visibility": "private"}); code != 200 {
			t.Fatal("patch collection")
		}
		if code, _ := anon.do("GET", "/u/alice/collections/public-shelf", nil); code != http.StatusNotFound {
			t.Errorf("collection now private, got %d", code)
		}
		anon.t = t
		// pub-public keeps its override; pub-inherit is now hidden.
		if code, _ := anon.do("GET", fmt.Sprintf("/u/alice/items/%d", ids["pub-public"]), nil); code != 200 {
			t.Errorf("explicit public item should stay public, got %d", code)
		}
		if code, _ := anon.do("GET", fmt.Sprintf("/u/alice/items/%d", ids["pub-inherit"]), nil); code != http.StatusNotFound {
			t.Errorf("inherited item should now be hidden, got %d", code)
		}
	})
}

// publicTitlesOwner is publicTitles without the notes-leak assertion (owners may see notes).
func (c *client) publicTitlesOwner(user, slug string) (int, []string) {
	code, out := c.do("GET", fmt.Sprintf("/u/%s/collections/%s", user, slug), nil)
	var titles []string
	if items, ok := out["items"].([]any); ok {
		for _, it := range items {
			titles = append(titles, it.(map[string]any)["title"].(string))
		}
	}
	return code, titles
}

func TestOwnershipIsolation(t *testing.T) {
	srv := newTestServer(t)
	alice := signup(t, srv.URL, "alice")
	bob := signup(t, srv.URL, "bob")
	cid := alice.mustCreateCollection("Mine", "movie", "public")
	iid := alice.mustCreateItem(cid, "Alien", "")

	cpath := fmt.Sprintf("/collections/%d", cid)
	ipath := fmt.Sprintf("/items/%d", iid)
	for _, tc := range []struct{ method, path string }{
		{"GET", cpath}, {"PATCH", cpath}, {"DELETE", cpath},
		{"GET", cpath + "/items"}, {"POST", cpath + "/items"},
		{"GET", ipath}, {"PATCH", ipath}, {"DELETE", ipath},
	} {
		var body any
		switch tc.method {
		case "PATCH":
			body = map[string]string{"visibility": "private"}
			if tc.path == cpath {
				body = map[string]string{"name": "hacked"}
			}
		case "POST":
			body = map[string]string{"title": "injected"}
		}
		if code, _ := bob.do(tc.method, tc.path, body); code != http.StatusNotFound {
			t.Errorf("bob %s %s: got %d, want 404", tc.method, tc.path, code)
		}
	}

	anon := newClient(t, srv.URL)
	for _, p := range []string{"/collections", cpath, ipath} {
		if code, _ := anon.do("GET", p, nil); code != http.StatusUnauthorized {
			t.Errorf("anonymous GET %s: got %d, want 401", p, code)
		}
	}

	// Alice's data is untouched.
	if code, out := alice.do("GET", ipath, nil); code != 200 || out["title"] != "Alien" {
		t.Errorf("alice's item changed: %d %v", code, out)
	}
	if code, _ := alice.do("GET", cpath, nil); code != 200 {
		t.Errorf("alice's collection missing: %d", code)
	}
}

func TestRatings(t *testing.T) {
	srv := newTestServer(t)
	alice := signup(t, srv.URL, "alice")
	cid := alice.mustCreateCollection("Games", "game", "private")
	iid := alice.mustCreateItem(cid, "Celeste", "")
	path := fmt.Sprintf("/items/%d", iid)

	if code, out := alice.do("PATCH", path, map[string]any{"rating": 3.5}); code != 200 || out["rating"] != 3.5 {
		t.Fatalf("set 3.5: %d %v", code, out)
	}
	for _, bad := range []any{3.3, 0, 0.25, 5.5, "four"} {
		if code, _ := alice.do("PATCH", path, map[string]any{"rating": bad}); code != http.StatusBadRequest {
			t.Errorf("rating %v: got %d, want 400", bad, code)
		}
	}
	// The lowest rating is half a star.
	if code, out := alice.do("PATCH", path, map[string]any{"rating": 0.5}); code != 200 || out["rating"] != 0.5 {
		t.Errorf("set 0.5: %d %v", code, out)
	}
	if code, out := alice.do("PATCH", path, map[string]any{"rating": 3.5}); code != 200 || out["rating"] != 3.5 {
		t.Fatalf("reset 3.5: %d %v", code, out)
	}
	// Updating another field leaves the rating alone.
	if code, out := alice.do("PATCH", path, map[string]any{"notes": "great"}); code != 200 || out["rating"] != 3.5 {
		t.Errorf("rating should be unchanged: %d %v", code, out)
	}
	// Explicit null clears it.
	if code, out := alice.do("PATCH", path, map[string]any{"rating": nil}); code != 200 || out["rating"] != nil {
		t.Errorf("null should clear rating: %d %v", code, out)
	}
	if code, out := alice.do("PATCH", path, map[string]any{"rating": 5}); code != 200 || out["rating"] != 5.0 {
		t.Errorf("set 5: %d %v", code, out)
	}
}

func TestCollectionSlugsAndValidation(t *testing.T) {
	srv := newTestServer(t)
	alice := signup(t, srv.URL, "alice")
	bob := signup(t, srv.URL, "bob")

	_, a := alice.do("POST", "/collections", map[string]any{"name": "My Movies", "type": "movie"})
	_, b := alice.do("POST", "/collections", map[string]any{"name": "My Movies", "type": "movie"})
	_, c := bob.do("POST", "/collections", map[string]any{"name": "My Movies", "type": "movie"})
	if a["slug"] != "my-movies" || b["slug"] != "my-movies-2" || c["slug"] != "my-movies" {
		t.Errorf("slugs: %v %v %v", a["slug"], b["slug"], c["slug"])
	}
	if a["visibility"] != "private" {
		t.Errorf("collections should default to private, got %v", a["visibility"])
	}
	for _, bad := range []map[string]any{
		{"type": "movie"},
		{"name": "x"},
		{"name": "x", "type": "vinyl"},
		{"name": "x", "type": "book", "visibility": "friends"},
		{"name": "x", "type": "book", "fieldDefs": map[string]any{"not": "array"}},
	} {
		if code, _ := alice.do("POST", "/collections", bad); code != http.StatusBadRequest {
			t.Errorf("%v: got %d, want 400", bad, code)
		}
	}
	// Type is immutable.
	id := int64(a["id"].(float64))
	if code, _ := alice.do("PATCH", fmt.Sprintf("/collections/%d", id), map[string]string{"type": "book"}); code != http.StatusBadRequest {
		t.Errorf("type change: got %d, want 400", code)
	}
	// Items default to inherit; deleting the collection removes its items.
	iid := alice.mustCreateItem(id, "Heat", "")
	if code, out := alice.do("GET", fmt.Sprintf("/items/%d", iid), nil); code != 200 || out["visibility"] != "inherit" {
		t.Errorf("item default visibility: %d %v", code, out)
	}
	if code, _ := alice.do("DELETE", fmt.Sprintf("/collections/%d", id), nil); code != http.StatusNoContent {
		t.Fatalf("delete collection: %d", code)
	}
	if code, _ := alice.do("GET", fmt.Sprintf("/items/%d", iid), nil); code != http.StatusNotFound {
		t.Errorf("item should be gone with its collection, got %d", code)
	}
}

// titlesOf lists the item titles of a response body's "items" array, or of a bare array.
func titlesOf(t *testing.T, c *client, path string) []string {
	t.Helper()
	resp, err := c.c.Get(c.base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Fatalf("GET %s: %d", path, resp.StatusCode)
	}
	var raw json.RawMessage
	if err := json.NewDecoder(resp.Body).Decode(&raw); err != nil {
		t.Fatal(err)
	}
	var wrapped struct {
		Items []struct{ Title string } `json:"items"`
	}
	var bare []struct{ Title string }
	var items []struct{ Title string }
	if json.Unmarshal(raw, &wrapped) == nil && wrapped.Items != nil {
		items = wrapped.Items
	} else if err := json.Unmarshal(raw, &bare); err == nil {
		items = bare
	}
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

func TestItemSorting(t *testing.T) {
	srv := newTestServer(t)
	alice := signup(t, srv.URL, "alice")
	cid := alice.mustCreateCollection("Sorted", "movie", "public")
	add := func(title string, year, rating any, vis string) {
		body := map[string]any{"title": title, "year": year, "rating": rating}
		if vis != "" {
			body["visibility"] = vis
		}
		if code, out := alice.do("POST", fmt.Sprintf("/collections/%d/items", cid), body); code != http.StatusCreated {
			t.Fatalf("add %s: %d %v", title, code, out)
		}
	}
	// Created in this order, so "date added" ascending is banana, Apple, cherry, Date.
	add("banana", 2001, 3, "")
	add("Apple", 1999, 5, "")
	add("cherry", nil, nil, "") // no year and no rating
	add("Date", 2010, 4.5, "")
	add("zzz hidden", 2020, 1, "private") // must never appear to visitors, whatever the sort

	base := fmt.Sprintf("/collections/%d/items", cid)
	for _, tc := range []struct {
		name, query string
		want        []string
	}{
		{"default is newest added first", "", []string{"zzz hidden", "Date", "cherry", "Apple", "banana"}},
		{"added asc", "?sort=added&order=asc", []string{"banana", "Apple", "cherry", "Date", "zzz hidden"}},
		{"added desc", "?sort=added&order=desc", []string{"zzz hidden", "Date", "cherry", "Apple", "banana"}},
		// titles sort case-insensitively: "Apple" < "banana" < "cherry" < "Date"
		{"title asc", "?sort=title&order=asc", []string{"Apple", "banana", "cherry", "Date", "zzz hidden"}},
		{"title desc", "?sort=title&order=desc", []string{"zzz hidden", "Date", "cherry", "banana", "Apple"}},
		{"title defaults to A-Z", "?sort=title", []string{"Apple", "banana", "cherry", "Date", "zzz hidden"}},
		// unrated items go last in BOTH directions
		{"rating desc", "?sort=rating&order=desc", []string{"Apple", "Date", "banana", "zzz hidden", "cherry"}},
		{"rating asc", "?sort=rating&order=asc", []string{"zzz hidden", "banana", "Date", "Apple", "cherry"}},
		{"rating defaults to highest first", "?sort=rating", []string{"Apple", "Date", "banana", "zzz hidden", "cherry"}},
		// items without a year go last in both directions too
		{"year desc", "?sort=year&order=desc", []string{"zzz hidden", "Date", "banana", "Apple", "cherry"}},
		{"year asc", "?sort=year&order=asc", []string{"Apple", "banana", "Date", "zzz hidden", "cherry"}},
		{"year defaults to newest first", "?sort=year", []string{"zzz hidden", "Date", "banana", "Apple", "cherry"}},
		// bad input falls back to the default instead of erroring or reaching SQL
		{"unknown sort", "?sort=bogus", []string{"zzz hidden", "Date", "cherry", "Apple", "banana"}},
		{"sql in sort", "?sort=" + url.QueryEscape("title; DROP TABLE items--"), []string{"zzz hidden", "Date", "cherry", "Apple", "banana"}},
		{"unknown order", "?sort=title&order=sideways", []string{"Apple", "banana", "cherry", "Date", "zzz hidden"}},
		{"search plus sort", "?q=a&sort=title&order=desc", []string{"Date", "banana", "Apple"}},
	} {
		if got := titlesOf(t, alice, base+tc.query); !equalStrings(got, tc.want) {
			t.Errorf("%s (%s):\n  got  %v\n  want %v", tc.name, tc.query, got, tc.want)
		}
	}

	// The public view sorts the same way, and the private item stays hidden in every ordering.
	anon := newClient(t, srv.URL)
	pub := "/u/alice/collections/sorted"
	for _, tc := range []struct {
		query string
		want  []string
	}{
		{"?sort=added&order=asc", []string{"banana", "Apple", "cherry", "Date"}},
		{"?sort=title&order=desc", []string{"Date", "cherry", "banana", "Apple"}},
		{"?sort=rating&order=desc", []string{"Apple", "Date", "banana", "cherry"}},
		{"?sort=year&order=asc", []string{"Apple", "banana", "Date", "cherry"}},
	} {
		if got := titlesOf(t, anon, pub+tc.query); !equalStrings(got, tc.want) {
			t.Errorf("public %s:\n  got  %v\n  want %v", tc.query, got, tc.want)
		}
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
