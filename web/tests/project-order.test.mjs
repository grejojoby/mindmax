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
