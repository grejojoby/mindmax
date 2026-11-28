import { useEffect, useRef } from 'react';
import { formatCombo, formatKeys, SHORTCUTS, WRITING } from './keymap.ts';
import './keys.css';

/** The shortcut sheet (frame 6): every key, grouped, in this platform's notation. */
export function ShortcutSheet({ open, onClose, mac, available }: { open: boolean; onClose: () => void; mac: boolean; available: (id: string) => boolean }) {
  const dialog = useRef<HTMLDialogElement>(null);
  const restore = useRef<HTMLElement | null>(null);
  useEffect(() => {
    const d = dialog.current;
    if (!d) return;
    if (open && !d.open) { restore.current = document.activeElement as HTMLElement | null; d.showModal(); }
    else if (!open && d.open) { d.close(); restore.current?.focus?.(); }
  }, [open]);
  const groups = (['General', 'Navigate'] as const).map(group => ({ group, items: SHORTCUTS.filter(s => s.group === group && available(s.id)) }));
  return <dialog ref={dialog} className="shortcut-sheet" aria-labelledby="shortcut-title" onCancel={e => { e.preventDefault(); onClose(); }} onClick={e => { if (e.target === dialog.current) onClose(); }}>
    <div className="shortcut-head">
      <h2 id="shortcut-title">Keyboard shortcuts</h2>
      <button type="button" className="shortcut-close" aria-label="Close" onClick={onClose}>✕</button>
    </div>
    <div className="shortcut-groups">
      {groups.map(({ group, items }) => <section key={group}>
        <h3>{group}</h3>
        <dl>{items.map(s => <div key={s.id}><dt>{s.label}{s.note && <span className="shortcut-note"> · {s.note}</span>}</dt><dd><kbd>{formatCombo(s.combos[0], mac)}</kbd></dd></div>)}</dl>
      </section>)}
      <section>
        <h3>Write</h3>
        <dl>{WRITING.map(w => <div key={w.label}><dt>{w.label}</dt><dd><kbd>{formatKeys(w.keys, mac)}</kbd></dd></div>)}</dl>
      </section>
    </div>
    <p className="shortcut-foot">Shortcuts wait while you are composing text with an input method (for example Hindi). Browser keys such as {mac ? '⌘T, ⌘W and ⌘L' : 'Ctrl+T, Ctrl+W and Ctrl+L'} stay the browser's.</p>
  </dialog>;
}
