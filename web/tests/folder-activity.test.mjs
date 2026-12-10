import assert from 'node:assert/strict';
import test from 'node:test';
import { folderAction, readFolderActivity } from '../src/notes/folder-activity.ts';

const selected = { id: '11111111-1111-4111-8111-111111111111', revision: 5 };
const disk = { ...selected, title: 'On disk', revision: 6, updatedAt: '2026-12-09T00:00:00Z',
  schemaVersion: 1, content: { type: 'doc', content: [] }, changedOnDisk: true };
const update = { generation: 3, note: disk };

test('outside edits refresh clean notes and retain drafts typed during the request', () => {
  assert.equal(folderAction(selected, selected, update, false), 'refresh');
  assert.equal(folderAction(selected, selected, update, true), 'conflict');
  assert.equal(folderAction(selected, { ...selected, revision: 6 }, update, false), 'ignore');
  assert.equal(folderAction(selected, null, update, true), 'ignore');
});

test('outside deletion closes clean notes and leaves dirty notes available to copy', () => {
  const removed = { generation: 4, removed: true };
  assert.equal(folderAction(selected, selected, removed, false), 'close-removed');
  assert.equal(folderAction(selected, selected, removed, true), 'keep-removed-draft');
});

test('activity rejects a stale or unrelated note and preserves the exact selected revision in its request', async () => {
  const result = await readFolderActivity(selected, { 'X-Mindmax-User': 'owner' }, async (path, init) => {
    assert.equal(path, '/api/v1/notes-folder/activity?noteId=' + selected.id + '&revision=5');
    assert.equal(init.headers['X-Mindmax-User'], 'owner');
    return update;
  });
  assert.equal(result.note.revision, 6);
  await assert.rejects(readFolderActivity(selected, {}, async () => ({ ...update, note: { ...disk, revision: 5 } })));
  await assert.rejects(readFolderActivity(selected, {}, async () => ({ ...update, note: { ...disk, id: '22222222-2222-4222-8222-222222222222' } })));
  await assert.rejects(readFolderActivity(selected, {}, async () => ({ ...update, removed: true })));
});
