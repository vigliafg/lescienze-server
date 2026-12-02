/* Le Scienze — service worker.
 *
 * Online-first by design: the archive data always comes from the network, so a
 * search never returns stale results. The app shell, icons and PDF.js are
 * cached for fast starts and for the iOS home-screen experience; covers are
 * cached on demand. PDFs and /api/ are never cached here.
 */
'use strict';

const SHELL_VERSION = 'v4';
const RUNTIME_VERSION = 'v2';
const SHELL = `ls-shell-${SHELL_VERSION}`;
const RUNTIME = `ls-runtime-${RUNTIME_VERSION}`;

const SHELL_ASSETS = [
  '/',
  '/index.html',
  '/style.css',
  '/app.js',
  '/manifest.webmanifest',
  '/icons/icon.svg',
  '/icons/icon-192.png',
  '/icons/icon-512.png',
  '/icons/apple-touch-icon.png',
];

const MAX_COVERS = 180;

self.addEventListener('install', event => {
  event.waitUntil((async () => {
    const cache = await caches.open(SHELL);
    // Cache each asset on its own: a single failure (for example a 401 while
    // Basic Auth is enabled) must not abort the whole installation.
    await Promise.all(SHELL_ASSETS.map(async url => {
      try {
        const res = await fetch(url, { cache: 'reload' });
        if (res.ok) await cache.put(url, res);
      } catch (_) { /* offline durante l'installazione */ }
    }));
    await self.skipWaiting();
  })());
});

self.addEventListener('activate', event => {
  event.waitUntil((async () => {
    const keys = await caches.keys();
    await Promise.all(keys
      .filter(k => k.startsWith('ls-shell-') && k !== SHELL)
      .map(k => caches.delete(k)));
    await self.clients.claim();
  })());
});

async function staleWhileRevalidate(request, cacheName) {
  const cache = await caches.open(cacheName);
  const cached = await cache.match(request);
  const network = fetch(request).then(res => {
    if (res && res.ok) cache.put(request, res.clone());
    return res;
  }).catch(() => null);
  return cached || (await network) || Response.error();
}

async function cacheFirst(request, cacheName, trim) {
  const cache = await caches.open(cacheName);
  const cached = await cache.match(request);
  if (cached) return cached;
  const res = await fetch(request);
  if (res && res.ok) {
    await cache.put(request, res.clone());
    if (trim) {
      const keys = await cache.keys();
      if (keys.length > MAX_COVERS) {
        await Promise.all(keys.slice(0, keys.length - MAX_COVERS).map(k => cache.delete(k)));
      }
    }
  }
  return res;
}

self.addEventListener('fetch', event => {
  const req = event.request;
  if (req.method !== 'GET') return;
  const url = new URL(req.url);
  if (url.origin !== self.location.origin) return;

  // Archive data and PDFs are always live: no stale indexes, and Range
  // requests must reach the Go handler untouched.
  if (url.pathname.startsWith('/api/') || url.pathname.startsWith('/pdf/')) return;

  if (req.mode === 'navigate') {
    event.respondWith((async () => {
      try {
        const res = await fetch(req);
        if (res && res.ok) {
          const cache = await caches.open(SHELL);
          cache.put('/index.html', res.clone());
        }
        return res;
      } catch (_) {
        const cached = await caches.match('/index.html') || await caches.match('/');
        if (cached) return cached;
        return new Response(
          '<!doctype html><meta charset="utf-8"><title>Le Scienze — offline</title>' +
          '<body style="font-family:system-ui;padding:2rem;background:#f6f2ea;color:#1a1712">' +
          '<h1>Le Scienze</h1><p>Sei offline e l\'archivio non è ancora stato salvato su questo dispositivo.</p>' +
          '<p>Riconnettiti e ricarica la pagina.</p></body>',
          { status: 503, headers: { 'Content-Type': 'text/html; charset=utf-8' } }
        );
      }
    })());
    return;
  }

  if (url.pathname.startsWith('/covers/')) {
    event.respondWith(cacheFirst(req, RUNTIME, true));
    return;
  }

  if (url.pathname.startsWith('/pdfjs/') ||
      url.pathname === '/app.js' ||
      url.pathname === '/style.css' ||
      url.pathname === '/manifest.webmanifest' ||
      url.pathname.startsWith('/icons/')) {
    event.respondWith(staleWhileRevalidate(req, url.pathname.startsWith('/pdfjs/') ? RUNTIME : SHELL));
  }
});
