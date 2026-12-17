package providers

import (
	"context"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/time/rate"
)

var (
	gbIDRe   = regexp.MustCompile(`^[A-Za-z0-9_-]{4,32}$`)
	htmlTags = regexp.MustCompile(`<[^>]*>`)
)

// GoogleBooks uses the Google Books volumes API. The API key is optional but raises quota.
type GoogleBooks struct {
	c     *Client
	lim   *rate.Limiter
	cache *searchCache
	base  string
	key   string
}

func NewGoogleBooks(c *Client, apiKey string) *GoogleBooks {
	return &GoogleBooks{
		c: c, lim: rate.NewLimiter(5, 5), cache: newSearchCache(),
		base: "https://www.googleapis.com/books/v1", key: apiKey,
	}
}

func (g *GoogleBooks) Name() string  { return "googlebooks" }
func (g *GoogleBooks) Label() string { return "Google Books" }
func (g *GoogleBooks) Type() string  { return "book" }

type gbVolume struct {
	ID         string `json:"id"`
	VolumeInfo struct {
		Title       string   `json:"title"`
		Authors     []string `json:"authors"`
		Published   string   `json:"publishedDate"`
		Description string   `json:"description"`
		Publisher   string   `json:"publisher"`
		PageCount   int      `json:"pageCount"`
		Categories  []string `json:"categories"`
		ImageLinks  struct {
			Thumbnail  string `json:"thumbnail"`
			Medium     string `json:"medium"`
			Large      string `json:"large"`
			ExtraLarge string `json:"extraLarge"`
		} `json:"imageLinks"`
		Identifiers []struct {
			Type string `json:"type"`
			ID   string `json:"identifier"`
		} `json:"industryIdentifiers"`
	} `json:"volumeInfo"`
}

// secureImage upgrades Google's http image links to https and removes the page-curl effect.
func secureImage(u string) string {
	if u == "" {
		return ""
	}
	pu, err := url.Parse(u)
	if err != nil || pu.Host == "" {
		return ""
	}
	pu.Scheme = "https"
	q := pu.Query()
	q.Del("edge")
	pu.RawQuery = q.Encode()
	return pu.String()
}

func (g *GoogleBooks) withKey(v url.Values) url.Values {
	if g.key != "" {
		v.Set("key", g.key)
	}
	return v
}

func (g *GoogleBooks) Search(ctx context.Context, q string) ([]Result, error) {
	q = strings.TrimSpace(q)
	if isbn, ok := normalizeISBN(q); ok {
		q = "isbn:" + isbn
	}
	if res, ok := g.cache.get(q); ok {
		return res, nil
	}
	v := g.withKey(url.Values{"q": {q}, "maxResults": {"12"}, "printType": {"books"}})
	var resp struct {
		Items []gbVolume `json:"items"`
	}
	if err := g.c.get(ctx, g.lim, g.base+"/volumes?"+v.Encode(), nil, &resp); err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(resp.Items))
	for _, it := range resp.Items {
		if !gbIDRe.MatchString(it.ID) || it.VolumeInfo.Title == "" {
			continue
		}
		out = append(out, Result{
			Provider: g.Name(), ID: it.ID, Type: "book",
			Title:    it.VolumeInfo.Title,
			Year:     yearFrom(it.VolumeInfo.Published),
			Creator:  joinMax(it.VolumeInfo.Authors, 3),
			Summary:  truncate(stripHTML(it.VolumeInfo.Description), 300),
			CoverURL: secureImage(it.VolumeInfo.ImageLinks.Thumbnail),
		})
	}
	g.cache.set(q, out)
	return out, nil
}

func (g *GoogleBooks) Details(ctx context.Context, id string) (*Result, error) {
	if !gbIDRe.MatchString(id) {
		return nil, errors.New("invalid Google Books id")
	}
	var vol gbVolume
	endpoint := g.base + "/volumes/" + id
	if g.key != "" {
		endpoint += "?" + g.withKey(url.Values{}).Encode()
	}
	if err := g.c.get(ctx, g.lim, endpoint, nil, &vol); err != nil {
		return nil, err
	}
	vi := vol.VolumeInfo
	r := &Result{
		Provider: g.Name(), ID: id, Type: "book",
		Title:       vi.Title,
		Year:        yearFrom(vi.Published),
		Creator:     joinMax(vi.Authors, 3),
		ExternalIDs: map[string]any{"googlebooks": id},
		Metadata:    map[string]any{},
	}
	if d := stripHTML(vi.Description); d != "" {
		r.Metadata["description"] = d
		r.Summary = truncate(d, 300)
	}
	if vi.Publisher != "" {
		r.Metadata["publisher"] = vi.Publisher
	}
	if vi.PageCount > 0 {
		r.Metadata["pageCount"] = vi.PageCount
	}
	if len(vi.Categories) > 0 {
		r.Metadata["categories"] = vi.Categories
	}
	for _, ident := range vi.Identifiers {
		switch ident.Type {
		case "ISBN_13":
			r.Metadata["isbn13"] = ident.ID
			r.ExternalIDs["isbn13"] = ident.ID
		case "ISBN_10":
			r.Metadata["isbn10"] = ident.ID
		}
	}
	il := vi.ImageLinks
	for _, u := range []string{il.ExtraLarge, il.Large, il.Medium, il.Thumbnail} {
		if u != "" {
			r.FullCoverURL = secureImage(u)
			break
		}
	}
	return r, nil
}

func stripHTML(s string) string {
	s = strings.NewReplacer("<br>", "\n", "<br/>", "\n", "<br />", "\n", "</p>", "\n").Replace(s)
	return strings.TrimSpace(html.UnescapeString(htmlTags.ReplaceAllString(s, "")))
}
