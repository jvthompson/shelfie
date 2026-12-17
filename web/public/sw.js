/* Shelfie service worker.
 *
 * Goal: the app shell opens instantly and still opens offline. It deliberately NEVER touches
 * /api/*: those responses can contain private collections, so they always go to the network
 * (and are sent with Cache-Control: no-store). Cover images live under /api too, so they are
 * not cached here either.
 *
 *  - Navigations: network first, falling back to the cached app shell when offline.
 *  - /assets/* (content-hashed, immutable): cache first.
 *  - Other same-origin files (icons, manifest, theme script): network first, cache fallback.
 */
const VERSION = "v1";
const SHELL = `shelfie-shell-${VERSION}`;
const ASSETS = `shelfie-assets-${VERSION}`;
const PRECACHE = ["/", "/icon.svg", "/icon-192.png", "/manifest.webmanifest", "/theme-init.js"];

self.addEventListener("install", (event) => {
  event.waitUntil(
    (async () => {
      const shell = await caches.open(SHELL);
      await shell.addAll(PRECACHE);
      // Also cache the hashed JS/CSS the shell refers to, so a first offline start works.
      const html = await (await shell.match("/")).text();
      const urls = [...new Set(html.match(/\/assets\/[^"'\s)]+/g) ?? [])];
      const assets = await caches.open(ASSETS);
      await assets.addAll(urls);
      await self.skipWaiting();
    })(),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    (async () => {
      for (const key of await caches.keys()) {
        if (key !== SHELL && key !== ASSETS) await caches.delete(key);
      }
      await self.clients.claim();
    })(),
  );
});

self.addEventListener("fetch", (event) => {
  const req = event.request;
  if (req.method !== "GET") return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return; // never intercept third-party images
  if (url.pathname.startsWith("/api/") || url.pathname === "/healthz") return; // network only

  if (req.mode === "navigate") {
    event.respondWith(
      (async () => {
        try {
          const res = await fetch(req);
          if (res.ok) {
            // Every client-side route returns the same shell; keep it fresh under "/".
            const copy = res.clone();
            event.waitUntil(caches.open(SHELL).then((c) => c.put("/", copy)));
          }
          return res;
        } catch {
          const cached = await caches.match("/", { cacheName: SHELL });
          return cached ?? Response.error();
        }
      })(),
    );
    return;
  }

  if (url.pathname.startsWith("/assets/")) {
    event.respondWith(
      (async () => {
        const cache = await caches.open(ASSETS);
        const hit = await cache.match(req);
        if (hit) return hit;
        const res = await fetch(req);
        if (res.ok) event.waitUntil(cache.put(req, res.clone()));
        return res;
      })(),
    );
    return;
  }

  event.respondWith(
    (async () => {
      try {
        const res = await fetch(req);
        if (res.ok) {
          const copy = res.clone();
          event.waitUntil(caches.open(SHELL).then((c) => c.put(req, copy)));
        }
        return res;
      } catch {
        const cached = await caches.match(req);
        return cached ?? Response.error();
      }
    })(),
  );
});
