import { useEffect, useState, type RefObject } from 'react';
import type { Editor } from '@tiptap/react';
import { MenuButton } from '../ui/Menu';
import { insertSlashAfter, moveTopBlock, topIndexAt } from './block-ops.ts';

/** Block handles (UI1.2) and the insert control (UI1.3) beside the block under the pointer, or the caret's
 * block on touch screens. ⌥⇧↑ / ⌥⇧↓ move the caret's block without a drag. */
export function BlockGutter({ editor, wrap, mac }: { editor: Editor | null; wrap: RefObject<HTMLDivElement | null>; mac: boolean }) {
  const [spot, setSpot] = useState<{ index: number; top: number } | null>(null);
  const [menuOpen, setMenuOpen] = useState(false);
  useEffect(() => {
    if (!editor || !wrap.current) return;
    const root = wrap.current;
    const dom = editor.view.dom as HTMLElement;
    const place = (block: Element | null | undefined) => {
      if (!block || block.parentElement !== dom) return;
      const index = Array.prototype.indexOf.call(dom.children, block);
      const top = (block as HTMLElement).getBoundingClientRect().top - root.getBoundingClientRect().top;
      setSpot(old => old && old.index === index && old.top === top ? old : { index, top });
    };
    const blockOf = (node: Node | null) => {
      let el = node instanceof Element ? node : node?.parentElement ?? null;
      while (el && el.parentElement && el.parentElement !== dom) el = el.parentElement;
      return el && el.parentElement === dom ? el : null;
    };
    const touch = typeof window.matchMedia === 'function' && window.matchMedia('(hover: none)').matches;
    const move = (e: MouseEvent) => { if (!touch && !menuOpen) place(blockOf(document.elementFromPoint(Math.min(e.clientX + 80, dom.getBoundingClientRect().right - 4), e.clientY))); };
    const caret = () => {
      if (editor.isDestroyed || menuOpen) return;
      if (!touch && !editor.isFocused) return;
      const at = editor.view.domAtPos(editor.state.selection.from);
      place(blockOf(at.node));
    };
    const keys = (e: KeyboardEvent) => {
      if (e.isComposing || !e.altKey || !e.shiftKey || e.metaKey || e.ctrlKey || (e.key !== 'ArrowUp' && e.key !== 'ArrowDown')) return;
      e.preventDefault();
      moveTopBlock(editor, topIndexAt(editor, editor.state.selection.from), e.key === 'ArrowUp' ? -1 : 1);
    };
    root.addEventListener('mousemove', move);
    dom.addEventListener('keydown', keys);
    editor.on('selectionUpdate', caret);
    editor.on('update', caret);
    return () => { root.removeEventListener('mousemove', move); dom.removeEventListener('keydown', keys); editor.off('selectionUpdate', caret); editor.off('update', caret); };
  }, [editor, wrap, menuOpen]);
  if (!editor || !spot || !editor.isEditable) return null;
  const count = editor.state.doc.childCount;
  const hint = (d: string) => mac ? `⌥⇧${d}` : `Alt+Shift+${d}`;
  return <div className="block-gutter" style={{ top: spot.top }}>
    <button type="button" className="block-insert" aria-label="Insert a block below" title="Insert a block below" onMouseDown={e => e.preventDefault()}
      onClick={() => { if (insertSlashAfter(editor, spot.index)) editor.commands.focus(); }}>＋</button>
    <MenuButton label="Block actions" className="block-handle" triggerText="⋮⋮" align="start" onOpenChange={setMenuOpen} items={[
      { label: 'Move up', hint: hint('↑'), disabled: spot.index === 0, onSelect: () => { moveTopBlock(editor, spot.index, -1); editor.commands.focus(); } },
      { label: 'Move down', hint: hint('↓'), disabled: spot.index >= count - 1, onSelect: () => { moveTopBlock(editor, spot.index, 1); editor.commands.focus(); } },
      { label: 'Insert below', onSelect: () => { if (insertSlashAfter(editor, spot.index)) editor.commands.focus(); } },
    ]} />
  </div>;
}
