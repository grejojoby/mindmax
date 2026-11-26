import test from 'node:test';
import assert from 'node:assert/strict';
import { ask, answerParts, AskError } from '../src/answers/api.ts';

const c1 = { id: 'S1', noteId: 'n1', title: 'Plan', chunkIndex: 0, text: 'Plan\nShip Friday.' };

test('citation markers become references; unknown markers stay as text', () => {
  const parts = answerParts('Ships Friday [S1]. Also [S9].', [c1]);
  assert.deepEqual(parts.map(p => 'cite' in p ? p.cite.id : p.text), ['Ships Friday ', 'S1', '. Also [S9].']);
});

test('ask posts the question and sources; errors carry the server message', async () => {
  let body;
  const ok = await ask('When?', [{ noteId: 'n1' }], undefined, async (_u, init) => { body = JSON.parse(init.body); return new Response(JSON.stringify({ answer: 'Friday [S1].', insufficient: false, citations: [c1], passages: [c1], model: 'm' }), { status: 200 }); });
  assert.equal(ok.citations[0].noteId, 'n1');
  assert.deepEqual(body, { question: 'When?', sources: [{ noteId: 'n1' }] });
  await assert.rejects(ask('x', [{ noteId: 'n1' }], undefined, async () => new Response(JSON.stringify({ code: 'consent_required', error: 'Ask AI is off.' }), { status: 409 })),
    e => e instanceof AskError && e.code === 'consent_required' && e.message === 'Ask AI is off.');
});
