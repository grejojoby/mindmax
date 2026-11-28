import { useEffect, useState } from 'react';
import { backlinks, type NavigationItem } from './navigation-api';

/** "Linked from · N" at the foot of a note (proposal 10); hidden when nothing links here. */
export function Backlinks({ noteId, refresh, open }: { noteId: string; refresh: number; open: (item: NavigationItem) => void }) {
  const [items, setItems] = useState<NavigationItem[]>([]);
  useEffect(() => {
    let live = true;
    setItems([]);
    backlinks(noteId).then(list => { if (live) setItems(list); }, () => { if (live) setItems([]); });
    return () => { live = false; };
  }, [noteId, refresh]);
  if (!items.length) return null;
  return <section className="backlinks" aria-labelledby="backlinks-title">
    <h2 id="backlinks-title">Linked from · {items.length}</h2>
    <ul>{items.map(item => <li key={item.id}><button type="button" onClick={() => open(item)}>
      {item.icon && <span className="nav-icon" aria-hidden="true">{item.icon}</span>}{item.title || 'Untitled'}
    </button></li>)}</ul>
  </section>;
}
