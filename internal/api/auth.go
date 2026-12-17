package api

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jvthompson/shelfie/internal/auth"
)

const sessionTTL = 30 * 24 * time.Hour

var (
	usernameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{2,31}$`)
	emailRe    = regexp.MustCompile(`^[^@\s]+@[^@\s]+\.[^@\s]+$`)
)

// dummyHash is verified against when a user is not found, so login timing does not
// reveal whether an account exists.
var dummyHash, _ = auth.HashPassword("shelfie-dummy-password")

type credentials struct {
	Username string `json:"username"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

func (s *Server) handleAuthConfig(w http.ResponseWriter, r *http.Request) {
	var open bool
	var users int
	err := s.pool.QueryRow(r.Context(),
		`SELECT (SELECT registration_open FROM settings), (SELECT count(*) FROM users)`).Scan(&open, &users)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	// The first account can always register (and becomes admin).
	writeJSON(w, http.StatusOK, map[string]any{
		"registrationOpen": open || users == 0,
		"needsSetup":       users == 0,
	})
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	in.Username = strings.ToLower(strings.TrimSpace(in.Username))
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
	switch {
	case !usernameRe.MatchString(in.Username):
		writeError(w, http.StatusBadRequest, "username must be 3-32 characters: letters, digits, '_' or '-'")
		return
	case !emailRe.MatchString(in.Email) || len(in.Email) > 254:
		writeError(w, http.StatusBadRequest, "invalid email address")
		return
	case len(in.Password) < 8 || len(in.Password) > 128:
		writeError(w, http.StatusBadRequest, "password must be 8-128 characters")
		return
	}
	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}

	ctx := r.Context()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Serialise registrations so exactly one "first user" becomes admin.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(7001)`); err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	var open bool
	var count int
	if err := tx.QueryRow(ctx,
		`SELECT (SELECT registration_open FROM settings), (SELECT count(*) FROM users)`).Scan(&open, &count); err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	if count > 0 && !open {
		writeError(w, http.StatusForbidden, "registration is closed")
		return
	}
	u := User{Username: in.Username, Email: in.Email, IsAdmin: count == 0}
	err = tx.QueryRow(ctx,
		`INSERT INTO users (username, email, password_hash, is_admin) VALUES ($1,$2,$3,$4) RETURNING id`,
		u.Username, u.Email, hash, u.IsAdmin).Scan(&u.ID)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			writeError(w, http.StatusConflict, "username or email already in use")
			return
		}
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	if err := tx.Commit(ctx); err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	if err := s.startSession(w, r, u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in credentials
	if !decode(w, r, &in) {
		return
	}
	ident := strings.ToLower(strings.TrimSpace(in.Username))
	if ident == "" {
		ident = strings.ToLower(strings.TrimSpace(in.Email))
	}
	var u User
	var hash string
	err := s.pool.QueryRow(r.Context(),
		`SELECT id, username, email, is_admin, password_hash FROM users WHERE username=$1 OR email=$1`,
		ident).Scan(&u.ID, &u.Username, &u.Email, &u.IsAdmin, &hash)
	found := err == nil
	if !found {
		if !errors.Is(err, pgx.ErrNoRows) {
			writeError(w, http.StatusInternalServerError, "server error")
			return
		}
		hash = dummyHash
	}
	ok, _ := auth.VerifyPassword(in.Password, hash)
	if !found || !ok {
		writeError(w, http.StatusUnauthorized, "invalid username or password")
		return
	}
	if err := s.startSession(w, r, u.ID); err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		_, _ = s.pool.Exec(r.Context(), `DELETE FROM sessions WHERE token_hash=$1`, auth.HashToken(c.Value))
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
	// Drop cached responses (e.g. private cover images) so the next person on a shared
	// device cannot see them.
	w.Header().Set("Clear-Site-Data", `"cache"`)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	u := userFrom(r.Context())
	if u == nil {
		writeError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	writeJSON(w, http.StatusOK, u)
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request, userID int64) error {
	token, hash, err := auth.NewSessionToken()
	if err != nil {
		return err
	}
	exp := time.Now().Add(sessionTTL)
	if _, err := s.pool.Exec(r.Context(),
		`INSERT INTO sessions (token_hash, user_id, expires_at) VALUES ($1,$2,$3)`, hash, userID, exp); err != nil {
		return err
	}
	// Opportunistic cleanup of expired sessions.
	_, _ = s.pool.Exec(r.Context(), `DELETE FROM sessions WHERE expires_at < now()`)
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", Expires: exp,
		HttpOnly: true, Secure: s.secure, SameSite: http.SameSiteLaxMode})
	return nil
}

func (s *Server) userForToken(ctx context.Context, token string) (*User, error) {
	var u User
	err := s.pool.QueryRow(ctx,
		`SELECT u.id, u.username, u.email, u.is_admin
		   FROM sessions s JOIN users u ON u.id = s.user_id
		  WHERE s.token_hash=$1 AND s.expires_at > now()`, auth.HashToken(token)).
		Scan(&u.ID, &u.Username, &u.Email, &u.IsAdmin)
	if err != nil {
		return nil, err
	}
	return &u, nil
}

// ---- admin ----

func (s *Server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	var open bool
	if err := s.pool.QueryRow(r.Context(), `SELECT registration_open FROM settings`).Scan(&open); err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"registrationOpen": open})
}

func (s *Server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RegistrationOpen bool `json:"registrationOpen"`
	}
	if !decode(w, r, &in) {
		return
	}
	if _, err := s.pool.Exec(r.Context(), `UPDATE settings SET registration_open=$1`, in.RegistrationOpen); err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"registrationOpen": in.RegistrationOpen})
}

func (s *Server) handleListUsers(w http.ResponseWriter, r *http.Request) {
	rows, err := s.pool.Query(r.Context(),
		`SELECT id, username, email, is_admin FROM users ORDER BY id`)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.Email, &u.IsAdmin); err != nil {
			writeError(w, http.StatusInternalServerError, "server error")
			return
		}
		users = append(users, u)
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) handleDeleteUser(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}
	if id == userFrom(r.Context()).ID {
		writeError(w, http.StatusBadRequest, "you cannot delete your own account")
		return
	}
	tag, err := s.pool.Exec(r.Context(), `DELETE FROM users WHERE id=$1`, id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "server error")
		return
	}
	if tag.RowsAffected() == 0 {
		writeError(w, http.StatusNotFound, "user not found")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
