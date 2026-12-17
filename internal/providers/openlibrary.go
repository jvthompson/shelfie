package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"strings"

	"golang.org/x/time/rate"
)

var (
	isbnRe     = regexp.MustCompile(`^(\d{9}[\dXx]|\d{13})$`)
	olWorkIDRe = regexp.MustCompile(`^OL\d{1,12}W$`)

	olAuthorIDRe = regexp.MustCompile(`^OL\d{1,12}A$`)
)

// normalizeISBN returns the digits of q if it looks like an ISBN-10/13.
func normalizeISBN(q string) (string, bool) {
	s := strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(q))
	return strings.ToUpper(s), isbnRe.MatchString(s)
}

// OpenLibrary searches openlibrary.org (no API key required).
type OpenLibrary struct {
	c          *Client
	lim        *rate.Limiter
	cache      *searchCache
	base       string
	coversBase string
}

func NewOpenLibrary(c *Client) *OpenLibrary {
	return &OpenLibrary{
		c:          c,
		lim:        rate.NewLimiter(3, 3), // Open Library allows ~3 req/s to identified clients
		cache:      newSearchCache(),
		base:       "https://openlibrary.org",
		coversBase: "https://covers.openlibrary.org",
	}
}

func (o *OpenLibrary) Name() string  { return "openlibrary" }
func (o *OpenLibrary) Label() string { return "Open Library" }
func (o *OpenLibrary) Type() string  { return "book" }

func (o *OpenLibrary) Search(ctx context.Context, q string) ([]Result, error) {
	q = strings.TrimSpace(q)
	if isbn, ok := normalizeISBN(q); ok {
		q = "isbn:" + isbn
	}
	if res, ok := o.cache.get(q); ok {
		return res, nil
	}
	v := url.Values{
		"q":      {q},
		"limit":  {"12"},
		"fields": {"key,title,author_name,first_publish_year,cover_i"},
	}
	var resp struct {
		Docs []struct {
			Key       string   `json:"key"`
			Title     string   `json:"title"`
			Authors   []string `json:"author_name"`
			FirstYear int      `json:"first_publish_year"`
			CoverID   int      `json:"cover_i"`
		} `json:"docs"`
	}
	if err := o.c.get(ctx, o.lim, o.base+"/search.json?"+v.Encode(), nil, &resp); err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(resp.Docs))
	for _, d := range resp.Docs {
		id := path.Base(d.Key)
		if !olWorkIDRe.MatchString(id) || d.Title == "" {
			continue
		}
		r := Result{Provider: o.Name(), ID: id, Type: "book", Title: d.Title, Creator: joinMax(d.Authors, 3)}
		if d.FirstYear > 0 {
			y := d.FirstYear
			r.Year = &y
		}
		if d.CoverID > 0 {
			r.CoverURL = fmt.Sprintf("%s/b/id/%d-L.jpg", o.coversBase, d.CoverID)
		}
		out = append(out, r)
	}
	o.cache.set(q, out)
	return out, nil
}

func (o *OpenLibrary) Details(ctx context.Context, id string) (*Result, error) {
	if !olWorkIDRe.MatchString(id) {
		return nil, errors.New("invalid Open Library work id")
	}
	var w struct {
		Title       string          `json:"title"`
		Description json.RawMessage `json:"description"` // string or {"value": "..."}
		Subjects    []string        `json:"subjects"`
		Covers      []int           `json:"covers"`
		FirstDate   string          `json:"first_publish_date"`
		Authors     []struct {
			Author struct {
				Key string `json:"key"`
			} `json:"author"`
		} `json:"authors"`
	}
	if err := o.c.get(ctx, o.lim, o.base+"/works/"+id+".json", nil, &w); err != nil {
		return nil, err
	}
	r := &Result{
		Provider:    o.Name(),
		ID:          id,
		Type:        "book",
		Title:       w.Title,
		Year:        yearFrom(w.FirstDate),
		ExternalIDs: map[string]any{"openlibrary": id},
		Metadata:    map[string]any{},
	}
	if d := olDescription(w.Description); d != "" {
		r.Metadata["description"] = d
		r.Summary = truncate(d, 300)
	}
	if len(w.Subjects) > 0 {
		s := w.Subjects
		if len(s) > 15 {
			s = s[:15]
		}
		r.Metadata["subjects"] = s
	}
	for _, c := range w.Covers {
		if c > 0 { // negative ids mark deleted covers
			r.FullCoverURL = fmt.Sprintf("%s/b/id/%d-L.jpg", o.coversBase, c)
			break
		}
	}
	// Some works have no "covers" list although search shows a cover (cover_i); fall back to it.
	if r.FullCoverURL == "" {
		v := url.Values{"q": {"key:/works/" + id}, "limit": {"1"}, "fields": {"key,cover_i"}}
		var sr struct {
			Docs []struct {
				CoverID int `json:"cover_i"`
			} `json:"docs"`
		}
		if err := o.c.get(ctx, o.lim, o.base+"/search.json?"+v.Encode(), nil, &sr); err == nil &&
			len(sr.Docs) > 0 && sr.Docs[0].CoverID > 0 {
			r.FullCoverURL = fmt.Sprintf("%s/b/id/%d-L.jpg", o.coversBase, sr.Docs[0].CoverID)
		}
	}
	// Resolve up to three author names (one request each).
	var names []string
	for _, a := range w.Authors {
		if len(names) == 3 {
			break
		}
		key := path.Base(a.Author.Key)
		if !olAuthorIDRe.MatchString(key) {
			continue
		}
		var au struct {
			Name string `json:"name"`
		}
		if err := o.c.get(ctx, o.lim, o.base+"/authors/"+key+".json", nil, &au); err == nil && au.Name != "" {
			names = append(names, au.Name)
		}
	}
	r.Creator = strings.Join(names, ", ")
	return r, nil
}

func olDescription(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return strings.TrimSpace(s)
	}
	var o struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &o) == nil {
		return strings.TrimSpace(o.Value)
	}
	return ""
}
