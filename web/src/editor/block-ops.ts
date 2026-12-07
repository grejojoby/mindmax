// Editor affordances (UI refresh 11; backlog UI1.1–UI1.3). Pure helpers and editor commands, unit-tested
// with a headless editor.
import type { Editor, JSONContent } from '@tiptap/core';
import { TextSelection } from '@tiptap/pm/state';

/** Index of the top-level block holding a document position. */
export function topIndexAt(editor: Editor, pos: number): number {
  const doc = editor.state.doc;
  const clamped = Math.max(0, Math.min(pos, doc.content.size));
  return doc.resolve(clamped).index(0);
}

/** Moves the top-level block at `index` one place up (-1) or down (+1). Every node, ID and mark is kept,
 * the caret stays in the moved block, and one undo step restores the order. False at a boundary. */
export function moveTopBlock(editor: Editor, index: number, delta: -1 | 1): boolean {
  const doc = editor.state.doc;
  const target = index + delta;
  if (index < 0 || index >= doc.childCount || target < 0 || target >= doc.childCount) return false;
  const first = Math.min(index, target);
  let start = 0;
  for (let i = 0; i < first; i++) start += doc.child(i).nodeSize;
  const a = doc.child(first), b = doc.child(first + 1);
  return editor.chain().command(({ tr }) => {
    tr.replaceWith(start, start + a.nodeSize + b.nodeSize, [b, a]);
    const movedStart = delta < 0 ? start : start + b.nodeSize;
    tr.setSelection(TextSelection.near(tr.doc.resolve(Math.min(movedStart + 1, tr.doc.content.size))));
    tr.scrollIntoView();
    return true;
  }).run();
}

/** Callers focus the editor afterwards (a headless editor has no view to focus). */
/** Opens the slash menu at a block (touch insert, UI1.3): a new paragraph after it holding "/", caret after it.
 * An empty paragraph is reused instead of adding another. */
export function insertSlashAfter(editor: Editor, index: number): boolean {
  const doc = editor.state.doc;
  if (index < 0 || index >= doc.childCount) return false;
  let start = 0;
  for (let i = 0; i < index; i++) start += doc.child(i).nodeSize;
  const node = doc.child(index);
  if (node.type.name === 'paragraph' && node.content.size === 0) {
    return editor.chain().setTextSelection(start + 1).insertContent({ type: 'text', text: '/' }).run();
  }
  const after = start + node.nodeSize;
  return editor.chain().insertContentAt(after, { type: 'paragraph', content: [{ type: 'text', text: '/' }] }).setTextSelection(after + 2).run();
}

/** Click below the last block: keep typing in an empty last paragraph, adding one if needed. */
export function focusEnd(editor: Editor): boolean {
  const doc = editor.state.doc;
  const last = doc.lastChild;
  if (last && last.type.name === 'paragraph' && last.content.size === 0) return editor.chain().setTextSelection(doc.content.size - 1).run();
  return editor.chain().insertContentAt(doc.content.size, { type: 'paragraph' }).command(({ tr }) => { tr.setSelection(TextSelection.atEnd(tr.doc)); return true; }).run();
}

/** Inserts template blocks as one undo step (D4). The slash text in `range` is removed first; an empty paragraph at the
 * caret is replaced, otherwise the blocks go after the caret's top-level block. The caret lands at the start of them. */
export function insertTemplateBlocks(editor: Editor, nodes: JSONContent[], range?: { from: number; to: number }): boolean {
  if (!nodes.length) return false;
  return editor.chain().command(({ tr, state }) => {
    try {
      const pm = nodes.map(n => state.schema.nodeFromJSON(n));
      if (range) tr.delete(range.from, range.to);
      const pos = range ? range.from : state.selection.from;
      const $pos = tr.doc.resolve(Math.min(pos, tr.doc.content.size));
      if ($pos.depth < 1) return false;
      const top = $pos.node(1), start = $pos.before(1);
      const empty = top.type.name === 'paragraph' && top.content.size === 0;
      const at = empty ? start : start + top.nodeSize;
      if (empty) tr.replaceWith(start, start + top.nodeSize, pm); else tr.insert(at, pm);
      tr.setSelection(TextSelection.near(tr.doc.resolve(Math.min(at + 1, tr.doc.content.size))));
      tr.scrollIntoView();
      return true;
    } catch { return false; }
  }).run();
}
