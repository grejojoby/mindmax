import test from 'node:test';
import assert from 'node:assert/strict';
import { readFileSync } from 'node:fs';
import { fileName, nameKey, unique } from '../src/files/names.ts';

// The same file is checked by the Go package (internal/filenames TestSharedFixture).
const fixture = JSON.parse(readFileSync(new URL('../../internal/filenames/testdata/names.json', import.meta.url), 'utf8'));

test('file names match the shared fixture', () => {
  assert.ok(fixture.names.length >= 30);
  for (const c of fixture.names) {
    assert.deepEqual(fileName(c.title), { name: c.name, needsTitle: c.needsTitle }, JSON.stringify(c.title));
  }
});

test('unique names match the shared fixture', () => {
  for (const c of fixture.unique) {
    assert.equal(unique(c.name, c.siblings), c.want, JSON.stringify(c));
  }
});

test('name keys ignore case and normalisation', () => {
  assert.equal(nameKey('Plan'), nameKey('plan'));
  assert.equal(nameKey('café'), nameKey('café'));
});
