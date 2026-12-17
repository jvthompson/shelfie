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

	"github.com/jvthompson/shelfie/internal/api"
	"github.com/jvthompson/shelfie/internal/config"
	"github.com/jvthompson/shelfie/internal/db"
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

	apiServer := api.New(cfg, pool, log)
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
