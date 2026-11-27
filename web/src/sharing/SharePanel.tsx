import { useEffect, useRef, useState } from 'react';
import { shareURL, sharesApi, type Contact, type Inherited, type Item, type Share, type SharesApi } from './api.ts';
import '../meetings/meetings.css';
import './sharing.css';

/** The Share dialog for one note (docs/design/sharing-storyboard.md). */
export function SharePanel({ noteId, noteTitle, onClose, api: given }: { noteId: string; noteTitle: string; onClose: () => void; api?: SharesApi }) {
  const api = useRef(given ?? sharesApi()).current;
  const [include, setInclude] = useState(false);
  const [preview, setPreview] = useState<{ notes: Item[]; truncated: boolean } | null>(null);
  const [shares, setShares] = useState<Share[]>([]);
  const [inherited, setInherited] = useState<Inherited | null>(null);
  const [people, setPeople] = useState<Contact[]>([]);
  const [person, setPerson] = useState('');
  const [canEdit, setCanEdit] = useState(false);
  const [link, setLink] = useState('');
  const [error, setError] = useState('');
  const [status, setStatus] = useState('');
  const [busy, setBusy] = useState(false);
  const dialog = useRef<HTMLDivElement>(null);
  const fail = (e: unknown) => setError(e instanceof Error ? e.message : 'Something went wrong.');
  const reload = () => api.listWithProject(noteId).then(r => { setShares(r.shares); setInherited(r.project); }, fail);

  useEffect(() => { void reload(); api.directory().then(setPeople, fail); dialog.current?.focus(); }, [noteId]);
  useEffect(() => { setPreview(null); api.preview(noteId, include).then(setPreview, fail); }, [noteId, include]);
  useEffect(() => { const k = (e: KeyboardEvent) => { if (e.key === 'Escape') onClose(); }; window.addEventListener('keydown', k); return () => window.removeEventListener('keydown', k); }, [onClose]);

  async function run(fn: () => Promise<void>) { setBusy(true); setError(''); setStatus(''); try { await fn(); } catch (e) { fail(e); } finally { setBusy(false); } }
  const files = preview?.notes.reduce((n, i) => n + (i.files ?? 0), 0) ?? 0;

  return <div className="sh-backdrop" onClick={e => { if (e.target === e.currentTarget) onClose(); }}>
    <div className="sh-dialog mt" role="dialog" aria-modal="true" aria-labelledby="sh-title" tabIndex={-1} ref={dialog}>
      <h2 id="sh-title">Share “{noteTitle || 'Untitled'}”</h2>
      <p className="mt-hint">People you share with can read and download. Choose Can edit to let a person change the text too; links and projects are always read-only. Copies they download stay with them after you stop sharing.</p>
      <label className="mt-check"><input type="checkbox" checked={include} onChange={e => setInclude(e.target.checked)} /> <span>Include sub-notes (also ones added later)</span></label>
      <section aria-label="What will be visible" className="sh-preview">
        {!preview ? <p role="status">Checking what will be shared…</p> : <>
          <p><strong>Visible:</strong> {preview.notes.length}{preview.truncated ? '+' : ''} {preview.notes.length === 1 ? 'note' : 'notes'} and {files} {files === 1 ? 'file' : 'files'}. No history, trash or other notes.</p>
          <ul>{preview.notes.slice(0, 12).map(n => <li key={n.id}>{n.title || 'Untitled'}{n.files ? ` · ${n.files} ${n.files === 1 ? 'file' : 'files'}` : ''}</li>)}</ul>
          {preview.notes.length > 12 && <p className="mt-hint">and {preview.notes.length - 12} more</p>}
        </>}
      </section>

      <h3>With a person on this server</h3>
      {people.length === 0 ? <p className="mt-hint">No one else has an account here yet. The administrator can add people in Settings → People.</p> : <div className="mt-actions">
        <label className="sh-sr" htmlFor="sh-person">Person</label>
        <select id="sh-person" value={person} onChange={e => setPerson(e.target.value)}>
          <option value="">Choose a person…</option>
          {people.map(p => <option key={p.id} value={p.id}>{p.name} ({p.email})</option>)}
        </select>
        <label className="sh-sr" htmlFor="sh-access">Access</label>
        <select id="sh-access" value={canEdit ? 'edit' : 'read'} onChange={e => setCanEdit(e.target.value === 'edit')}>
          <option value="read">Can read</option>
          <option value="edit">Can edit</option>
        </select>
        <button type="button" className="primary" disabled={busy || !person} onClick={() => void run(async () => { const s = await api.shareWith(noteId, person, include, canEdit); setStatus(`Shared with ${s.recipientName}${s.canEdit ? ', who can edit' : ''}.`); setPerson(''); setCanEdit(false); await reload(); })}>Share</button>
      </div>}

      <h3>With a secret link</h3>
      <p className="mt-hint">Anyone with the link can read {include ? 'the note and its sub-notes' : 'the note'} without an account, until you turn it off.</p>
      <div className="mt-actions"><button type="button" className="secondary" disabled={busy} onClick={() => void run(async () => { const r = await api.createLink(noteId, include); setLink(shareURL(window.location.origin, r.token)); await reload(); })}>Create link</button></div>
      {link && <div className="sh-link">
        <label htmlFor="sh-link-url">Copy this link now; it is shown only once.</label>
        <input id="sh-link-url" readOnly value={link} onFocus={e => e.target.select()} />
        <button type="button" className="secondary" onClick={() => void navigator.clipboard?.writeText(link).then(() => setStatus('Link copied.'), () => setStatus('Select the link and copy it.'))}>Copy</button>
      </div>}

      <h3>Shared now</h3>
      {shares.length === 0 ? <p className="mt-hint">Not shared.</p> : <ul className="sh-list">{shares.map(s => <li key={s.id}>
        <span>{s.kind === 'link' ? `Secret link, created ${new Date(s.createdAt).toLocaleDateString()}` : `${s.recipientName} (${s.recipientEmail})`}{s.includeChildren ? ' · with sub-notes' : ''}{s.canEdit ? ' · can edit' : ''}</span>
        {s.kind === 'person' && s.recipientId && <button type="button" className="secondary" disabled={busy} onClick={() => void run(async () => { await api.shareWith(noteId, s.recipientId!, s.includeChildren, !s.canEdit); setStatus(s.canEdit ? `${s.recipientName} can now only read it.` : `${s.recipientName} can now edit it.`); await reload(); })}>{s.canEdit ? 'Make read-only' : 'Allow editing'}</button>}
        <button type="button" className="secondary" disabled={busy} onClick={() => void run(async () => { await api.revoke(s.id); setStatus(s.kind === 'link' ? 'The link no longer works.' : `${s.recipientName} can no longer read it.`); await reload(); })}>{s.kind === 'link' ? 'Turn off' : 'Stop sharing'}</button>
      </li>)}</ul>}
      {inherited && inherited.people.length > 0 && <p className="mt-hint">Also readable through the project “{inherited.projectName}”: {inherited.people.join(', ')}. Change this in Settings → Projects.</p>}

      {error && <p role="alert" className="mt-alert">{error}</p>}
      <p role="status">{status}</p>
      <div className="mt-actions"><button type="button" className="secondary" onClick={onClose}>Done</button></div>
    </div>
  </div>;
}
