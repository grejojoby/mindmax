import test from 'node:test';
import assert from 'node:assert/strict';
import { ChunkUploader, memoryChunks, splitFile, partsFrom, resumeFromLocal, sha256Hex, retryable } from '../src/meetings/uploader.ts';
import { ApiError } from '../src/meetings/api.ts';

const noSleep = async () => {};
const blob = (text) => new Blob([text]);

test('chunks are persisted locally before any upload attempt', async () => {
  const store = memoryChunks();
  const order = [];
  const api = { putChunk: async (m, p, i) => { order.push(['put', i, (await store.list(m)).length]); } };
  const up = new ChunkUploader({ meetingId: 'm', api, store, sleep: noSleep });
  await up.add(0, 0, blob('a')); await up.add(0, 1, blob('b'));
  await up.drain();
  assert.deepEqual(order.map(o => o[0]), ['put', 'put']);
  assert.ok(order[0][2] >= 1, 'chunk 0 was already stored when it was sent');
  assert.deepEqual(up.state, { saved: 2, total: 2, stalled: '' });
  assert.equal((await store.list('m')).length, 2, 'acknowledged chunks stay until the meeting is finalized');
});
test('chunks are sent strictly in order, one at a time', async () => {
  const sent = []; let active = 0, overlap = false;
  const api = { putChunk: async (_m, _p, i) => { if (++active > 1) overlap = true; await new Promise(r => setTimeout(r, 5)); sent.push(i); active--; } };
  const up = new ChunkUploader({ meetingId: 'm', api, store: memoryChunks(), sleep: noSleep });
  for (let i = 0; i < 4; i++) await up.add(0, i, blob('x' + i));
  await up.drain();
  assert.deepEqual(sent, [0, 1, 2, 3]);
  assert.equal(overlap, false);
});
test('failed sends retry with backoff, then stall without losing anything, and resume', async () => {
  const store = memoryChunks(); let calls = 0, fail = true; const waits = [];
  const api = { putChunk: async () => { calls++; if (fail) throw new TypeError('offline'); } };
  const up = new ChunkUploader({ meetingId: 'm', api, store, attempts: 3, backoffMs: 100, sleep: async ms => { waits.push(ms); } });
  await up.add(0, 0, blob('a'));
  await assert.rejects(up.drain(), /safe in this browser/);
  assert.equal(calls, 3);
  assert.deepEqual(waits, [100, 200]);
  assert.ok(up.state.stalled);
  assert.equal((await store.list('m')).length, 1);
  fail = false; up.resume();
  await up.drain();
  assert.deepEqual(up.state, { saved: 1, total: 1, stalled: '' });
});
test('non-retryable errors are not retried and keep the server message', async () => {
  let calls = 0;
  const api = { putChunk: async () => { calls++; throw new ApiError('This recording is already complete.', 409, 'finalized'); } };
  const up = new ChunkUploader({ meetingId: 'm', api, store: memoryChunks(), sleep: noSleep });
  await up.add(0, 0, blob('a'));
  await assert.rejects(up.drain(), /already complete/);
  assert.equal(calls, 1);
  assert.equal(retryable(new ApiError('x', 409)), false);
  assert.equal(retryable(new ApiError('x', 422)), true);
  assert.equal(retryable(new ApiError('x', 503)), true);
  assert.equal(retryable(new TypeError('offline')), true);
});
test('the checksum sent is the SHA-256 of the chunk bytes', async () => {
  let seen;
  const api = { putChunk: async (_m, _p, _i, _b, sha) => { seen = sha; } };
  const up = new ChunkUploader({ meetingId: 'm', api, store: memoryChunks(), sleep: noSleep });
  await up.add(0, 0, blob('abc')); await up.drain();
  assert.equal(seen, 'ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad');
  assert.equal(await sha256Hex(blob('abc')), seen);
});
test('a file is split into bounded parts that rejoin exactly', async () => {
  const file = new Blob(['0123456789']);
  const parts = splitFile(file, 4);
  assert.deepEqual(await Promise.all(parts.map(p => p.text())), ['0123', '4567', '89']);
  assert.equal(splitFile(new Blob([]), 4).length, 0);
});
test('parts for finalize are contiguous per part, otherwise refused', () => {
  assert.deepEqual(partsFrom([{ part: 1, index: 0 }, { part: 0, index: 1 }, { part: 0, index: 0 }]), [{ part: 0, chunks: 2 }, { part: 1, chunks: 1 }]);
  assert.throws(() => partsFrom([{ part: 0, index: 0 }, { part: 0, index: 2 }]), /gap/);
});
test('resuming after a reload uploads only what the server lacks', async () => {
  const store = memoryChunks();
  for (let i = 0; i < 3; i++) await store.put('m', 0, i, blob('c' + i));
  const put = [];
  const api = { chunks: async () => ({ chunks: [{ part: 0, index: 0, size: 2, sha256: '' }], finalized: false }), putChunk: async (_m, _p, i) => { put.push(i); } };
  const up = new ChunkUploader({ meetingId: 'm', api, store, sleep: noSleep });
  const parts = await resumeFromLocal('m', api, store, up);
  assert.deepEqual(put, [1, 2]);
  assert.deepEqual(parts, [{ part: 0, chunks: 3 }]);
  assert.deepEqual(up.state, { saved: 3, total: 3, stalled: '' });
});
