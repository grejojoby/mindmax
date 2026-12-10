import assert from 'node:assert/strict';
import test from 'node:test';
import { profileScope, validateRecord, checkCapacity, DEVICE_LIMITS, readRecord } from '../src/offline/device-store.ts';

const id = '11111111-1111-4111-8111-111111111111';
const draft = () => ({ note: { id, title: 'Device draft', revision: 0, updatedAt: '', schemaVersion: 1,
  content: { type: 'doc', content: [] } }, dirty: true, pending: null, conflict: null });

test('scope uses both exact server identifiers without delimiter collisions', () => {
  assert.notEqual(profileScope('a:b', 'c'), profileScope('a', 'b:c'));
  assert.notEqual(profileScope('User', 'workspace'), profileScope('user', 'workspace'));
  assert.throws(() => profileScope('', 'workspace'));
});

test('device records retain new drafts and exact pending intent with newer typing', () => {
  const value = draft();
  value.pending = { mutationId: id, expectedRevision: 0, title: 'Original intent', schemaVersion: 1, content: {type: 'doc', content: []} };
  assert.deepEqual(validateRecord(value), value);
  assert.equal(validateRecord(value).pending.title, 'Original intent');
});

test('device records retain a read-only disk version and its Markdown conflict draft', () => {
  const value = draft();
  value.conflict = { ...value.note, revision: 1, updatedAt: '2026-12-09T00:00:00Z', readOnly: true,
    fileConflictDraft: `.mindmax/conflicts/${id}.md` };
  assert.deepEqual(validateRecord(value), value);
  value.conflict.fileConflictDraft = '../../another-note.md';
  assert.throws(() => validateRecord(value), /conflict copy path/);
});

test('rejects invalid identities, revision state, pending receipts, and foreign conflicts', () => {
  for (const change of [
    r => { r.note.id = 'bad'; }, r => { r.note.revision = -1; },
    r => { r.note.revision = 1; }, r => { r.dirty = 'yes'; },
    r => { r.pending = { mutationId: id, expectedRevision: 2, title: '', schemaVersion: 1, content: {type: 'doc', content: []} }; },
    r => { r.conflict = { ...r.note, id: '22222222-2222-4222-8222-222222222222', revision: 1, updatedAt: '2026-11-17T00:00:00Z' }; },
    r => { r.note.content = { type: 'doc', content: [], hidden: undefined }; },
  ]) {
    const record = draft(); change(record);
    assert.throws(() => validateRecord(record));
  }
});

test('uses serialized UTF-8 bytes and rejects record overflow', () => {
  const value = draft();
  value.note.content.content = [{ type: 'paragraph', attrs: { id }, content: Array.from({length: 2400}, () => ({type: 'text', text: '界', marks: [{type: 'link', attrs: {href: '/' + 'a'.repeat(4090)}}]})) }];
  assert.throws(() => validateRecord(value), /limit|large/i);
});

test('replacement capacity subtracts the existing record and preserves global bounds', () => {
  assert.doesNotThrow(() => checkCapacity(200, DEVICE_LIMITS.totalBytes, 100, 100));
  assert.throws(() => checkCapacity(200, 1000, 0, 100), /limit/i);
  assert.throws(() => checkCapacity(2, DEVICE_LIMITS.totalBytes, 100, 101), /limit/i);
});

test('missing IndexedDB fails closed with a useful device error', async () => {
  await assert.rejects(readRecord(profileScope('user', 'workspace'), id), /device|browser/i);
});

test('rejects non-JSON editor values instead of silently changing pending content', () => {
  for (const hidden of [NaN, Infinity, new Date(), () => {}, 1n]) {
    const value = draft();
    value.note.content.extra = hidden;
    assert.throws(() => validateRecord(value));
  }
  const cyclic = draft();
  cyclic.note.content.content.push(cyclic.note.content);
  assert.throws(() => validateRecord(cyclic));
});

let blockSequence = 0;
const blockID = () => 'aaaaaaaa-aaaa-4aaa-8aaa-' + String(++blockSequence).padStart(12, '0');
const paragraph = (text = 'Kept exactly') => ({ type: 'paragraph', attrs: { id: blockID() }, content: [{ type: 'text', text }] });
test('fails closed for editor nodes, marks and attributes the editor would discard', () => {
  for (const change of [
    n => { n.type = 'image'; },
    n => { n.extra = 'unrecognized node field'; },
    n => { n.attrs.color = 'red'; },
    n => { n.attrs.id = 12; },
    n => { n.content[0].marks = [{ type: 'mystery' }]; },
    n => { n.content[0].marks = [{ type: 'bold', extra: true }]; },
    n => { n.content[0].marks = [{ type: 'bold', attrs: { weight: 900 } }]; },
    n => { n.content[0].marks = [{ type: 'link', attrs: { href: '/safe', custom: 'lost' } }]; },
  ]) {
    const value = draft(); const block = paragraph(); change(block);
    value.note.content.content = [block];
    assert.throws(() => validateRecord(value), /unsupported|invalid/i);
  }
});

