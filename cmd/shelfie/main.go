package main

import (
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jvthompson/shelfie/internal/api"
	"github.com/jvthompson/shelfie/internal/config"
	"github.com/jvthompson/shelfie/internal/db"
	"github.com/jvthompson/shelfie/internal/images"
	"github.com/jvthompson/shelfie/internal/providers"
	"github.com/jvthompson/shelfie/web"
)

func main() {
	log := slog.New(slog.NewTextHandler(os.Stdout, nil))
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.Migrate(pool); err != nil {
		return err
	}

	r := chi.NewRouter()
	// Note: no RealIP middleware; it trusts X-Forwarded-For and would let clients
	// spoof the address used by the login rate limiter.
	r.Use(middleware.RequestID, middleware.Recoverer)

	store, err := images.NewStore(cfg.DataDir)
	if err != nil {
		return err
	}
	reg := providers.FromOptions(providers.Options{
		UserAgent:         cfg.UserAgent,
		TMDBAPIKey:        cfg.TMDBAPIKey,
		IGDBClientID:      cfg.IGDBClientID,
		IGDBClientSecret:  cfg.IGDBClientSecret,
		GoogleBooksAPIKey: cfg.GoogleBooksAPIKey,
	})
	reg.OnError = func(provider string, err error) { log.Warn("provider search failed", "provider", provider, "err", err) }
	log.Info("metadata providers enabled",
		"books", len(reg.ForType("book")), "movies", len(reg.ForType("movie")), "games", len(reg.ForType("game")))
	go sweepCovers(ctx, log, pool, store)

	apiServer := api.New(cfg, pool, log, reg, store, images.NewDownloader(cfg.UserAgent))
	r.Mount("/api", apiServer.Routes())

	r.Get("/healthz", func(w http.ResponseWriter, req *http.Request) {
		if err := pool.Ping(req.Context()); err != nil {
			http.Error(w, "db unavailable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok"))
	})

	// Serve the embedded SPA, falling back to index.html for client-side routes.
	dist, err := fs.Sub(web.Dist, "dist")
	if err != nil {
		return err
	}
	files := http.FileServerFS(dist)
	r.Get("/*", func(w http.ResponseWriter, req *http.Request) {
		p := req.URL.Path[1:]
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(dist, p); err != nil {
			req.URL.Path = "/"
		}
		files.ServeHTTP(w, req)
	})

	srv := &http.Server{Addr: cfg.Addr, Handler: r, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()

	log.Info("shelfie listening", "addr", cfg.Addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// sweepCovers periodically deletes cover files that no item references any more
// (after an item, collection or account is deleted, or a cover is replaced).
func sweepCovers(ctx context.Context, log *slog.Logger, pool *pgxpool.Pool, store *images.Store) {
	referenced := func(ctx context.Context) (map[string]bool, error) {
		rows, err := pool.Query(ctx, `SELECT DISTINCT cover_path FROM items WHERE cover_path IS NOT NULL`)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		used := map[string]bool{}
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				return nil, err
			}
			used[n] = true
		}
		return used, rows.Err()
	}
	run := func() {
		n, err := store.Sweep(ctx, referenced, time.Hour)
		if err != nil {
			log.Warn("cover sweep failed", "err", err)
		} else if n > 0 {
			log.Info("removed unreferenced covers", "count", n)
		}
	}
	run()
	t := time.NewTicker(6 * time.Hour)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			run()
		}
	}
}
