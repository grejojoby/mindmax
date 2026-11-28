import test from 'node:test';
import assert from 'node:assert/strict';
import { tasksApi, parseTask, TaskError } from '../src/tasks/api.ts';
import { groupTasks, applyResult, localDate, ownerOk, dueOk, errorText } from '../src/tasks/logic.ts';

const t = (o = {}) => ({ noteId: 'n1', noteTitle: 'Tasks', noteRevision: 3, itemId: 'i1', text: 'a', checked: false, owner: null, due: null, ...o });

test('parseTask accepts the server shape and rejects bad ones', () => {
  assert.deepEqual(parseTask(t()), t());
  assert.equal(parseTask({ ...t(), checked: 'yes' }), null);
  assert.equal(parseTask({ ...t(), owner: 4 }), null);
  assert.equal(parseTask(null), null);
});

test('closed tasks are hidden unless shown; groups keep order', () => {
  const list = [t({ itemId: 'a' }), t({ itemId: 'b', checked: true }), t({ noteId: 'n2', noteTitle: 'Plan', itemId: 'c' })];
  const open = groupTasks(list, 'source', false, '2026-11-25');
  assert.deepEqual(open.map(g => [g.title, g.tasks.length]), [['Tasks', 1], ['Plan', 1]]);
  assert.equal(groupTasks(list, 'source', true, '2026-11-25')[0].tasks.length, 2);
});

test('grouping by due date puts overdue first and undated last', () => {
  const list = [t({ itemId: 'a' }), t({ itemId: 'b', due: '2026-12-01' }), t({ itemId: 'c', due: '2026-11-20' }), t({ itemId: 'd', due: '2026-11-25' })];
  assert.deepEqual(groupTasks(list, 'due', false, '2026-11-25').map(g => g.title), ['Overdue · 2026-11-20', 'Today', '2026-12-01', 'No date']);
});

test('a result updates the task and the revision of its note siblings only', () => {
  const list = [t({ itemId: 'a' }), t({ itemId: 'b' }), t({ noteId: 'n2', itemId: 'c' })];
  const out = applyResult(list, t({ itemId: 'a', checked: true, noteRevision: 4 }));
  assert.deepEqual(out.map(x => [x.itemId, x.checked, x.noteRevision]), [['a', true, 4], ['b', false, 4], ['c', false, 3]]);
});

test('local date and field checks', () => {
  assert.equal(localDate(new Date(2026, 10, 5)), '2026-11-05');
  assert.ok(ownerOk('Sam') && !ownerOk('  ') && !ownerOk('x'.repeat(101)));
  assert.ok(dueOk('2026-12-01') && !dueOk('2026-02-31') && !dueOk('12/01/2026'));
  assert.match(errorText(409, 'conflict', ''), /changed/);
});

test('the client sends the note revision and maps failures', async () => {
  const calls = [];
  const fetcher = async (url, init) => { calls.push([url, init.method, init.body]); return { ok: true, json: async () => ({ task: t({ checked: true, noteRevision: 4 }) }) }; };
  const api = tasksApi(fetcher);
  const out = await api.update(t(), { checked: true, owner: null });
  assert.equal(out.noteRevision, 4);
  assert.equal(calls[0][0], '/api/v1/tasks/n1/i1');
  assert.deepEqual(JSON.parse(calls[0][2]), { revision: 3, checked: true, owner: null });
  const fail = tasksApi(async () => ({ ok: false, status: 409, json: async () => ({ code: 'conflict', error: 'x' }) }));
  await assert.rejects(fail.update(t(), { checked: true }), e => e instanceof TaskError && e.code === 'conflict');
  const garbled = tasksApi(async () => ({ ok: true, json: async () => ({ tasks: [{ nope: 1 }] }) }));
  await assert.rejects(garbled.list(), e => e.code === 'bad_response');
});

test('due chips read as words near today and flag overdue dates', async () => {
  const { dueLabel } = await import('../src/tasks/logic.ts');
  assert.deepEqual(dueLabel('2026-11-28', '2026-11-28'), { text: 'Today', overdue: false });
  assert.deepEqual(dueLabel('2026-11-29', '2026-11-28'), { text: 'Tomorrow', overdue: false });
  assert.deepEqual(dueLabel('2026-11-27', '2026-11-28'), { text: 'Overdue · Yesterday', overdue: true });
  assert.deepEqual(dueLabel('2026-11-20', '2026-11-28'), { text: 'Overdue · 20 Nov', overdue: true });
  assert.deepEqual(dueLabel('2027-01-05', '2026-11-28'), { text: '5 Jan 2027', overdue: false });
});
