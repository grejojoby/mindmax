import { createHash } from 'node:crypto';
import { readdir, readFile, writeFile } from 'node:fs/promises';
import { extname, join, relative } from 'node:path';

const dist = process.argv[2] ?? 'dist';
const types = { '.html': 'text/html', '.js': 'text/javascript', '.css': 'text/css', '.svg': 'image/svg+xml', '.png': 'image/png', '.jpg': 'image/jpeg', '.jpeg': 'image/jpeg', '.gif': 'image/gif', '.webp': 'image/webp', '.avif': 'image/avif', '.ico': 'image/x-icon', '.woff': 'font/woff', '.woff2': 'font/woff2' };
async function files(dir) {
  const result = [];
  for (const entry of await readdir(dir, { withFileTypes: true })) {
    const name = join(dir, entry.name);
    if (entry.isDirectory()) result.push(...await files(name));
    else if (entry.isFile()) result.push(name);
  }
  return result;
}
const paths = (await files(dist)).filter(file => relative(dist, file) === 'index.html' || (relative(dist, file).startsWith('assets/') && types[extname(file)]));
if (!paths.some(file => relative(dist, file) === 'index.html')) throw new Error('missing index.html');
const manifest = [];
for (const file of paths.sort()) {
  const body = await readFile(file);
  if (!body.length || body.length > 16 * 1024 * 1024) throw new Error(`invalid asset size: ${file}`);
  manifest.push({ url: '/' + relative(dist, file), type: types[extname(file)], size: body.length, hash: createHash('sha256').update(body).digest('hex') });
}
const template = `const MANIFEST = ${JSON.stringify(manifest)};
const CACHE = "__MINDMAX_CACHE_NAME__";
const allowed = new Map(MANIFEST.map(item => [item.url, item]));
self.addEventListener('install', event => event.waitUntil((async () => {
  try {
    const cache = await caches.open(CACHE);
    for (const item of MANIFEST) {
      const url = new URL(item.url, self.location.origin);
      if (url.origin !== self.location.origin || url.pathname !== item.url) throw new Error('invalid asset URL');
      const response = await fetch(new Request(url.href, { cache: 'no-store', credentials: 'omit', redirect: 'error' }));
      if (!response.ok || response.type === 'opaque' || response.redirected || (response.headers.get('content-type') || '').split(';')[0].trim().toLowerCase() !== item.type) throw new Error('invalid asset response');
      if (!response.body) throw new Error('missing asset body');
      const reader = response.body.getReader(), chunks = [];
      let length = 0;
      while (true) {
        const { done, value } = await reader.read();
        if (done) break;
        length += value.byteLength;
        if (length > item.size) { await reader.cancel(); throw new Error('invalid asset size'); }
        chunks.push(value);
      }
      if (length !== item.size) throw new Error('invalid asset size');
      const bytes = new Uint8Array(length);
      let offset = 0;
      for (const chunk of chunks) { bytes.set(chunk, offset); offset += chunk.byteLength; }
      const digest = [...new Uint8Array(await crypto.subtle.digest('SHA-256', bytes))].map(n => n.toString(16).padStart(2, '0')).join('');
      if (digest !== item.hash) throw new Error('invalid asset content');
      const headers = new Headers(response.headers);
      headers.delete('content-encoding');
      headers.delete('content-length');
      await cache.put(url.href, new Response(bytes, { status: response.status, statusText: response.statusText, headers }));
    }
  } catch (error) { await caches.delete(CACHE); throw error; }
})()));
self.addEventListener('fetch', event => {
  const request = event.request, url = new URL(request.url);
  if (request.method !== 'GET' || url.origin !== self.location.origin || url.search) return;
  const key = request.mode === 'navigate' && url.pathname === '/' ? '/index.html' : url.pathname;
  if (!allowed.has(key) || (key === '/index.html' && request.mode !== 'navigate')) return;
  const cached = async () => (await caches.open(CACHE)).match(new URL(key, self.location.origin).href);
  if (key === '/index.html') {
    // The page itself comes from the network while online, so a launch or reload always gets the newest build
    // (its hashed assets are fetched from the server when this worker does not list them); offline, or on a
    // server error or a 5 s stall, the cached shell is used. No skipWaiting or forced reload.
    event.respondWith((async () => {
      const stop = new AbortController();
      const timer = setTimeout(() => stop.abort(), 5000);
      try {
        const response = await fetch(new Request(url.href, { cache: 'no-store', credentials: 'same-origin', redirect: 'error', signal: stop.signal }));
        if (response.ok && (response.headers.get('content-type') || '').split(';')[0].trim().toLowerCase() === 'text/html') return response;
      } catch {} finally { clearTimeout(timer); }
      return (await cached()) || fetch(request);
    })());
    return;
  }
  event.respondWith((async () => (await cached()) || fetch(request))());
});
self.addEventListener('message', event => {
  if (event.data !== 'mindmax-shell-ready' || !event.ports[0]) return;
  event.waitUntil((async () => {
    const cache = await caches.open(CACHE);
    const present = await Promise.all(MANIFEST.map(item => cache.match(new URL(item.url, self.location.origin).href)));
    event.ports[0].postMessage({ ready: present.every(Boolean), build: CACHE });
  })());
});
`;
const build = createHash('sha256').update(template).digest('hex').slice(0, 20);
const worker = template.replace('__MINDMAX_CACHE_NAME__', 'mindmax-shell-' + build);
await writeFile(join(dist, 'sw.js'), worker);
