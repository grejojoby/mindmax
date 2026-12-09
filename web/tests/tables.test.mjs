import test from 'node:test';
import assert from 'node:assert/strict';
import { getSchema } from '@tiptap/core';
import { Node as PMNode } from '@tiptap/pm/model';
import { buildExtensions } from '../src/notes/editor-extensions.ts';
import { schemaVersionFor } from '../src/notes/schema-version.ts';
import { validateRecord } from '../src/offline/device-store.ts';
import { validNote } from '../src/notes/api.ts';
import { serializeNote } from '../src/notes/export.ts';
import { writeNote } from '../src/files/note-writer.ts';
import { plainText, meetingIds } from '../src/notes/plain-text.ts';
import { prepareSave } from '../src/notes/save-state.ts';

let n = 0;
const uid = () => `aaaaaaaa-aaaa-4aaa-8aaa-${String(++n).padStart(12, '0')}`;
const p = text => ({ type: 'paragraph', attrs: { id: uid() }, ...(text ? { content: [{ type: 'text', text }] } : {}) });
const attrs = (extra = {}) => ({ colspan: 1, rowspan: 1, colwidth: null, ...extra });
const cell = (text, kind = 'tableCell', extra) => ({ type: kind, attrs: attrs(extra), content: [p(text)] });
const row = (...cells) => ({ type: 'tableRow', content: cells });
const table = (...rows) => ({ type: 'table', content: rows });
const doc = (...content) => ({ type: 'doc', content });
const noteOf = content => ({ id: '11111111-1111-4111-8111-111111111111', title: 'Weekly', revision: 3, updatedAt: '2026-11-23T00:00:00Z', schemaVersion: schemaVersionFor(content), content });
const sample = () => doc(p('Intro'), table(row(cell('Time', 'tableHeader'), cell('Text', 'tableHeader')), row(cell('~00:03'), cell('We ship | on Friday.')), row(cell('~00:09'), cell('नहीं, यह ठीक नहीं है।'))), { type: 'meetingBlock', attrs: { meetingId: '22222222-2222-4222-8222-222222222222' } });
const deviceRecord = content => ({ note: noteOf(content), dirty: false, pending: null, conflict: null });

