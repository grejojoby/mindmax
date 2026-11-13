import assert from 'node:assert/strict';
import test from 'node:test';
import { requestSession, logout } from '../src/session.ts';

const initial = { setupRequired: true, user: null, workspace: null };
test('reads initial session without assuming setup after a failure', async () => {
  assert.deepEqual(await requestSession('/api/v1/session', undefined, async () => Response.json(initial)), initial);
  await assert.rejects(requestSession('/api/v1/session', undefined, async () => { throw new TypeError('offline'); }));
  await assert.rejects(requestSession('/api/v1/session', undefined, async () => Response.json({ setupRequired: true })));
});
test('posts setup data with same-origin credentials and preserves server errors', async () => {
  const fields = { name: 'Asha', email: 'a@example.com', password: 'long enough password', workspaceName: 'Work' };
  let options;
  await assert.rejects(requestSession('/api/v1/setup', fields, async (_url, value) => { options = value; return Response.json({ error: 'Mindmax is already set up.' }, { status: 409 }); }), /already set up/);
  assert.equal(options.credentials, 'same-origin');
  assert.equal(options.headers['X-Mindmax-Request'], '1');
  assert.deepEqual(JSON.parse(options.body), fields);
  assert.deepEqual(Object.keys(JSON.parse(options.body)).sort(), ['email', 'name', 'password', 'workspaceName']);
});
test('signs out with a protected same-origin request', async () => {
  await logout(async (url, options) => { assert.equal(url, '/api/v1/logout'); assert.equal(options.body, '{}'); assert.equal(options.headers['X-Mindmax-Request'], '1'); return Response.json({ ok: true }); });
  await assert.rejects(logout(async () => new Response('', { status: 503 })));
});

test('rejects unexpected success statuses and malformed signed-in state', async () => {
  const signedIn = { setupRequired: false, user: { id: 'u', name: 'A', email: 'a@b.test' }, workspace: { id: 'w', name: 'W' } };
  await assert.rejects(requestSession('/api/v1/login', {}, async () => Response.json(signedIn, { status: 201 })));
  await assert.rejects(requestSession('/api/v1/session', undefined, async () => Response.json({ ...signedIn, user: { ...signedIn.user, id: '' } })));
  await assert.rejects(requestSession('/api/v1/setup', {}, async () => Response.json(initial, { status: 201 })));
  assert.deepEqual(await requestSession('/api/v1/login', {}, async () => Response.json(signedIn)), signedIn);
});
test('bounds stalled requests and allows caller cancellation', async () => {
  const stalled = async (_url, { signal }) => new Promise((_resolve, reject) => signal.addEventListener('abort', () => reject(signal.reason), { once: true }));
  await assert.rejects(requestSession('/api/v1/session', undefined, stalled, undefined, 10));
  const controller = new AbortController();
  const pending = requestSession('/api/v1/session', undefined, stalled, controller.signal);
  controller.abort();
  await assert.rejects(pending);
});

test('times out while reading a stalled response body', async () => {
  const stalledBody = async (_url, { signal }) => ({ status: 200, json: () => new Promise((_resolve, reject) => signal.addEventListener('abort', () => reject(signal.reason), { once: true })) });
  await assert.rejects(requestSession('/api/v1/session', undefined, stalledBody, undefined, 10));
  await assert.rejects(logout(stalledBody, 10));
});
test('rejects malformed logout success responses', async () => {
  await assert.rejects(logout(async () => Response.json({ ok: false })));
  await assert.rejects(logout(async () => new Response('invalid', { status: 200 })));
});
