import test from 'node:test';
import assert from 'node:assert/strict';
import { importsApi, parseStatus, ImportError } from '../src/imports/api.ts';
import { checkChoice, progressText, summaryText, stateLabel, failureText, UNDO_CONFIRM } from '../src/imports/text.ts';

const id = '33333333-3333-4333-8333-333333333333';
const status = { id, sourceName: 'vault.zip', state: 'running', queued: true, createdAt: '2026-11-24T09:00:00Z', updatedAt: '2026-11-24T09:00:00Z', total: 0, created: 0, converted: 0 };
const done = { ...status, state: 'done', queued: false, total: 4, created: 4, converted: 4, report: { importId: id, reportNoteId: '44444444-4444-4444-8444-444444444444', firstNoteId: '55555555-5555-4555-8555-555555555555', notes: 4, folders: 1, converted: 4, attached: 1, counts: { 'unresolved-link': 2, 'image-not-inline': 1 }, needsReview: 2, skipped: [{ path: 'a', reason: 'tool-folder' }] } };
const reply = (body, code = 200) => async () => Response.json(body, { status: code });

test('status parsing accepts the server shape and rejects anything else', () => {
  assert.equal(parseStatus(status).state, 'running');
  assert.equal(parseStatus(done).report.reportNoteId, '44444444-4444-4444-8444-444444444444');
  assert.equal(parseStatus(done).report.skippedCount, 1);
  assert.equal(parseStatus({ ...status, state: 'weird' }), null);
  assert.equal(parseStatus({ ...status, id: 'nope' }), null);
  assert.equal(parseStatus({ ...status, total: '1' }), null);
  assert.equal(parseStatus(null), null);
});

test('calls use same-origin JSON and keep server error code and message', async () => {
  let seen;
  const api = importsApi(async (url, init) => { seen = { url, init }; return Response.json({ imports: [status] }); });
  assert.equal((await api.list()).length, 1);
  assert.equal(seen.url, '/api/v1/imports');
  assert.equal(seen.init.credentials, 'same-origin');
  await assert.rejects(importsApi(reply({ error: 'This import is still running. Roll it back when it stops.', code: 'busy' }, 409)).rollback(id), (e) => e instanceof ImportError && e.status === 409 && e.code === 'busy' && /still running/.test(e.message));
  await assert.rejects(importsApi(reply({ imports: [{ nope: 1 }] })).list(), /read the server response/);
  await assert.rejects(importsApi(reply('<html>', 502)).status(id), /Something went wrong/);
  assert.equal(await importsApi(reply({ id, state: 'rolled-back', trashed: 5 })).rollback(id), 5);
  let method;
  await importsApi(async (url, init) => { method = [url, init.method, init.body]; return Response.json(status); }).resume(id);
  assert.deepEqual(method, [`/api/v1/imports/${id}/resume`, 'POST', '{}']);
});

function fakeXhr(respond) {
  const x = { headers: {}, upload: {}, open(m, u) { x.method = m; x.url = u; }, setRequestHeader(k, v) { x.headers[k] = v; }, abort() { x.onabort?.(); },
    send(body) { x.body = body; respond(x); } };
  return x;
}

test('upload sends the zip as octet-stream with an encoded file name and reports progress', async () => {
  const progress = [];
  const x = fakeXhr(x => { x.upload.onprogress({ loaded: 5, total: 10, lengthComputable: true }); x.status = 202; x.responseText = JSON.stringify(status); x.onload(); });
  const { done: result } = importsApi(fetch, () => x).upload(id, new Blob(['zip']), 'my vault é.zip', (l, t) => progress.push([l, t]));
  assert.equal((await result).id, id);
  assert.equal(x.method, 'PUT');
  assert.equal(x.url, `/api/v1/imports/${id}`);
  assert.equal(x.headers['Content-Type'], 'application/octet-stream');
  assert.equal(decodeURIComponent(x.headers['X-Filename']), 'my vault é.zip');
  assert.deepEqual(progress, [[5, 10]]);
  assert.equal(x.withCredentials, true);
});

test('upload refusals carry the server reason; transport failures are interruptions; cancel is distinct', async () => {
  const refused = fakeXhr(x => { x.status = 422; x.responseText = JSON.stringify({ error: 'This zip cannot be imported: an absolute path (/etc/x)', code: 'archive_rejected' }); x.onload(); });
  await assert.rejects(importsApi(fetch, () => refused).upload(id, new Blob(['z']), 'a.zip', () => {}).done, (e) => e.status === 422 && e.code === 'archive_rejected' && /absolute path/.test(e.message));
  const broken = fakeXhr(x => x.onerror());
  await assert.rejects(importsApi(fetch, () => broken).upload(id, new Blob(['z']), 'a.zip', () => {}).done, (e) => e.code === 'interrupted');
  const garbage = fakeXhr(x => { x.status = 202; x.responseText = '<html>'; x.onload(); });
  await assert.rejects(importsApi(fetch, () => garbage).upload(id, new Blob(['z']), 'a.zip', () => {}).done, /read the server response/);
  const held = fakeXhr(() => {});
  const up = importsApi(fetch, () => held).upload(id, new Blob(['z']), 'a.zip', () => {});
  up.cancel();
  await assert.rejects(up.done, (e) => e.code === 'cancelled');
});

test('file choice is checked before upload', () => {
  assert.match(checkChoice('notes.tar.gz', 10), /\.zip/);
  assert.match(checkChoice('a.zip', 0), /empty/);
  assert.match(checkChoice('a.zip', 300 * 1024 * 1024), /limit is 200 MiB/);
  assert.equal(checkChoice('Vault.ZIP', 1024), '');
});

test('status text names each step in words', () => {
  assert.equal(progressText(status), 'Waiting for another import to finish.');
  assert.equal(progressText({ ...status, queued: false }), 'Checking the zip…');
  assert.equal(progressText({ ...status, queued: false, total: 40, created: 12 }), 'Creating notes 12 of 40');
  assert.equal(progressText({ ...status, queued: false, total: 40, created: 40, converted: 7 }), 'Filling in notes 7 of 40');
  assert.equal(progressText(parseStatus(done)), '');
  assert.equal(summaryText(parseStatus(done)), 'Imported 4 notes · 2 items need review');
  assert.equal(summaryText(parseStatus({ ...done, report: { ...done.report, notes: 1, counts: {}, needsReview: 0 } })), 'Imported 1 note · nothing needs review');
  assert.deepEqual(['running', 'done', 'failed', 'rolled-back'].map(state => stateLabel({ ...parseStatus(status), queued: false, total: 1, state })), ['Importing', 'Done', 'Stopped', 'Undone']);
  assert.match(failureText('upload_missing', ''), /zip was removed/);
  assert.match(failureText('interrupted', ''), /will not create a duplicate/);
  assert.match(UNDO_CONFIRM(41), /Move 41 notes from this import to Trash/);
});
