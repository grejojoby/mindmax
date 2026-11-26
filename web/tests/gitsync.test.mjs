import test from 'node:test';
import assert from 'node:assert/strict';
import { gitSyncApi, reportText, GitSyncError } from '../src/gitsync/api.ts';

test('reportText describes pushes and no-change runs', () => {
  assert.equal(reportText({ notes: 3, files: 1, committed: false }), 'No changes: 3 notes and 1 files already up to date.');
  assert.equal(reportText({ notes: 3, files: 0, committed: true, commit: 'abcdef1234', added: 2, deleted: 1, modified: 0, renamed: 0 }), 'Pushed abcdef1: 2 added, 1 removed (3 notes, 0 files).');
  assert.equal(reportText(null), '');
});

test('errors carry the server message and code; the token is only ever sent', async () => {
  let sent;
  const api = gitSyncApi(async (path, init) => {
    sent = init.body;
    return new Response(JSON.stringify({ code: 'invalid', error: 'That branch name is not valid.' }), { status: 422 });
  });
  await assert.rejects(api.save({ repoUrl: 'https://x/y', branch: '..', directory: 'm', username: '', token: 't0k', intervalMinutes: 60, paused: false, acknowledged: true }),
    e => e instanceof GitSyncError && e.code === 'invalid' && e.message === 'That branch name is not valid.');
  assert.match(sent, /"token":"t0k"/);
  const ok = gitSyncApi(async () => new Response(JSON.stringify({ connected: true, canStoreToken: true, config: { repoUrl: 'https://x/y', hasToken: true } }), { status: 200 }));
  const s = await ok.get();
  assert.equal(s.connected, true);
  assert.equal(JSON.stringify(s).includes('t0k'), false);
});
