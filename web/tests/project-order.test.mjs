import test from 'node:test';
import assert from 'node:assert/strict';
import { moveBy, placeBefore } from '../src/notes/order.ts';

test('dropping a project heading places it just before the target', () => {
  assert.deepEqual(placeBefore(['a', 'b', 'c', 'd'], 'd', 'b'), ['a', 'd', 'b', 'c']);
  assert.deepEqual(placeBefore(['a', 'b', 'c'], 'a', 'c'), ['b', 'a', 'c']);
  assert.deepEqual(placeBefore(['a', 'b'], 'x', 'b'), ['a', 'b']);
  assert.deepEqual(placeBefore(['a', 'b'], 'a', 'x'), ['a', 'b']);
});

test('Move up and Move down swap neighbours and stop at the ends', () => {
  assert.deepEqual(moveBy(['a', 'b', 'c'], 'b', -1), ['b', 'a', 'c']);
  assert.deepEqual(moveBy(['a', 'b', 'c'], 'b', 1), ['a', 'c', 'b']);
  assert.deepEqual(moveBy(['a', 'b', 'c'], 'a', -1), ['a', 'b', 'c']);
  assert.deepEqual(moveBy(['a', 'b', 'c'], 'c', 1), ['a', 'b', 'c']);
});

test('project tree, branch and path follow parent links', async () => {
  const { projectTree, projectBranch, projectPath } = await import('../src/projects/api.ts');
  const list = [
    { id: 'b', name: 'B', parentId: null }, { id: 'a1', name: 'A1', parentId: 'a' },
    { id: 'a', name: 'A', parentId: null }, { id: 'a1x', name: 'A1x', parentId: 'a1' }, { id: 'orphan', name: 'O', parentId: 'gone' },
  ];
  assert.deepEqual(projectTree(list).map(p => `${p.id}:${p.depth}`), ['b:0', 'a:0', 'a1:1', 'a1x:2', 'orphan:0']);
  assert.deepEqual([...projectBranch(list, 'a')].sort(), ['a', 'a1', 'a1x']);
  assert.deepEqual(projectPath(list, 'a1x').map(p => p.name), ['A', 'A1']);
  assert.deepEqual(projectPath(list, 'b'), []);
});
