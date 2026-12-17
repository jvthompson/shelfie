package api

import (
	"context"
	"net/http"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/jvthompson/shelfie/internal/providers"
)

type providerInfo struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// allowLookup applies the per-user limit shared by searches and detail lookups.
func (s *Server) allowLookup(w http.ResponseWriter, r *http.Request) bool {
	if !s.lookupLim.allow(strconv.FormatInt(userFrom(r.Context()).ID, 10)) {
		writeError(w, http.StatusTooManyRequests, "too many searches, slow down")
		return false
	}
	return true
}

// handleLookupConfig tells the UI which lookup sources exist for each collection type, so
// it can hide search where nothing is configured.
func (s *Server) handleLookupConfig(w http.ResponseWriter, r *http.Request) {
	out := map[string][]providerInfo{"book": {}, "movie": {}, "game": {}}
	for typ := range out {
		for _, p := range s.providers.ForType(typ) {
			out[typ] = append(out[typ], providerInfo{Name: p.Name(), Label: p.Label()})
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// handleLookup searches the metadata providers for a collection type.
func (s *Server) handleLookup(w http.ResponseWriter, r *http.Request) {
	if !s.allowLookup(w, r) {
		return
	}
	typ := r.URL.Query().Get("type")
	q := r.URL.Query().Get("q")
	if n := utf8.RuneCountInString(q); n < 2 || n > 200 {
		writeError(w, http.StatusBadRequest, "search text must be 2-200 characters")
		return
	}
	if len(s.providers.ForType(typ)) == 0 {
		writeError(w, http.StatusBadRequest, "no lookup sources are available for this collection type")
		return
	}
	only := r.URL.Query().Get("provider")
	if only != "" {
		if p, ok := s.providers.Get(only); !ok || p.Type() != typ {
			writeError(w, http.StatusBadRequest, "unknown lookup source")
			return
		}
	}
	results, errs := s.providers.SearchAll(r.Context(), typ, q, only)
	if errs == nil {
		errs = []providers.ProviderError{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results, "errors": errs})
}

// fetchLookup resolves a provider reference to full details, writing an error response on failure.
func (s *Server) fetchLookup(w http.ResponseWriter, r *http.Request, collectionType string, ref *lookupRef) (*providers.Result, bool) {
	prov, ok := s.providers.Get(ref.Provider)
	if !ok || prov.Type() != collectionType {
		writeError(w, http.StatusBadRequest, "unknown lookup source for this collection")
		return nil, false
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	d, err := prov.Details(ctx, ref.ID)
	if err != nil {
		s.log.Warn("lookup details failed", "provider", ref.Provider, "err", err)
		writeError(w, http.StatusBadGateway,
			prov.Label()+" didn't respond. Try again, or add the item manually.")
		return nil, false
	}
	return d, true
}

// fetchCover downloads cover art from an allowed host into the image store. Failure is
// not fatal: the item is simply created without a cover.
func (s *Server) fetchCover(ctx context.Context, coverURL string) *string {
	if s.store == nil || s.dl == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 25*time.Second)
	defer cancel()
	body, err := s.dl.Fetch(ctx, coverURL)
	if err != nil {
		s.log.Warn("cover download failed", "err", err)
		return nil
	}
	defer body.Close()
	name, err := s.store.Save(body)
	if err != nil {
		s.log.Warn("cover rejected", "err", err)
		return nil
	}
	return &name
}

// lookupDetails is what the add-item dialog shows about a search result: the same record
// the server uses when the item is saved, minus anything about images (the browser already
// has the thumbnail, and covers are always downloaded by the server, never the client).
type lookupDetails struct {
	Provider string         `json:"provider"`
	ID       string         `json:"id"`
	Type     string         `json:"type"`
	Title    string         `json:"title"`
	Year     *int           `json:"year"`
	Creator  string         `json:"creator"`
	Summary  string         `json:"summary,omitempty"`
	Metadata map[string]any `json:"metadata"`
}

// handleLookupDetails returns full details for one search result (genres, runtime,
// platforms, description...) so the dialog can show them before the item is added.
func (s *Server) handleLookupDetails(w http.ResponseWriter, r *http.Request) {
	if !s.allowLookup(w, r) {
		return
	}
	prov, ok := s.providers.Get(r.URL.Query().Get("provider"))
	if !ok {
		writeError(w, http.StatusBadRequest, "unknown lookup source")
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" || len(id) > 64 {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	d, err := prov.Details(ctx, id)
	if err != nil {
		s.log.Warn("lookup details failed", "provider", prov.Name(), "err", err)
		writeError(w, http.StatusBadGateway, prov.Label()+" didn't respond.")
		return
	}
	meta := d.Metadata
	if meta == nil {
		meta = map[string]any{}
	}
	writeJSON(w, http.StatusOK, lookupDetails{
		Provider: d.Provider, ID: d.ID, Type: d.Type, Title: d.Title, Year: d.Year,
		Creator: d.Creator, Summary: d.Summary, Metadata: meta,
	})
}
