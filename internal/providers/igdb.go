package providers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

var igdbIDRe = regexp.MustCompile(`^\d{1,10}$`)

// IGDB looks up games via the IGDB v4 API, authenticated with Twitch client credentials.
type IGDB struct {
	c        *Client
	lim      *rate.Limiter
	cache    *searchCache
	base     string
	tokenURL string
	imgBase  string
	id       string
	secret   string

	mu      sync.Mutex
	token   string
	expires time.Time
}

func NewIGDB(c *Client, clientID, clientSecret string) *IGDB {
	return &IGDB{
		c: c, lim: rate.NewLimiter(4, 4), cache: newSearchCache(),
		base: "https://api.igdb.com/v4", tokenURL: "https://id.twitch.tv/oauth2/token",
		imgBase: "https://images.igdb.com/igdb/image/upload",
		id:      clientID, secret: clientSecret,
	}
}

func (g *IGDB) Name() string  { return "igdb" }
func (g *IGDB) Label() string { return "IGDB" }
func (g *IGDB) Type() string  { return "game" }

// accessToken returns a cached Twitch app token, fetching a new one when it is missing or
// about to expire. force discards the cached token (used after a 401).
func (g *IGDB) accessToken(ctx context.Context, force bool) (string, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !force && g.token != "" && time.Until(g.expires) > time.Minute {
		return g.token, nil
	}
	v := url.Values{"client_id": {g.id}, "client_secret": {g.secret}, "grant_type": {"client_credentials"}}
	var resp struct {
		AccessToken string `json:"access_token"`
		ExpiresIn   int    `json:"expires_in"`
	}
	err := g.c.do(ctx, request{method: http.MethodPost, url: g.tokenURL + "?" + v.Encode(), limiter: g.lim}, &resp)
	if err != nil {
		return "", fmt.Errorf("igdb auth: %w", err)
	}
	if resp.AccessToken == "" {
		return "", errors.New("igdb auth: empty token")
	}
	g.token = resp.AccessToken
	g.expires = time.Now().Add(time.Duration(resp.ExpiresIn) * time.Second)
	return g.token, nil
}

// query runs an Apicalypse query against an IGDB endpoint, retrying once on 401.
func (g *IGDB) query(ctx context.Context, endpoint, body string, out any) error {
	for attempt := 0; ; attempt++ {
		tok, err := g.accessToken(ctx, attempt > 0)
		if err != nil {
			return err
		}
		err = g.c.do(ctx, request{
			method: http.MethodPost, url: g.base + endpoint, body: body, limiter: g.lim,
			headers: map[string]string{"Client-ID": g.id, "Authorization": "Bearer " + tok, "Content-Type": "text/plain"},
		}, out)
		var se *StatusError
		if attempt == 0 && errors.As(err, &se) && se.Code == http.StatusUnauthorized {
			continue // token revoked or expired early: refresh and retry once
		}
		return err
	}
}

type igdbGame struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	Released  int64  `json:"first_release_date"`
	Summary   string `json:"summary"`
	Storyline string `json:"storyline"`
	URL       string `json:"url"`
	Cover     struct {
		ImageID string `json:"image_id"`
	} `json:"cover"`
	Genres    []struct{ Name string } `json:"genres"`
	Platforms []struct{ Name string } `json:"platforms"`
	Companies []struct {
		Developer bool `json:"developer"`
		Company   struct {
			Name string `json:"name"`
		} `json:"company"`
	} `json:"involved_companies"`
}

func (g *igdbGame) developers() string {
	var devs, all []string
	for _, c := range g.Companies {
		if c.Company.Name == "" {
			continue
		}
		all = append(all, c.Company.Name)
		if c.Developer {
			devs = append(devs, c.Company.Name)
		}
	}
	if len(devs) == 0 {
		devs = all
	}
	return joinMax(devs, 3)
}

var imageIDRe = regexp.MustCompile(`^[A-Za-z0-9]{3,40}$`)

func (g *IGDB) cover(imageID, size string) string {
	if !imageIDRe.MatchString(imageID) {
		return ""
	}
	return g.imgBase + "/" + size + "/" + imageID + ".jpg"
}

// apicalypseString escapes a user string for use inside an Apicalypse double-quoted literal.
func apicalypseString(s string) string {
	s = strings.NewReplacer("\r", " ", "\n", " ").Replace(s)
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

const igdbFields = "name,first_release_date,summary,cover.image_id,involved_companies.developer,involved_companies.company.name"

func (g *IGDB) Search(ctx context.Context, q string) ([]Result, error) {
	q = strings.TrimSpace(q)
	if res, ok := g.cache.get(q); ok {
		return res, nil
	}
	var games []igdbGame
	body := fmt.Sprintf(`search "%s"; fields %s; limit 12;`, apicalypseString(q), igdbFields)
	if err := g.query(ctx, "/games", body, &games); err != nil {
		return nil, err
	}
	out := make([]Result, 0, len(games))
	for _, gm := range games {
		if gm.Name == "" {
			continue
		}
		r := Result{
			Provider: g.Name(), ID: fmt.Sprint(gm.ID), Type: "game",
			Title: gm.Name, Creator: gm.developers(), Summary: truncate(gm.Summary, 300),
			CoverURL: g.cover(gm.Cover.ImageID, "t_cover_big"),
		}
		if gm.Released > 0 {
			y := time.Unix(gm.Released, 0).UTC().Year()
			r.Year = &y
		}
		out = append(out, r)
	}
	g.cache.set(q, out)
	return out, nil
}

func (g *IGDB) Details(ctx context.Context, id string) (*Result, error) {
	if !igdbIDRe.MatchString(id) {
		return nil, errors.New("invalid IGDB id")
	}
	var games []igdbGame
	body := fmt.Sprintf(`fields %s,storyline,url,genres.name,platforms.name; where id = %s;`, igdbFields, id)
	if err := g.query(ctx, "/games", body, &games); err != nil {
		return nil, err
	}
	if len(games) == 0 {
		return nil, errors.New("game not found")
	}
	gm := games[0]
	r := &Result{
		Provider: g.Name(), ID: id, Type: "game",
		Title: gm.Name, Creator: gm.developers(),
		ExternalIDs:  map[string]any{"igdb": id},
		Metadata:     map[string]any{},
		FullCoverURL: g.cover(gm.Cover.ImageID, "t_720p"),
	}
	if gm.Released > 0 {
		y := time.Unix(gm.Released, 0).UTC().Year()
		r.Year = &y
	}
	if gm.Summary != "" {
		r.Metadata["description"] = gm.Summary
		r.Summary = truncate(gm.Summary, 300)
	}
	if gm.Storyline != "" {
		r.Metadata["storyline"] = gm.Storyline
	}
	if names := nameList(gm.Genres); len(names) > 0 {
		r.Metadata["genres"] = names
	}
	if names := nameList(gm.Platforms); len(names) > 0 {
		r.Metadata["platforms"] = names
	}
	if strings.HasPrefix(gm.URL, "https://www.igdb.com/") {
		r.Metadata["igdbUrl"] = gm.URL
	}
	return r, nil
}

func nameList(in []struct{ Name string }) []string {
	out := make([]string, 0, len(in))
	for _, x := range in {
		if x.Name != "" {
			out = append(out, x.Name)
		}
	}
	return out
}
