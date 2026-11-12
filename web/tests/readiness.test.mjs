import assert from 'node:assert/strict';
import test from 'node:test';
import { checkReadiness } from '../src/readiness.ts';

const signal = () => new AbortController().signal;

test('accepts only a successful ready response from the same origin', async () => {
  let requested;
  const result = await checkReadiness(signal(), async (url, options) => {
    requested = { url, options };
    return Response.json({ status: 'ready' });
  });
  assert.equal(result, true);
  assert.equal(requested.url, '/readyz');
  assert.equal(requested.options.cache, 'no-store');
  assert.ok(requested.options.signal instanceof AbortSignal);
});

test('reports unavailable for HTTP errors, unexpected bodies, and network failure', async () => {
  const responses = [
    () => Response.json({ status: 'ready' }, { status: 503 }),
    () => Response.json({ status: 'ready' }, { status: 201 }),
    () => Response.json({ status: 'unavailable' }),
    () => Response.json(null),
    () => new Response('<html>Not the readiness endpoint</html>'),
    () => { throw new TypeError('Network request failed'); },
  ];
  for (const response of responses) {
    assert.equal(await checkReadiness(signal(), async () => response()), false);
  }
});

test('bounds a stalled connection and cancels its request', async () => {
  let aborted = false;
  const result = await checkReadiness(signal(), async (_url, { signal }) => {
    return new Promise((_resolve, reject) => {
      signal.addEventListener('abort', () => {
        aborted = true;
        reject(signal.reason);
      }, { once: true });
    });
  }, 20);
  assert.equal(result, false);
  assert.equal(aborted, true);
});

test('allows the caller to cancel a connection check', async () => {
  const controller = new AbortController();
  const result = checkReadiness(controller.signal, async (_url, { signal }) => {
    return new Promise((_resolve, reject) => {
      signal.addEventListener('abort', () => reject(signal.reason), { once: true });
    });
  });
  controller.abort();
  assert.equal(await result, false);
});
