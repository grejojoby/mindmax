import test from 'node:test';
import assert from 'node:assert/strict';
import { syncDeviceNotes } from '../src/offline/sync.ts';

const profile = { scope: '["owner","space"]', user: { id: 'owner', name: 'Owner' }, workspace: { id: 'space', name: 'Space' }, enabled: true, locked: false };
const id = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const note = { id, title: 'draft', revision: 0, updatedAt: '', schemaVersion: 1, content: { type: 'doc', content: [] } };
const session = { user: profile.user, workspace: profile.workspace };
const payload = { mutationId: 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', expectedRevision: 0, title: 'draft', schemaVersion: 1, content: note.content };
const ack = { ...note, revision: 1, updatedAt: '2026-01-01T00:00:00Z' };
function fixture() {
  let record = { note, dirty: true, pending: null, conflict: null }, events = [];
  const store = {
    list: async () => [record],
    prepare: async () => { events.push('persist'); record = { ...record, pending: record.pending ?? payload }; return { record, payload: record.pending }; },
    acknowledge: async (_scope, _id, sent, saved) => { events.push('ack'); assert.deepEqual(sent, payload); record = { ...record, note: { ...record.note, revision: saved.revision, updatedAt: saved.updatedAt }, pending: null }; return record; },
    conflict: async (_scope, _id, _payload, server) => { events.push('conflict'); record = { ...record, pending: null, conflict: server }; return record; },
  };
  return { store, events, get record() { return record; }, set record(v) { record = v; } };
}
const options = (f, extra = {}) => ({ profile, storage: f.store, session: async () => session, send: async () => ({ note: ack }), active: () => true, ...extra });

test('persists pending before PUT and replays same payload with scope headers', async () => {
  const f = fixture(); const sends = [];
  const send = async (path, init) => { f.events.push('send'); sends.push([path, init]); return { note: ack }; };
  const result = await syncDeviceNotes(options(f, { send }));
  assert.deepEqual(f.events, ['persist', 'send', 'ack']);
  assert.equal(sends[0][0], '/api/v1/notes/' + id);
  assert.equal(sends[0][1].headers['X-Mindmax-User'], 'owner');
  assert.equal(sends[0][1].headers['X-Mindmax-Workspace'], 'space');
  assert.deepEqual(JSON.parse(sends[0][1].body), payload);
  assert.equal(result.outcomes[0].status, 'saved');
});

test('never transmits when session differs or caller stops', async () => {
  for (const extra of [{ session: async () => ({ user: { id: 'other' }, workspace: profile.workspace }) }, { active: () => false }]) {
    const f = fixture(); let sent = false;
    const result = await syncDeviceNotes(options(f, { ...extra, send: async () => { sent = true; } }));
    assert.equal(sent, false); assert.notEqual(result.status, 'complete');
  }
});

test('retains exact pending intent after unknown failure and retries it', async () => {
  const f = fixture(); let sends = [];
  const send = async (_path, init) => { sends.push(JSON.parse(init.body)); throw new Error('offline'); };
  await syncDeviceNotes(options(f, { send }));
  await syncDeviceNotes(options(f, { send }));
  assert.deepEqual(sends, [payload, payload]); assert.deepEqual(f.record.pending, payload);
});

test('valid conflict is committed and missing notes are retained without retry loop', async () => {
  const f = fixture();
  const conflict = { ...ack, revision: 3 };
  const result = await syncDeviceNotes(options(f, { send: async () => { throw Object.assign(new Error('conflict'), { status: 409, data: { note: conflict } }); } }));
  assert.equal(result.outcomes[0].status, 'conflict'); assert.deepEqual(f.record.conflict, conflict);
  const missing = fixture(); let calls = 0;
  const r = await syncDeviceNotes(options(missing, { send: async () => { calls++; throw Object.assign(new Error('missing'), { status: 404 }); } }));
  assert.equal(calls, 1); assert.equal(r.outcomes[0].status, 'missing'); assert.deepEqual(missing.record.pending, payload);
});

 test('invalid acknowledgement retains pending intent', async () => {
  const f = fixture();
  const result = await syncDeviceNotes(options(f, { send: async () => ({ note: { ...ack, id: 'cccccccc-cccc-4ccc-8ccc-cccccccccccc' } }) }));
  assert.equal(result.status, 'retry');
  assert.deepEqual(f.record.pending, payload);
  assert.ok(!f.events.includes('ack'));
});

test('stops after intent persistence if caller loses writer coordination', async () => {
  const f = fixture(); let active = true, sent = false;
  const prepare = f.store.prepare;
  f.store.prepare = async (...args) => { const result = await prepare(...args); active = false; return result; };
  const result = await syncDeviceNotes(options(f, { active: () => active, send: async () => { sent = true; } }));
  assert.equal(result.status, 'stopped'); assert.equal(sent, false); assert.deepEqual(f.record.pending, payload);
});

test('auth failure pauses the pass', async () => {
  const f = fixture();
  const result = await syncDeviceNotes(options(f, { session: async () => { throw Object.assign(new Error('signed out'), { status: 401 }); } }));
  assert.equal(result.status, 'identity'); assert.deepEqual(f.events, []);
});

 test('never sends the open note, including when selection changes during prepare', async () => {
  for (const initiallySelected of [true, false]) {
    const f = fixture(); let selected = initiallySelected ? id : null, sent = false;
    const prepare = f.store.prepare;
    f.store.prepare = async (...args) => { const result = await prepare(...args); selected = id; return result; };
    await syncDeviceNotes(options(f, { selectedId: () => selected, send: async () => { sent = true; } }));
    assert.equal(sent, false);
  }
});

 test('caller can suppress missing IDs on subsequent passes', async () => {
  const f = fixture(); let sent = false;
  await syncDeviceNotes(options(f, { excludeId: value => value === id, send: async () => { sent = true; } }));
  assert.equal(sent, false); assert.deepEqual(f.events, []);
});

test('acknowledgement is delegated to atomic storage after newer typing', async () => {
  const f = fixture();
  const result = await syncDeviceNotes(options(f, { send: async () => {
    f.record = { ...f.record, note: { ...f.record.note, title: 'new typing' }, dirty: true };
    return { note: ack };
  } }));
  assert.equal(result.outcomes[0].status, 'saved');
  assert.equal(f.record.note.title, 'new typing');
  assert.equal(f.record.note.revision, 1);
  assert.equal(f.record.dirty, true);
});

test('a pass yields after its batch and signals more eligible work', async () => {
  const f = fixture();
  const other = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc';
  f.store.list = async () => [f.record, { ...f.record, note: { ...note, id: other } }];
  let calls = 0;
  const result = await syncDeviceNotes(options(f, { maxItems: 1, send: async () => { calls++; return { note: ack }; } }));
  assert.equal(calls, 1);
  assert.equal(result.status, 'more');
  assert.equal(result.outcomes.length, 1);
});
test('a rejected oversized draft does not starve later notes',async()=>{
 const first={...note,id:'11111111-1111-4111-8111-111111111111'},second={...note,id:'22222222-2222-4222-8222-222222222222'};
 const records=[first,second].map(n=>({note:n,dirty:true,pending:null,conflict:null}));
 let accepted=[];
 const storage={list:async()=>records,prepare:async(_scope,id)=>({record:records.find(r=>r.note.id===id),payload}),acknowledge:async(_scope,id)=>{accepted.push(id);return records.find(r=>r.note.id===id)},conflict:async()=>{throw Error('unexpected')}};
 const result=await syncDeviceNotes({profile,storage,session:async()=>session,active:()=>true,send:async path=>{if(path.endsWith(first.id))throw Object.assign(new Error('too large'),{status:413});return {note:{...ack,id:second.id}}}});
 assert.deepEqual(result.outcomes.map(x=>x.status),['rejected','saved']);assert.deepEqual(accepted,[second.id]);
});
test('a non-JSON proxy rejection retains its status without exposing HTML',async()=>{
 const {request}=await import('../src/notes/api.ts');const original=globalThis.fetch;
 try {globalThis.fetch=async()=>new Response('<html>private proxy output</html>',{status:413});await assert.rejects(request('/api/v1/notes/'+id),error=>error.status===413&&!error.message.includes('private proxy output'));}
 finally {globalThis.fetch=original;}
});