test('bounds editor document nodes, nesting and total Unicode text', () => {
  const many = draft(); many.note.content.content = Array.from({length: 200000}, () => paragraph());
  assert.throws(() => validateRecord(many), /limit/i);
  const long = draft(); long.note.content.content = [paragraph('界'.repeat(200001))];
  assert.throws(() => validateRecord(long), /limit/i);
  const deep = draft(); let block = paragraph();
  for (let i = 0; i < 32; i++) block = {type: 'blockquote', attrs: {id: blockID()}, content: [block]};
  deep.note.content.content = [block];
  assert.throws(() => validateRecord(deep), /limit/i);
});

test('retains supported editor blocks and marks including configured attributes', () => {
  const value = draft();
  const marked = paragraph();
  marked.content[0].marks = [{ type: 'bold' }, {type: 'link', attrs: {href: 'https://example.com/path', target: null, rel: null, class: null}}];
  value.note.content.content = [marked,
    { type: 'heading', attrs: {id: blockID(), level: 3}, content: [{ type: 'text', text: 'Heading' }] },
    { type: 'orderedList', attrs: {id: blockID(), start: 2, type: null}, content: [{ type: 'listItem', attrs: {id: blockID()}, content: [paragraph()] }] },
    { type: 'taskList', attrs: {id: blockID()}, content: [{ type: 'taskItem', attrs: {id: blockID(), checked: false}, content: [paragraph()] }] },
    { type: 'codeBlock', attrs: {id: blockID(), language: null}, content: [{type: 'text', text: 'const a = 1;'}] },
    { type: 'horizontalRule', attrs: {id: blockID()} },
  ];
  assert.deepEqual(validateRecord(value), value);
});

test('validates pending and conflict documents as strictly as the visible draft', () => {
  for (const target of ['pending', 'conflict']) {
    const value = draft();
    value.pending = {mutationId: id, expectedRevision: 0, title: 'Exact retry', schemaVersion: 1, content: {type: 'doc', content: [paragraph()]}};
    value.conflict = {...structuredClone(value.note), revision: 1, updatedAt: '2026-11-17T00:00:00Z', content: {type: 'doc', content: [paragraph()]}};
    value[target].content.content[0].attrs.unrecognized = 'must survive; do not drop';
    assert.throws(() => validateRecord(value), /unsupported|invalid/i);
  }
});

test('rejects missing or duplicate stable block identities before the editor can rewrite them',()=>{
 for(const content of [
  [{type:'paragraph'}],
  [{type:'paragraph',attrs:{id}},{type:'paragraph',attrs:{id}}],
 ]){const value=draft();value.note.content.content=content;assert.throws(()=>validateRecord(value));}
});

test('bounds traversal of small shared graphs before expanding their repeated children', () => {
  const value = draft();
  let shared = paragraph();
  // IndexedDB structured clones preserve these references. Only 20 objects are
  // retained, but naïve JSON traversal visits more than a million occurrences.
  for (let i = 0; i < 19; i++) shared = {type: 'blockquote', attrs: {id}, content: [shared, shared]};
  value.note.content.content = [shared];
  assert.throws(() => validateRecord(value), /JSON validation limit/);
});

test('JSON traversal budget accommodates 5000 supported nodes with all editor marks', () => {
  const value = draft();
  value.note.content.content = [{type: 'paragraph', attrs: {id}, content: Array.from({length: 4998}, () => ({
    type: 'text', text: '界', marks: [{type: 'bold', attrs: {}}, {type: 'italic', attrs: {}},
      {type: 'strike', attrs: {}}, {type: 'code', attrs: {}},
      {type: 'link', attrs: {href: '/safe', target: null, rel: null, class: null}}],
  }))}];
  assert.doesNotThrow(() => validateRecord(value));
});

test('atomic save states preserve the exact receipt and merge newer draft typing', async () => {
  const { prepareRecordState, acknowledgeRecordState, conflictRecordState } = await import('../src/offline/device-store.ts');
  const original = draft();
  const prepared = prepareRecordState(original);
  assert.equal(original.pending, null);
  assert.ok(prepared.pending);
  const pending = structuredClone(prepared.pending);
  const latest = {...prepared, note: {...prepared.note, title: 'New typing'}};
  const saved = {...prepared.note, revision: 1, updatedAt: '2026-11-17T00:00:00Z'};
  const acked = acknowledgeRecordState(latest, pending, saved);
  assert.equal(acked.note.title, 'New typing');
  assert.equal(acked.note.revision, 1);
  assert.equal(acked.dirty, true);
  assert.equal(acked.pending, null);
  assert.deepEqual(prepareRecordState(latest).pending, pending);
  assert.equal(acknowledgeRecordState(acked, pending, saved), acked, 'an old acknowledgement cannot settle a later intent');
  const conflicted = conflictRecordState(latest, pending, saved);
  assert.equal(conflicted.note.title, 'New typing');
  assert.deepEqual(conflicted.conflict, saved);
  assert.equal(conflicted.pending, null);
  assert.equal(prepareRecordState(conflicted), null);
});