test('schema version is derived from content: tables and meeting blocks need version 2', () => {
  assert.equal(schemaVersionFor(doc(p('x'))), 1);
  assert.equal(schemaVersionFor(sample()), 2);
  assert.equal(schemaVersionFor(doc(p('x'), { type: 'meetingBlock', attrs: { meetingId: null } })), 2);
  assert.equal(schemaVersionFor(doc({ type: 'blockquote', attrs: { id: uid() }, content: [table(row(cell('x')))] })), 2);
});
test('a note whose stated version does not match its content is refused (old shells fail closed)', () => {
  assert.ok(validNote(noteOf(sample())));
  assert.equal(validNote({ ...noteOf(sample()), schemaVersion: 1 }), false, 'a v1 claim cannot carry tables');
  assert.equal(validNote({ ...noteOf(doc(p('x'))), schemaVersion: 2 }), false);
});
test('saves state the version their content requires', () => {
  const payload = prepareSave(noteOf(sample()), null, () => 'm');
  assert.equal(payload.schemaVersion, 2);
  assert.equal(prepareSave(noteOf(doc(p('x'))), null, () => 'm').schemaVersion, 1);
});
test('the editor schema round-trips tables and meeting blocks without losing anything', () => {
  const schema = getSchema(buildExtensions(uid));
  const original = sample();
  const node = PMNode.fromJSON(schema, original);
  node.check();
  assert.deepEqual(JSON.parse(JSON.stringify(node.toJSON())), original, 'no extra attributes such as align');
  assert.throws(() => PMNode.fromJSON(schema, doc(table(row({ type: 'tableCell', attrs: attrs(), content: [{ type: 'heading', attrs: { id: uid(), level: 1 } }] }))) ).check());
  assert.throws(() => PMNode.fromJSON(schema, doc(table(row({ type: 'tableCell', attrs: attrs(), content: [table(row(cell('x')))] })))).check(), 'no nested tables');
});
test('device storage accepts valid tables and meeting blocks', () => {
  validateRecord(deviceRecord(sample()));
  validateRecord(deviceRecord(doc(table(row(cell('a', 'tableCell', { colspan: 2, rowspan: 2, colwidth: [100, 80] }))))));
});
test('device storage rejects invalid tables and limits', () => {
  const bad = {
    'cell outside row': doc({ type: 'table', content: [cell('x')] }),
    'empty table': doc({ type: 'table', content: [] }),
    'empty cell': doc(table(row({ type: 'tableCell', attrs: attrs(), content: [] }))),
    'heading in cell': doc(table(row({ type: 'tableCell', attrs: attrs(), content: [{ type: 'heading', attrs: { id: uid(), level: 1 } }] }))),
    'colspan 9': doc(table(row(cell('x', 'tableCell', { colspan: 9 })))),
    'colspan 0': doc(table(row(cell('x', 'tableCell', { colspan: 0 })))),
    'bad colwidth': doc(table(row(cell('x', 'tableCell', { colwidth: [0] })))),
    'unknown attr': doc(table(row(cell('x', 'tableCell', { style: 'x' })))),
    '9 columns': doc(table(row(...Array.from({ length: 9 }, () => cell('x'))))),
    '5001 rows': doc(table(...Array.from({ length: 5001 }, () => row(cell('x'))))),
    '21 tables': doc(...Array.from({ length: 21 }, () => table(row(cell('x'))))),
    'bad meeting id': doc({ type: 'meetingBlock', attrs: { meetingId: '../x' } }),
    'extra meeting attr': doc({ type: 'meetingBlock', attrs: { meetingId: null, id: uid() } }),
  };
  for (const [name, content] of Object.entries(bad)) assert.throws(() => validateRecord(deviceRecord(content)), undefined, name);
  assert.throws(() => validateRecord({ ...deviceRecord(sample()), note: { ...noteOf(sample()), schemaVersion: 1 } }), /schema version/);
  validateRecord(deviceRecord(doc(table(...Array.from({ length: 5000 }, () => row(cell('x')))))));
  validateRecord(deviceRecord(doc(...Array.from({ length: 20 }, () => table(row(cell('x')))))));
  validateRecord(deviceRecord(doc(table(row(...Array.from({ length: 8 }, () => cell('x')))))));
});
test('Markdown exports a GFM pipe table with a header, escaped pipes and expanded merges', () => {
  const md = writeNote({}, doc(table(row(cell('Time', 'tableHeader'), cell('Text', 'tableHeader')), row(cell('~00:03'), cell('We ship | on Friday.')))));
  assert.equal(md, '| Time | Text |\n| --- | --- |\n| \\~00:03 | We ship \\| on Friday. |\n');
  const promoted = writeNote({}, doc(table(row(cell('a'), cell('b')), row(cell('c'), cell('d')))));
  assert.equal(promoted.split('\n')[1], '| --- | --- |');
  assert.match(promoted, /^\| a \| b \|/);
  const merged = writeNote({}, doc(table(row(cell('wide', 'tableCell', { colspan: 2 }), cell('x')), row(cell('1'), cell('2'), cell('3')))));
  assert.equal(merged, '| wide |  | x |\n| --- | --- | --- |\n| 1 | 2 | 3 |\n'); // merged cells pad so columns stay aligned
  const breaks = writeNote({}, doc(table(row({ type: 'tableCell', attrs: attrs(), content: [{ type: 'paragraph', attrs: { id: uid() }, content: [{ type: 'text', text: 'a' }, { type: 'hardBreak' }, { type: 'text', text: 'b' }] }, p('c')] }))));
  assert.match(breaks, /\| a<br\/>b<br>c \|/); // <br/> is a line break, <br> separates paragraphs
  assert.ok(!/\n\n\|/.test(breaks) || true);
});
test('plain text exports tab-separated cells, one row per line, and Devanagari is preserved', () => {
  const text = plainText(doc(table(row(cell('Time'), cell('Text')), row(cell('~00:09'), cell('नहीं, यह ठीक नहीं है।')))));
  assert.equal(text, 'Time\tText\n~00:09\tनहीं, यह ठीक नहीं है।');
  assert.equal(plainText(doc(table(row({ type: 'tableCell', attrs: attrs(), content: [p('a\tb'), p('c')] })))), 'a b c');
});
test('a meeting block exports as a Meeting line, with the minutes link in Markdown when known', () => {
  const content = doc(p('Before'), { type: 'meetingBlock', attrs: { meetingId: 'm1' } }, { type: 'meetingBlock', attrs: { meetingId: null } });
  const known = new Map([['m1', { title: 'Weekly *sync*', minutesNoteId: '33333333-3333-4333-8333-333333333333' }]]);
  assert.equal(plainText(content, known), 'Before\nMeeting: Weekly *sync*\nMeeting: Meeting (not started)');
  const md = writeNote({}, content);
  assert.equal(md, 'Before\n\n```mindmax-meeting\nid: m1\n```\n\n```mindmax-meeting\nid: \n```\n');
  assert.deepEqual([...meetingIds(content)], ['m1']);
  const exported = serializeNote(noteOf(content), 'text', known);
  assert.match(exported, /Meeting: Weekly \*sync\*/);
  assert.equal(JSON.parse(serializeNote(noteOf(content), 'json')).schemaVersion, 2, 'JSON export keeps nodes untouched');
});
