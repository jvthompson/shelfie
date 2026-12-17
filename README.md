# 📚 Shelfie

A free, open-source, **self-hosted collection tracker** for your books, movies & TV, games, and
anything else you collect. Search public databases for details and cover art, rate everything
in half-star steps, and choose exactly what the world can see.

![Shelfie on desktop: a shelf of films with posters, ratings and privacy badges](docs/screenshots/desktop-shelf-dark.jpg)

## Features

- **Multiple users.** Everyone gets their own shelves. The first account becomes the administrator,
  who can open or close registration.
- **Your own profile.** An account settings page lets you set a display name, upload an avatar (shown as a
  circle next to your collections), and change your email address and password.
- **Collections for anything.** Books, movies & TV, games, or a custom collection for everything else.
- **Fine-grained privacy.** Each collection is *public* or *private*. Each item is *inherit*
  (the default), *public*, or *private*. Private things return "not found" to everyone else, covers
  included. Your notes are never shown to anyone but you. [How it works](#privacy-model)
- **Metadata and artwork from public sources.** Search [Open Library](https://openlibrary.org)
  (books), [TMDB](https://www.themoviedb.org) (movies & TV), [IGDB](https://www.igdb.com) (games), and
  optionally [Google Books](https://books.google.com). Results appear as a grid of large covers; select
  one to see its details (genres, runtime, description...) in a sidebar, then add it and the details and cover
  are filled in. You can also enter items by hand and upload your own cover.
- **Sort your shelves** by title, star rating, date added or release year, ascending or descending. Your
  choice is remembered for each collection. Items without a rating or year always sort last.
- **Half-star ratings,** from ½ to 5 stars. Click, use the keyboard, or drag a finger across the stars.
- **Dark mode by default,** with a light-mode toggle that remembers your choice.
- **Works on your phone.** Responsive layout with bottom navigation, and installable as an app
  (PWA). The app shell opens offline; your data is never cached on the device by the service worker.
- **Easy to run.** One Docker Compose file: the app (a single Go binary with the web UI built in)
  plus PostgreSQL.

|  |  |
|---|---|
| ![Browsing TMDB results: a grid of covers with a details sidebar](docs/screenshots/desktop-search-dark.jpg) | ![The light theme](docs/screenshots/desktop-shelf-light.jpg) |
| ![On a phone](docs/screenshots/mobile-shelf-dark.jpg) | ![Editing an item on a phone](docs/screenshots/mobile-editor-dark.jpg) |

## Quick start

You need [Docker](https://docs.docker.com/get-docker/) with Compose.

```sh
git clone <this repository> shelfie
cd shelfie
cp .env.example .env
```

Edit `.env` and set at least `POSTGRES_PASSWORD` to a long random value (for example
`openssl rand -hex 24`). Then start it:

```sh
docker compose up -d --build
```

Open <http://localhost:8080> and **create your account right away**. The first account to register
becomes the administrator, so do this before exposing the server to the internet.

Book search works immediately. To enable movies, TV and games, add free API keys:
[Metadata sources](#metadata-sources).

Putting it on a real domain with HTTPS? See the [self-hosting guide](docs/self-hosting.md).

## Configuration

Settings are environment variables, normally set in `.env` (Docker Compose passes that file
to the app).

| Variable | Default | Description |
|---|---|---|
| `POSTGRES_PASSWORD` | *(required)* | Password for the bundled PostgreSQL database. |
| `PUBLIC_URL` | `http://localhost:8080` | The address people use to reach Shelfie. Use an `https://` URL in production: it turns on `Secure` cookies and HSTS. |
| `TRUST_PROXY` | `false` | Set to `true` **only** behind a reverse proxy that sets `X-Forwarded-For`. See the [self-hosting guide](docs/self-hosting.md#reverse-proxy-and-https). |
| `USER_AGENT` | `Shelfie/0.1 (self-hosted)` | Sent to metadata providers. Open Library asks for a contact: use `Shelfie/0.1(+https://your-site; you@example.com)`. |
| `TMDB_API_KEY` | *(off)* | Enables movie & TV search. |
| `IGDB_CLIENT_ID`, `IGDB_CLIENT_SECRET` | *(off)* | Enable game search. Both are needed. |
| `GOOGLE_BOOKS_API_KEY` | *(off)* | Adds Google Books as a second book source. |
| `DATABASE_URL` | set by `docker-compose.yml` | PostgreSQL connection string, if you run the app without Compose. |
| `DATA_DIR` | `/data` | Where cover images are stored (a Docker volume by default). |
| `SHELFIE_ADDR` | `:8080` | Address the server listens on. |

## Metadata sources

| Source | Covers | Needs a key? |
|---|---|---|
| Open Library | Books | No. Always on. |
| Google Books | Books | Optional. Without a key, Google's shared anonymous quota is usually exhausted, so Shelfie only enables it when you provide one. |
| TMDB | Movies & TV | Yes, free. |
| IGDB | Games | Yes, free (a Twitch developer application). |

How to get the keys is in the [self-hosting guide](docs/self-hosting.md#getting-api-keys).

Shelfie only ever sends the provider a search term or an item ID, plus your `USER_AGENT`. When you
add an item, the **server** downloads the cover and stores it on your own volume, from a short allow-list
of image hosts. Search results show small thumbnails loaded directly from the provider's image
servers, so your browser contacts them while you browse results.

## Privacy model

| Collection | Item set to… | Visible to others? |
|---|---|---|
| Public | Inherit | Yes |
| Public | Private | **No** |
| Private | Inherit | **No** |
| Private | Public | Yes: by direct link and on your profile, *without* revealing the collection's name |

- Anything others may not see answers **404 Not Found**, never "forbidden", so its existence isn't revealed.
- Cover images follow the same rule as the item they belong to.
- Notes are always private to you.
- Your **display name and avatar are public**, like your username: anyone who can see your public
  collections can see them. Your **email address is never shown** to anyone else. Photos you upload, as an
  avatar or as a cover, are resized and re-encoded, so location data (EXIF) in a phone photo is not kept.
- Your profile is `/u/<username>`, a collection is `/u/<username>/c/<slug>`.

## Install it as an app

Shelfie is a Progressive Web App. In Chrome, Edge or Android, use the browser menu's
**Install app** (or the Install button in Shelfie's *Settings*). On iPhone/iPad, tap
**Share → Add to Home Screen**. For installing, the site must be served over HTTPS (or be `localhost`).

## Backups and upgrades

Everything lives in two Docker volumes: `pgdata` (the database) and `shelfie-data` (cover images).
See the [self-hosting guide](docs/self-hosting.md#backups) for how to back them up. To upgrade:

```sh
git pull
docker compose up -d --build
```

Database migrations run automatically on startup.

## Known limitations

Shelfie is young. Things it does **not** do yet:

- No “forgot my password” reset, and no email sending. You can change your password while signed in, but if you lose it, an administrator has to delete the account so you can register again.
- No single sign-on (OIDC/SAML).
- No import or export (CSV/JSON).
- Items can't be moved between collections.
- Custom collections use the same fields as the others (title, creator, year, rating, notes, cover);
  user-defined fields aren't editable in the interface yet.

## Development

See [docs/development.md](docs/development.md) for running it locally, the test suites and the project layout.

## License

Shelfie is free software under the **GNU Affero General Public License v3.0**. See [LICENSE](LICENSE).
In short: you can use, modify and self-host it freely; if you run a modified version as a service for
others, you must make your changes available to them under the same license.

Copyright © 2026 James Thompson.
