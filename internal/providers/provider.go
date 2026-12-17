// Package providers looks up book, movie/TV and game metadata from public sources.
package providers

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// Result is one normalised search hit or detail record.
type Result struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
	Type     string `json:"type"` // collection type: book, movie or game
	Title    string `json:"title"`
	Year     *int   `json:"year"`
	Creator  string `json:"creator"`
	Summary  string `json:"summary,omitempty"`
	// CoverURL is a small thumbnail for the search list only.
	CoverURL string `json:"coverUrl,omitempty"`

	// Filled by Details; never sent to the browser. The server uses them when saving.
	FullCoverURL string         `json:"-"`
	Metadata     map[string]any `json:"-"`
	ExternalIDs  map[string]any `json:"-"`
}

// Provider is one metadata source for one kind of collection.
type Provider interface {
	Name() string  // stable id, e.g. "tmdb"
	Label() string // display name, e.g. "TMDB"
	Type() string  // collection type it serves
	Search(ctx context.Context, query string) ([]Result, error)
	Details(ctx context.Context, id string) (*Result, error)
}

// ProviderError reports a provider that failed during a fan-out search.
type ProviderError struct {
	Provider string `json:"provider"`
	Message  string `json:"message"`
}

// Registry holds the enabled providers.
type Registry struct {
	byName map[string]Provider
	byType map[string][]Provider

	// OnError, if set, is told about provider failures (the browser only gets a generic
	// message, so operators need the detail in their logs).
	OnError func(provider string, err error)
}

func NewRegistry(ps ...Provider) *Registry {
	r := &Registry{byName: map[string]Provider{}, byType: map[string][]Provider{}}
	for _, p := range ps {
		r.byName[p.Name()] = p
		r.byType[p.Type()] = append(r.byType[p.Type()], p)
	}
	return r
}

func (r *Registry) Get(name string) (Provider, bool) {
	p, ok := r.byName[name]
	return p, ok
}

func (r *Registry) ForType(t string) []Provider { return r.byType[t] }

// Options configures the built-in providers. Providers without credentials are omitted.
type Options struct {
	UserAgent         string
	TMDBAPIKey        string
	IGDBClientID      string
	IGDBClientSecret  string
	GoogleBooksAPIKey string
}

// FromOptions builds a registry of every provider that can run with the given options.
// Open Library needs no key; Google Books, TMDB and IGDB are enabled by their credentials.
func FromOptions(o Options) *Registry {
	c := NewClient(o.UserAgent)
	ps := []Provider{NewOpenLibrary(c)}
	// Without a key, Google Books shares one tiny anonymous quota with every other
	// keyless caller and is usually exhausted, so it is only offered when configured.
	if o.GoogleBooksAPIKey != "" {
		ps = append(ps, NewGoogleBooks(c, o.GoogleBooksAPIKey))
	}
	if o.TMDBAPIKey != "" {
		ps = append(ps, NewTMDB(c, o.TMDBAPIKey))
	}
	if o.IGDBClientID != "" && o.IGDBClientSecret != "" {
		ps = append(ps, NewIGDB(c, o.IGDBClientID, o.IGDBClientSecret))
	}
	return NewRegistry(ps...)
}

// SearchAll queries the providers for a collection type in parallel. If only is set, just
// that provider runs. Results are interleaved so no single provider floods the list, and
// a failing provider does not hide the others' results.
func (r *Registry) SearchAll(ctx context.Context, typ, query, only string) ([]Result, []ProviderError) {
	ps := r.ForType(typ)
	if only != "" {
		ps = nil
		if p, ok := r.byName[only]; ok && p.Type() == typ {
			ps = []Provider{p}
		}
	}
	ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
	defer cancel()

	type out struct {
		p   Provider
		res []Result
		err error
	}
	outs := make([]out, len(ps))
	var wg sync.WaitGroup
	for i, p := range ps {
		wg.Add(1)
		go func() {
			defer wg.Done()
			res, err := p.Search(ctx, query)
			outs[i] = out{p, res, err}
		}()
	}
	wg.Wait()

	var errs []ProviderError
	lists := make([][]Result, 0, len(outs))
	for _, o := range outs {
		if o.err != nil {
			if r.OnError != nil {
				r.OnError(o.p.Name(), o.err)
			}
			errs = append(errs, ProviderError{Provider: o.p.Name(), Message: fmt.Sprintf("%s is unavailable right now", o.p.Label())})
			continue
		}
		lists = append(lists, o.res)
	}
	sort.SliceStable(errs, func(i, j int) bool { return errs[i].Provider < errs[j].Provider })

	merged := []Result{}
	for i := 0; ; i++ {
		added := false
		for _, l := range lists {
			if i < len(l) {
				merged = append(merged, l[i])
				added = true
			}
		}
		if !added {
			break
		}
	}
	return merged, errs
}
