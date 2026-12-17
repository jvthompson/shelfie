package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type collectionJSON struct {
	ID          int64           `json:"id"`
	Name        string          `json:"name"`
	Slug        string          `json:"slug"`
	Description string          `json:"description"`
	Type        string          `json:"type"`
	Visibility  string          `json:"visibility"`
	FieldDefs   json.RawMessage `json:"fieldDefs"`
	ItemCount   int             `json:"itemCount"`
	CreatedAt   time.Time       `json:"createdAt"`
}

const collectionCols = `c.id, c.name, c.slug, c.description, c.type, c.visibility, c.field_defs, c.created_at`

func scanCollection(row pgx.Row, count *int) (collectionJSON, error) {
	var c collectionJSON
	dest := []any{&c.ID, &c.Name, &c.Slug, &c.Description, &c.Type, &c.Visibility, &c.FieldDefs, &c.CreatedAt}
	if count != nil {
		dest = append(dest, count)
	}
	err := row.Scan(dest...)
	if count != nil {
		c.ItemCount = *count
	}
	return c, err
}

func pathID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	return id, err == nil && id > 0
}

func (s *Server) handleListCollections(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	rows, err := s.pool.Query(r.Context(),
		`SELECT `+collectionCols+`, (SELECT count(*) FROM items i WHERE i.collection_id = c.id)
		   FROM collections c WHERE c.owner_id=$1 ORDER BY c.created_at, c.id`, u.ID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	defer rows.Close()
	out := []collectionJSON{}
	for rows.Next() {
		var n int
		c, err := scanCollection(rows, &n)
		if err != nil {
			s.serverError(w, err)
			return
		}
		out = append(out, c)
	}
	writeJSON(w, http.StatusOK, out)
}

type collectionInput struct {
	Name        *string         `json:"name"`
	Description *string         `json:"description"`
	Type        *string         `json:"type"`
	Visibility  *string         `json:"visibility"`
	FieldDefs   json.RawMessage `json:"fieldDefs"`
}

func (in *collectionInput) validate(creating bool) string {
	if in.Name != nil {
		*in.Name = strings.TrimSpace(*in.Name)
		if *in.Name == "" || len(*in.Name) > 100 {
			return "name must be 1-100 characters"
		}
	} else if creating {
		return "name is required"
	}
	if in.Description != nil && len(*in.Description) > 2000 {
		return "description is too long"
	}
	if in.Type != nil {
		if !creating {
			return "type cannot be changed"
		}
		if !collectionTypes[*in.Type] {
			return "type must be book, movie, game or custom"
		}
	} else if creating {
		return "type is required"
	}
	if in.Visibility != nil && !collVisibility[*in.Visibility] {
		return "visibility must be public or private"
	}
	if !validJSONArray(in.FieldDefs, 16<<10) {
		return "fieldDefs must be a JSON array under 16KB"
	}
	return ""
}

func (s *Server) handleCreateCollection(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	var in collectionInput
	if !decode(w, r, &in) {
		return
	}
	if msg := in.validate(true); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	vis := "private" // collections are private unless the owner says otherwise
	if in.Visibility != nil {
		vis = *in.Visibility
	}
	desc := ""
	if in.Description != nil {
		desc = *in.Description
	}
	defs := in.FieldDefs
	if len(defs) == 0 {
		defs = json.RawMessage(`[]`)
	}

	base := slugify(*in.Name)
	for attempt := 1; attempt <= 25; attempt++ {
		slug := base
		if attempt > 1 {
			slug = fmt.Sprintf("%s-%d", base, attempt)
		}
		row := s.pool.QueryRow(r.Context(),
			`INSERT INTO collections (owner_id, name, slug, description, type, visibility, field_defs)
			 VALUES ($1,$2,$3,$4,$5,$6,$7)
			 RETURNING id, name, slug, description, type, visibility, field_defs, created_at`,
			u.ID, *in.Name, slug, desc, *in.Type, vis, []byte(defs))
		c, err := scanCollection(row, nil)
		if err == nil {
			writeJSON(w, http.StatusCreated, c)
			return
		}
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			continue // slug taken, try the next suffix
		}
		s.serverError(w, err)
		return
	}
	writeError(w, http.StatusConflict, "could not generate a unique slug; choose a different name")
}

func (s *Server) handleGetCollection(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var n int
	row := s.pool.QueryRow(r.Context(),
		`SELECT `+collectionCols+`, (SELECT count(*) FROM items i WHERE i.collection_id = c.id)
		   FROM collections c WHERE c.id=$1 AND c.owner_id=$2`, id, userFrom(r.Context()).ID)
	c, err := scanCollection(row, &n)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, c)
}

func (s *Server) handleUpdateCollection(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	var in collectionInput
	if !decode(w, r, &in) {
		return
	}
	if msg := in.validate(false); msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	set := newSetBuilder()
	if in.Name != nil {
		set.add("name", *in.Name)
	}
	if in.Description != nil {
		set.add("description", *in.Description)
	}
	if in.Visibility != nil {
		set.add("visibility", *in.Visibility)
	}
	if len(in.FieldDefs) > 0 {
		set.add("field_defs", []byte(in.FieldDefs))
	}
	if set.empty() {
		writeError(w, http.StatusBadRequest, "nothing to update")
		return
	}
	u := userFrom(r.Context())
	sql, args := set.update("collections", "id", id, "owner_id", u.ID)
	tag, err := s.pool.Exec(r.Context(), sql, args...)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.handleGetCollection(w, r)
}

func (s *Server) handleDeleteCollection(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	tag, err := s.pool.Exec(r.Context(),
		`DELETE FROM collections WHERE id=$1 AND owner_id=$2`, id, userFrom(r.Context()).ID)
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

// setBuilder assembles a parameterised UPDATE from a fixed set of column names.
// Column names come only from literals in this package, never from user input.
type setBuilder struct {
	cols []string
	args []any
}

func newSetBuilder() *setBuilder { return &setBuilder{} }

func (b *setBuilder) add(col string, val any) {
	b.args = append(b.args, val)
	b.cols = append(b.cols, fmt.Sprintf("%s=$%d", col, len(b.args)))
}

func (b *setBuilder) empty() bool { return len(b.cols) == 0 }

func (b *setBuilder) update(table, keyCol string, key int64, scopeCol string, scope int64) (string, []any) {
	args := append(append([]any{}, b.args...), key, scope)
	n := len(b.args)
	return fmt.Sprintf("UPDATE %s SET %s WHERE %s=$%d AND %s=$%d",
		table, strings.Join(b.cols, ", "), keyCol, n+1, scopeCol, n+2), args
}

func (s *Server) serverError(w http.ResponseWriter, err error) {
	s.log.Error("request failed", "err", err)
	writeError(w, http.StatusInternalServerError, "server error")
}
