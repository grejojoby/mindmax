import test from 'node:test';
import assert from 'node:assert/strict';
import { tasksApi, tasksQuery, parseTask } from '../src/tasks/api.ts';
import { groupTasks, keepTask, weekEnd, parseTasksHash, tasksHash, projectPaths } from '../src/tasks/logic.ts';
import { shareToken } from '../src/sharing/api.ts';
import { noteLinkTarget } from '../src/notes/editor-extensions.ts';

const t = (o = {}) => ({ noteId: 'n1', noteTitle: 'Tasks', noteRevision: 3, itemId: 'i1', text: 'a', checked: false, owner: null, due: null, ...o });
const P = '11111111-1111-4111-8111-111111111111';

test('this week runs from today to the coming Sunday', () => {
  assert.equal(weekEnd('2026-12-07'), '2026-12-13'); // Monday
  assert.equal(weekEnd('2026-12-13'), '2026-12-13'); // Sunday
  assert.equal(weekEnd('2026-12-31'), '2027-01-03');
});

test('owner and due filters match the server rules', () => {
  const today = '2026-12-07';
  const keep = (task, f) => keepTask(task, { owner: '', ownerless: false, due: '', ...f }, today);
  assert.ok(keep(t({ owner: ' Priya ' }), { owner: 'priya' }));
  assert.ok(!keep(t({ owner: 'Priyanka' }), { owner: 'Priya' }));
  assert.ok(keep(t(), { ownerless: true }) && !keep(t({ owner: 'Sam' }), { ownerless: true }));
  assert.ok(keep(t({ due: '2026-12-06' }), { due: 'overdue' }));
  assert.ok(!keep(t({ due: '2026-12-06', checked: true }), { due: 'overdue' }), 'closed is never overdue');
  assert.ok(!keep(t({ due: '2026-12-07' }), { due: 'overdue' }));
  assert.ok(keep(t({ due: '2026-12-07' }), { due: 'today' }));
  assert.ok(keep(t({ due: '2026-12-13' }), { due: 'week' }) && !keep(t({ due: '2026-12-14' }), { due: 'week' }) && !keep(t({ due: '2026-12-06' }), { due: 'week' }));
  assert.ok(keep(t(), { due: 'none' }) && !keep(t({ due: '2026-12-07' }), { due: 'none' }));
});

test('the address round-trips and ignores bad values', () => {
  const f = { project: P, owner: 'Priya Rao', ownerless: false, due: 'week', closed: true, group: 'project' };
  assert.equal(tasksHash(f), `#tasks?project=${P}&owner=Priya+Rao&due=week&closed=1&group=project`);
  assert.deepEqual(parseTasksHash(tasksHash(f)), f);
  assert.equal(tasksHash({ project: '', owner: '', ownerless: false, due: '', closed: false, group: 'source' }), '#tasks');
  assert.equal(parseTasksHash('#tasks'), null);
  assert.equal(parseTasksHash('#note=' + P), null);
  assert.deepEqual(parseTasksHash('#tasks?project=nope&due=soon&group=x&ownerless=1&owner=Sam'),
    { project: '', owner: '', ownerless: true, due: '', closed: false, group: 'source' });
  assert.equal(parseTasksHash('#tasks?project=none').project, 'none');
});

test('a #tasks address is not a share link or a note link', () => {
  const hash = `#tasks?project=${P}&owner=Priya&due=week&closed=1&group=project`;
  assert.equal(shareToken(hash), null);
  assert.equal(shareToken('#tasks'), null);
  assert.equal(noteLinkTarget(hash), null);
  assert.equal(parseTasksHash(`#share=${'a'.repeat(43)}`), null);
});

test('the request carries only the filters that are set', async () => {
  assert.equal(tasksQuery(), '');
  assert.equal(tasksQuery({ today: '2026-12-07' }), '');
  assert.equal(tasksQuery({ project: 'none', ownerless: true, due: 'week', today: '2026-12-07', hideClosed: true }), '?project=none&ownerless=1&due=week&today=2026-12-07&closed=0');
  const urls = [];
  const api = tasksApi(async url => { urls.push(url); return { ok: true, json: async () => ({ tasks: [], truncated: false }) }; });
  await api.list();
  await api.list({ owner: 'Priya Rao' });
  assert.deepEqual(urls, ['/api/v1/tasks', '/api/v1/tasks?owner=Priya+Rao']);
});

test('projectId is optional and read when present', () => {
  assert.deepEqual(parseTask(t()), t());
  assert.equal(parseTask(t({ projectId: P })).projectId, P);
  assert.equal(parseTask(t({ projectId: null })).projectId, null);
  assert.equal(parseTask(t({ projectId: 4 })), null);
});

test('grouping by project follows the project list, No project last', () => {
  const paths = projectPaths([{ id: 'a', name: 'Payments', depth: 0 }, { id: 'b', name: 'Billing', depth: 1 }, { id: 'c', name: 'Web', depth: 0 }]);
  assert.deepEqual(paths.map(p => p.path), ['Payments', 'Payments / Billing', 'Web']);
  const list = [t({ itemId: '1' }), t({ itemId: '2', projectId: 'c' }), t({ itemId: '3', projectId: 'b' }), t({ itemId: '4', projectId: 'a' }), t({ itemId: '5', projectId: 'gone' })];
  assert.deepEqual(groupTasks(list, 'project', false, '2026-12-07', paths).map(g => g.title), ['Payments', 'Payments / Billing', 'Web', 'Other project', 'No project']);
});
