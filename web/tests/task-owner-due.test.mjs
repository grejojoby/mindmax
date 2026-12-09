import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { Editor, getSchema } from '@tiptap/core';
import { Node as PMNode } from '@tiptap/pm/model';
import { buildExtensions } from '../src/notes/editor-extensions.ts';
import { schemaVersionFor, validTaskDue, validTaskOwner, withoutEmptyTaskAttrs } from '../src/notes/schema-version.ts';
import { validateRecord } from '../src/offline/device-store.ts';
import { validNote } from '../src/notes/api.ts';
import { writeNote } from '../src/files/note-writer.ts';
import { plainText } from '../src/notes/plain-text.ts';
import { prepareSave } from '../src/notes/save-state.ts';

// The same files are validated by the Go server (internal/notes TestSharedTaskFixturesAgreeWithClient).
const fixture = name => JSON.parse(readFileSync(new URL(`../../internal/notes/testdata/${name}`, import.meta.url), 'utf8'));
const withOwnerDue = fixture('task-owner-due.json');
const oldClient = fixture('task-plain.json');
const noteOf = content => ({ id: '11111111-1111-4111-8111-111111111111', title: 'Tasks', revision: 3, updatedAt: '2026-11-25T00:00:00Z', schemaVersion: schemaVersionFor(content), content });
const record = content => ({ note: noteOf(content), dirty: false, pending: null, conflict: null });
const mutation = '22222222-2222-4222-8222-222222222222';

test('task owner and due need schema version 3; documents without them keep their version', () => {
  assert.equal(schemaVersionFor(withOwnerDue), 3);
  assert.equal(schemaVersionFor(oldClient), 1);
  const nulls = structuredClone(oldClient);
  Object.assign(nulls.content[0].content[0].attrs, { owner: null, due: null });
  assert.equal(schemaVersionFor(nulls), 1);
  const table = { type: 'table', content: [{ type: 'tableRow', content: [{ type: 'tableCell', content: [] }] }] };
  assert.equal(schemaVersionFor({ type: 'doc', content: [table] }), 2);
  assert.equal(schemaVersionFor({ type: 'doc', content: [table, ...withOwnerDue.content] }), 3);
  assert.equal(schemaVersionFor({ type: 'doc', content: [...withOwnerDue.content, table] }), 3);
});

test('client validators accept the version 3 fixture and an old client-style document', () => {
  for (const content of [withOwnerDue, oldClient]) {
    const note = noteOf(content);
    assert.equal(validNote(note), true);
    assert.doesNotThrow(() => validateRecord(record(content)));
    const pending = { ...record(content), dirty: true, pending: { mutationId: mutation, expectedRevision: 3, title: 'Tasks', schemaVersion: note.schemaVersion, content } };
    assert.doesNotThrow(() => validateRecord(pending));
    assert.equal(prepareSave(note, null).schemaVersion, note.schemaVersion);
  }
  assert.equal(noteOf(withOwnerDue).schemaVersion, 3);
  assert.equal(noteOf(oldClient).schemaVersion, 1);
});

test('a stated version that does not equal the content version is refused', () => {
  assert.equal(validNote({ ...noteOf(withOwnerDue), schemaVersion: 1 }), false);
  assert.equal(validNote({ ...noteOf(withOwnerDue), schemaVersion: 2 }), false);
  assert.equal(validNote({ ...noteOf(oldClient), schemaVersion: 3 }), false);
  assert.equal(validNote({ ...noteOf(oldClient), schemaVersion: 4 }), false);
  assert.throws(() => validateRecord({ ...record(withOwnerDue), note: { ...noteOf(withOwnerDue), schemaVersion: 2 } }));
  const draft = { ...record(withOwnerDue), dirty: true, pending: { mutationId: mutation, expectedRevision: 3, title: 'Tasks', schemaVersion: 1, content: withOwnerDue } };
  assert.throws(() => validateRecord(draft));
});

test('owner and due rules match the server', () => {
  for (const owner of ['A', 'Asha K', 'नेहा', 'é'.repeat(100)]) assert.equal(validTaskOwner(owner), true, owner);
  for (const owner of ['', '   ', ' Asha', 'Asha ', 'a'.repeat(101), 'A\u0007B', 'A\nB', 5, null, {}]) assert.equal(validTaskOwner(owner), false, String(owner));
  for (const due of ['2026-12-01', '2028-02-29', '2026-01-31']) assert.equal(validTaskDue(due), true, due);
  for (const due of ['', '2026-1-5', '2026/12/01', '2026-12-01T00:00:00Z', '2026-02-30', '2027-02-29', '2026-13-01', '2026-00-10', 20261201, null]) assert.equal(validTaskDue(due), false, String(due));
  for (const attrs of [{ owner: '' }, { owner: ' x' }, { due: '2026-02-30' }, { due: 'soon' }, { assignee: 'A' }]) {
    const bad = structuredClone(withOwnerDue);
    Object.assign(bad.content[0].content[0].attrs, attrs);
    assert.throws(() => validateRecord(record(bad)), JSON.stringify(attrs));
  }
});

