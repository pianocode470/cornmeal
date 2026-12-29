// Lets Cornmeal open with no signal, for store mode. The app is always
// loaded from the server when it answers; the copy saved on this device
// (see saveAppForOffline in store.js) is only used when it doesn't.
// Browsers only run this file on secure (HTTPS) pages.
"use strict";

// Named before the app was called Cornmeal. A new name would leave phones
// without their saved copy until the next export to store mode.
const CACHE = "foodsday-app";
const WAIT_MS = 3000; // a home address can hang for minutes on mobile data

// After one file had to come from the saved copy, the rest do too: it's
// quicker, and it never mixes files from two versions of the app.
let offlineUntil = 0;

self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (e) => e.waitUntil(self.clients.claim()));

self.addEventListener("fetch", (e) => {
  const url = new URL(e.request.url);
  if (e.request.method !== "GET" || url.origin !== self.location.origin) return;
  if (url.pathname.startsWith("/api/") || url.pathname === "/healthz") return;
  e.respondWith(load(e.request));
});

async function load(request) {
  const saved = await (await caches.open(CACHE)).match(request, { ignoreVary: true });
  if (!saved) return fetch(request);
  // A page load is a fresh chance to find the server.
  if (request.mode !== "navigate" && Date.now() < offlineUntil) return saved;
  try {
    const res = await Promise.race([
      fetch(request),
      new Promise((_, no) => setTimeout(() => no(new Error("no answer")), WAIT_MS)),
    ]);
    // A proxy answers 502 or similar when the server behind it is off.
    if (res.status < 500) {
      if (request.mode === "navigate") offlineUntil = 0;
      return res;
    }
  } catch { /* no signal, or not at home */ }
  offlineUntil = Date.now() + 10000;
  return saved;
}
