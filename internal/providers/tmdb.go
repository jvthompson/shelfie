package providers

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"golang.org/x/time/rate"
)

var tmdbIDRe = regexp.MustCompile(`^(movie|tv):(\d{1,10})$`)

// TMDB looks up movies and TV shows on themoviedb.org. It accepts either a v3 API key
// (sent as a query parameter) or a v4 read-access token (a JWT, sent as a Bearer header).
type TMDB struct {
	c       *Client
	lim     *rate.Limiter
	cache   *searchCache
	base    string
	imgBase string
	key     string
}

func NewTMDB(c *Client, key string) *TMDB {
	return &TMDB{
		c: c, lim: rate.NewLimiter(20, 20), cache: newSearchCache(),
		base: "https://api.themoviedb.org/3", imgBase: "https://image.tmdb.org/t/p", key: key,
	}
}

func (t *TMDB) Name() string  { return "tmdb" }
func (t *TMDB) Label() string { return "TMDB" }
func (t *TMDB) Type() string  { return "movie" }

// call authenticates and performs a GET against the TMDB API.
func (t *TMDB) call(ctx context.Context, p string, v url.Values, out any) error {
	headers := map[string]string{}
	if strings.HasPrefix(t.key, "eyJ") { // v4 JWT read access token
		headers["Authorization"] = "Bearer " + t.key
	} else {
		v.Set("api_key", t.key)
	}
	return t.c.get(ctx, t.lim, t.base+p+"?"+v.Encode(), headers, out)
}

func (t *TMDB) Search(ctx context.Context, q string) ([]Result, error) {
	q = strings.TrimSpace(q)
	if res, ok := t.cache.get(q); ok {
		return res, nil
	}
	var resp struct {
		Results []struct {
			ID        int    `json:"id"`
			MediaType string `json:"media_type"`
			Title     string `json:"title"`
			Name      string `json:"name"`
			Release   string `json:"release_date"`
			FirstAir  string `json:"first_air_date"`
			Overview  string `json:"overview"`
			Poster    string `json:"poster_path"`
		} `json:"results"`
	}
	v := url.Values{"query": {q}, "include_adult": {"false"}, "language": {"en-US"}, "page": {"1"}}
	if err := t.call(ctx, "/search/multi", v, &resp); err != nil {
		return nil, err
	}
	out := []Result{}
	for _, r := range resp.Results {
		if (r.MediaType != "movie" && r.MediaType != "tv") || len(out) >= 12 {
			continue
		}
		title, date := r.Title, r.Release
		if r.MediaType == "tv" {
			title, date = r.Name, r.FirstAir
		}
		if title == "" {
			continue
		}
		res := Result{
			Provider: t.Name(), ID: fmt.Sprintf("%s:%d", r.MediaType, r.ID), Type: "movie",
			Title: title, Year: yearFrom(date), Summary: truncate(r.Overview, 300),
		}
		if r.MediaType == "tv" {
			res.Metadata = map[string]any{"kind": "tv"}
		}
		if r.Poster != "" {
			res.CoverURL = t.imgBase + "/w342" + r.Poster
		}
		out = append(out, res)
	}
	t.cache.set(q, out)
	return out, nil
}

func (t *TMDB) Details(ctx context.Context, id string) (*Result, error) {
	m := tmdbIDRe.FindStringSubmatch(id)
	if m == nil {
		return nil, errors.New("invalid TMDB id")
	}
	kind, num := m[1], m[2]
	var d struct {
		Title       string                  `json:"title"`
		Name        string                  `json:"name"`
		Release     string                  `json:"release_date"`
		FirstAir    string                  `json:"first_air_date"`
		Overview    string                  `json:"overview"`
		Tagline     string                  `json:"tagline"`
		Poster      string                  `json:"poster_path"`
		Runtime     int                     `json:"runtime"`
		EpisodeRT   []int                   `json:"episode_run_time"`
		Seasons     int                     `json:"number_of_seasons"`
		Genres      []struct{ Name string } `json:"genres"`
		CreatedBy   []struct{ Name string } `json:"created_by"`
		ExternalIDs struct {
			IMDB string `json:"imdb_id"`
		} `json:"external_ids"`
		Credits struct {
			Crew []struct {
				Job  string `json:"job"`
				Name string `json:"name"`
			} `json:"crew"`
		} `json:"credits"`
	}
	v := url.Values{"append_to_response": {"credits,external_ids"}, "language": {"en-US"}}
	if err := t.call(ctx, "/"+kind+"/"+num, v, &d); err != nil {
		return nil, err
	}
	r := &Result{
		Provider: t.Name(), ID: id, Type: "movie",
		Title:       d.Title,
		Year:        yearFrom(d.Release),
		ExternalIDs: map[string]any{"tmdb": id},
		Metadata:    map[string]any{"kind": kind},
	}
	var people []string
	if kind == "tv" {
		r.Title, r.Year = d.Name, yearFrom(d.FirstAir)
		for _, c := range d.CreatedBy {
			people = append(people, c.Name)
		}
		if d.Seasons > 0 {
			r.Metadata["seasons"] = d.Seasons
		}
		if len(d.EpisodeRT) > 0 && d.EpisodeRT[0] > 0 {
			r.Metadata["episodeRuntime"] = d.EpisodeRT[0]
		}
	} else {
		for _, c := range d.Credits.Crew {
			if c.Job == "Director" {
				people = append(people, c.Name)
			}
		}
		if d.Runtime > 0 {
			r.Metadata["runtime"] = d.Runtime
		}
	}
	r.Creator = joinMax(people, 3)
	if d.Overview != "" {
		r.Metadata["description"] = d.Overview
		r.Summary = truncate(d.Overview, 300)
	}
	if d.Tagline != "" {
		r.Metadata["tagline"] = d.Tagline
	}
	if len(d.Genres) > 0 {
		g := make([]string, 0, len(d.Genres))
		for _, x := range d.Genres {
			g = append(g, x.Name)
		}
		r.Metadata["genres"] = g
	}
	if d.ExternalIDs.IMDB != "" {
		r.Metadata["imdbId"] = d.ExternalIDs.IMDB
		r.ExternalIDs["imdb"] = d.ExternalIDs.IMDB
	}
	if d.Poster != "" {
		r.FullCoverURL = t.imgBase + "/w780" + d.Poster
	}
	return r, nil
}
