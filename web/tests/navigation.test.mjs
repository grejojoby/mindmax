import test from 'node:test';
import assert from 'node:assert/strict';
import {validItem,validPage,validDetail} from '../src/notes/navigation-api.ts';
const item = id => ({id, title:'Note',revision:1,updatedAt:'2026-11-16T00:00:00Z',parentId:null,favorite:false});
const a=item('00000000-0000-4000-8000-000000000001'), b=item('00000000-0000-4000-8000-000000000002');
test('validates hierarchy pages and pagination boundaries',()=>{assert.ok(validPage({items:[a,b],nextCursor:b.id}));assert.ok(!validPage({items:[b,a],nextCursor:null}));assert.ok(!validPage({items:[a,a],nextCursor:null}));assert.ok(!validPage({items:[a],nextCursor:b.id}));assert.ok(validPage({items:[b,a],nextCursor:null},false));});
test('validates metadata separately from content',()=>{assert.ok(validItem(a));assert.ok(!validItem({...a,parentId:'bad'}));assert.ok(!validItem({...a,favorite:'yes'}));assert.ok(validDetail({item:b,ancestors:[a]}));assert.ok(!validDetail({item:b,ancestors:Array(32).fill(a)}));});

test('retains access to a trashed unsent draft without duplicating ordinary cached notes', async () => {
  const { showLocalRecord } = await import('../src/notes/navigation-api.ts');
  const kept = { note: { id: 'retained', revision: 3 }, dirty: true, pending: null, conflict: null };
  const clean = { note: { id: 'clean', revision: 2 }, dirty: false, pending: null, conflict: null };
  const fresh = { note: { id: 'new', revision: 0 }, dirty: true, pending: null, conflict: null };
  const missing = new Set(['retained']);
  assert.equal(showLocalRecord(kept, false, missing), true);
  assert.equal(showLocalRecord(clean, false, missing), false);
  assert.equal(showLocalRecord(fresh, false, missing), true);
  assert.equal(showLocalRecord(clean, true, missing), true);
});

test('keeps a conflicted draft reachable when its server note is trashed, and clears on restore', async () => {
  const { retainedDraftIds } = await import('../src/notes/navigation-api.ts');
  const record = { note: { id: 'conflicted', revision: 3 }, dirty: true, pending: null, conflict: { revision: 4 } };
  const trashed = [{ noteId: 'conflicted', kind: 'trash', revision: 5, cursor: 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.1' }];
  assert.equal(retainedDraftIds(new Set(), trashed, [record]).has('conflicted'), true);
  assert.equal(retainedDraftIds(new Set(), [{ ...trashed[0], kind: 'upsert', revision: 6 }], [record]).has('conflicted'), false);
  assert.equal(retainedDraftIds(new Set(), trashed, [{ ...record, dirty: false, conflict: null }]).has('conflicted'), false);
});

test('a long note path keeps its first and last parent and collapses the middle', async () => {
  const { collapsePath } = await import('../src/notes/navigation-api.ts');
  assert.deepEqual(collapsePath([]), []);
  assert.deepEqual(collapsePath(['a', 'b', 'c']), ['a', 'b', 'c']);
  assert.deepEqual(collapsePath(['a', 'b', 'c', 'd', 'e']), ['a', '…', 'e']);
});
