import test from 'node:test';
import assert from 'node:assert/strict';
import { applyOp, applyQueue, baseRevision, flush } from '../src/projects/offline-queue.ts';
import { settleIntents, validProjectCache } from '../src/offline/device-store.ts';

const P = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', Q = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', N = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc';
const op = (n) => `dddddddd-dddd-4ddd-8ddd-${String(n).padStart(12, '0')}`;
const cache = () => ({ projects: [{ id: P, name: 'Launch', archived: false, revision: 3 }], notes: {}, intents: {}, at: '', queue: [] });
const err = (status, data = {}) => Object.assign(new Error('x'), { status, data });

test('queued changes show at once on the device', () => {
  let c = applyOp(cache(), { id: op(1), kind: 'create', projectId: Q, name: 'Hiring' });
  c = applyOp(c, { id: op(2), kind: 'update', projectId: P, baseRevision: 3, name: 'Launch v2' });
  c = applyOp(c, { id: op(3), kind: 'assign', noteId: N, noteTitle: 'Plan', projectId: Q });
  assert.deepEqual(c.projects.map(p => [p.name, p.revision]), [['Launch v2', 4], ['Hiring', 1]]);
  assert.equal(c.notes[N], Q);
  assert.equal(baseRevision(c, P), 4, 'a second offline change builds on the first');
  assert.equal(applyOp(c, { id: op(4), kind: 'assign', noteId: N, noteTitle: 'Plan', projectId: null }).notes[N], undefined);
  const fromServer = { ...cache(), queue: [{ id: op(1), kind: 'create', projectId: Q, name: 'Hiring' }] };
  assert.equal(applyQueue(fromServer).projects.length, 2, 'a refresh keeps waiting projects visible');
});

const deps = (log, overrides = {}) => ({
  create: async (id, name) => { log.push(['create', id, name]); },
  update: async (id, rev, change) => { log.push(['update', id, rev, change]); },
  assign: async (note, project) => { log.push(['assign', note, project]); },
  preview: async () => '',
  ...overrides,
});
const name = id => (id === P ? 'Launch' : 'Hiring');

test('changes are sent in order and leave the queue', async () => {
  const log = [];
  const queue = [{ id: op(1), kind: 'create', projectId: Q, name: 'Hiring' }, { id: op(2), kind: 'assign', noteId: N, noteTitle: 'Plan', projectId: Q }, { id: op(3), kind: 'update', projectId: Q, baseRevision: 1, archived: true }];
  const r = await flush(queue, deps(log), name);
  assert.deepEqual(log.map(l => l[0]), ['create', 'assign', 'update']);
  assert.deepEqual(r, { remaining: [], notices: [] });
});

test('a connection failure keeps the rest for later, in order', async () => {
  const log = [];
  const queue = [{ id: op(1), kind: 'create', projectId: Q, name: 'Hiring' }, { id: op(2), kind: 'update', projectId: P, baseRevision: 3, name: 'X' }, { id: op(3), kind: 'create', projectId: P, name: 'Y' }];
  const r = await flush(queue, deps(log, { update: async () => { throw new Error('offline'); } }), name);
  assert.deepEqual(r.remaining.map(o => o.id), [op(2), op(3)]);
  assert.deepEqual(r.notices, []);
});

test('a retry after a lost reply is accepted; a change made elsewhere wins with a notice', async () => {
  const again = await flush([{ id: op(1), kind: 'update', projectId: P, baseRevision: 3, name: 'Launch v2' }],
    deps([], { update: async () => { throw err(409, { code: 'changed', project: { name: 'Launch v2', archived: false } }); } }), name);
  assert.deepEqual(again, { remaining: [], notices: [] });
  const lost = await flush([{ id: op(1), kind: 'update', projectId: P, baseRevision: 3, name: 'Launch v2' }],
    deps([], { update: async () => { throw err(409, { code: 'changed', project: { name: 'Go-to-market', archived: false } }); } }), name);
  assert.match(lost.notices[0], /“Go-to-market” changed elsewhere, so your rename to “Launch v2” was not applied/);
  const gone = await flush([{ id: op(1), kind: 'update', projectId: P, baseRevision: 3, archived: true }], deps([], { update: async () => { throw err(404); } }), name);
  assert.match(gone.notices[0], /no longer exists, so archiving it was not applied/);
});

test('an offline move that would change who can read a note waits for the person', async () => {
  const log = [];
  const move = { id: op(1), kind: 'assign', noteId: N, noteTitle: 'Plan', projectId: P };
  const r = await flush([move], deps(log, { preview: async () => 'Asha will be able to read it.' }), name);
  assert.equal(log.length, 0, 'nothing is sent');
  assert.equal(r.remaining[0].confirm, 'Asha will be able to read it.');
  const later = await flush(r.remaining, deps(log), name);
  assert.equal(log.length, 0, 'a waiting move is not sent by later passes');
  assert.equal(later.remaining.length, 1);
  const sub = await flush([move], deps([], { assign: async () => { throw err(409, { code: 'sub_note' }); } }), name);
  assert.match(sub.notices[0], /sub-note/);
});

test('notes that arrived before their offline project are placed once it exists', () => {
  const r = settleIntents({ [N]: Q }, {}, () => true, new Set([Q]), new Set());
  assert.deepEqual(r, { intents: {}, outside: [], place: [N] });
  const waiting = settleIntents({ [N]: Q }, {}, () => true, new Set(), new Set([Q]));
  assert.deepEqual(waiting.intents, { [N]: Q }, 'kept while the project is still waiting to be created');
});

test('stored queues are validated', () => {
  const good = { ...cache(), queue: [{ id: op(1), kind: 'update', projectId: P, baseRevision: 3, name: 'X' }, { id: op(2), kind: 'assign', noteId: N, noteTitle: 'Plan', projectId: null }] };
  assert.deepEqual(validProjectCache(good), good);
  const old = { projects: [{ id: P, name: 'Launch', archived: false }], notes: {}, intents: {}, at: '' };
  assert.deepEqual(validProjectCache(old), old, 'a cache saved before queues still reads');
  for (const bad of [
    { ...good, queue: [{ id: op(1), kind: 'delete', projectId: P }] },
    { ...good, queue: [{ id: op(1), kind: 'update', projectId: P, baseRevision: 3 }] },
    { ...good, queue: [{ id: op(1), kind: 'create', projectId: P, name: '   ' }] },
    { ...good, queue: [{ id: op(1), kind: 'assign', noteId: 'x', noteTitle: '', projectId: null }] },
  ]) assert.throws(() => validProjectCache(bad));
});
