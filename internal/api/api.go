// Package api implements Shelfie's JSON HTTP API.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jvthompson/shelfie/internal/config"
	"github.com/jvthompson/shelfie/internal/images"
	"github.com/jvthompson/shelfie/internal/providers"
)

const sessionCookie = "shelfie_session"

type Server struct {
	cfg     *config.Config
	pool    *pgxpool.Pool
	log     *slog.Logger
	limiter *rateLimiter
	secure  bool

	publicHost string // host of PUBLIC_URL, also accepted as a request Origin
	trustProxy bool

	providers  *providers.Registry
	store      *images.Store
	dl         *images.Downloader
	lookupLim  *rateLimiter
	accountLim *rateLimiter
}

func New(cfg *config.Config, pool *pgxpool.Pool, log *slog.Logger, reg *providers.Registry, store *images.Store, dl *images.Downloader) *Server {
	u, _ := url.Parse(cfg.PublicURL)
	if reg == nil {
		reg = providers.NewRegistry()
	}
	publicHost := ""
	if u != nil {
		publicHost = u.Host
	}
	return &Server{
		publicHost: publicHost,
		cfg:        cfg,
		pool:       pool,
		log:        log,
		limiter:    newRateLimiter(10, 1), // burst 10, then 1 attempt/sec per IP
		secure:     u != nil && u.Scheme == "https",

		trustProxy: cfg.TrustProxy,

		providers: reg,
		store:     store,
		dl:        dl,
		lookupLim: newRateLimiter(20, 2), // burst 20 searches, then 2/s per user
		// Account changes that check a password or process an upload: burst 10, then one every
		// 2s, per user (not per IP, so a shared network or proxy can't lock others out).
		accountLim: newRateLimiter(10, 0.5),
	}
}

// Routes returns the router mounted at /api.
func (s *Server) Routes() http.Handler {
	r := chi.NewRouter()
	r.Use(noStore, s.sameOrigin, s.loadUser)

	r.Route("/auth", func(r chi.Router) {
		r.Get("/config", s.handleAuthConfig)
		r.With(s.limit).Post("/register", s.handleRegister)
		r.With(s.limit).Post("/login", s.handleLogin)
		r.Post("/logout", s.handleLogout)
		r.Get("/me", s.handleMe)
	})

	// Owner-only: everything here is scoped to the signed-in user's own data.
	r.Group(func(r chi.Router) {
		r.Use(s.requireUser)
		r.Get("/collections", s.handleListCollections)
		r.Post("/collections", s.handleCreateCollection)
		r.Get("/collections/{id}", s.handleGetCollection)
		r.Patch("/collections/{id}", s.handleUpdateCollection)
		r.Delete("/collections/{id}", s.handleDeleteCollection)
		r.Get("/collections/{id}/items", s.handleListItems)
		r.Post("/collections/{id}/items", s.handleCreateItem)
		r.Get("/items/{id}", s.handleGetItem)
		r.Patch("/items/{id}", s.handleUpdateItem)
		r.Delete("/items/{id}", s.handleDeleteItem)
		r.Post("/items/{id}/cover", s.handleUploadCover)
		r.Delete("/items/{id}/cover", s.handleDeleteCover)
		r.Get("/lookup/config", s.handleLookupConfig)
		r.Get("/lookup", s.handleLookup)
		r.Get("/lookup/details", s.handleLookupDetails)
	})

	// Cover images: anonymous viewers allowed; access is decided per item in the handler.
	r.Get("/items/{id}/cover", s.handleItemCover)

	// Public (viewer may be anonymous): visibility is enforced in each handler.
	r.Route("/u/{username}", func(r chi.Router) {
		r.Get("/", s.handlePublicProfile)
		r.Get("/collections/{slug}", s.handlePublicCollection)
		r.Get("/items/{id}", s.handlePublicItem)
		r.Get("/avatar", s.handleAvatar)
	})

	// The signed-in user's own account. Changes that confirm a password, and uploads, are rate
	// limited per user so a stolen session cannot be used to guess the account password.
	r.Route("/account", func(r chi.Router) {
		r.Use(s.requireUser)
		r.With(s.limitAccount).Patch("/", s.handleUpdateAccount)
		r.With(s.limitAccount).Put("/password", s.handleChangePassword)
		r.With(s.limitAccount).Post("/avatar", s.handleUploadAvatar)
		r.Delete("/avatar", s.handleDeleteAvatar)
	})

	r.Route("/admin", func(r chi.Router) {
		r.Use(s.requireAdmin)
		r.Get("/settings", s.handleGetSettings)
		r.Put("/settings", s.handlePutSettings)
		r.Get("/users", s.handleListUsers)
		r.Delete("/users/{id}", s.handleDeleteUser)
	})
	return r
}

