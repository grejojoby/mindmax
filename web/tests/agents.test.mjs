import test from 'node:test';
import assert from 'node:assert/strict';
import { diffLines, stepText } from '../src/agents/diff.ts';
import { agentsApi, validProposal, validRun, AgentError } from '../src/agents/api.ts';

test('line diff keeps common lines and marks removals and additions in order', () => {
  const d = diffLines(['# Plan', 'Launch on Friday.', 'Budget is fixed.'], ['# Plan', 'Launch on Monday.', 'Budget is fixed.', 'Owner: Asha']);
  assert.deepEqual(d.map(l => `${l.kind}:${l.text}`), ['same:# Plan', 'removed:Launch on Friday.', 'added:Launch on Monday.', 'same:Budget is fixed.', 'added:Owner: Asha']);
  assert.deepEqual(diffLines([], ['a']), [{ kind: 'added', text: 'a' }]);
  assert.deepEqual(diffLines(['a'], []), [{ kind: 'removed', text: 'a' }]);
});

test('steps read as plain sentences and unsupported tools say they were refused', () => {
  assert.equal(stepText({ tool: 'search_notes', detail: 'budget', result: '4 found' }), 'Searched notes for "budget" (4 found)');
  assert.equal(stepText({ tool: 'read_note', detail: 'Weekly sync', result: 'read' }), 'Read "Weekly sync"');
  assert.match(stepText({ tool: 'unsupported', detail: 'delete_everything', result: 'rejected' }), /refused/);
});

const op = { id: 'op1', kind: 'edit', noteId: 'n', title: 'Plan', parentId: null, before: ['a'], after: ['b'] };
const proposal = { id: 'p1', request: 'r', summary: 's', operations: [op], state: 'pending', createdAt: '2026-11-26T09:00:00Z', expiresAt: '2026-12-03T09:00:00Z', appliedAt: null, canUndo: false };
const run = { id: 'r1', request: 'r', contextNoteId: null, state: 'done', steps: [{ tool: 'finish', result: '1 changes proposed' }], modelCalls: 2, toolCalls: 3, proposalId: 'p1', createdAt: '2026-11-26T09:00:00Z', finishedAt: null };

test('responses are validated before use', () => {
  assert.ok(validProposal(proposal));
  assert.ok(validRun(run));
  assert.equal(validProposal({ ...proposal, state: 'weird' }), false);
  assert.equal(validProposal({ ...proposal, operations: [{ ...op, kind: 'delete' }] }), false);
  assert.equal(validProposal({ ...proposal, operations: [{ ...op, before: [1] }] }), false);
  assert.equal(validRun({ ...run, steps: [{}] }), false);
});

test('apply sends every decision and a stale refusal carries the stale changes', async () => {
  const sent = [];
  const api = agentsApi(async (path, init = {}) => {
    sent.push({ path, method: init.method ?? 'GET', body: init.body });
    if (path.endsWith('/apply')) throw new AgentError('Some notes changed', 409, 'stale', ['op1']);
    return { proposal };
  });
  await assert.rejects(api.apply('p1', { op1: true }), e => e instanceof AgentError && e.code === 'stale' && e.stale[0] === 'op1');
  assert.deepEqual(sent[0], { path: '/api/v1/agents/proposals/p1/apply', method: 'POST', body: '{"decisions":{"op1":true}}' });
  await api.undo('p1');
  assert.equal(sent[1].path, '/api/v1/agents/proposals/p1/undo');
});
