package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
)

// Public routes. Anything the viewer is not allowed to see answers 404 (not 403) so
// the existence of private collections and items is not revealed.
//
// Rules:
//   - A collection page is visible if the collection is public, or the viewer owns it.
//   - Items are shown according to item_effective_visibility: public items to everyone,
//     private ones only to the owner.
//   - An item marked public inside a private collection is reachable by its own link and
//     is listed on the owner's profile, but its collection's name/page stays hidden.
//   - Notes are never returned to anyone but the owner.

// publicUser is what anyone may see about an account: never the email address.
type publicUser struct {
	ID          int64   `json:"id"`
	Username    string  `json:"username"`
	DisplayName string  `json:"displayName"`
	AvatarURL   *string `json:"avatarUrl"`
}

// looseItem is a public item that lives in a private collection. The collection's
// name is deliberately not included.
type looseItem struct {
	itemJSON
	CollectionType string `json:"collectionType"`
}

func (s *Server) lookupUser(r *http.Request) (publicUser, error) {
	var u publicUser
	var avatar *string
	err := s.pool.QueryRow(r.Context(),
		`SELECT id, username, display_name, avatar_path FROM users WHERE username=$1`,
		strings.ToLower(chi.URLParam(r, "username"))).Scan(&u.ID, &u.Username, &u.DisplayName, &avatar)
	u.AvatarURL = avatarURL(u.Username, avatar)
	return u, err
}

func isOwner(r *http.Request, ownerID int64) bool {
	u := userFrom(r.Context())
	return u != nil && u.ID == ownerID
}

func (s *Server) handlePublicProfile(w http.ResponseWriter, r *http.Request) {
	owner, err := s.lookupUser(r)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	self := isOwner(r, owner.ID)

	// Collections: public ones for everyone; the owner also sees their private ones.
	// itemCount counts only what this viewer may see.
	rows, err := s.pool.Query(r.Context(),
		`SELECT `+collectionCols+`,
		        (SELECT count(*) FROM item_effective_visibility v
		          WHERE v.collection_id = c.id AND ($2 OR v.effective = 'public'))
		   FROM collections c
		  WHERE c.owner_id=$1 AND ($2 OR c.visibility='public')
		  ORDER BY c.created_at, c.id`, owner.ID, self)
	if err != nil {
		s.serverError(w, err)
		return
	}
	defer rows.Close()
	collections := []collectionJSON{}
	for rows.Next() {
		var n int
		c, err := scanCollection(rows, &n)
		if err != nil {
			s.serverError(w, err)
			return
		}
		collections = append(collections, c)
	}
	rows.Close()

	// Public items sitting in private collections (not shown to the owner here, since
	// the owner already sees everything via their own collections).
	loose := []looseItem{}
	if !self {
		irows, err := s.pool.Query(r.Context(),
			`SELECT `+itemCols+`, c.type `+itemFrom+`
			   JOIN collections c ON c.id = i.collection_id
			  WHERE c.owner_id=$1 AND c.visibility='private' AND v.effective='public'
			  ORDER BY i.added_at DESC, i.id DESC LIMIT 200`, owner.ID)
		if err != nil {
			s.serverError(w, err)
			return
		}
		defer irows.Close()
		for irows.Next() {
			var ctype string
			it, err := scanItem(irows, false, &ctype)
			if err != nil {
				s.serverError(w, err)
				return
			}
			it.CollectionID = 0 // do not leak private collection ids
			loose = append(loose, looseItem{itemJSON: it, CollectionType: ctype})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"user":        owner,
		"collections": collections,
		"items":       loose,
	})
}

func (s *Server) handlePublicCollection(w http.ResponseWriter, r *http.Request) {
	owner, err := s.lookupUser(r)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	self := isOwner(r, owner.ID)
	var n int
	c, err := scanCollection(s.pool.QueryRow(r.Context(),
		`SELECT `+collectionCols+`,
		        (SELECT count(*) FROM item_effective_visibility v
		          WHERE v.collection_id = c.id AND ($3 OR v.effective = 'public'))
		   FROM collections c
		  WHERE c.owner_id=$1 AND c.slug=$2 AND ($3 OR c.visibility='public')`,
		owner.ID, chi.URLParam(r, "slug"), self), &n)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	opts := parseListOpts(r)
	opts.publicOnly = !self
	items, err := s.listItems(r.Context(), c.ID, opts)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": owner, "collection": c, "items": items})
}

func (s *Server) handlePublicItem(w http.ResponseWriter, r *http.Request) {
	owner, err := s.lookupUser(r)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	self := isOwner(r, owner.ID)
	it, err := scanItem(s.pool.QueryRow(r.Context(),
		`SELECT `+itemCols+` `+itemFrom+`
		  WHERE i.id=$1 AND v.owner_id=$2 AND ($3 OR v.effective='public')`,
		id, owner.ID, self), self)
	if errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !self {
		it.CollectionID = 0
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": owner, "item": it})
}
