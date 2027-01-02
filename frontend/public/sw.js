// Shows the page that lib/offline.ts has kept when there is no connection.
// Everything else goes to the network as if this file was not there.
self.addEventListener("install", () => self.skipWaiting());
self.addEventListener("activate", (event) => event.waitUntil(self.clients.claim()));
self.addEventListener("fetch", (event) => {
  if (event.request.mode === "navigate") {
    event.respondWith(fetch(event.request).catch(async () => (await caches.match("/offline")) ?? Response.error()));
  }
});
