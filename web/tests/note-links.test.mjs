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

test('[[ and @ open the note link picker; emails do not', async () => {
  const { matchLinkTrigger, noteHref, linkText } = await import('../src/notes/note-links.ts');
  assert.deepEqual(matchLinkTrigger('See [[Laun'), { offset: 4, query: 'Laun' });
  assert.deepEqual(matchLinkTrigger('[['), { offset: 0, query: '' });
  assert.deepEqual(matchLinkTrigger('Ask @asha'), { offset: 4, query: 'asha' });
  assert.deepEqual(matchLinkTrigger('@'), { offset: 0, query: '' });
  assert.equal(matchLinkTrigger('mail me at asha@example'), null);
  assert.equal(matchLinkTrigger('[[done]] after'), null);
  assert.equal(matchLinkTrigger('@two words'), null);
  assert.equal(noteHref('ABCDEF00-0000-4000-8000-000000000001'), '#note=abcdef00-0000-4000-8000-000000000001');
  assert.equal(linkText('  '), 'Untitled');
});

test('a full address of this server is a note link too', async () => {
  const { noteLinkTarget } = await import('../src/notes/editor-extensions.ts');
  const id = '0a0a0a0a-0000-4000-8000-000000000001';
  assert.equal(noteLinkTarget(`#note=${id}`, 'https://notes.example'), id);
  assert.equal(noteLinkTarget(`https://notes.example/#note=${id.toUpperCase()}`, 'https://notes.example'), id);
  assert.equal(noteLinkTarget(`https://elsewhere.example/#note=${id}`, 'https://notes.example'), null);
  assert.equal(noteLinkTarget('https://notes.example/#note=nope', 'https://notes.example'), null);
});
