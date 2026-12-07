import { useEffect, useRef, useState } from 'react';
import { STARTERS } from './templates.ts';
import './templates.css';

/** First use (storyboard frame 3): nothing is created until Add or Create empty. `exists`: opened from a list's footer link. */
export function StarterDialog({ open, exists, onAdd, onCreateEmpty, onNotNow, onNever }: {
  open: boolean; exists: boolean;
  onAdd: (titles: string[]) => void; onCreateEmpty: () => void; onNotNow: () => void; onNever: () => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  const [ticked, setTicked] = useState(() => new Set(STARTERS.map(s => s.title)));
  useEffect(() => {
    const d = dialog.current;
    if (!d) return;
    if (open && !d.open) { setTicked(new Set(STARTERS.map(s => s.title))); d.showModal(); } else if (!open && d.open) d.close();
  }, [open]);
  return <dialog ref={dialog} className="tpl-dialog" aria-labelledby="tpl-starter-title" onCancel={e => { e.preventDefault(); onNotNow(); }}>
    <h2 id="tpl-starter-title">{exists ? 'Add starter templates' : 'You have no templates yet'}</h2>
    <p>{exists ? 'Adds the ticked starters that are not already under Templates.' : 'Add the starter set? These are ordinary notes under a new Templates note. You can edit or delete them.'}</p>
    <ul className="tpl-starters">{STARTERS.map(s => <li key={s.title}><label>
      <input type="checkbox" checked={ticked.has(s.title)} onChange={e => setTicked(t => { const n = new Set(t); if (e.target.checked) n.add(s.title); else n.delete(s.title); return n; })} />{s.title}
    </label></li>)}</ul>
    <div className="tpl-actions">
      <button type="button" autoFocus disabled={!ticked.size} onClick={() => onAdd(STARTERS.filter(s => ticked.has(s.title)).map(s => s.title))}>Add</button>
      {!exists && <button type="button" onClick={onCreateEmpty}>Create empty Templates note</button>}
      <button type="button" onClick={onNotNow}>Not now</button>
    </div>
    {!exists && <button type="button" className="tpl-link" onClick={onNever}>Don’t offer again on this device</button>}
  </dialog>;
}
