import test from 'node:test';
import assert from 'node:assert/strict';
import { EMOJI, searchEmoji, rememberIcon, readRecentIcons, emojiName } from '../src/icons/emoji.ts';
import { validItem } from '../src/notes/navigation-api.ts';

test('every curated emoji has a name and fits the server limit', () => {
  const all = EMOJI.flatMap(g => g.items);
  assert.ok(all.length > 80);
  for (const x of all) {
    assert.ok(x.n.length > 0);
    assert.ok(new TextEncoder().encode(x.e).length <= 64 && [...x.e].length <= 16 && !/\s/.test(x.e), x.e);
  }
  assert.equal(new Set(all.map(x => x.e)).size, all.length, 'no duplicates');
});

test('search matches word prefixes of names', () => {
  assert.ok(searchEmoji('note').some(x => x.e === '📓'));
  assert.ok(searchEmoji('chart up').some(x => x.e === '📈'));
  assert.deepEqual(searchEmoji(''), []);
  assert.equal(emojiName('📓'), 'notebook');
});

test('recent icons: newest first, no repeats, at most 12, safe with bad storage', () => {
  let r = [];
  for (const e of ['a', 'b', 'a', ...'cdefghijkl']) r = rememberIcon(r, e);
  assert.equal(r.length, 12);
  assert.equal(r[0], 'l');
  assert.equal(r.filter(x => x === 'a').length, 1);
  assert.equal(rememberIcon(r, 'z').length, 12, 'the oldest drops off');
  assert.deepEqual(readRecentIcons({ getItem: () => '{' }, 'k'), []);
  assert.deepEqual(readRecentIcons({ getItem: () => '["📓",3]' }, 'k'), ['📓']);
});

test('navigation items may carry an icon string or null', () => {
  const item = { id: '00000000-0000-4000-8000-000000000001', title: 'N', revision: 1, updatedAt: '2026-11-27T00:00:00Z', parentId: null, favorite: false };
  assert.ok(validItem({ ...item, icon: '📓' }));
  assert.ok(validItem({ ...item, icon: null }));
  assert.ok(!validItem({ ...item, icon: 5 }));
});
