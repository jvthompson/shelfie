# Development

## What you need

- [Go](https://go.dev/dl/), the version in `go.mod`
- [Node.js](https://nodejs.org) 22 or newer
- Docker (for PostgreSQL and the full-stack tests)

## Project layout

```
cmd/shelfie/        main.go: wires everything together and serves the app
internal/
  api/              HTTP handlers, middleware, security headers, tests
  auth/             password hashing (argon2id) and session tokens
  config/           environment variables
  db/               connection pool and migrations runner
  images/           cover/avatar storage (content-addressed), the allow-listed downloader, avatar processing
  providers/        Open Library, Google Books, TMDB, IGDB
db/migrations/      SQL migrations (goose), applied automatically at startup
web/                React + Vite + TypeScript + Tailwind frontend
  e2e/              Playwright tests
  public/           manifest, service worker, icons
docs/               documentation and screenshots
```

The production binary embeds the built frontend (`web/dist`) and serves both the API and the UI.

## Running it locally

Start a throwaway PostgreSQL, then the backend:

```sh
docker run -d --name shelfie-dev-db -p 5432:5432 \
  -e POSTGRES_PASSWORD=dev -e POSTGRES_DB=shelfie postgres:16-alpine

export DATABASE_URL='postgres://postgres:dev@localhost:5432/shelfie?sslmode=disable'
export DATA_DIR=./data
# optional, to try the metadata search: TMDB_API_KEY, IGDB_CLIENT_ID, IGDB_CLIENT_SECRET
go run ./cmd/shelfie
```

In another terminal, the frontend with hot reload (it proxies `/api` to port 8080):

```sh
cd web
npm install
npm run dev
```

Open the address Vite prints. Or run everything the way production does:

```sh
cp .env.example .env   # set POSTGRES_PASSWORD
docker compose up -d --build
```

## Tests

| What | Command |
|---|---|
| Go unit tests | `go test ./...` |
| Go integration tests (need a database) | `TEST_DATABASE_URL='postgres://postgres:dev@localhost:5432/shelfie_test?sslmode=disable' go test ./...` |
| Frontend type check | `cd web && npm run typecheck` |
| Frontend unit tests | `cd web && npm test` |
| Browser tests | `cd web && npx playwright install chromium && npx playwright test` |
| Browser tests against the real metadata APIs | `E2E_LIVE=1 npx playwright test` (needs provider keys in `.env`) |

**Integration tests wipe the database's `public` schema.** Point `TEST_DATABASE_URL` at a throwaway database,
never your real one. Without it, those tests are skipped.

The browser tests run against a live server (default `http://localhost:8080`, override with
`E2E_BASE_URL`), so bring the Compose stack up first. They create their own users, so they can run against
a fresh or an existing install.

## Conventions

- **Privacy lives in one place.** Whether an item is publicly visible is decided by the
  `item_effective_visibility` database view. Every read path for non-owners goes through it, and the HTTP-level
  tests in `internal/api/collections_test.go` and `lookup_test.go` cover the full matrix. If you add a way to read
  items or their images, add it to those tests.
- **Migrations are append-only.** Add `db/migrations/NNNNN_description.sql` with `-- +goose Up` and
  `-- +goose Down`; never edit one that has shipped.
- **Provider code never leaks keys.** `providers/httpx.go` strips URLs from errors. A test guards this.
- **Uploaded photos are re-encoded.** `images.ProcessAvatar` decodes, rotates by EXIF, crops, scales and writes
  fresh pixels, which is what drops metadata such as GPS. Don't store an uploaded image as-is if people can see it.
- **A new column that holds an image name must be added to `db.ReferencedImages`,** or the periodic sweep will
  delete those files.
- **The server never fetches client-supplied URLs.** Covers come from the provider's own details response and only
  from the hosts in `images.DefaultAllow`.
- Format with `gofmt`; `go vet ./...` must pass.

## Regenerating the app icons

The PNG icons are generated from vector art in `web/scripts/gen-icons.mjs` using Playwright's Chromium:

```sh
cd web && node scripts/gen-icons.mjs
```

## Adding a metadata provider

Implement `providers.Provider` (`Name`, `Label`, `Type`, `Search`, `Details`), register it in
`providers.FromOptions`, and add its image host to `images.allowedHosts` and the CSP `img-src` in
`internal/api/headers.go`. Look at `providers_test.go` for how to test against a fake server.
