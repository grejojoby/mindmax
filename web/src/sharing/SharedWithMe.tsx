import { useEffect, useRef, useState } from 'react';
import { sharesApi, type Share, type SharedProject, type SharesApi } from './api.ts';
import { SharedNoteView } from './SharedNoteView';
import '../meetings/meetings.css';
import './sharing.css';

/** "Shared with me": notes other people on this server shared with this account (read-only, or editable: L3). */
export function SharedWithMe({ api: given, active, offline = false, target }: { api?: SharesApi; active: boolean; offline?: boolean; target?: { shareId: string; noteId: string; ownerName: string; at: number } }) {
  const api = useRef(given ?? sharesApi()).current;
  const [shares, setShares] = useState<Share[] | null>(null);
  const [open, setOpen] = useState<Share | null>(null);
  // A shared project (P7.4): its top-level notes, and the one opened from it.
  const [project, setProject] = useState<{ share: Share; data: SharedProject | null } | null>(null);
  const [error, setError] = useState('');
  // A search result opens its note directly.
  useEffect(() => { if (target) setOpen({ id: target.shareId, noteId: target.noteId, noteTitle: '', kind: 'person', ownerName: target.ownerName, includeChildren: false, createdAt: '' }); }, [target]);
  useEffect(() => {
    if (!active || offline) return;
    api.sharedWithMe().then(s => { setShares(s); setError(''); }, e => setError(e instanceof Error ? e.message : 'Could not load shared notes.'));
  }, [api, active, offline]);
  if (offline) return <p role="status">Shared notes need a connection.</p>;
  if (open && project && open.id === project.share.id) return <SharedNoteView rootId={open.noteId} ownerName={open.ownerName ?? ''} read={id => api.read(open.id, id)}
    download={f => { window.location.assign(api.fileURL(open.id, f.id)); }} onBack={() => setOpen(null)} backLabel={project.share.projectName || 'Project'} />;
  if (project) return <div className="mt">
    <p className="mt-hint"><button type="button" className="sh-textlink" onClick={() => setProject(null)}>All shared notes</button></p>
    <h1>{project.share.projectName || 'Project'}</h1>
    <p className="mt-hint">Project shared by {project.share.ownerName} · read-only · every note in it, with sub-notes and files</p>
    {error && <p role="alert" className="mt-alert">{error}</p>}
    {!project.data && !error && <p role="status">Loading…</p>}
    {project.data && project.data.notes.length === 0 && <p>This project has no notes yet.</p>}
    {project.data && project.data.notes.length > 0 && <ul className="sh-list">{project.data.notes.map(n => <li key={n.id}>
      <button type="button" className="sh-textlink" onClick={() => setOpen({ ...project.share, noteId: n.id, noteTitle: n.title })}>{n.title || 'Untitled'}</button>
    </li>)}</ul>}
    {project.data?.truncated && <p className="mt-hint">Showing the first 500 notes.</p>}
  </div>;
  if (open) return <SharedNoteView rootId={open.noteId} ownerName={open.ownerName ?? ''} read={id => api.read(open.id, id)}
    download={f => { window.location.assign(api.fileURL(open.id, f.id)); }} onBack={() => setOpen(null)} save={(id, body) => api.save(open.id, id, body)} />;
  return <div className="mt">
    <h1>Shared with me</h1>
    {error && <p role="alert" className="mt-alert">{error}</p>}
    {!shares && !error && <p role="status">Loading…</p>}
    {shares && shares.length === 0 && <p>Nothing is shared with you yet. When someone on this server shares a note with you, it appears here.</p>}
    {shares && shares.length > 0 && <ul className="sh-list">{shares.map(s => <li key={s.id}>
      {s.kind === 'project' ? <>
        <button type="button" className="sh-textlink" onClick={() => {
          setProject({ share: s, data: null }); setError('');
          api.sharedProject(s.id).then(data => setProject({ share: s, data }), e => setError(e instanceof Error ? e.message : 'Could not open the project.'));
        }}>{s.projectName || 'Project'}</button>
        <span className="mt-hint"> project from {s.ownerName}</span>
      </> : <>
        <button type="button" className="sh-textlink" onClick={() => setOpen(s)}>{s.noteTitle || 'Untitled'}</button>
        <span className="mt-hint"> from {s.ownerName}{s.includeChildren ? ' · with sub-notes' : ''}{s.canEdit ? ' · you can edit' : ''}</span>
      </>}
    </li>)}</ul>}
  </div>;
}
