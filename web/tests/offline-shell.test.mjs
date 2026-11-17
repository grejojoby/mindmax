import test from 'node:test';
import assert from 'node:assert/strict';
import { mkdtemp, mkdir, readFile, rm, writeFile } from 'node:fs/promises';
import { tmpdir } from 'node:os';
import { join } from 'node:path';
import { execFile } from 'node:child_process';
import { promisify } from 'node:util';
import vm from 'node:vm';
import { webcrypto } from 'node:crypto';

const run = promisify(execFile);
const generator = new URL('../scripts/build-offline.mjs', import.meta.url).pathname;

async function workerFixture() {
  const dir = await mkdtemp(join(tmpdir(), 'mindmax-shell-'));
  await mkdir(join(dir, 'assets'));
  await writeFile(join(dir, 'index.html'), '<script src="/assets/main-abcdef.js"></script>');
  await writeFile(join(dir, 'assets/main-abcdef.js'), 'main');
  await writeFile(join(dir, 'assets/Notes-abcdef.js'), 'lazy');
  await writeFile(join(dir, 'assets/main-abcdef.css'), 'body{}');
  await run(process.execPath, [generator, dir]);
  return { dir, source: await readFile(join(dir, 'sw.js'), 'utf8') };
}

function harness(source, invalid = '', badType = false, badBody = false, oversizedStream = null) {
  const listeners = new Map(), stores = new Map(), fetched = [];
  const cache = {
    async put(request, response) { stores.set(new URL(request.url ?? request, 'https://example.test').pathname, response); },
    async match(request) { return stores.get(new URL(request.url ?? request, 'https://example.test').pathname); }
  };
  const context = {
    self: { location: new URL('https://example.test/sw.js'), addEventListener: (name, callback) => listeners.set(name, callback) },
    caches: { open: async () => cache, delete: async () => { stores.clear(); return true; }, keys: async () => [] },
    fetch: async request => {
      const url = new URL(request.url ?? request, 'https://example.test'); fetched.push(url.pathname);
      const type = url.pathname.endsWith('.html') || url.pathname === '/' ? 'text/html' : url.pathname.endsWith('.css') ? 'text/css' : 'text/javascript';
      if (oversizedStream && url.pathname === '/assets/main-abcdef.js') return new Response(oversizedStream, { headers: { 'content-type': type } });
      const bodies = { '/index.html': '<script src="/assets/main-abcdef.js"></script>', '/assets/main-abcdef.js': 'main', '/assets/Notes-abcdef.js': 'lazy', '/assets/main-abcdef.css': 'body{}' };
      return new Response(badBody && url.pathname === '/assets/main-abcdef.js' ? 'tampered' : bodies[url.pathname], { status: url.pathname === invalid ? 404 : 200, headers: { 'content-type': badType && url.pathname === '/assets/main-abcdef.js' ? 'text/html' : type } });
    }, URL, Request, Response, Headers, console, Set, Map, Promise, Uint8Array, crypto: webcrypto
  };
  vm.runInNewContext(source, context);
  return { listeners, stores, fetched };
}

async function install(h) {
  let promise;
  h.listeners.get('install')({ waitUntil(value) { promise = value; } });
  await promise;
}

test('build worker precaches exact shell and lazy bundled assets', async () => {
  const { dir, source } = await workerFixture();
  try {
    const h = harness(source); await install(h);
    assert.deepEqual([...h.fetched].sort(), ['/assets/Notes-abcdef.js', '/assets/main-abcdef.css', '/assets/main-abcdef.js', '/index.html']);
    assert.equal(h.stores.size, 4);
  } finally { await rm(dir, { recursive: true, force: true }); }
});

test('failed response aborts installation and removes partial cache', async () => {
  const { dir, source } = await workerFixture();
  try {
    const h = harness(source, '/assets/main-abcdef.js');
    await assert.rejects(install(h));
    assert.equal(h.stores.size, 0);
  } finally { await rm(dir, { recursive: true, force: true }); }
});

test('worker does not intercept private, arbitrary, cross-origin, or non-GET requests', async () => {
  const { dir, source } = await workerFixture();
  try {
    const h = harness(source); await install(h);
    for (const [url, method] of [['https://example.test/api/session', 'GET'], ['https://example.test/healthz', 'GET'], ['https://example.test/uploads/a', 'GET'], ['https://example.test/unknown.js', 'GET'], ['https://other.test/assets/main-abcdef.js', 'GET'], ['https://example.test/', 'POST']]) {
      let intercepted = false;
      h.listeners.get('fetch')({ request: new Request(url, { method }), respondWith() { intercepted = true; } });
      assert.equal(intercepted, false, `${method} ${url}`);
    }
  } finally { await rm(dir, { recursive: true, force: true }); }
});

 test('wrong asset type or content prevents installation', async () => {
  const { dir, source } = await workerFixture();
  try {
    for (const [badType, badBody] of [[true, false], [false, true]]) {
      const h = harness(source, '', badType, badBody);
      await assert.rejects(install(h));
      assert.equal(h.stores.size, 0);
    }
  } finally { await rm(dir, { recursive: true, force: true }); }
});

test('readiness acknowledges only a complete cache', async () => {
  const { dir, source } = await workerFixture();
  try {
    const h = harness(source); await install(h);
    async function ready() {
      let promise, result;
      h.listeners.get('message')({ data: 'mindmax-shell-ready', ports: [{ postMessage(value) { result = value; } }], waitUntil(value) { promise = value; } });
      await promise; return result.ready;
    }
    assert.equal(await ready(), true);
    h.stores.delete('/assets/Notes-abcdef.js');
    assert.equal(await ready(), false);
  } finally { await rm(dir, { recursive: true, force: true }); }
});

test('worker policy changes use a distinct cache even when assets are unchanged', async () => {
  const { dir, source } = await workerFixture();
  try {
    const script = await readFile(generator, 'utf8');
    const changed = script.replace("self.addEventListener('install'", "// revised policy\nself.addEventListener('install'");
    assert.notEqual(changed, script);
    const alternate = join(dir, 'alternate.mjs');
    await writeFile(alternate, changed);
    await run(process.execPath, [alternate, dir]);
    const revised = await readFile(join(dir, 'sw.js'), 'utf8');
    const cacheName = text => text.match(/const CACHE = "([^"]+)"/)[1];
    assert.notEqual(cacheName(source), cacheName(revised));
  } finally { await rm(dir, { recursive: true, force: true }); }
});

 test('oversized streaming response is canceled before the rest is read', async () => {
  const { dir, source } = await workerFixture();
  try {
    let pulls = 0, canceled = false;
    const stream = new ReadableStream({
      pull(controller) { pulls++; controller.enqueue(new Uint8Array(16)); if (pulls > 8) controller.close(); },
      cancel() { canceled = true; }
    }, { highWaterMark: 0 });
    const h = harness(source, '', false, false, stream);
    await assert.rejects(install(h));
    assert.equal(canceled, true);
    assert.equal(pulls, 1);
    assert.equal(h.stores.size, 0);
  } finally { await rm(dir, { recursive: true, force: true }); }
});
