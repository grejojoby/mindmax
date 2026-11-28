import { useEffect, useRef, useState } from 'react';
import type { Editor } from '@tiptap/react';
import { bubblePosition } from './bubble.ts';

type Spot = { left: number; top: number };
const MARKS = [
  { id: 'bold', label: 'Bold', text: 'B', run: (e: Editor) => e.chain().focus().toggleBold().run() },
  { id: 'italic', label: 'Italic', text: 'I', run: (e: Editor) => e.chain().focus().toggleItalic().run() },
  { id: 'strike', label: 'Strikethrough', text: 'S', run: (e: Editor) => e.chain().focus().toggleStrike().run() },
  { id: 'code', label: 'Inline code', text: '‹›', run: (e: Editor) => e.chain().focus().toggleCode().run() },
] as const;

/** Selection formatting bubble (UI1.1): bold, italic, strikethrough, code and link for selected text.
 * ⌥F10 moves focus into it (toolbar pattern); Escape dismisses it and returns to the text. */
export function FormatBubble({ editor, requestLink }: { editor: Editor | null; requestLink: () => string | null }) {
  const [spot, setSpot] = useState<Spot | null>(null);
  const bar = useRef<HTMLDivElement>(null);
  const hidden = useRef(false);
  useEffect(() => {
    if (!editor) return;
    let composing = false;
    const sync = () => {
      if (editor.isDestroyed) return;
      const { selection } = editor.state;
      const inBar = !!bar.current?.contains(document.activeElement);
      if (selection.empty) hidden.current = false;
      const show = !composing && !editor.view.composing && (editor.isFocused || inBar) && !selection.empty && !hidden.current &&
        editor.isEditable && !editor.isActive('codeBlock') && 'from' in selection && editor.state.doc.textBetween(selection.from, selection.to, ' ').trim().length > 0;
      if (!show) { setSpot(null); return; }
      const start = editor.view.coordsAtPos(selection.from), end = editor.view.coordsAtPos(selection.to);
      // Measured while hidden it is 0 × 0, so fall back to its usual size.
      const width = bar.current?.offsetWidth || 200, height = bar.current?.offsetHeight || 40;
      setSpot(bubblePosition({ top: Math.min(start.top, end.top), bottom: Math.max(start.bottom, end.bottom), left: Math.min(start.left, end.left), right: Math.max(start.right, end.right) }, width, height, window.innerWidth));
    };
    const onKey = (event: KeyboardEvent) => {
      if (event.isComposing || event.keyCode === 229) return;
      if (event.key === 'F10' && event.altKey && !editor.state.selection.empty) { event.preventDefault(); bar.current?.querySelector('button')?.focus(); }
      else if (event.key === 'Escape' && !editor.state.selection.empty && !hidden.current) { hidden.current = true; setSpot(null); }
    };
    const start = () => { composing = true; setSpot(null); };
    const end = () => { composing = false; requestAnimationFrame(sync); };
    const blur = () => setTimeout(sync, 0);
    const dom = editor.view.dom;
    dom.addEventListener('keydown', onKey);
    dom.addEventListener('compositionstart', start);
    dom.addEventListener('compositionend', end);
    editor.on('selectionUpdate', sync);
    editor.on('transaction', sync);
    editor.on('focus', sync);
    editor.on('blur', blur);
    window.addEventListener('scroll', sync, true);
    window.addEventListener('resize', sync);
    return () => {
      dom.removeEventListener('keydown', onKey);
      dom.removeEventListener('compositionstart', start);
      dom.removeEventListener('compositionend', end);
      editor.off('selectionUpdate', sync);
      editor.off('transaction', sync);
      editor.off('focus', sync);
      editor.off('blur', blur);
      window.removeEventListener('scroll', sync, true);
      window.removeEventListener('resize', sync);
    };
  }, [editor]);
  if (!editor) return null;
  const linked = editor.isActive('link');
  return <div ref={bar} className={'format-bubble' + (spot ? ' is-open' : '')} role="toolbar" aria-label="Format selected text" aria-hidden={!spot}
    style={spot ? { left: spot.left, top: spot.top } : undefined}
    onMouseDown={e => e.preventDefault()}
    onKeyDown={e => {
      const buttons = Array.from(bar.current?.querySelectorAll('button') ?? []);
      const at = buttons.indexOf(document.activeElement as HTMLButtonElement);
      if (e.key === 'ArrowRight' || e.key === 'ArrowLeft') { e.preventDefault(); buttons[(at + (e.key === 'ArrowRight' ? 1 : -1) + buttons.length) % buttons.length]?.focus(); }
      if (e.key === 'Escape') { e.preventDefault(); editor.commands.focus(); }
    }}>
    {MARKS.map(m => <button key={m.id} type="button" tabIndex={spot ? 0 : -1} className={'format-' + m.id} aria-label={m.label} title={m.label} aria-pressed={editor.isActive(m.id)} onClick={() => m.run(editor)}>{m.text}</button>)}
    <button type="button" tabIndex={spot ? 0 : -1} aria-label={linked ? 'Remove link' : 'Link'} title={linked ? 'Remove link' : 'Link'} aria-pressed={linked} onClick={() => {
      if (linked) { editor.chain().focus().extendMarkRange('link').unsetLink().run(); return; }
      const href = requestLink();
      if (href) editor.chain().focus().extendMarkRange('link').setLink({ href }).run();
      else editor.commands.focus();
    }}>🔗</button>
  </div>;
}
