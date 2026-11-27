import test from 'node:test';
import assert from 'node:assert/strict';
import { shareToken, shareURL, linkApi, sharesApi, LINK_HEADER, ShareError } from '../src/sharing/api.ts';

const token = 'A'.repeat(21) + '_' + 'b'.repeat(20) + '-';

test('a link token is read only from #share=<43 url-safe characters>', () => {
  assert.equal(shareToken('#share=' + token), token);
  assert.equal(shareToken('#share=short'), null);
  assert.equal(shareToken('#note=' + token), null);
  assert.equal(shareToken(''), null);
  assert.equal(shareURL('https://notes.example', token), 'https://notes.example/#share=' + token);
});

test('link reads send the secret in a header, never the URL, and no cookies', async () => {
  const seen = [];
  const api = linkApi(token, async (url, init) => { seen.push({ url, init }); return new Response(JSON.stringify({ rootId: 'r', title: 't', ownerName: 'o', includeChildren: false }), { status: 200 }); });
  await api.info();
  assert.equal(seen[0].url.includes(token), false);
  assert.equal(seen[0].init.headers[LINK_HEADER], token);
  const files = [];
  const f = linkApi(token, async (url, init) => { files.push(init); return new Response('x', { status: 200 }); });
  await f.file('id');
  assert.equal(files[0].credentials, 'omit');
});

test('share mutations send the request header and surface server errors', async () => {
  let init;
  const api = sharesApi(async (_url, i) => { init = i; return new Response(JSON.stringify({ code: 'not_found', error: 'That person was not found.' }), { status: 404 }); });
  await assert.rejects(api.shareWith('n', 'p', true), e => e instanceof ShareError && e.status === 404 && e.message === 'That person was not found.');
  assert.equal(init.headers['X-Mindmax-Request'], '1');
  assert.match(init.body, /"includeChildren":true/);
});

import { nextSave } from '../src/sharing/api.ts';
test('edit shares: a save keeps its identifier until answered and carries a 409 copy (L3)', async () => {
  const doc = { type: 'doc', content: [{ type: 'paragraph', attrs: { id: 'p' }, content: [{ type: 'text', text: 'hi' }] }] };
  let n = 0; const id = () => `m${++n}`;
  const first = nextSave(null, 3, 'Plan', doc, id);
  assert.deepEqual(first, { mutationId: 'm1', expectedRevision: 3, title: 'Plan', schemaVersion: 1, content: doc });
  assert.equal(nextSave(first, 3, 'Plan', structuredClone(doc), id), first, 'a retry of the same content replays the same identifier');
  assert.equal(nextSave(first, 3, 'Plan 2', doc, id).mutationId, 'm2', 'new content gets a new identifier');
  assert.equal(nextSave(first, 4, 'Plan', doc, id).mutationId, 'm3', 'a new base revision gets a new identifier');

  const calls = [];
  const server = { id: 'n1', title: 'Plan', revision: 5, updatedAt: '2026-11-27T00:00:00Z', schemaVersion: 1, content: doc };
  const fake = async (url, init) => { calls.push([url, init]); return new Response(JSON.stringify({ error: 'This note changed while you were editing.', code: 'conflict', note: server }), { status: 409 }); };
  await assert.rejects(sharesApi(fake).save('s1', 'n1', first), e => e instanceof ShareError && e.status === 409 && e.code === 'conflict' && e.note.revision === 5);
  assert.equal(calls[0][0], '/api/v1/shared/s1/notes/n1');
  assert.equal(calls[0][1].method, 'POST');
  assert.deepEqual(JSON.parse(calls[0][1].body), first);
  const shareCalls = [];
  const ok = async (url, init) => { shareCalls.push(JSON.parse(init.body)); return new Response(JSON.stringify({ share: { id: 's', canEdit: true } }), { status: 201 }); };
  await sharesApi(ok).shareWith('n1', 'u1', true, true);
  await sharesApi(ok).shareWith('n1', 'u1', false);
  assert.deepEqual(shareCalls, [{ noteId: 'n1', recipientId: 'u1', includeChildren: true, canEdit: true }, { noteId: 'n1', recipientId: 'u1', includeChildren: false, canEdit: false }]);
});
