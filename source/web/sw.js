'use strict';

// Keeps a copy of the app so it opens with no connection.
// The server's copy is used when it answers, so updating the app only means
// replacing the program on the server.
const PREFIX = 'todo:' + self.registration.scope + ':';
const CACHE = PREFIX + 'v14';
const WAIT_MS = 3000;
const FILES = [
  './',
  'style.css',
  'app.js',
  'manifest.json',
  'icons/gear.svg',
  'icons/list.svg',
  'icons/note.svg',
  'icons/icon-192.png',
  'icons/icon-512.png',
  'icons/apple-touch-icon.png',
];

self.addEventListener('install', (event) => {
  event.waitUntil(
    caches.open(CACHE)
      .then((cache) => cache.addAll(FILES.map((file) => new Request(file, { cache: 'no-cache' }))))
      .then(() => self.skipWaiting())
  );
});

self.addEventListener('activate', (event) => {
  event.waitUntil(
    caches.keys()
      .then((names) => Promise.all(
        names.filter((name) => name.startsWith(PREFIX) && name !== CACHE).map((name) => caches.delete(name))
      ))
      .then(() => self.clients.claim())
  );
});

self.addEventListener('fetch', (event) => {
  const { request } = event;
  if (request.method !== 'GET' || !request.url.startsWith(self.registration.scope)) return;
  if (request.url.startsWith(self.registration.scope + 'api/')) return; // api/live never ends

  const fresh = fetch(request, { cache: 'no-cache' }).then(async (response) => {
    if (response.ok && !response.redirected) {
      const cache = await caches.open(CACHE);
      await cache.put(request, response.clone());
    }
    return response;
  });
  event.waitUntil(fresh.catch(() => {}));
  event.respondWith(answer(request, fresh));
});

async function answer(request, fresh) {
  const cache = await caches.open(CACHE);
  const saved = (await cache.match(request, { ignoreSearch: true }))
    || (request.mode === 'navigate' ? await cache.match('./') : undefined);
  if (!saved) return fresh;
  const slow = new Promise((resolve) => setTimeout(resolve, WAIT_MS, saved));
  return Promise.race([fresh.catch(() => saved), slow]);
}
