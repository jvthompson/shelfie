package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jvthompson/shelfie/internal/providers"
)

type itemJSON struct {
	ID                  int64           `json:"id"`
	CollectionID        int64           `json:"collectionId"`
	Title               string          `json:"title"`
	Year                *int            `json:"year"`
	Creator             string          `json:"creator"`
	ExternalIDs         json.RawMessage `json:"externalIds"`
	Metadata            json.RawMessage `json:"metadata"`
	Notes               string          `json:"notes,omitempty"` // owner only
	Rating              *float64        `json:"rating"`
	Visibility          string          `json:"visibility"`
	EffectiveVisibility string          `json:"effectiveVisibility"`
	AddedAt             time.Time       `json:"addedAt"`
	CoverURL            *string         `json:"coverUrl"`
}

// Every item read goes through item_effective_visibility so the inherit/public/
// private rule lives in exactly one place (see db/migrations).
const itemFrom = `FROM items i JOIN item_effective_visibility v ON v.item_id = i.id`
const itemCols = `i.id, i.collection_id, i.title, i.year, i.creator, i.external_ids, i.metadata,
	i.notes, i.rating, i.visibility, v.effective, i.added_at, i.cover_path`

// scanItem reads one item row. Notes are dropped unless forOwner is set, so a public
// response can never carry them by accident.
func scanItem(row pgx.Row, forOwner bool, extra ...any) (itemJSON, error) {
	var it itemJSON
	var units *int16
	var cover *string
	dest := append([]any{&it.ID, &it.CollectionID, &it.Title, &it.Year, &it.Creator, &it.ExternalIDs,
		&it.Metadata, &it.Notes, &units, &it.Visibility, &it.EffectiveVisibility, &it.AddedAt, &cover}, extra...)
	err := row.Scan(dest...)
	it.Rating = unitsToRating(units)
	if cover != nil && len(*cover) >= 12 {
		u := fmt.Sprintf("/api/items/%d/cover?v=%s", it.ID, (*cover)[:12])
		it.CoverURL = &u
	}
	if !forOwner {
		it.Notes = ""
	}
	return it, err
}

type listOpts struct {
	query      string
	sort       string
	desc       bool
	limit      int
	offset     int
	publicOnly bool
}

// sortColumns maps the API's sort names to SQL expressions. These are fixed strings and
// the only SQL a caller can influence, so user input is never spliced into a query.
var sortColumns = map[string]string{
	"title":  "lower(i.title)", // case-insensitive
	"rating": "i.rating",
	"year":   "i.year",
	"added":  "i.added_at",
}

func parseListOpts(r *http.Request) listOpts {
	q := r.URL.Query()
	o := listOpts{query: strings.TrimSpace(q.Get("q")), sort: q.Get("sort"), limit: 100}
	if _, ok := sortColumns[o.sort]; !ok {
		o.sort = "added" // missing or unrecognised: most recently added
	}
	switch q.Get("order") {
	case "asc":
		o.desc = false
	case "desc":
		o.desc = true
	default: // each field's natural direction: A-Z for titles, newest/highest first otherwise
		o.desc = o.sort != "title"
	}
	if n, err := strconv.Atoi(q.Get("limit")); err == nil && n > 0 && n <= 200 {
		o.limit = n
	}
	if n, err := strconv.Atoi(q.Get("offset")); err == nil && n > 0 {
		o.offset = n
	}
	return o
}

