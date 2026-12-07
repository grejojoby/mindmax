import type { Editor } from '@tiptap/core';

// Palette commands that reuse the node views' own controls (code-block-node.ts, task-chips.ts): they find the block
// around the caret and open its picker or chip, so the validation and the save are exactly the ones a click uses.
function ancestorDom(editor: Editor, type: string): HTMLElement | null {
  const { $from } = editor.state.selection;
  for (let depth = $from.depth; depth >= 1; depth--) {
    if ($from.node(depth).type.name === type) {
      const dom = editor.view.nodeDOM($from.before(depth));
      return dom instanceof HTMLElement ? dom : null;
    }
  }
  return null;
}
/** Whether the caret is inside a node of this type (for enabling a command). */
export function caretIn(editor: Editor | null, type: 'codeBlock' | 'taskItem'): boolean {
  if (!editor || editor.isDestroyed || !editor.isEditable) return false;
  const { $from } = editor.state.selection;
  for (let depth = $from.depth; depth >= 1; depth--) if ($from.node(depth).type.name === type) return true;
  return false;
}
export function setCodeLanguage(editor: Editor): boolean {
  const select = ancestorDom(editor, 'codeBlock')?.querySelector<HTMLSelectElement>('select.note-code-picker');
  if (!select) return false;
  select.focus();
  try { select.showPicker?.(); } catch { /* needs a user gesture; the focused select still works */ }
  return true;
}
export function openTaskChip(editor: Editor, kind: 'owner' | 'due'): boolean {
  const chip = ancestorDom(editor, 'taskItem')?.querySelector<HTMLButtonElement>(`[data-chip=${kind}]`);
  if (!chip) return false;
  chip.click();
  return true;
}