// ---- helpers ----

type apiError struct {
	Error string `json:"error"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if v != nil {
		_ = json.NewEncoder(w).Encode(v)
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, apiError{Error: msg})
}

func decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return false
	}
	return true
}

// ---- middleware ----

// sameOrigin rejects cross-site state-changing requests (CSRF defence in depth on
// top of SameSite=Lax cookies).
func (s *Server) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			if origin := r.Header.Get("Origin"); origin != "" {
				ou, err := url.Parse(origin)
				if err != nil || !s.originAllowed(ou.Host, r.Host) {
					writeError(w, http.StatusForbidden, "cross-origin request blocked")
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

type ctxKey int

const userKey ctxKey = 1

// User is the authenticated account attached to a request.
type User struct {
	ID          int64   `json:"id"`
	Username    string  `json:"username"`
	Email       string  `json:"email"`
	IsAdmin     bool    `json:"isAdmin"`
	DisplayName string  `json:"displayName"` // empty until the user sets one
	AvatarURL   *string `json:"avatarUrl"`
}

// userCols selects everything User needs (from a users row aliased "u"); scanUser reads it.
const userCols = `u.id, u.username, u.email, u.is_admin, u.display_name, u.avatar_path`

type scanner interface{ Scan(dest ...any) error }

// scanUser reads userCols (plus any extra trailing columns) from a row.
func scanUser(row scanner, extra ...any) (User, error) {
	var u User
	var avatar *string
	err := row.Scan(append([]any{&u.ID, &u.Username, &u.Email, &u.IsAdmin, &u.DisplayName, &avatar}, extra...)...)
	u.AvatarURL = avatarURL(u.Username, avatar)
	return u, err
}

// avatarURL is where a user's avatar is served. The ?v= part changes whenever the image does,
// so browsers can cache it forever without ever showing a stale picture.
func avatarURL(username string, path *string) *string {
	if path == nil || len(*path) < 12 {
		return nil
	}
	u := "/api/u/" + username + "/avatar?v=" + (*path)[:12]
	return &u
}

func userFrom(ctx context.Context) *User {
	u, _ := ctx.Value(userKey).(*User)
	return u
}

// loadUser attaches the session's user to the context, if any.
func (s *Server) loadUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if c, err := r.Cookie(sessionCookie); err == nil {
			if u, err := s.userForToken(r.Context(), c.Value); err == nil {
				r = r.WithContext(context.WithValue(r.Context(), userKey, u))
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (s *Server) requireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u := userFrom(r.Context())
		if u == nil {
			writeError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		if !u.IsAdmin {
			writeError(w, http.StatusForbidden, "admin only")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequireUser is exported for later route groups that need a signed-in user.
func (s *Server) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if userFrom(r.Context()) == nil {
			writeError(w, http.StatusUnauthorized, "not signed in")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// originAllowed reports whether a request Origin host is this site. It accepts the Host the
// request arrived with and the host in PUBLIC_URL, so proxies that rewrite Host still work.
func (s *Server) originAllowed(originHost, requestHost string) bool {
	return strings.EqualFold(originHost, requestHost) ||
		(s.publicHost != "" && strings.EqualFold(originHost, s.publicHost))
}
