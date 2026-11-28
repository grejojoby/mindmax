import test from 'node:test';
import assert from 'node:assert/strict';
import { showDisclosure, readCollapsed, validItem } from '../src/notes/navigation-api.ts';

const item = { id: '00000000-0000-4000-8000-000000000001', title: 'Note', revision: 1, updatedAt: '2026-11-27T00:00:00Z', parentId: null, favorite: false };

test('the disclosure shows only for notes with sub-notes, or when unknown', () => {
  assert.equal(showDisclosure({ hasChildren: true }), true);
  assert.equal(showDisclosure({ hasChildren: false }), false);
  assert.equal(showDisclosure({}), true);
});

test('list rows may carry hasChildren, but only as a boolean', () => {
  assert.ok(validItem({ ...item, hasChildren: true }));
  assert.ok(validItem(item));
  assert.ok(!validItem({ ...item, hasChildren: 'yes' }));
});

test('collapsed sections survive bad or blocked storage', () => {
  assert.deepEqual([...readCollapsed({ getItem: () => '["favorites"]' }, 'k')], ['favorites']);
  assert.deepEqual([...readCollapsed({ getItem: () => '{bad' }, 'k')], []);
  assert.deepEqual([...readCollapsed({ getItem: () => '[1,"notes"]' }, 'k')], ['notes']);
  assert.deepEqual([...readCollapsed({ getItem: () => { throw new Error('blocked'); } }, 'k')], []);
  assert.deepEqual([...readCollapsed(undefined, 'k')], []);
});