// listItems returns the items of a collection. With publicOnly, only effectively
// public items are returned and notes are stripped.
func (s *Server) listItems(ctx context.Context, collectionID int64, o listOpts) ([]itemJSON, error) {
	order, ok := sortColumns[o.sort]
	if !ok {
		order = sortColumns["added"]
	}
	dir := "ASC"
	if o.desc {
		dir = "DESC"
	}
	where := "i.collection_id = $1"
	args := []any{collectionID}
	if o.publicOnly {
		where += " AND v.effective = 'public'"
	}
	if o.query != "" {
		args = append(args, "%"+escapeLike(o.query)+"%")
		where += fmt.Sprintf(" AND (i.title ILIKE $%d OR i.creator ILIKE $%d)", len(args), len(args))
	}
	args = append(args, o.limit, o.offset)
	sql := fmt.Sprintf(`SELECT %s %s WHERE %s ORDER BY %s %s NULLS LAST, i.id DESC LIMIT $%d OFFSET $%d`,
		itemCols, itemFrom, where, order, dir, len(args)-1, len(args))
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []itemJSON{}
	for rows.Next() {
		it, err := scanItem(rows, !o.publicOnly)
		if err != nil {
			return nil, err
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}

// ownsCollection reports whether the collection exists and belongs to the user.
func (s *Server) ownsCollection(ctx context.Context, collectionID, userID int64) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM collections WHERE id=$1 AND owner_id=$2)`, collectionID, userID).Scan(&ok)
	return ok, err
}

func (s *Server) handleListItems(w http.ResponseWriter, r *http.Request) {
	cid, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	owns, err := s.ownsCollection(r.Context(), cid, userFrom(r.Context()).ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !owns {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	items, err := s.listItems(r.Context(), cid, parseListOpts(r))
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

type itemInput struct {
	Title       *string         `json:"title"`
	Year        json.RawMessage `json:"year"` // number or null
	Creator     *string         `json:"creator"`
	ExternalIDs json.RawMessage `json:"externalIds"`
	Metadata    json.RawMessage `json:"metadata"`
	Notes       *string         `json:"notes"`
	Rating      json.RawMessage `json:"rating"` // stars, or null to clear
	Visibility  *string         `json:"visibility"`
	// Lookup (create only) names a metadata-provider record to enrich the item with.
	// The server re-fetches it from the provider; it never trusts client-supplied URLs.
	Lookup *lookupRef `json:"lookup"`
}

type lookupRef struct {
	Provider string `json:"provider"`
	ID       string `json:"id"`
}

// parsed holds validated column values; clearYear/clearRating distinguish an
// explicit null from an absent field.
type parsedItem struct {
	year    *int
	hasYear bool
	rating  *int16
	hasRate bool
}

func (in *itemInput) validate(creating bool) (parsedItem, string) {
	var p parsedItem
	if in.Title != nil {
		*in.Title = strings.TrimSpace(*in.Title)
		if *in.Title == "" || len(*in.Title) > 300 {
			return p, "title must be 1-300 characters"
		}
	} else if creating {
		return p, "title is required"
	}
	if in.Creator != nil && len(*in.Creator) > 300 {
		return p, "creator is too long"
	}
	if in.Notes != nil && len(*in.Notes) > 10000 {
		return p, "notes are too long"
	}
	if in.Visibility != nil && !itemVisibility[*in.Visibility] {
		return p, "visibility must be inherit, public or private"
	}
	if in.Year != nil {
		p.hasYear = true
		if string(in.Year) != "null" {
			var y int
			if err := json.Unmarshal(in.Year, &y); err != nil || y < 0 || y > 9999 {
				return p, "year must be a number between 0 and 9999"
			}
			p.year = &y
		}
	}
	if in.Rating != nil {
		p.hasRate = true
		if string(in.Rating) != "null" {
			var f float64
			if err := json.Unmarshal(in.Rating, &f); err != nil {
				return p, "rating must be a number"
			}
			units, err := ratingToUnits(f)
			if err != nil {
				return p, err.Error()
			}
			p.rating = &units
		}
	}
	if !validJSONObject(in.ExternalIDs, 8<<10) {
		return p, "externalIds must be a JSON object under 8KB"
	}
	if !validJSONObject(in.Metadata, 64<<10) {
		return p, "metadata must be a JSON object under 64KB"
	}
	return p, ""
}

func (s *Server) handleCreateItem(w http.ResponseWriter, r *http.Request) {
	cid, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	u := userFrom(r.Context())
	ctype, err := s.collectionType(r.Context(), cid, u.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if ctype == "" {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var in itemInput
	if !decode(w, r, &in) {
		return
	}
	p, msg := in.validate(true)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}

	var enrich *providers.Result
	if in.Lookup != nil {
		if enrich, ok = s.fetchLookup(w, r, ctype, in.Lookup); !ok {
			return
		}
	}

	// Values the user typed win; the provider fills the gaps.
	creator, year := "", p.year
	if in.Creator != nil {
		creator = *in.Creator
	}
	var metaBase, idsBase map[string]any
	var coverName *string
	if enrich != nil {
		if creator == "" {
			creator = enrich.Creator
		}
		if !p.hasYear {
			year = enrich.Year
		}
		metaBase, idsBase = enrich.Metadata, enrich.ExternalIDs
		if enrich.FullCoverURL != "" {
			coverName = s.fetchCover(r.Context(), enrich.FullCoverURL)
		}
	}
	metadata, err := mergeObject(metaBase, in.Metadata)
	if err != nil {
		writeError(w, http.StatusBadRequest, "metadata must be a JSON object")
		return
	}
	externalIDs, err := mergeObject(idsBase, in.ExternalIDs)
	if err != nil {
		writeError(w, http.StatusBadRequest, "externalIds must be a JSON object")
		return
	}

	vis := "inherit" // items follow their collection unless overridden
	if in.Visibility != nil {
		vis = *in.Visibility
	}
	notes := ""
	if in.Notes != nil {
		notes = *in.Notes
	}
	var id int64
	err = s.pool.QueryRow(r.Context(),
		`INSERT INTO items (collection_id, title, year, creator, external_ids, metadata, notes, rating, visibility, cover_path)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10) RETURNING id`,
		cid, *in.Title, year, creator, externalIDs, metadata, notes, p.rating, vis, coverName).Scan(&id)
	if err != nil {
		s.serverError(w, err)
		return
	}
	it, err := s.getOwnedItem(r.Context(), id, u.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, it)
}

// collectionType returns the type of a collection the user owns, or "" if there is none.
func (s *Server) collectionType(ctx context.Context, collectionID, userID int64) (string, error) {
	var t string
	err := s.pool.QueryRow(ctx,
		`SELECT type FROM collections WHERE id=$1 AND owner_id=$2`, collectionID, userID).Scan(&t)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return t, err
}

// mergeObject overlays the user's JSON object on provider-supplied values.
func mergeObject(base map[string]any, override json.RawMessage) ([]byte, error) {
	out := map[string]any{}
	for k, v := range base {
		out[k] = v
	}
	if len(override) > 0 {
		var o map[string]any
		if err := json.Unmarshal(override, &o); err != nil || o == nil {
			return nil, errors.New("not an object")
		}
		for k, v := range o {
			out[k] = v
		}
	}
	return json.Marshal(out)
}

func (s *Server) getOwnedItem(ctx context.Context, id, userID int64) (itemJSON, error) {
	return scanItem(s.pool.QueryRow(ctx,
		`SELECT `+itemCols+` `+itemFrom+` WHERE i.id=$1 AND v.owner_id=$2`, id, userID), true)
}

func (s *Server) handleGetItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	it, err := s.getOwnedItem(r.Context(), id, userFrom(r.Context()).ID)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}

func (s *Server) handleUpdateItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var in itemInput
	if !decode(w, r, &in) {
		return
	}
	if in.Lookup != nil {
		writeError(w, http.StatusBadRequest, "lookup is only supported when creating an item")
		return
	}
	p, msg := in.validate(false)
	if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	set := newSetBuilder()
	if in.Title != nil {
		set.add("title", *in.Title)
	}
	if p.hasYear {
		set.add("year", p.year)
	}
	if in.Creator != nil {
		set.add("creator", *in.Creator)
	}
	if len(in.ExternalIDs) > 0 {
		set.add("external_ids", []byte(in.ExternalIDs))
	}
	if len(in.Metadata) > 0 {
		set.add("metadata", []byte(in.Metadata))
	}
	if in.Notes != nil {
		set.add("notes", *in.Notes)
	}
	if p.hasRate {
		set.add("rating", p.rating)
	}
	if in.Visibility != nil {
		set.add("visibility", *in.Visibility)
	}
	if set.empty() {
		writeError(w, http.StatusBadRequest, "nothing to update")
		return
	}
	u := userFrom(r.Context())
	n := len(set.args)
	sql := fmt.Sprintf(`UPDATE items SET %s WHERE id=$%d
		AND collection_id IN (SELECT id FROM collections WHERE owner_id=$%d)`,
		strings.Join(set.cols, ", "), n+1, n+2)
	tag, err := s.pool.Exec(r.Context(), sql, append(set.args, id, u.ID)...)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.handleGetItem(w, r)
}

func (s *Server) handleDeleteItem(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	tag, err := s.pool.Exec(r.Context(),
		`DELETE FROM items WHERE id=$1
		   AND collection_id IN (SELECT id FROM collections WHERE owner_id=$2)`, id, userFrom(r.Context()).ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
