// The dashboard's service worker. It does two things: makes the app
// installable, and lets the shell open with no network (where it says the
// server cannot be reached, instead of the browser's error page).
//
// The shell is fetched from the server first and kept as a fallback, so a
// new server version shows on the next load with nothing to invalidate.
// The API is never touched: offers, credits and advice must be live, and a
// reply carries the owner's data, which does not belong in a cache.
const CACHE = "cashbacks-shell-v1";
const SHELL = ["./", "app.css", "app.js", "icon.svg", "icon-192.png", "dev-badge.png", "dev-badge-full.png", "manifest.webmanifest"];

self.addEventListener("install", (event) => {
  event.waitUntil(caches.open(CACHE).then((cache) => cache.addAll(SHELL)).then(() => self.skipWaiting()));
});

self.addEventListener("activate", (event) => {
  event.waitUntil(
    caches.keys()
      .then((names) => Promise.all(names.filter((n) => n !== CACHE).map((n) => caches.delete(n))))
      .then(() => self.clients.claim()),
  );
});

self.addEventListener("fetch", (event) => {
  const request = event.request;
  const url = new URL(request.url);
  if (request.method !== "GET" || url.origin !== self.location.origin || url.pathname.startsWith("/api/")) return;
  event.respondWith(
    fetch(request)
      .then((response) => {
        if (response.ok) {
          const copy = response.clone();
          caches.open(CACHE).then((cache) => cache.put(request, copy));
        }
        return response;
      })
      // Offline: the kept copy, or the shell for a link into the app.
      .catch(() => caches.match(request).then((hit) => hit || (request.mode === "navigate" ? caches.match("./") : Response.error()))),
  );
});
