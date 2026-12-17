# Self-hosting guide

This covers running Shelfie on a server with a real domain: HTTPS, API keys, backups and upgrades.
For a first try on your own machine, the [Quick start](../README.md#quick-start) is enough.

## Contents

- [Before you expose it to the internet](#before-you-expose-it-to-the-internet)
- [Reverse proxy and HTTPS](#reverse-proxy-and-https)
- [Getting API keys](#getting-api-keys)
- [Backups](#backups)
- [Upgrading](#upgrading)
- [Troubleshooting](#troubleshooting)

## Before you expose it to the internet

1. **Register your account first.** The first account to register becomes the administrator.
   Do it before the server is reachable by anyone else.
2. **Decide who may sign up.** Open registration is on by default. When your friends and family
   have accounts, sign in as the administrator, open **Admin**, and turn **Open registration** off.
3. **Set `PUBLIC_URL`** to the real `https://` address in `.env`. This marks session cookies `Secure` and
   sends an HSTS header.
4. **Use a strong `POSTGRES_PASSWORD`.** The database isn't published on any host port, but a good
   password is still cheap insurance.
5. **Set a real `USER_AGENT`** (see [Configuration](../README.md#configuration)) so Open Library can
   contact you if your server ever misbehaves.

## Reverse proxy and HTTPS

Shelfie speaks plain HTTP on port 8080 and expects a reverse proxy to provide HTTPS. By default
Compose publishes `8080` on all interfaces. When a proxy on the same machine fronts Shelfie, bind it to
localhost instead by changing the `ports` line in `docker-compose.yml`:

```yaml
    ports:
      - "127.0.0.1:8080:8080"
```

Then, in `.env`:

```sh
PUBLIC_URL=https://shelfie.example.com
TRUST_PROXY=true
```

> **Why `TRUST_PROXY`?** Behind a proxy, every request arrives from the proxy's address. Login and
> registration are rate-limited per client address, so without this setting one person guessing passwords could lock
> everyone out. With it, Shelfie uses the client address the proxy reports in `X-Forwarded-For`.
> **Only enable it when a proxy is actually in front**, and make sure the proxy sets that header:
> otherwise a client could forge it.

### Caddy

[Caddy](https://caddyserver.com) obtains and renews certificates automatically:

```caddyfile
shelfie.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

### nginx

```nginx
server {
    listen 443 ssl;
    server_name shelfie.example.com;
    # ssl_certificate / ssl_certificate_key ...

    client_max_body_size 10m;   # cover and avatar uploads are up to 8 MB; nginx's default of 1 MB would reject them

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
    }
}
```

Shelfie reads the rightmost `X-Forwarded-For` entry, which is the address your proxy itself saw.
Cloudflare or another CDN in front of your proxy adds another hop; in that case configure your
proxy to replace the header with the real client address.

## Getting API keys

The sites change their screens from time to time, so treat these as signposts. All the keys are free.
Put the values in `.env` and run `docker compose up -d` to apply them. The startup log says which
providers are active (`metadata providers enabled books=… movies=… games=…`).

### TMDB: movies & TV

1. Create an account at <https://www.themoviedb.org> and open **Settings → API**.
2. Request a **developer** key (personal use, non-commercial). Describe it as a personal collection tracker.
3. Copy the **API Key** (the short v3 key) into `TMDB_API_KEY`. The longer "API Read Access Token" also works.

TMDB requires attribution if you publish a site that uses its data; see their terms.

### IGDB: games

IGDB is owned by Twitch, so you register a Twitch application.

1. Sign in at <https://dev.twitch.tv/console> (turn on two-factor authentication if asked).
2. **Register Your Application**: any name; OAuth Redirect URL `http://localhost`; category *Application Integration*.
3. Open the application and copy the **Client ID** into `IGDB_CLIENT_ID`.
4. Click **New Secret** and copy it into `IGDB_CLIENT_SECRET`. It is shown only once.

### Google Books: optional extra book source

Open Library is always on and good for most books. To add Google Books as a second source,
enable the **Books API** in a [Google Cloud](https://console.cloud.google.com/) project, create an API key, and
set `GOOGLE_BOOKS_API_KEY`.

### Open Library

No key. It does ask API users to identify themselves, which is what `USER_AGENT` is for.

## Backups

Everything worth keeping is in two Docker volumes:

| Volume | Contains | Notes |
|---|---|---|
| `pgdata` | The database: users, collections, items, ratings, notes | **Must be backed up.** |
| `shelfie-data` | Cover images and user avatars | Covers downloaded from providers can be re-fetched, but covers and avatars people uploaded can't. |

The volume names are prefixed with your Compose project name (the folder name by default, for example
`shelfie_pgdata`). List them with `docker volume ls`.

**Database backup**

```sh
docker compose exec -T db pg_dump -U shelfie shelfie | gzip > shelfie-$(date +%F).sql.gz
```

**Cover images backup**

```sh
docker run --rm -v shelfie_shelfie-data:/data -v "$PWD":/backup alpine \
  tar czf /backup/shelfie-covers-$(date +%F).tar.gz -C /data .
```

**Restore** into a fresh install (stop the app first so nothing writes to the database):

```sh
docker compose stop shelfie
docker compose exec -T db psql -U shelfie -c 'DROP SCHEMA public CASCADE; CREATE SCHEMA public;' shelfie
gunzip -c shelfie-2026-01-01.sql.gz | docker compose exec -T db psql -U shelfie shelfie
docker run --rm -v shelfie_shelfie-data:/data -v "$PWD":/backup alpine \
  sh -c 'cd /data && tar xzf /backup/shelfie-covers-2026-01-01.tar.gz && chown -R 65532:65532 /data'
docker compose start shelfie
```

Test a restore at least once before you need it.

**Using a folder instead of a named volume?** The app runs as user ID `65532`, so give it the folder:
`sudo chown 65532:65532 ./data` and mount `./data:/data`.

## Upgrading

```sh
git pull
docker compose up -d --build
```

Database migrations run automatically when the new version starts. Take a [backup](#backups) first.
Browsers pick up the new web interface on their next visit.

## Troubleshooting

**The container keeps restarting.** Run `docker compose logs shelfie`. Common causes: a wrong
`POSTGRES_PASSWORD` after you changed it (the database keeps the password it was first created with, so
change it inside Postgres or recreate the volume), or a bind-mounted data folder the app can't write to (see above).

**Logins or other changes fail with "cross-origin request blocked".** `PUBLIC_URL` doesn't match the address in
your browser. Set it to exactly what you type to reach the site, scheme and port included.

**"too many attempts" for everyone.** You're behind a proxy without `TRUST_PROXY=true`.

**Cover or avatar uploads fail behind nginx.** Raise `client_max_body_size` (see above).

**Searches for movies or games say a source is unavailable.** Check the logs for `provider search failed`.
A 401 or 403 usually means a wrong key or secret. A 429 means you've hit the provider's rate limit; wait and retry.

**Nothing happens when I click Install.** Installing needs HTTPS (or `localhost`) and a browser that supports it.
On iPhone use Share → Add to Home Screen.
