import test from 'node:test';
import assert from 'node:assert/strict';
import { createToasts } from '../src/ui/toast.ts';

test('toasts show, cap at the limit and dismiss', () => {
  const t = createToasts(2);
  const seen = [];
  t.subscribe(list => seen.push(list.map(x => x.text)));
  t.show('a'); t.show('b'); const c = t.show('c');
  assert.deepEqual(t.list().map(x => x.text), ['b', 'c']);
  t.dismiss(c);
  assert.deepEqual(t.list().map(x => x.text), ['b']);
  assert.deepEqual(seen[0], []);
});

test('Undo runs once and removes the toast', async () => {
  const t = createToasts();
  let undone = 0;
  const id = t.show('Moved to Trash', () => { undone++; });
  assert.equal(await t.undo(id), true);
  assert.equal(await t.undo(id), false);
  assert.equal(undone, 1);
  assert.equal(t.list().length, 0);
  assert.equal(await t.undo(t.show('Saved')), false, 'no Undo on plain toasts');
});
