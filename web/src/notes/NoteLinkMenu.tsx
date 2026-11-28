import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import type { Editor } from '@tiptap/react';
import { menuPosition } from './slash-commands';
import { linkText, matchLinkTrigger, noteHref } from './note-links.ts';
import { Icon } from '../ui/icons';
import './slash-menu.css';

type Match = { from: number; to: number; query: string };
export type LinkCandidate = { id: string; title: string; icon?: string | null };
type Option = { kind: 'note'; note: LinkCandidate } | { kind: 'create'; title: string };

/** `[[` or `@` in the editor: pick a note to link, or make a new one (proposal 10). */
export function NoteLinkMenu({ editor, find, createNote, currentId }: {
  editor: Editor | null;
  find: (query: string, signal: AbortSignal) => Promise<LinkCandidate[]>;
  /** Saves a new note with this title and returns it; null when that is not possible (offline). */
  createNote?: (title: string) => Promise<LinkCandidate | null>;
  currentId: string | null;
}) {
  const listId = useId();
  const [match, setMatch] = useState<Match | null>(null);
  const [found, setFound] = useState<LinkCandidate[]>([]);
  const [selected, setSelected] = useState(0);
  const [position, setPosition] = useState({ left: 12, top: 12, maxHeight: 320 });
  const popup = useRef<HTMLDivElement>(null);
  const active = useRef<Match | null>(null);
  const dismissed = useRef<number | null>(null);
  const index = useRef(0);
  const options: Option[] = [
    ...found.filter(n => n.id !== currentId).slice(0, 6).map(note => ({ kind: 'note' as const, note })),
    ...(createNote && match?.query.trim() ? [{ kind: 'create' as const, title: match.query.trim() }] : []),
  ];
  const optionsRef = useRef(options);
  optionsRef.current = options;

  function dismiss() {
    dismissed.current = active.current?.from ?? null;
    active.current = null;
    setMatch(null);
  }
  async function choose(option: Option | undefined) {
    const range = active.current;
    if (!editor || !range || !option) return;
    dismiss();
    let target: LinkCandidate | null = option.kind === 'note' ? option.note : null;
    if (option.kind === 'create') target = await createNote?.(option.title) ?? null;
    if (!target || editor.isDestroyed) return;
    editor.chain().focus().deleteRange({ from: range.from, to: range.to })
      .insertContent([{ type: 'text', text: linkText(target.title), marks: [{ type: 'link', attrs: { href: noteHref(target.id) } }] }, { type: 'text', text: ' ' }])
      .run();
  }
  const chooseRef = useRef(choose);
  chooseRef.current = choose;

  useEffect(() => {
    if (!match) { setFound([]); return; }
    const controller = new AbortController();
    const timer = setTimeout(() => {
      find(match.query, controller.signal).then(list => { if (!controller.signal.aborted) setFound(list); }, () => { if (!controller.signal.aborted) setFound([]); });
    }, 120);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [match?.query, match?.from, find]);

  useEffect(() => {
    if (!editor) return;
    let composing = false;
    const sync = () => {
      if (editor.isDestroyed) return;
      const { selection } = editor.state;
      const { $from } = selection;
      let next: Match | null = null;
      if (!composing && !editor.view.composing && editor.isFocused && selection.empty &&
          $from.parent.isTextblock && !editor.isActive('codeBlock') && !editor.isActive('code')) {
        const before = $from.parent.textBetween(0, $from.parentOffset, undefined, '￼');
        const hit = matchLinkTrigger(before);
        if (hit) next = { from: $from.start() + hit.offset, to: $from.pos, query: hit.query };
      }
      if (!next) dismissed.current = null;
      if (next?.from === dismissed.current) next = null;
      if (next?.from !== active.current?.from || next?.query !== active.current?.query) { index.current = 0; setSelected(0); }
      active.current = next;
      setMatch(next);
    };
    const onKey = (event: KeyboardEvent) => {
      if (!active.current || event.isComposing || editor.view.composing || composing || event.keyCode === 229) return;
      if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); dismiss(); return; }
      if (event.ctrlKey || event.metaKey || event.altKey) return;
      const list = optionsRef.current;
      if (!list.length) return;
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault(); event.stopPropagation();
        index.current = (index.current + (event.key === 'ArrowDown' ? 1 : -1) + list.length) % list.length;
        setSelected(index.current);
      } else if ((event.key === 'Enter' && !event.shiftKey) || event.key === 'Tab') {
        event.preventDefault(); event.stopPropagation();
        void chooseRef.current(list[index.current] ?? list[0]);
      }
    };
    const start = () => { composing = true; active.current = null; setMatch(null); };
    const end = () => { composing = false; requestAnimationFrame(sync); };
    const blur = () => { active.current = null; setMatch(null); };
    const dom = editor.view.dom;
    dom.addEventListener('keydown', onKey, true);
    dom.addEventListener('compositionstart', start);
    dom.addEventListener('compositionend', end);
    editor.on('transaction', sync);
    editor.on('focus', sync);
    editor.on('blur', blur);
    sync();
    return () => {
      dom.removeEventListener('keydown', onKey, true);
      dom.removeEventListener('compositionstart', start);
      dom.removeEventListener('compositionend', end);
      editor.off('transaction', sync);
      editor.off('focus', sync);
      editor.off('blur', blur);
    };
  }, [editor]);

  useLayoutEffect(() => {
    if (!match || !editor || !popup.current) return;
    const caret = editor.view.coordsAtPos(match.from);
    const rect = popup.current.getBoundingClientRect();
    const next = menuPosition({ left: caret.left, top: caret.top, bottom: caret.bottom }, window.innerWidth, window.innerHeight, rect.width, rect.height);
    setPosition({ left: next.left, top: next.top, maxHeight: Math.max(0, Math.min(320, window.innerHeight - 24)) });
  }, [match, editor, found.length]);

  return <>
    <span className="slash-announcement" role="status" aria-live="polite" aria-atomic="true">
      {match ? `${options.length} notes to link. Use up and down arrows, Enter to link, Escape to dismiss.` : ''}
    </span>
    {match && <div className="slash-menu note-link-menu" ref={popup} style={position}>
      <div className="slash-menu-heading">{match.query ? `Link to a note · ${match.query}` : 'Link to a note'}</div>
      <div id={listId} role="listbox" aria-label="Notes to link" className="slash-menu-list">
        {options.map((option, i) => <div key={option.kind === 'note' ? option.note.id : 'create'} id={`${listId}-${i}`} role="option" aria-selected={i === selected} className="slash-menu-option"
          onPointerDown={event => event.preventDefault()} onMouseEnter={() => { index.current = i; setSelected(i); }} onClick={() => void choose(option)}>
          <span className="slash-command-icon" aria-hidden="true">{option.kind === 'note' ? option.note.icon || <Icon name="page" /> : '＋'}</span>
          <strong>{option.kind === 'note' ? option.note.title || 'Untitled' : `New “${option.title}” note`}</strong>
        </div>)}
      </div>
      {!options.length && <p className="slash-menu-empty">{match.query ? 'No notes match. Keep typing or press Esc.' : 'Type to find a note.'}</p>}
      <div className="slash-menu-footer" aria-hidden="true">↑↓ to choose <span>↵ link · esc close</span></div>
    </div>}
  </>;
}
