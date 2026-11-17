import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { Note, Summary } from './api';
import { historyList, historyPreview, trashPage, prepareRecovery, sendRecovery, type RecoveryAction, type RecoveryIntent, type TrashPage } from './recovery-api';
import './recovery.css';
export type RecoveryProps = {
  mode: 'history' | 'trash' | 'trash-note';
  note: Note | null;
  renderPreview: (note: Note) => ReactNode;
  onApplied: (action: RecoveryAction, note: Note) => void;
  onClose: () => void;
  onDiscard: () => void;
};
const date = (value: string) => new Date(value).toLocaleString();
export function Recovery({ mode, note, renderPreview, onApplied, onClose, onDiscard }: RecoveryProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const intent = useRef<RecoveryIntent | null>(null), flight = useRef(false);
  const [versions, setVersions] = useState<Summary[] | null>(null);
  const [trash, setTrash] = useState<TrashPage | null>(null);
  const [selected, setSelected] = useState<Summary | null>(null), [preview, setPreview] = useState<Note | null>(null);
  const [error, setError] = useState(''), [readError, setReadError] = useState('');
  const [loading, setLoading] = useState(mode !== 'trash-note'), [previewLoading, setPreviewLoading] = useState(false);
  const [pending, setPending] = useState(false), [busy, setBusy] = useState(false), [reload, setReload] = useState(0);
  const [confirmRestore, setConfirmRestore] = useState(false);
  const generation = useRef(0), previewGeneration = useRef(0);
  useEffect(() => {
    const trigger = document.activeElement as HTMLElement | null;
    const element = dialog.current;
    element?.showModal();
    const warn = (event: BeforeUnloadEvent) => { if (intent.current) { event.preventDefault(); event.returnValue = ''; } };
    window.addEventListener('beforeunload', warn);
    return () => { generation.current++; previewGeneration.current++; element?.close(); (trigger?.isConnected ? trigger : document.getElementById('workspace'))?.focus(); window.removeEventListener('beforeunload', warn); };
  }, []);
  useEffect(() => {
    if (mode === 'trash-note') return;
    const token = ++generation.current;
    setLoading(true); setReadError('');
    const load = mode === 'trash' ? trashPage() : historyList(note!.id);
    load.then(result => {
      if (token !== generation.current) return;
      if (Array.isArray(result)) setVersions(result); else setTrash(result);
    }).catch(() => { if (token === generation.current) setReadError(mode === 'trash' ? 'Could not load trash.' : 'Could not load previous versions.'); })
      .finally(() => { if (token === generation.current) setLoading(false); });
    return () => { generation.current++; };
  }, [mode, note?.id, reload]);
  async function select(item: Summary) {
    if (intent.current) return;
    const token = ++previewGeneration.current;
    setSelected(item); setPreview(null); setPreviewLoading(true); setReadError(''); setConfirmRestore(false);
    try { const result = await historyPreview(item.id, item.revision); if (token === previewGeneration.current) setPreview(result); }
    catch { if (token === previewGeneration.current) setReadError('Could not load this version. Select it to retry.'); }
    finally { if (token === previewGeneration.current) setPreviewLoading(false); }
  }
  async function more() {
    if (!trash?.nextCursor || loading || intent.current) return;
    const token = ++generation.current;
    setLoading(true); setReadError('');
    try {
      const page = await trashPage(trash.nextCursor);
      if (token === generation.current) setTrash({ notes: [...trash.notes, ...page.notes], nextCursor: page.nextCursor });
    } catch { if (token === generation.current) setReadError('Could not load more trash. Try Load more again.'); }
    finally { if (token === generation.current) setLoading(false); }
  }
  async function mutate(action?: RecoveryAction, target?: Summary, revision?: number) {
    if (flight.current) return;
    if (!intent.current) {
      if (!action || !target) return;
      intent.current = prepareRecovery(action, target, revision);
    }
    const original = intent.current;
    flight.current = true; setPending(true); setBusy(true); setError('');
    try {
      const result = await sendRecovery(original);
      intent.current = null; setPending(false);
      onApplied(original.action, result);
    } catch {
      setError('The request was not acknowledged. It may already have applied. Retry sends the same request. If it is stale or unavailable, discard this pending request and reopen to refresh.');
    } finally { flight.current = false; setBusy(false); }
  }
  const close = () => { if (!intent.current) onClose(); };
  function discard() {
    if (flight.current || !intent.current) return;
    if (!window.confirm('Discard this pending request? It may already have applied on the server. Discarding does not undo it. The current state will be refreshed.')) return;
    intent.current = null; setPending(false); onDiscard();
  }
  const heading = mode === 'history' ? 'Note history' : mode === 'trash' ? 'Trash' : 'Move note to trash?';
  return <dialog ref={dialog} className="recovery-dialog" aria-labelledby="recovery-heading" onCancel={event => { event.preventDefault(); close(); }}>
    <h2 id="recovery-heading">{heading}</h2>
    {mode === 'history' && <>
      <p>Up to 20 previous content versions. Files do not rewind.</p>
      <div className="recovery-history">
        <div className="recovery-list" aria-label="Previous versions">
          {versions?.length === 0 && <p>No previous versions yet. A version is kept when you next save.</p>}
          {versions?.map(item => <button key={item.revision} aria-pressed={selected?.revision === item.revision} disabled={pending} onClick={() => void select(item)}>
            {item.title || 'Untitled'}<small>{date(item.updatedAt)} · Revision {item.revision}</small>
          </button>)}
        </div>
        <section className="recovery-preview" aria-label="Read-only version preview" aria-busy={previewLoading}>
          {previewLoading ? <p role="status">Loading version…</p> : preview ? <>
            <p className="recovery-meta">Read-only preview · Revision {preview.revision}</p>
            <div key={preview.revision} className="notes-page">{renderPreview(preview)}</div>
            <p>Restore creates a new current version. Current content remains in history. Location and files stay as they are.</p>
            {confirmRestore ? <div className="recovery-confirm"><h3>Restore revision {preview.revision}?</h3><div className="recovery-actions">
              <button disabled={pending} onClick={() => setConfirmRestore(false)}>Cancel restore</button>
              <button disabled={pending} onClick={() => void mutate('restore-version', note!, preview.revision)}>Confirm restore</button>
            </div></div> : <button disabled={pending} onClick={() => setConfirmRestore(true)}>Restore this version…</button>}
          </> : <p>Select a version to preview.</p>}
        </section>
      </div>
    </>}
    {mode === 'trash' && <>
      <p>Notes stay here until restored. Trash does not free file storage. Restored notes appear at root, without a favorite.</p>
      {trash?.notes.length === 0 && <p>Trash is empty.</p>}
      <div className="recovery-list">{trash?.notes.map(item => <div className="recovery-row" key={item.id}>
        <div>{item.title || 'Untitled'}<small>Moved to trash {date(item.deletedAt)}</small></div>
        <button disabled={pending || loading} onClick={() => void mutate('restore-trash', item)}>Restore note</button>
      </div>)}</div>
      {trash?.nextCursor && <button disabled={loading || pending} onClick={() => void more()}>Load more</button>}
    </>}
    {mode === 'trash-note' && <>
      <h3>{note?.title || 'Untitled'}</h3>
      <p>Only this note moves to trash. Its direct child notes move to root; their descendants stay with them.</p>
      <p>This note and its files will be unavailable until restored. You can restore it from Trash.</p>
      <div className="recovery-actions"><button disabled={pending} onClick={() => void mutate('trash', note!)}>Move to trash</button></div>
    </>}
    {loading && <p role="status">{mode === 'trash' ? 'Loading trash…' : 'Loading previous versions…'}</p>}
    {readError && <p role="alert">{readError}</p>}
    {readError && !selected && !trash?.nextCursor && <button disabled={pending || loading} onClick={() => setReload(v => v + 1)}>Retry loading</button>}
    {busy && <p role="status">Waiting for server acknowledgement…</p>}
    {error && <p className="recovery-error" role="alert">{error}</p>}
    <div className="recovery-actions">
      {pending ? <><button disabled={busy} onClick={discard}>Discard pending request…</button><button disabled={busy} onClick={() => void mutate()}>Retry same request</button></> : <button onClick={close}>{mode === 'trash-note' ? 'Cancel' : 'Close'}</button>}
    </div>
  </dialog>;
}
