import test from 'node:test';
import assert from 'node:assert/strict';
import { segments, words, searchCached, search, SearchError } from '../src/search/api.ts';

test('snippets split on match markers into text only', () => {
  assert.deepEqual(segments('a \u0002budget\u0003 <b>x</b> \u0002चर्चा\u0003'), [
    { text: 'a ', hit: false }, { text: 'budget', hit: true }, { text: ' <b>x</b> ', hit: false }, { text: 'चर्चा', hit: true }]);
});

test('words match the server: letters, Devanagari marks and digits', () => {
  assert.deepEqual(words('Budget & !:* बैठक में 2026'), ['budget', 'बैठक', 'में', '2026']);
});

const rec = (id, title, text, updatedAt = '2026-01-01') => ({ note: { id, title, updatedAt, content: { type: 'doc', content: [{ type: 'paragraph', content: [{ type: 'text', text }] }] } } });

test('offline search matches word prefixes in title and text, title first', () => {
  const records = [rec('1', 'Notes', 'The marketing budget was set.'), rec('2', 'Budget', 'Numbers'), rec('3', 'कल की बैठक', 'बजट पर चर्चा')];
  assert.deepEqual(searchCached(records, 'budg').map(r => r.noteId), ['2', '1']);
  assert.deepEqual(searchCached(records, 'बैठ').map(r => r.noteId), ['3']);
  assert.deepEqual(searchCached(records, 'market budget').map(r => r.noteId), ['1']);
  assert.equal(searchCached(records, 'nothing').length, 0);
  assert.match(searchCached(records, 'marketing')[0].snippet, /\u0002marketing\u0003/);
});

test('a failed request reports a message', async () => {
  await assert.rejects(search('x', undefined, async () => new Response(JSON.stringify({ error: 'Search is unavailable. Try again.' }), { status: 503 })), e => e instanceof SearchError && e.status === 503);
});