test('the editor round-trips owner and due through JSON, and empty values are not saved', () => {
  const extensions = buildExtensions();
  const schema = getSchema(extensions);
  const roundTrip = content => JSON.parse(JSON.stringify(PMNode.fromJSON(schema, content).toJSON()));
  assert.deepEqual(roundTrip(withOwnerDue).content[0].content[0].attrs, withOwnerDue.content[0].content[0].attrs);
  // ProseMirror reports unset attributes as null; they are removed before saving.
  const raw = roundTrip(oldClient);
  assert.equal(raw.content[0].content[0].attrs.owner, null);
  assert.deepEqual(withoutEmptyTaskAttrs(raw), oldClient);
  const full = roundTrip(withOwnerDue);
  assert.deepEqual(withoutEmptyTaskAttrs(full), withOwnerDue);
  assert.equal(schemaVersionFor(withoutEmptyTaskAttrs(full)), 3);
  // A live editor produces content the validators accept.
  const editor = new Editor({ extensions, content: withOwnerDue });
  const json = JSON.parse(JSON.stringify(withoutEmptyTaskAttrs(editor.getJSON())));
  assert.deepEqual(json, withOwnerDue);
  assert.doesNotThrow(() => validateRecord(record(json)));
  editor.destroy();
});

test('exports write owner and due after the task', () => {
  assert.equal(writeNote({}, withOwnerDue), '- [ ] Send the report [owner:: Asha K] [due:: 2026-12-01]\n- [x] Old-style item without owner or due\n');
  assert.equal(plainText(withOwnerDue), 'Send the report (owner: Asha K, due: 2026-12-01)\nOld-style item without owner or due');
  const para = text => ({ type: 'paragraph', content: [{ type: 'text', text }] });
  const task = (attrs, ...content) => ({ type: 'taskItem', attrs: { checked: false, ...attrs }, content });
  const doc = { type: 'doc', content: [{ type: 'taskList', content: [
    task({ owner: 'A *B*', due: null }, para('Only owner')),
    task({ due: '2026-12-02' }, para('Parent'), { type: 'taskList', content: [task({ owner: 'Ravi' }, para('Child'))] }),
  ] }] };
  assert.equal(writeNote({}, doc), '- [ ] Only owner [owner:: A *B*]\n- [ ] Parent [due:: 2026-12-02]\n      - [ ] Child [owner:: Ravi]\n');
  assert.equal(plainText(doc), 'Only owner (owner: A *B*)\nParent (due: 2026-12-02)\nChild (owner: Ravi)');
});

test('saved content drops the link title TipTap adds, which the note schema does not have', async () => {
  const { savedContent } = await import('../src/notes/schema-version.ts');
  const { Editor } = await import('@tiptap/core');
  const { buildExtensions } = await import('../src/notes/editor-extensions.ts');
  const { validateRecord } = await import('../src/offline/device-store.ts');
  const editor = new Editor({ extensions: buildExtensions(() => crypto.randomUUID()), content: { type: 'doc', content: [{ type: 'paragraph', attrs: { id: crypto.randomUUID() }, content: [{ type: 'text', text: 'Reading list', marks: [{ type: 'link', attrs: { href: '#note=f45531b1-d464-46fe-8cc5-202b9e1866cc' } }] }] }] } });
  const raw = editor.getJSON();
  const linkAttrs = json => JSON.stringify(json).match(/"type":"link","attrs":(\{[^}]*\})/)[1];
  assert.match(linkAttrs(raw), /"title":null/, 'TipTap adds title');
  const saved = savedContent(raw);
  assert.doesNotMatch(linkAttrs(saved), /title/);
  assert.match(linkAttrs(saved), /"href":"#note=f45531b1/);
  const record = content => ({ note: { id: 'f45531b1-d464-46fe-8cc5-202b9e1866cd', title: 'N', revision: 1, updatedAt: '2026-11-27T00:00:00Z', schemaVersion: 1, content }, dirty: true, pending: null, conflict: null });
  assert.throws(() => validateRecord(record(JSON.parse(JSON.stringify(raw)))), /unsupported shape/, 'the raw editor JSON is what failed before');
  assert.doesNotThrow(() => validateRecord(record(JSON.parse(JSON.stringify(saved)))));
  editor.destroy();
});

test('a toggle block needs schema version 4, also with tables or task owners inside', async () => {
  const { schemaVersionFor, isSchemaVersion } = await import('../src/notes/schema-version.ts');
  const p = id => ({ type: 'paragraph', attrs: { id } });
  const toggle = { type: 'toggle', attrs: { id: '00000000-0000-4000-8000-0000000000a1' }, content: [p('00000000-0000-4000-8000-0000000000a2'), p('00000000-0000-4000-8000-0000000000a3')] };
  assert.equal(schemaVersionFor({ type: 'doc', content: [toggle] }), 4);
  assert.equal(schemaVersionFor({ type: 'doc', content: [{ type: 'taskList', content: [{ type: 'taskItem', attrs: { owner: 'Asha', checked: false }, content: [p('00000000-0000-4000-8000-0000000000a4')] }] }, toggle] }), 4);
  assert.equal(schemaVersionFor({ type: 'doc', content: [{ type: 'table', content: [] }, { type: 'taskList', content: [{ type: 'taskItem', attrs: { owner: 'Asha', checked: false }, content: [] }] }] }), 3);
  assert.ok(isSchemaVersion(4));
  assert.ok(isSchemaVersion(5));
  assert.ok(isSchemaVersion(6)); // version 6: heading levels 4-6 and markdownSource (files contract)
  assert.ok(!isSchemaVersion(7));
});
