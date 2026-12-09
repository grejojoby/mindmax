import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync, readdirSync } from 'node:fs';
import { schemaVersionFor } from '../src/notes/schema-version.ts';
import { validateRecord } from '../src/offline/device-store.ts';
import { validNote } from '../src/notes/api.ts';
import { writeNote } from '../src/files/note-writer.ts';
import { plainText } from '../src/notes/plain-text.ts';

// The same files are validated by the Go server (internal/notes TestSharedCalloutDecisionFixtures).
const dir = new URL('../../internal/notes/testdata/', import.meta.url);
const names = readdirSync(dir).filter(n => /^(callout|decision)-.*\.json$/.test(n));
const fixture = name => JSON.parse(readFileSync(new URL(name, dir), 'utf8'));
const record = content => ({ note: { id: '11111111-1111-4111-8111-111111111111', title: 'N', revision: 3, updatedAt: '2026-12-04T00:00:00Z', schemaVersion: 5, content }, dirty: false, pending: null, conflict: null });

test('valid callout and decision fixtures are version 5 and accepted; invalid ones are refused', () => {
  assert.ok(names.length >= 10);
  for (const name of names) {
    const content = fixture(name);
    if (name.includes('-invalid')) {
      assert.throws(() => validateRecord(record(content)), undefined, name);
    } else {
      assert.equal(schemaVersionFor(content), 5, name);
      assert.equal(validNote(record(content).note), true, name);
      assert.doesNotThrow(() => validateRecord(record(content)), name);
      assert.throws(() => validateRecord({ ...record(content), note: { ...record(content).note, schemaVersion: 4 } }), undefined, name);
    }
  }
});

test('version 5 wins over earlier features wherever the block sits', () => {
  const p = id => ({ type: 'paragraph', attrs: { id } });
  const callout = { type: 'callout', attrs: { id: '00000000-0000-4000-8000-0000000000b1', kind: 'tip' }, content: [p('00000000-0000-4000-8000-0000000000b2')] };
  const toggle = { type: 'toggle', attrs: { id: '00000000-0000-4000-8000-0000000000b3' }, content: [p('00000000-0000-4000-8000-0000000000b4')] };
  assert.equal(schemaVersionFor({ type: 'doc', content: [callout, toggle] }), 5);
  assert.equal(schemaVersionFor({ type: 'doc', content: [toggle, callout] }), 5);
  assert.equal(schemaVersionFor({ type: 'doc', content: [toggle] }), 4);
});

test('exports write admonitions and decision lines', () => {
  const doc = fixture('callout-valid.json');
  const md = writeNote({}, doc);
  assert.match(md, /^> \[!NOTE\]\n> Only the payments worker is affected\./);
  assert.match(md, /> \[!WARNING\]/);
  assert.match(md, /> \[!CAUTION\]/);
  const decision = writeNote({}, fixture('decision-valid.json'));
  assert.match(decision, /^> \[!CONDITIONAL\] 2026-12-03\n> Ship the retry change/);
  assert.match(decision, /\[condition:: The load test passes\.\]/);
  assert.match(decision, /\[replaces:: Retry only on 503\.\]/);
  assert.match(plainText(doc), /^Note: Only the payments worker is affected\./);
  assert.match(plainText(fixture('decision-valid.json')), /^Conditional decision \(2026-12-03\): Ship the retry change\nOn condition: /);
});
