import assert from 'node:assert/strict';
import test from 'node:test';
import { prepareSave, acknowledgeSave, retainSaveIntent } from '../src/notes/save-state.ts';

const draft = () => ({ id: 'note-a', title: 'Ideas', revision: 0, updatedAt: '', schemaVersion: 1,
  content: { type: 'doc', content: [{ type: 'paragraph', attrs: { id: 'block-a' }, content: [{ type: 'text', text: 'हिंदी ideas' }] }] } });
const accepted = (note, revision = 1) => ({ ...structuredClone(note), revision, updatedAt: '2026-11-16T00:00:00Z' });

test('freezes the intent against later document edits and reuses it after an unknown outcome', () => {
  const note = draft();
  const pending = prepareSave(note, null, () => 'mutation-a');
  note.title = 'Newer title';
  note.content.content[0].content[0].text = 'Newer body';
  const retry = prepareSave(note, pending, () => { throw new Error('A retry must not generate an ID'); });
  assert.equal(retry, pending);
  assert.equal(retry.title, 'Ideas');
  assert.equal(retry.content.content[0].content[0].text, 'हिंदी ideas');
  assert.equal(retry.expectedRevision, 0);
  assert.equal(retry.mutationId, 'mutation-a');
});

test('acknowledges only the sent snapshot and retains edits made during the request', () => {
  const note = draft();
  const payload = prepareSave(note, null, () => 'mutation-a');
  for (const change of [
    n => { n.title = 'New title'; },
    n => { n.content.content[0].content[0].text = 'नया काम'; },
  ]) {
    const edited = structuredClone(note);
    change(edited);
    const result = acknowledgeSave(edited, payload, accepted(note));
    assert.equal(result.dirty, true);
    assert.equal(result.note.title, edited.title);
    assert.deepEqual(result.note.content, edited.content);
    assert.equal(result.note.revision, 1);
    const next = prepareSave(result.note, null, () => 'mutation-b');
    assert.equal(next.expectedRevision, 1);
    assert.equal(next.mutationId, 'mutation-b');
  }
});

test('marks the current content saved only when it matches the acknowledged intent', () => {
  const note = draft();
  const payload = prepareSave(note, null, () => 'mutation-a');
  assert.equal(acknowledgeSave(note, payload, accepted(note)).dirty, false);
  assert.equal(note.revision, 0, 'acknowledgement must not mutate a caller snapshot');
});

test('rejects unrelated or unexpected acknowledgements and keeps recovery inputs intact', () => {
  const note = draft();
  const pending = prepareSave(note, null, () => 'mutation-a');
  assert.throws(() => acknowledgeSave(note, pending, { ...accepted(note), id: 'other-note' }));
  assert.throws(() => acknowledgeSave(note, pending, accepted(note, 2)));
  // A caller retains the pending intent on 409/failure; neither helper overwrites
  // the local draft or accepts a conflicting server revision as a success.
  assert.equal(prepareSave(note, pending), pending);
  assert.equal(note.revision, 0);
  assert.equal(pending.expectedRevision, 0);
});

test('permits a corrected save after validation failure while preserving unknown outcomes', () => {
  const note = draft();
  let pending = prepareSave(note, null, () => 'rejected-intent');
  for (const status of [400, 404, 413, 422]) assert.equal(retainSaveIntent(status), false);
  if (!retainSaveIntent(422)) pending = null;
  note.title = 'Corrected title';
  const corrected = prepareSave(note, pending, () => 'corrected-intent');
  assert.equal(corrected.title, 'Corrected title');
  assert.equal(corrected.mutationId, 'corrected-intent');
  for (const status of [undefined, 401, 409, 500, 502, 503]) assert.equal(retainSaveIntent(status), true);
});
