import { useEffect, useState } from 'react';
import { navigationPage, type NavigationItem } from '../notes/navigation-api';

/** Sub-notes listed at the end of their parent page, with ＋ Add sub-note (UI refresh 11). */
export function SubNotes({ noteId, refresh, open, add }: { noteId: string; refresh: number; open: (item: NavigationItem) => void; add?: () => void }) {
  const [items, setItems] = useState<NavigationItem[] | null>(null);
  useEffect(() => {
    let live = true;
    navigationPage('parentId=' + noteId).then(p => { if (live) setItems(p.items); }, () => { if (live) setItems(null); });
    return () => { live = false; };
  }, [noteId, refresh]);
  if (!items) return null;
  if (!items.length && !add) return null;
  return <section className="sub-notes" aria-labelledby="sub-notes-title">
    <h2 id="sub-notes-title">Sub-notes{items.length ? ` · ${items.length}` : ''}</h2>
    <ul>{items.map(item => <li key={item.id}><button type="button" onClick={() => open(item)}>
      {item.icon && <span className="nav-icon" aria-hidden="true">{item.icon}</span>}{item.title || 'Untitled'}
    </button></li>)}</ul>
    {add && <button type="button" className="sub-notes-add" onClick={add}>＋ Add sub-note</button>}
  </section>;
}
