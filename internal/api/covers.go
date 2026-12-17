package api

import (
	"bytes"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jvthompson/shelfie/internal/images"
)

// handleItemCover serves an item's cover. Access follows the item's effective visibility:
// public items to anyone, everything else to the owner only (404 otherwise).
func (s *Server) handleItemCover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok || s.store == nil {
		http.NotFound(w, r)
		return
	}
	var cover *string
	var owner int64
	var effective string
	err := s.pool.QueryRow(r.Context(),
		`SELECT i.cover_path, v.owner_id, v.effective
		   FROM items i JOIN item_effective_visibility v ON v.item_id = i.id
		  WHERE i.id = $1`, id).Scan(&cover, &owner, &effective)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && cover == nil) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	if u := userFrom(r.Context()); effective != "public" && (u == nil || u.ID != owner) {
		http.NotFound(w, r)
		return
	}
	f, err := s.store.Open(*cover)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", images.ContentType(*cover))
	h.Set("X-Content-Type-Options", "nosniff")
	// The URL carries the content hash (?v=), so a cached copy is never stale. "private"
	// keeps shared caches from storing covers of items that may later become private.
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	http.ServeContent(w, r, "", info.ModTime().Truncate(time.Second), f)
}

// handleUploadCover replaces an item's cover with an uploaded image (multipart field "file").
func (s *Server) handleUploadCover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok || s.store == nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	u := userFrom(r.Context())
	if _, err := s.getOwnedItem(r.Context(), id, u.ID); errors.Is(err, pgx.ErrNoRows) {
		writeError(w, http.StatusNotFound, "not found")
		return
	} else if err != nil {
		s.serverError(w, err)
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, images.MaxBytes+(1<<20))
	file, _, err := r.FormFile("file")
	if err != nil {
		var mbe *http.MaxBytesError
		if errors.As(err, &mbe) {
			writeError(w, http.StatusRequestEntityTooLarge, images.ErrTooLarge.Error())
			return
		}
		writeError(w, http.StatusBadRequest, "choose an image file to upload")
		return
	}
	defer file.Close()
	// Re-encode: a photo may carry its location in EXIF, and public items show their cover to anyone.
	processed, err := images.ProcessCover(file)
	var name string
	if err == nil {
		name, err = s.store.Save(bytes.NewReader(processed))
	}
	switch {
	case errors.Is(err, images.ErrNotImage):
		writeError(w, http.StatusUnsupportedMediaType, err.Error())
		return
	case errors.Is(err, images.ErrTooLarge), errors.Is(err, images.ErrDimensions):
		writeError(w, http.StatusRequestEntityTooLarge, err.Error())
		return
	case err != nil:
		s.serverError(w, err)
		return
	}
	s.setCover(w, r, id, u.ID, &name)
}

func (s *Server) handleDeleteCover(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r, "id")
	if !ok {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	s.setCover(w, r, id, userFrom(r.Context()).ID, nil)
}

// setCover updates an owned item's cover_path and responds with the item. Orphaned image
// files are removed later by the periodic sweep.
func (s *Server) setCover(w http.ResponseWriter, r *http.Request, itemID, userID int64, name *string) {
	tag, err := s.pool.Exec(r.Context(),
		`UPDATE items SET cover_path=$1 WHERE id=$2
		   AND collection_id IN (SELECT id FROM collections WHERE owner_id=$3)`, name, itemID, userID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	it, err := s.getOwnedItem(r.Context(), itemID, userID)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, it)
}
