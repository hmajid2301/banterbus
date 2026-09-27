
const CACHE_NAME = "banterbus-cache-v2";
const urlsToCache = [
  "/",
  "/static/css/styles.css",
  "/static/js/htmx.min.js",
  "/static/js/hx-ws.min.js",
  "/static/js/hx-alpine-compat.min.js",
  "/static/js/alpine.min.js",
  "/static/images/favicon.ico",
  "/static/images/favicon.svg",
  "/static/images/apple-touch-icon.png",
  "/static/images/favicon-48x48.png",
  "/static/site.webmanifest"
];

self.addEventListener("install", (event) => {
  self.skipWaiting();
  event.waitUntil(
    caches.open(CACHE_NAME).then((cache) => {
      return cache.addAll(urlsToCache);
    }),
  );
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches
      .keys()
      .then((names) =>
        Promise.all(
          names
            .filter((name) => name !== CACHE_NAME)
            .map((name) => caches.delete(name)),
        ),
      )
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  if (event.request.method !== "GET") return;
  // Network-first: never serve a stale htmx build from the cache, but keep a
  // cached copy for offline use.
  event.respondWith(
    fetch(event.request)
      .then((response) => {
        const copy = response.clone();
        caches.open(CACHE_NAME).then((cache) => cache.put(event.request, copy));
        return response;
      })
      .catch(() => caches.match(event.request)),
  );
});
