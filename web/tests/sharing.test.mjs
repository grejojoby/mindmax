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
