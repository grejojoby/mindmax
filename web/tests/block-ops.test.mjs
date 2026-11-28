import test from 'node:test';
import assert from 'node:assert/strict';
import { Editor } from '@tiptap/core';
import { buildExtensions } from '../src/notes/editor-extensions.ts';
import { moveTopBlock, topIndexAt, insertSlashAfter, focusEnd } from '../src/editor/block-ops.ts';

const p = (id, text) => ({ type: 'paragraph', attrs: { id }, content: text ? [{ type: 'text', text, marks: text === 'B' ? [{ type: 'bold' }] : undefined }] : undefined });
const ids = ['00000000-0000-4000-8000-00000000000a', '00000000-0000-4000-8000-00000000000b', '00000000-0000-4000-8000-00000000000c'];
const make = () => new Editor({ extensions: buildExtensions(() => crypto.randomUUID()), content: { type: 'doc', content: [p(ids[0], 'A'), p(ids[1], 'B'), { type: 'bulletList', attrs: { id: ids[2] }, content: [{ type: 'listItem', attrs: { id: '00000000-0000-4000-8000-00000000000d' }, content: [p('00000000-0000-4000-8000-00000000000e', 'C')] }] }] } });
const order = e => e.getJSON().content.map(n => n.attrs.id);

test('moving a block keeps every ID, mark and nesting and swaps only the two blocks', () => {
  const e = make();
  const before = e.getJSON();
  assert.ok(moveTopBlock(e, 1, 1));
  assert.deepEqual(order(e), [ids[0], ids[2], ids[1]]);
  const after = e.getJSON();
  assert.deepEqual(after.content[2], before.content[1], 'the bold paragraph is unchanged');
  assert.deepEqual(after.content[1], before.content[2], 'the list keeps its items and IDs');
  assert.equal(topIndexAt(e, e.state.selection.from), 2, 'the caret follows the moved block');
  assert.ok(moveTopBlock(e, 2, -1));
  assert.deepEqual(order(e), ids);
  e.destroy();
});

test('moves past either end are refused without changes', () => {
  const e = make();
  assert.equal(moveTopBlock(e, 0, -1), false);
  assert.equal(moveTopBlock(e, 2, 1), false);
  assert.equal(moveTopBlock(e, 9, 1), false);
  assert.deepEqual(order(e), ids);
  e.destroy();
});

test('touch insert opens the slash menu in a new line after the block, or reuses an empty one', () => {
  const e = make();
  assert.ok(insertSlashAfter(e, 0));
  const json = e.getJSON();
  assert.equal(json.content.length, 4);
  assert.equal(json.content[1].content[0].text, '/');
  assert.equal(e.state.doc.textBetween(e.state.selection.from - 1, e.state.selection.from), '/');
  e.destroy();
  const blank = new Editor({ extensions: buildExtensions(() => crypto.randomUUID()), content: { type: 'doc', content: [p(ids[0])] } });
  assert.ok(insertSlashAfter(blank, 0));
  assert.equal(blank.getJSON().content.length, 1);
  assert.equal(blank.getJSON().content[0].content[0].text, '/');
  blank.destroy();
});

test('clicking below the last block adds one empty paragraph at most', () => {
  const e = make();
  assert.ok(focusEnd(e));
  assert.equal(e.getJSON().content.length, 4);
  assert.ok(focusEnd(e));
  assert.equal(e.getJSON().content.length, 4);
  e.destroy();
});

test('the selection bubble sits above the selection, below it near the top, and inside the sides', async () => {
  const { bubblePosition } = await import('../src/editor/bubble.ts');
  assert.deepEqual(bubblePosition({ top: 200, bottom: 220, left: 300, right: 400 }, 200, 40, 1200), { left: 250, top: 152 });
  assert.deepEqual(bubblePosition({ top: 20, bottom: 40, left: 300, right: 400 }, 200, 40, 1200), { left: 250, top: 48 });
  assert.equal(bubblePosition({ top: 200, bottom: 220, left: 0, right: 20 }, 200, 40, 320).left, 8);
  assert.equal(bubblePosition({ top: 200, bottom: 220, left: 300, right: 318 }, 200, 40, 320).left, 112);
});
