import test from 'node:test';
import assert from 'node:assert/strict';
import { tasksFromRecords, changeRecord } from '../src/tasks/device.ts';
import { validateRecord } from '../src/offline/device-store.ts';

const nid = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa', a = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb', b = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc', list = 'dddddddd-dddd-4ddd-8ddd-dddddddddddd';
const item = (id, text, attrs = {}) => ({ type: 'taskItem', attrs: { id, checked: false, ...attrs }, content: [{ type: 'paragraph', attrs: { id: id.replace(/^./, 'e') }, content: [{ type: 'text', text }] }] });
const record = (o = {}) => ({
  note: { id: nid, title: 'Plan', revision: 2, updatedAt: '2026-01-01T00:00:00Z', schemaVersion: 1,
    content: { type: 'doc', content: [{ type: 'taskList', attrs: { id: list }, content: [item(a, 'Write  the spec'), item(b, 'Ship', { checked: true })] }] } },
  dirty: false, pending: null, conflict: null, ...o,
});

test('tasks come from cached notes, skipping a conflicted or open note', () => {
  const tasks = tasksFromRecords([record()], null);
  assert.deepEqual(tasks.map(t => [t.itemId, t.text, t.checked, t.noteTitle, t.noteRevision]), [[a, 'Write the spec', false, 'Plan', 2], [b, 'Ship', true, 'Plan', 2]]);
  assert.deepEqual(tasksFromRecords([record()], nid), []);
  assert.deepEqual(tasksFromRecords([record({ dirty: true, conflict: record().note })], null), []);
});

test('a change marks the cached note as an unsent edit and keeps it valid', () => {
  const changed = changeRecord(record(), a, { checked: true, owner: 'Sam', due: '2026-12-01' });
  assert.equal(changed.dirty, true);
  assert.equal(changed.note.schemaVersion, 3);
  assert.doesNotThrow(() => validateRecord(changed));
  const t = tasksFromRecords([changed], null).find(x => x.itemId === a);
  assert.deepEqual([t.checked, t.owner, t.due], [true, 'Sam', '2026-12-01']);
  const cleared = changeRecord(changed, a, { owner: null, due: null });
  assert.equal(cleared.note.schemaVersion, 1);
  assert.equal('owner' in cleared.note.content.content[0].content[0].attrs, false);
  assert.doesNotThrow(() => validateRecord(cleared));
});

test('a change that cannot apply is refused', () => {
  assert.equal(changeRecord(record(), 'missing', { checked: true }), null);
  assert.equal(changeRecord(record(), a, { owner: ' x ' }), null);
  assert.equal(changeRecord(record(), a, { due: '2026-02-31' }), null);
  assert.equal(changeRecord(record({ dirty: true, conflict: record().note }), a, { checked: true }), null);
});
