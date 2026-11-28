import { useEffect, useRef, useState } from 'react';
import { EMOJI, emojiName, readRecentIcons, rememberIcon, searchEmoji } from './emoji.ts';
import './icons.css';

/** The icon picker (frame 2): search, recent icons, emoji by group, Remove. */
export function IconPicker({ open, current, recentKey, onPick, onClose }: {
  open: boolean; current: string | null; recentKey: string;
  onPick: (icon: string | null) => void; onClose: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const restore = useRef<HTMLElement | null>(null);
  const [query, setQuery] = useState('');
  const [recent, setRecent] = useState<string[]>([]);
  useEffect(() => {
    const d = dialog.current;
    if (!d) return;
    if (open && !d.open) { restore.current = document.activeElement as HTMLElement | null; setQuery(''); setRecent(readRecentIcons(globalThis.localStorage, recentKey)); d.showModal(); }
    else if (!open && d.open) { d.close(); restore.current?.focus?.(); }
  }, [open, recentKey]);
  const pick = (icon: string | null) => {
    if (icon) {
      const next = rememberIcon(recent, icon);
      try { localStorage.setItem(recentKey, JSON.stringify(next)); } catch { /* per-device convenience */ }
    }
    onPick(icon);
  };
  const found = searchEmoji(query);
  const grid = (items: { e: string; n: string }[]) => <div className="icon-grid" role="group">
    {items.map(x => <button key={x.e} type="button" className={'icon-cell' + (x.e === current ? ' is-current' : '')} aria-label={x.n} title={x.n} onClick={() => pick(x.e)}>{x.e}</button>)}
  </div>;
  return <dialog ref={dialog} className="icon-picker" aria-labelledby="icon-picker-title" onCancel={e => { e.preventDefault(); onClose(); }} onClick={e => { if (e.target === dialog.current) onClose(); }}>
    <div className="icon-picker-head">
      <h2 id="icon-picker-title">Choose an icon</h2>
      {current && <button type="button" className="icon-remove" onClick={() => pick(null)}>Remove</button>}
    </div>
    <input className="icon-search" type="search" placeholder="Search icons" value={query} onChange={e => setQuery(e.target.value)} aria-label="Search icons" autoFocus />
    <div className="icon-scroll">
      {query.trim() ? (found.length ? grid(found) : <p className="icon-empty">No icons match “{query.trim()}”.</p>) : <>
        {recent.length > 0 && <><h3>Recent</h3>{grid(recent.map(e => ({ e, n: emojiName(e) })))}</>}
        {EMOJI.map(g => <div key={g.group}><h3>{g.group}</h3>{grid(g.items)}</div>)}
      </>}
    </div>
  </dialog>;
}
