import { useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react';
import './menu.css';

export type MenuItem = {
  label: string;
  onSelect: () => void;
  disabled?: boolean;
  /** Drawn in the error colour after a separator (Move to Trash). */
  danger?: boolean;
  separatorBefore?: boolean;
  /** Only shown on narrow screens, where the item's own button is hidden (Share in the note header). */
  narrowOnly?: boolean;
  hint?: string;
};

/** A ⋯ button with a menu (arrow keys, Home/End, Escape, outside click). `extra` is drawn under the items. */
export function MenuButton({ label, items, extra, className = '', triggerText = '⋯', align = 'end', onOpenChange }: {
  label: string; items: MenuItem[]; extra?: ReactNode; className?: string; triggerText?: ReactNode; align?: 'start' | 'end';
  onOpenChange?: (open: boolean) => void;
}) {
  const [open, setOpenState] = useState(false);
  const setOpen = (value: boolean) => { setOpenState(value); onOpenChange?.(value); };
  const root = useRef<HTMLDivElement>(null);
  const trigger = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const focusAt = useRef<number | null>(null);
  const id = useId();
  const entries = () => Array.from(list.current?.querySelectorAll<HTMLButtonElement>('[role=menuitem]:not(:disabled)') ?? []).filter(b => b.offsetParent !== null || !b.closest('.menu-narrow-only'));
  useLayoutEffect(() => {
    if (open && focusAt.current !== null) {
      const all = entries();
      all[focusAt.current < 0 ? all.length - 1 : focusAt.current]?.focus();
      focusAt.current = null;
    }
  }, [open]);
  useEffect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => { if (e.target instanceof Node && !root.current?.contains(e.target)) setOpen(false); };
    document.addEventListener('pointerdown', away, true);
    return () => document.removeEventListener('pointerdown', away, true);
  }, [open]);
  const close = (restore = true) => { setOpen(false); if (restore) trigger.current?.focus(); };
  return <div className={'menu ' + className} ref={root}
    onKeyDown={e => {
      if (!open) return;
      if (e.key === 'Escape') { e.preventDefault(); e.stopPropagation(); close(); return; }
      if (e.key === 'Tab') { setOpen(false); return; }
      const all = entries();
      const at = all.indexOf(document.activeElement as HTMLButtonElement);
      const next = e.key === 'ArrowDown' ? (at + 1) % all.length : e.key === 'ArrowUp' ? (at - 1 + all.length) % all.length : e.key === 'Home' ? 0 : e.key === 'End' ? all.length - 1 : null;
      if (next !== null && all.length && (document.activeElement as HTMLElement | null)?.tagName !== 'SELECT') { e.preventDefault(); all[next]?.focus(); }
    }}>
    <button ref={trigger} type="button" className="menu-trigger" aria-label={label} title={label} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined}
      onClick={() => { focusAt.current = null; setOpen(!open); }}
      onKeyDown={e => { if (e.key === 'ArrowDown' || e.key === 'ArrowUp') { e.preventDefault(); focusAt.current = e.key === 'ArrowUp' ? -1 : 0; setOpen(true); } }}>
      {triggerText}
    </button>
    {open && <div className={'menu-popup menu-' + align}>
      <div id={id} ref={list} role="menu" aria-label={label}>
        {items.map(item => <div key={item.label} className={item.narrowOnly ? 'menu-narrow-only' : undefined}>
          {item.separatorBefore && <hr className="menu-separator" />}
          <button type="button" role="menuitem" tabIndex={-1} disabled={item.disabled} className={item.danger ? 'menu-danger' : undefined}
            onClick={() => { close(false); item.onSelect(); }}>
            <span>{item.label}</span>{item.hint && <kbd>{item.hint}</kbd>}
          </button>
        </div>)}
      </div>
      {extra && <div className="menu-extra">{extra}</div>}
    </div>}
  </div>;
}
