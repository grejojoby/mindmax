import { useEffect, useRef, useState } from 'react';
import { sharesApi, type Share, type SharesApi } from './api.ts';
import { SharedNoteView } from './SharedNoteView';
import '../meetings/meetings.css';
import './sharing.css';

/** "Shared with me": notes other people on this server shared read-only with this account. */
export function SharedWithMe({ api: given, active, offline = false, target }: { api?: SharesApi; active: boolean; offline?: boolean; target?: { shareId: string; noteId: string; ownerName: string; at: number } }) {
  const api = useRef(given ?? sharesApi()).current;
  const [shares, setShares] = useState<Share[] | null>(null);
  const [open, setOpen] = useState<Share | null>(null);
  const [error, setError] = useState('');
  // A search result opens its note directly.
  useEffect(() => { if (target) setOpen({ id: target.shareId, noteId: target.noteId, noteTitle: '', kind: 'person', ownerName: target.ownerName, includeChildren: false, createdAt: '' }); }, [target]);
  useEffect(() => {
    if (!active || offline) return;
    api.sharedWithMe().then(s => { setShares(s); setError(''); }, e => setError(e instanceof Error ? e.message : 'Could not load shared notes.'));
  }, [api, active, offline]);
  if (offline) return <p role="status">Shared notes need a connection.</p>;
  if (open) return <SharedNoteView rootId={open.noteId} ownerName={open.ownerName ?? ''} read={id => api.read(open.id, id)}
    download={f => { window.location.assign(api.fileURL(open.id, f.id)); }} onBack={() => setOpen(null)} />;
  return <div className="mt">
    <h1>Shared with me</h1>
    {error && <p role="alert" className="mt-alert">{error}</p>}
    {!shares && !error && <p role="status">Loading…</p>}
    {shares && shares.length === 0 && <p>Nothing is shared with you yet. When someone on this server shares a note with you, it appears here.</p>}
    {shares && shares.length > 0 && <ul className="sh-list">{shares.map(s => <li key={s.id}>
      <button type="button" className="sh-textlink" onClick={() => setOpen(s)}>{s.noteTitle || 'Untitled'}</button>
      <span className="mt-hint"> from {s.ownerName}{s.includeChildren ? ' · with sub-notes' : ''}</span>
    </li>)}</ul>}
  </div>;
}
