import test from 'node:test';
import assert from 'node:assert/strict';
import { noteLinkTarget } from '../src/notes/editor-extensions.ts';

test('internal note links yield the note id; everything else is not one', () => {
  const id = '0a1b2c3d-4e5f-4a6b-8c7d-9e0f1a2b3c4d';
  assert.equal(noteLinkTarget(`#note=${id}`), id);
  assert.equal(noteLinkTarget(`#note=${id.toUpperCase()}`), id);
  for (const bad of [null, undefined, '', '#note=', '#note=abc', `#note=${id}x`, `x#note=${id}`, `https://a.test/#note=${id}`, '#heading'])
    assert.equal(noteLinkTarget(bad), null, String(bad));
});
