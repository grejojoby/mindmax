import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import type { KeyboardEvent } from 'react';
import type { Note } from './api';
import { downloadNote, type ExportFormat } from './export';
import { lookupMeetings } from './export-meetings';
import './export-menu.css';

const formats: { format: ExportFormat; label: string }[] = [
  { format: 'json', label: 'JSON' },
  { format: 'markdown', label: 'Markdown' },
  { format: 'text', label: 'Text' },
];

export function ExportMenu({ note }: { note: Note }) {
  const [open, setOpen] = useState(false);
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const items = useRef<(HTMLButtonElement | null)[]>([]);
  const suppressHover = useRef(false);
  const pinned = useRef(false);
  const pendingFocus = useRef<number | null>(null);
  const id = useId();

  function close(restoreFocus = false) {
    pinned.current = false;
    pendingFocus.current = null;
    setOpen(false);
    if (restoreFocus) trigger.current?.focus();
  }

  function openAt(index: number) {
    pinned.current = true;
    if (open) items.current[index]?.focus();
    else {
      pendingFocus.current = index;
      setOpen(true);
    }
  }

  useLayoutEffect(() => {
    if (open && pendingFocus.current !== null) {
      items.current[pendingFocus.current]?.focus();
      pendingFocus.current = null;
    }
  }, [open]);

  useEffect(() => {
    if (!open) return;
    function dismiss(event: PointerEvent) {
      if (event.target instanceof Node && !root.current?.contains(event.target)) close();
    }
    function escape(event: globalThis.KeyboardEvent) {
      if (event.key === 'Tab') {
        // A hover-open menu can coexist with focus elsewhere in the editor.
        close(items.current.includes(document.activeElement as HTMLButtonElement));
        return;
      }
      if (event.key !== 'Escape') return;
      const ownsFocus = !!root.current?.contains(document.activeElement);
      if (ownsFocus) {
        event.preventDefault();
        event.stopPropagation();
      }
      suppressHover.current = true;
      close(ownsFocus);
    }
    document.addEventListener('pointerdown', dismiss, true);
    document.addEventListener('keydown', escape, true);
    return () => {
      document.removeEventListener('pointerdown', dismiss, true);
      document.removeEventListener('keydown', escape, true);
    };
  }, [open]);

  function navigate(event: KeyboardEvent) {
    const index = items.current.findIndex(item => item === document.activeElement);
    let next: number | undefined;
    if (event.key === 'ArrowDown') next = (index + 1) % formats.length;
    if (event.key === 'ArrowUp') next = (index + formats.length - 1) % formats.length;
    if (event.key === 'Home') next = 0;
    if (event.key === 'End') next = formats.length - 1;
    if (next !== undefined) {
      event.preventDefault();
      items.current[next]?.focus();
    }
  }

  return <div className="notes-download" ref={root}
    onPointerEnter={event => {
      if (event.pointerType === 'mouse' && !suppressHover.current) setOpen(true);
    }}
    onPointerLeave={() => {
      suppressHover.current = false;
      if (!pinned.current && !items.current.includes(document.activeElement as HTMLButtonElement)) close();
    }}
    onBlur={event => {
      if (!event.currentTarget.contains(event.relatedTarget as Node | null)) close();
    }}>
    <button ref={trigger} id={`${id}-trigger`} type="button" className="notes-download-trigger"
      aria-haspopup="menu" aria-expanded={open} aria-controls={open ? `${id}-menu` : undefined}
      onClick={() => {
        if (pinned.current && open) close();
        else openAt(0);
      }}
      onKeyDown={event => {
        if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
          event.preventDefault();
          openAt(event.key === 'ArrowUp' ? formats.length - 1 : 0);
        }
      }}>
      <svg width="14" height="14" viewBox="0 0 16 16" fill="none" stroke="currentColor" strokeWidth="1.4" aria-hidden="true">
        <path d="M8 2v8m-3-3 3 3 3-3M3 10v3h10v-3" />
      </svg>
      Download
    </button>
    {open && <div className="notes-download-popup">
      <div id={`${id}-menu`} role="menu" aria-labelledby={`${id}-trigger`} className="notes-download-menu" onKeyDown={navigate}>
        {formats.map(({ format, label }, index) => <button key={format} type="button" role="menuitem" tabIndex={-1}
          ref={element => { items.current[index] = element; }}
          onClick={() => { suppressHover.current = true; close(true); void (format === 'json' ? Promise.resolve(undefined) : lookupMeetings(note)).then(meetings => downloadNote(note, format, meetings)); }}>
          {label}
        </button>)}
      </div>
    </div>}
  </div>;
}
