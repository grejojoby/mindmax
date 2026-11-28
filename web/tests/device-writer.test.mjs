import test from 'node:test';
import assert from 'node:assert/strict';
import { acquireDeviceWriter } from '../src/offline/useDeviceWriter.ts';

// A minimal exclusive lock manager: ifAvailable answers null when held; others queue until release.
function fakeLocks() {
  let held = false;
  const queue = [];
  const run = async (callback) => { held = true; try { return await callback({ name: 'x' }); } finally { held = false; const next = queue.shift(); if (next) next(); } };
  return {
    get held() { return held; },
    request(_name, options, callback) {
      if (options.ifAvailable) return held ? Promise.resolve(callback(null)) : run(callback);
      return new Promise((resolve, reject) => {
        const start = () => run(callback).then(resolve, reject);
        if (!held) { start(); return; }
        queue.push(start);
        options.signal?.addEventListener('abort', () => { const i = queue.indexOf(start); if (i >= 0) { queue.splice(i, 1); reject(new DOMException('aborted', 'AbortError')); } });
      });
    },
  };
}
const tick = () => new Promise(r => setTimeout(r, 0));

test('a blocked tab becomes the writer by itself when the other tab lets go (A18)', async () => {
  const locks = fakeLocks();
  const a = [], b = [];
  const stopA = acquireDeviceWriter(locks, s => a.push(s));
  await tick();
  assert.equal(a.at(-1).ready, true);
  const stopB = acquireDeviceWriter(locks, s => b.push(s));
  await tick();
  assert.deepEqual(b.at(-1), { ready: false, checking: false, unsupported: false }, 'open elsewhere');
  stopA(); // the first tab closes
  await tick(); await tick();
  assert.equal(b.at(-1).ready, true, 'no Retry needed');
  stopB();
});

test('a stopped tab leaves the queue and never takes the lock afterwards', async () => {
  const locks = fakeLocks();
  const stopA = acquireDeviceWriter(locks, () => {});
  await tick();
  const b = [];
  const stopB = acquireDeviceWriter(locks, s => b.push(s));
  await tick();
  stopB();
  stopA();
  await tick(); await tick();
  assert.equal(b.some(s => s.ready), false);
  assert.equal(locks.held, false);
});

test('no lock manager means device saving is unsupported', () => {
  const seen = [];
  acquireDeviceWriter(undefined, s => seen.push(s));
  assert.deepEqual(seen, [{ ready: false, checking: false, unsupported: true }]);
});
