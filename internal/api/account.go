package api

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jvthompson/shelfie/internal/auth"
	"github.com/jvthompson/shelfie/internal/images"
)

const maxDisplayName = 60

// userByID loads a user fresh from the database.
func (s *Server) userByID(ctx context.Context, id int64) (User, error) {
	return scanUser(s.pool.QueryRow(ctx, `SELECT `+userCols+` FROM users u WHERE u.id=$1`, id))
}

// passwordMatches reports whether the given password is the user's current one. Changes that
// could lock the owner out or take over the account (email, password) require it, so a
// stolen session alone is not enough.
func (s *Server) passwordMatches(ctx context.Context, userID int64, password string) (bool, error) {
	var hash string
	if err := s.pool.QueryRow(ctx, `SELECT password_hash FROM users WHERE id=$1`, userID).Scan(&hash); err != nil {
		return false, err
	}
	return auth.VerifyPassword(password, hash)
}

// validDisplayName trims a display name and checks it is reasonable to show to other people.
func validDisplayName(raw string) (string, string) {
	name := strings.TrimSpace(raw)
	if utf8.RuneCountInString(name) > maxDisplayName {
		return "", fmt.Sprintf("name must be %d characters or fewer", maxDisplayName)
	}
	for _, r := range name {
		if unicode.IsControl(r) { // newlines, escapes and the like
			return "", "name contains invalid characters"
		}
	}
	return name, ""
}

type accountInput struct {
	DisplayName     *string `json:"displayName"`
	Email           *string `json:"email"`
	CurrentPassword string  `json:"currentPassword"`
}

// handleUpdateAccount changes the display name and/or email. Changing the email needs the
// current password.
func (s *Server) handleUpdateAccount(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	var in accountInput
	if !decode(w, r, &in) {
		return
	}
	if in.DisplayName == nil && in.Email == nil {
		writeError(w, http.StatusBadRequest, "nothing to update")
		return
	}

	set := newSetBuilder()
	if in.DisplayName != nil {
		name, msg := validDisplayName(*in.DisplayName)
		if msg != "" {
			writeError(w, http.StatusBadRequest, msg)
			return
		}
		set.add("display_name", name)
	}
	if in.Email != nil {
		email := strings.ToLower(strings.TrimSpace(*in.Email))
		if !emailRe.MatchString(email) || len(email) > 254 {
			writeError(w, http.StatusBadRequest, "invalid email address")
			return
		}
		if email != u.Email {
			ok, err := s.passwordMatches(r.Context(), u.ID, in.CurrentPassword)
			if err != nil {
				s.serverError(w, err)
				return
			}
			if !ok {
				writeError(w, http.StatusForbidden, "current password is incorrect")
				return
			}
			set.add("email", email)
		}
	}

	if !set.empty() {
		n := len(set.args)
		sql := fmt.Sprintf("UPDATE users SET %s WHERE id=$%d", strings.Join(set.cols, ", "), n+1)
		if _, err := s.pool.Exec(r.Context(), sql, append(set.args, u.ID)...); err != nil {
			var pgErr *pgconn.PgError
			if errors.As(err, &pgErr) && pgErr.Code == "23505" {
				writeError(w, http.StatusConflict, "that email address is already in use")
				return
			}
			s.serverError(w, err)
			return
		}
	}
	s.respondWithUser(w, r, u.ID, http.StatusOK)
}

func (s *Server) respondWithUser(w http.ResponseWriter, r *http.Request, id int64, status int) {
	fresh, err := s.userByID(r.Context(), id)
	if err != nil {
		s.serverError(w, err)
		return
	}
	writeJSON(w, status, fresh)
}

// handleChangePassword sets a new password, given the current one. Every other signed-in
// session for the account is ended, so changing a password also kicks out whoever may have
// been using the old one; this session stays signed in.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	var in struct {
		CurrentPassword string `json:"currentPassword"`
		NewPassword     string `json:"newPassword"`
	}
	if !decode(w, r, &in) {
		return
	}
	if len(in.NewPassword) < 8 || len(in.NewPassword) > 128 {
		writeError(w, http.StatusBadRequest, "new password must be 8-128 characters")
		return
	}
	ok, err := s.passwordMatches(r.Context(), u.ID, in.CurrentPassword)
	if err != nil {
		s.serverError(w, err)
		return
	}
	if !ok {
		writeError(w, http.StatusForbidden, "current password is incorrect")
		return
	}
	hash, err := auth.HashPassword(in.NewPassword)
	if err != nil {
		s.serverError(w, err)
		return
	}
	var keep []byte
	if c, err := r.Cookie(sessionCookie); err == nil {
		keep = auth.HashToken(c.Value)
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		s.serverError(w, err)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE users SET password_hash=$1 WHERE id=$2`, hash, u.ID); err != nil {
		s.serverError(w, err)
		return
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND token_hash <> $2`, u.ID, keep); err != nil {
		s.serverError(w, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		s.serverError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleUploadAvatar replaces the avatar with an uploaded image (multipart field "file"). The
// image is cropped, resized and re-encoded server-side; see images.ProcessAvatar.
func (s *Server) handleUploadAvatar(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeError(w, http.StatusServiceUnavailable, "image storage is unavailable")
		return
	}
	u := userFrom(r.Context())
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

	processed, err := images.ProcessAvatar(file)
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
	name, err := s.store.Save(bytes.NewReader(processed))
	if err != nil {
		s.serverError(w, err)
		return
	}
	s.setAvatar(w, r, u.ID, &name)
}

func (s *Server) handleDeleteAvatar(w http.ResponseWriter, r *http.Request) {
	s.setAvatar(w, r, userFrom(r.Context()).ID, nil)
}

// setAvatar updates the avatar and responds with the user. The old file is left for the
// periodic sweep, which removes images nothing references.
func (s *Server) setAvatar(w http.ResponseWriter, r *http.Request, userID int64, name *string) {
	if _, err := s.pool.Exec(r.Context(), `UPDATE users SET avatar_path=$1 WHERE id=$2`, name, userID); err != nil {
		s.serverError(w, err)
		return
	}
	s.respondWithUser(w, r, userID, http.StatusOK)
}

// handleAvatar serves a user's avatar to anyone. Avatars are public profile information,
// like the display name and username.
func (s *Server) handleAvatar(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		http.NotFound(w, r)
		return
	}
	var avatar *string
	err := s.pool.QueryRow(r.Context(),
		`SELECT avatar_path FROM users WHERE username=$1`, strings.ToLower(chi.URLParam(r, "username"))).Scan(&avatar)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && avatar == nil) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.serverError(w, err)
		return
	}
	f, err := s.store.Open(*avatar)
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
	h.Set("Content-Type", images.ContentType(*avatar))
	h.Set("X-Content-Type-Options", "nosniff")
	// The URL's ?v= changes with the image, so a cached copy is never stale.
	h.Set("Cache-Control", "public, max-age=31536000, immutable")
	http.ServeContent(w, r, "", info.ModTime(), f)
}
