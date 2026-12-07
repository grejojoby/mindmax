import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import type { Editor } from '@tiptap/react';
import { filterCommands, matchSlash, menuPosition, type SlashCommand } from './slash-commands';
import './slash-menu.css';

type Match = { from: number; to: number; query: string };

export function SlashMenu({ editor, requestLink, onTemplate }: {
  editor: Editor | null;
  requestLink: () => string | null;
  /** Opens the template list for /template; the command is hidden when absent (a note that cannot be edited). */
  onTemplate?: (range: { from: number; to: number }) => void;
}) {
  const listId = useId();
  const [match, setMatch] = useState<Match | null>(null);
  const [selected, setSelected] = useState(0);
  const [position, setPosition] = useState({ left: 12, top: 12, maxHeight: 360 });
  const popup = useRef<HTMLDivElement>(null);
  const active = useRef<Match | null>(null);
  const dismissed = useRef<number | null>(null);
  const index = useRef(0);
  const available = (list: readonly SlashCommand[]) => list.filter(command => command.id !== 'template' || onTemplate);
  const items = match ? available(filterCommands(match.query)) : [];
  const formatting = ['bold', 'italic', 'strike', 'code', 'link'];
  const groups = [
    { label: 'Blocks', items: items.filter(command => !formatting.includes(command.id)) },
    { label: 'Formatting', items: items.filter(command => formatting.includes(command.id)) },
  ].filter(group => group.items.length > 0);

  function dismiss() {
    dismissed.current = active.current?.from ?? null;
    active.current = null;
    setMatch(null);
  }

  function choose(command: SlashCommand) {
    const range = active.current;
    if (!editor || !range) return;
    // Request the URL before changing the document; cancellation leaves the text intact.
    const href = command.id === 'link' ? requestLink() : null;
    if (command.id === 'link' && !href) { dismiss(); return; }
    dismiss();
    if (command.id === 'template') { onTemplate?.({ from: range.from, to: range.to }); return; }
    const chain = editor.chain().focus().deleteRange({ from: range.from, to: range.to });
    switch (command.id) {
      case 'text': chain.clearNodes().setParagraph().unsetAllMarks().run(); break;
      case 'h1': chain.setHeading({ level: 1 }).run(); break;
      case 'h2': chain.setHeading({ level: 2 }).run(); break;
      case 'h3': chain.setHeading({ level: 3 }).run(); break;
      case 'bullet': chain.toggleBulletList().run(); break;
      case 'ordered': chain.toggleOrderedList().run(); break;
      case 'task': chain.toggleTaskList().run(); break;
      case 'quote': chain.toggleBlockquote().run(); break;
      case 'codeBlock': chain.toggleCodeBlock().run(); break;
      case 'divider': chain.setHorizontalRule().run(); break;
      case 'toggle': chain.insertToggle().run(); break;
      case 'callout': case 'note': chain.insertCallout('note').run(); break;
      case 'tip': case 'warning': case 'risk': chain.insertCallout(command.id).run(); break;
      case 'decision': chain.insertDecision().run(); break;
      case 'noteLink': chain.insertContent('[[').run(); break; // opens the note picker
      case 'table': chain.insertTable({ rows: 3, cols: 3, withHeaderRow: true }).run(); break;
      case 'meeting': chain.insertContent({ type: 'meetingBlock', attrs: { meetingId: null } }).run(); break;
      case 'bold': chain.toggleBold().run(); break;
      case 'italic': chain.toggleItalic().run(); break;
      case 'strike': chain.toggleStrike().run(); break;
      case 'code': chain.toggleCode().run(); break;
      case 'link': chain.setLink({ href: href! }).run(); break;
    }
  }
  const chooseRef = useRef(choose);
  chooseRef.current = choose;
  const availableRef = useRef(available);
  availableRef.current = available;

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
        const before = $from.parent.textBetween(0, $from.parentOffset, undefined, '\ufffc');
        const found = matchSlash(before);
        if (found) next = { from: $from.start() + found.offset, to: $from.pos, query: found.query };
      }
      if (!next) dismissed.current = null;
      if (next?.from === dismissed.current) next = null;
      if (next?.from !== active.current?.from || next?.query !== active.current?.query) {
        index.current = 0;
        setSelected(0);
      }
      active.current = next;
      setMatch(next);
    };
    const onKey = (event: KeyboardEvent) => {
      if (!active.current || event.isComposing || editor.view.composing || composing || event.keyCode === 229) return;
      if (event.key === 'Escape' || event.key === 'Tab') {
        if (event.key === 'Escape') { event.preventDefault(); event.stopPropagation(); }
        dismiss();
        return;
      }
      if (event.ctrlKey || event.metaKey || event.altKey || (event.shiftKey && event.key !== 'Enter')) return;
      const commands = availableRef.current(filterCommands(active.current.query));
      if (!commands.length) return;
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault(); event.stopPropagation();
        index.current = (index.current + (event.key === 'ArrowDown' ? 1 : -1) + commands.length) % commands.length;
        setSelected(index.current);
      } else if (event.key === 'Enter' && !event.shiftKey && !event.ctrlKey && !event.metaKey && !event.altKey) {
        event.preventDefault(); event.stopPropagation();
        chooseRef.current(commands[index.current] ?? commands[0]);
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
    const place = () => {
      if (!popup.current || editor.isDestroyed) return;
      const caret = editor.view.coordsAtPos(match.from);
      const viewport = window.visualViewport;
      const offsetLeft = viewport?.offsetLeft ?? 0, offsetTop = viewport?.offsetTop ?? 0;
      const rect = popup.current.getBoundingClientRect();
      const next = menuPosition({ left: caret.left - offsetLeft, top: caret.top - offsetTop, bottom: caret.bottom - offsetTop },
        viewport?.width ?? window.innerWidth, viewport?.height ?? window.innerHeight, rect.width, rect.height);
      setPosition({ left: next.left + offsetLeft, top: next.top + offsetTop, maxHeight: Math.max(0, Math.min(360, (viewport?.height ?? window.innerHeight) - 24)) });
    };
    place();
    window.addEventListener('resize', place);
    window.addEventListener('scroll', place, true);
    window.visualViewport?.addEventListener('resize', place);
    window.visualViewport?.addEventListener('scroll', place);
    return () => {
      window.removeEventListener('resize', place);
      window.removeEventListener('scroll', place, true);
      window.visualViewport?.removeEventListener('resize', place);
      window.visualViewport?.removeEventListener('scroll', place);
    };
  }, [match, editor]);

  useEffect(() => {
    popup.current?.querySelector('[aria-selected="true"]')?.scrollIntoView({ block: 'nearest' });
  }, [selected]);

  useEffect(() => {
    if (!editor) return;
    const dom = editor.view.dom;
    dom.setAttribute('aria-haspopup', 'listbox');
    if (match) {
      dom.setAttribute('aria-controls', listId);
      if (items[selected]) dom.setAttribute('aria-activedescendant', `${listId}-${items[selected].id}`);
      else dom.removeAttribute('aria-activedescendant');
    } else {
      dom.removeAttribute('aria-controls');
      dom.removeAttribute('aria-activedescendant');
    }
    return () => {
      dom.removeAttribute('aria-haspopup');
      dom.removeAttribute('aria-controls');
      dom.removeAttribute('aria-activedescendant');
    };
  }, [editor, match, selected, listId, items]);

  return <>
    <span className="slash-announcement" role="status" aria-live="polite" aria-atomic="true">
      {match ? `${items.length} commands. ${items[selected]?.label ?? 'No matches'}. Use up and down arrows, Enter to apply, Escape to dismiss.` : ''}
    </span>
    {match && <div className="slash-menu" ref={popup} style={position}>
      <div className="slash-menu-heading">{match.query ? `Commands · ${match.query}` : 'Add or format'}</div>
      <div id={listId} role="listbox" aria-label="Editor commands" className="slash-menu-list">
        {groups.map(group => <div key={group.label} role="group" aria-label={group.label}>
          <div className="slash-menu-group" aria-hidden="true">{group.label}</div>
          {group.items.map(command => {
            const itemIndex = items.indexOf(command);
            return <div
              key={command.id} id={`${listId}-${command.id}`} role="option"
              aria-selected={itemIndex === selected} className="slash-menu-option"
              title={command.detail} aria-describedby={`${listId}-${command.id}-detail`}
              onPointerDown={event => event.preventDefault()}
              onMouseEnter={() => { index.current = itemIndex; setSelected(itemIndex); }}
              onClick={() => choose(command)}
            >
              <span className={`slash-command-icon slash-command-${command.id}`} aria-hidden="true">{command.icon}</span>
              <strong>{command.label}</strong>
              <span id={`${listId}-${command.id}-detail`} className="slash-announcement">{command.detail}</span>
            </div>;
          })}
        </div>)}
      </div>
      {!items.length && <p className="slash-menu-empty">No commands found. Keep typing or press Esc.</p>}
      <div className="slash-menu-footer" aria-hidden="true">↑↓ to choose <span>↵ apply · esc close</span></div>
    </div>}
  </>;
}
