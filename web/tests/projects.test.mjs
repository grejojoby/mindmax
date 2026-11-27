import test from 'node:test';
import assert from 'node:assert/strict';
import { cleanName, projectQuery, resolveFilter, newNoteProject, validProject, filterKey, projectError } from '../src/projects/api.ts';
import { prepareSave } from '../src/notes/save-state.ts';
import { validateRecord } from '../src/offline/device-store.ts';

const a = 'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const b = 'bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb';
const project = (id, archived = false) => ({ id, name: 'P ' + id.slice(0, 4), revision: 1, archived, noteCount: 0, createdAt: '2026-11-26T00:00:00Z', updatedAt: '2026-11-26T00:00:00Z' });

test('project names are trimmed, 1–200 characters, without control characters', () => {
  assert.equal(cleanName('  Launch  '), 'Launch');
  assert.equal(cleanName('   '), null);
  assert.equal(cleanName('x'.repeat(201)), null);
  assert.equal(cleanName('界'.repeat(200)), '界'.repeat(200));
  assert.equal(cleanName('a\u0007b'), null);
});

test('only the top-level query carries the filter, and only valid values', () => {
  assert.equal(projectQuery(''), '');
  assert.equal(projectQuery('none'), '&project=none');
  assert.equal(projectQuery(a), '&project=' + a);
  assert.equal(projectQuery('manage'), '');
  assert.equal(projectQuery('../x'), '');
});

test('a remembered filter survives only while its project is active', () => {
  assert.equal(resolveFilter(null, null), '');
  assert.equal(resolveFilter('none', []), 'none');
  assert.equal(resolveFilter(a, null), a, 'kept until the list loads');
  assert.equal(resolveFilter(a, [project(a)]), a);
  assert.equal(resolveFilter(a, [project(a, true)]), '', 'archived');
  assert.equal(resolveFilter(a, [project(b)]), '', 'deleted');
  assert.equal(resolveFilter('junk', null), '');
});

test('new notes start in the selected active project only', () => {
  assert.equal(newNoteProject('', [project(a)]), undefined);
  assert.equal(newNoteProject('none', [project(a)]), undefined);
  assert.equal(newNoteProject(a, [project(a)]), a);
  assert.equal(newNoteProject(a, [project(a, true)]), undefined);
  assert.equal(newNoteProject(a, null), undefined);
});

test('the first save carries the project; later saves and retries keep their payload', () => {
  const note = { id: a, title: 'T', revision: 0, updatedAt: '', schemaVersion: 1, content: { type: 'doc', content: [] } };
  const first = prepareSave(note, null, () => b, a);
  assert.equal(first.projectId, a);
  assert.equal(prepareSave(note, first, () => 'other', undefined), first, 'a retry reuses the exact intent');
  assert.equal('projectId' in prepareSave({ ...note, revision: 3 }, null, () => b, a), false);
  assert.equal('projectId' in prepareSave(note, null, () => b), false);
});

test('a device record may hold a first save with a project, never a later one', () => {
  const record = { note: { id: a, title: 'T', revision: 0, updatedAt: '', schemaVersion: 1, content: { type: 'doc', content: [] } }, dirty: true, conflict: null,
    pending: { mutationId: b, expectedRevision: 0, title: 'T', schemaVersion: 1, content: { type: 'doc', content: [] }, projectId: a } };
  assert.equal(validateRecord(record).pending.projectId, a);
  assert.throws(() => validateRecord({ ...record, pending: { ...record.pending, projectId: 'bad' } }));
});

test('responses are validated and errors read from the server', () => {
  assert.equal(validProject(project(a)), true);
  assert.equal(validProject({ ...project(a), name: '' }), false);
  assert.equal(validProject({ ...project(a), revision: 0 }), false);
  assert.notEqual(filterKey('u1', 'w'), filterKey('u', '1w'));
  assert.equal(projectError({ status: 409, data: { error: 'This project is archived. Restore it first.' } }, 'x'), 'This project is archived. Restore it first.');
  assert.equal(projectError(new Error('net'), 'fallback'), 'fallback');
});

test('a move preview names the project change and the people affected', async () => {
  const { previewLines } = await import('../src/notes/navigation-api.ts');
  const p = { id: a, name: 'Launch' };
  assert.deepEqual(previewLines({ projectFrom: null, projectTo: null, lost: [], gained: [] }), []);
  assert.deepEqual(previewLines({ projectFrom: p, projectTo: p, lost: [], gained: [] }), []);
  assert.match(previewLines({ projectFrom: null, projectTo: p, lost: [], gained: [] })[0], /move to the project “Launch”/);
  assert.match(previewLines({ projectFrom: p, projectTo: null, lost: [], gained: [] })[0], /leave the project “Launch”/);
  assert.deepEqual(previewLines({ projectFrom: null, projectTo: null, lost: ['Ravi'], gained: ['Asha', 'B', 'C', 'D', 'a link'] }),
    ['Will be able to read it: Asha, B, C and 2 more.', 'Will no longer be able to read it: Ravi.']);
  assert.deepEqual(previewLines({ projectFrom: null, projectTo: null, lost: ['a link', 'a link'], gained: ['a link'] }),
    ['Will be able to read it: anyone with a secret link.', 'Will no longer be able to read it: anyone with one of 2 secret links.']);
});

