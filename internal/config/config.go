// Package config loads Shelfie settings from environment variables.
package config

import (
	"errors"
	"os"
	"strings"
)

type Config struct {
	Addr              string
	DatabaseURL       string
	SecretKey         string
	DataDir           string
	PublicURL         string
	TMDBAPIKey        string
	IGDBClientID      string
	IGDBClientSecret  string
	GoogleBooksAPIKey string
	// UserAgent identifies this server to metadata providers (Open Library asks for a contact).
	UserAgent string
	// TrustProxy makes the server believe the client address in X-Forwarded-For. Enable only
	// when running behind a reverse proxy that sets it; otherwise clients could spoof it.
	TrustProxy bool
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// Load reads configuration from the environment and validates required values.
func Load() (*Config, error) {
	c := &Config{
		Addr:              getenv("SHELFIE_ADDR", ":8080"),
		DatabaseURL:       os.Getenv("DATABASE_URL"),
		SecretKey:         os.Getenv("SECRET_KEY"),
		DataDir:           getenv("DATA_DIR", "/data"),
		PublicURL:         getenv("PUBLIC_URL", "http://localhost:8080"),
		TMDBAPIKey:        os.Getenv("TMDB_API_KEY"),
		IGDBClientID:      os.Getenv("IGDB_CLIENT_ID"),
		IGDBClientSecret:  os.Getenv("IGDB_CLIENT_SECRET"),
		GoogleBooksAPIKey: os.Getenv("GOOGLE_BOOKS_API_KEY"),
		UserAgent:         getenv("USER_AGENT", "Shelfie/0.1 (self-hosted)"),
		TrustProxy:        isTrue(os.Getenv("TRUST_PROXY")),
	}
	if c.DatabaseURL == "" {
		return nil, errors.New("DATABASE_URL is required")
	}
	if len(c.SecretKey) < 32 {
		return nil, errors.New("SECRET_KEY is required and must be at least 32 characters")
	}
	return c, nil
}
