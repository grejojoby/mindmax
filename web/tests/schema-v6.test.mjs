import assert from 'node:assert/strict';
import test from 'node:test';
import { schemaVersionFor } from '../src/notes/schema-version.ts';
import { validateRecord } from '../src/offline/device-store.ts';
import { getSchema } from '@tiptap/core';
import { Node as PMNode } from '@tiptap/pm/model';
import { buildExtensions } from '../src/notes/editor-extensions.ts';
import { writeNote } from '../src/files/note-writer.ts';

// Note schema version 6 (files contract section 11): heading levels 4-6 and the markdownSource block.
const id = n => `00000000-0000-4000-8000-${String(n).padStart(12, '0')}`;
const doc = (...content) => ({ type: 'doc', content });
const heading = level => ({ type: 'heading', attrs: { id: id(1), level }, content: [{ type: 'text', text: 'H' }] });
const source = (...content) => ({ type: 'markdownSource', attrs: { id: id(2) }, content });
const record = content => ({ note: { id: id(99), title: 'T', revision: 1, updatedAt: '2026-12-07T00:00:00.000Z', schemaVersion: schemaVersionFor(content), content }, dirty: false, pending: null, conflict: null });

test('heading levels 4-6 and source blocks need version 6; callouts stay 5', () => {
  assert.equal(schemaVersionFor(doc(heading(3))), 1);
  assert.equal(schemaVersionFor(doc(heading(4))), 6);
  assert.equal(schemaVersionFor(doc(source({ type: 'text', text: '[^1]: kept' }))), 6);
  assert.equal(schemaVersionFor(doc({ type: 'callout', attrs: { id: id(3), kind: 'note' }, content: [{ type: 'paragraph', attrs: { id: id(4) } }] }, heading(6))), 6);
  assert.equal(schemaVersionFor(doc({ type: 'callout', attrs: { id: id(3), kind: 'note' }, content: [{ type: 'paragraph', attrs: { id: id(4) } }] })), 5);
});

test('the device store accepts version 6 content and rejects what the server rejects', () => {
  validateRecord(record(doc(heading(6))));
  validateRecord(record(doc(source({ type: 'text', text: '<div>kept</div>' }))));
  validateRecord(record(doc(source())));
  for (const bad of [
    doc(heading(7)),
    doc(source({ type: 'text', text: 'x', marks: [{ type: 'bold' }] })),
    doc(source({ type: 'hardBreak' })),
    doc(source({ type: 'paragraph', attrs: { id: id(5) } })),
    doc({ type: 'callout', attrs: { id: id(3), kind: 'note' }, content: [{ type: 'paragraph', attrs: { id: id(4) } }, source()] }),
  ]) assert.throws(() => validateRecord(record(bad)));
});

test('the editor keeps heading levels 4-6 and source blocks exactly, and refuses marks in source', () => {
  const schema = getSchema(buildExtensions(() => id(50)));
  const original = doc(heading(4), heading(6), source({ type: 'text', text: '<div>\n  kept  \n</div>' }));
  const node = PMNode.fromJSON(schema, original);
  node.check();
  assert.deepEqual(JSON.parse(JSON.stringify(node.toJSON())), original);
  PMNode.fromJSON(schema, doc(source())).check();
  assert.throws(() => PMNode.fromJSON(schema, doc(source({ type: 'text', text: 'x', marks: [{ type: 'bold' }] }))).check());
});

test('today\'s export writes headings 4-6 at their level', () => {
  assert.match(writeNote({}, doc(heading(5))), /^##### H/);
});