test('search asks the server for the selected scope only', async () => {
  const { searchURL } = await import('../src/search/api.ts');
  assert.equal(searchURL('budget', false), '/api/v1/search?q=budget&limit=30');
  assert.equal(searchURL('बजट', true, 'none'), '/api/v1/search?q=%E0%A4%AC%E0%A4%9C%E0%A4%9F&limit=30&mode=meaning&project=none');
  assert.equal(searchURL('x', false, a), '/api/v1/search?q=x&limit=30&project=' + a);
});

test('a project move says who gains or loses read access', async () => {
  const { accessText } = await import('../src/projects/api.ts');
  assert.equal(accessText({ lost: [], gained: [] }), '');
  assert.equal(accessText({ lost: [], gained: ['Asha'] }), 'Asha will be able to read it.');
  assert.equal(accessText({ lost: ['Ravi', 'Mei'], gained: ['Asha'] }), 'Asha will be able to read it; Ravi, Mei will no longer be able to read it.');
});

test('offline: the project filter applies to saved notes', async () => {
  const { inProjectFilter } = await import('../src/projects/api.ts');
  assert.equal(inProjectFilter('', a), true);
  assert.equal(inProjectFilter('none', undefined), true);
  assert.equal(inProjectFilter('none', a), false);
  assert.equal(inProjectFilter(a, a), true);
  assert.equal(inProjectFilter(a, b), false);
  assert.equal(inProjectFilter(a, undefined), false);
});

test('the device project cache is validated before use', async () => {
  const { validProjectCache } = await import('../src/offline/device-store.ts');
  const good = { projects: [{ id: a, name: 'Launch', archived: false }], notes: { [b]: a }, intents: {}, at: '2026-11-27T00:00:00Z' };
  assert.deepEqual(validProjectCache(good), good);
  for (const bad of [
    { ...good, extra: 1 },
    { ...good, projects: [{ id: 'x', name: 'L', archived: false }] },
    { ...good, projects: [{ id: a, name: '', archived: false }] },
    { ...good, notes: { [b]: 'not-a-project' } },
    { ...good, intents: { nope: a } },
  ]) assert.throws(() => validProjectCache(bad));
});

test('notes created offline in a project are reported when they land outside it', async () => {
  const { settleIntents } = await import('../src/offline/device-store.ts');
  const c = 'cccccccc-cccc-4ccc-8ccc-cccccccccccc';
  const intents = { [a]: b, [c]: b, [b]: a };
  const server = { [a]: b }; // a landed in its project
  const synced = id => id !== b; // b is not on the server yet
  assert.deepEqual(settleIntents(intents, server, synced), { intents: { [b]: a }, outside: [c], place: [] });
});

test('the background outbox gives a new note its project on the first save only', async () => {
  const { prepareRecordState } = await import('../src/offline/device-store.ts');
  const record = { note: { id: a, title: 'T', revision: 0, updatedAt: '', schemaVersion: 1, content: { type: 'doc', content: [] } }, dirty: true, pending: null, conflict: null };
  assert.equal(prepareRecordState(record, b).pending.projectId, b);
  const saved = { ...record, note: { ...record.note, revision: 2, updatedAt: '2026-11-27T00:00:00Z' } };
  assert.equal('projectId' in prepareRecordState(saved, b).pending, false);
});

test('imports can go into a project', async () => {
  const { uploadURL, projectNameFor } = await import('../src/imports/api.ts');
  assert.equal(uploadURL(a), '/api/v1/imports/' + a);
  assert.equal(uploadURL(a, { project: b }), `/api/v1/imports/${a}?project=${b}`);
  assert.equal(uploadURL(a, { newProject: '  Launch   लॉन्च ' }), `/api/v1/imports/${a}?newProject=Launch%20${encodeURIComponent('लॉन्च')}`);
  assert.equal(uploadURL(a, { newProject: '   ' }), '/api/v1/imports/' + a);
  assert.equal(projectNameFor('Launch notes.zip'), 'Launch notes');
  assert.equal(projectNameFor('mindmax-project-archive-2026-11-27.zip'), 'Imported project');
  assert.equal(projectNameFor('my_vault.ZIP'), 'my vault');
});
