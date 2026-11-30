import { useEffect, useRef, useState, type ReactNode } from 'react';
import type { Note, Summary } from './api';
import { historyList, historyPreview, trashPage, prepareRecovery, sendRecovery, notePurgePreview, trashPurgePreview, preparePurge, prepareEmpty, sendPurge, type RecoveryAction, type RecoveryIntent, type TrashPage, type TrashSummary, type PurgePreview, type PurgeIntent } from './recovery-api';
import { formatBytes } from '../meetings/format';
import { plural, purgeFacts } from './recovery-api';
import { Icon } from '../ui/icons';
import './recovery.css';
export type RecoveryProps = {
  mode: 'history' | 'trash' | 'trash-note';
  note: Summary | null;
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
  // Permanent deletion: the trashed note (or the whole trash) being confirmed, its server preview and the pending request.
  const [purgeTarget, setPurgeTarget] = useState<TrashSummary | 'all' | null>(null);
  const [purgeInfo, setPurgeInfo] = useState<{ preview: PurgePreview; notes?: number; asOf?: string | null } | null>(null);
  const [purgeLoad, setPurgeLoad] = useState(0), [purgeReadError, setPurgeReadError] = useState('');
  const [announce, setAnnounce] = useState('');
  const purgeIntent = useRef<PurgeIntent | null>(null), purged = useRef({ deleted: 0, freed: 0 });
  const generation = useRef(0), previewGeneration = useRef(0);
  useEffect(() => {
    const trigger = document.activeElement as HTMLElement | null;
    const element = dialog.current;
    element?.showModal();
    const warn = (event: BeforeUnloadEvent) => { if (intent.current || purgeIntent.current) { event.preventDefault(); event.returnValue = ''; } };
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
  useEffect(() => {
    if (!purgeTarget) return;
    const token = ++generation.current;
    setPurgeInfo(null); setPurgeReadError('');
    const load = purgeTarget === 'all' ? trashPurgePreview() : notePurgePreview(purgeTarget.id).then(r => ({ preview: r.preview, notes: r.notes }));
    load.then(info => { if (token === generation.current) setPurgeInfo(info); })
      .catch(() => { if (token === generation.current) setPurgeReadError("Couldn't load what will be removed."); });
    return () => { generation.current++; };
  }, [purgeTarget, purgeLoad]);
  // Sends the pending purge request (or the next Empty trash batch) and keeps its exact body on an unknown outcome.
  async function purge() {
    if (flight.current || !purgeTarget) return;
    if (!purgeIntent.current) {
      if (purgeTarget === 'all') { if (!purgeInfo?.asOf) return; purgeIntent.current = prepareEmpty(purgeInfo.asOf); }
      else purgeIntent.current = preparePurge(purgeTarget);
      purged.current = { deleted: 0, freed: 0 };
    }
    flight.current = true; setPending(true); setBusy(true); setError('');
    try {
      for (;;) {
        const sent = purgeIntent.current!;
        const result = await sendPurge(sent);
        purged.current = { deleted: purged.current.deleted + result.deleted, freed: purged.current.freed + result.freedBytes };
        if (sent.kind === 'empty' && result.remaining && result.deleted > 0) { purgeIntent.current = prepareEmpty(sent.asOf); continue; }
        break;
      }
      purgeIntent.current = null; setPending(false);
      const { deleted, freed } = purged.current;
      const removedID = purgeTarget === 'all' ? null : purgeTarget.id;
      setTrash(page => page && (removedID ? { ...page, notes: page.notes.filter(n => n.id !== removedID) } : { notes: [], nextCursor: null }));
      setPurgeTarget(null); setPurgeInfo(null);
      setAnnounce(`Deleted ${plural(deleted, 'note')} forever.${freed ? ` ${formatBytes(freed)} freed.` : ''}`);
      if (!removedID) setReload(v => v + 1);
      requestAnimationFrame(() => document.getElementById('recovery-heading')?.focus());
    } catch (reason) {
      const failure = reason as { status?: number; data?: { code?: unknown } };
      if (failure.status === 409 && failure.data?.code === 'meeting-busy') { purgeIntent.current = null; setPending(false); setError('A meeting in this note is being processed. Delete it forever when processing has finished.'); }
      else if (failure.status === 409 || failure.status === 404) { purgeIntent.current = null; setPending(false); setError('This note changed or is no longer in Trash. Nothing was deleted. Close and reopen Trash to see it now.'); }
      else setError("The server didn't confirm. It may already be deleted. Retry sends the same request and is safe.");
    } finally { flight.current = false; setBusy(false); }
  }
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
  const close = () => { if (!intent.current && !purgeIntent.current) onClose(); };
  function discard() {
    if (flight.current || (!intent.current && !purgeIntent.current)) return;
    if (!window.confirm('Discard this pending request? It may already have applied on the server. Discarding does not undo it. The current state will be refreshed.')) return;
    if (purgeIntent.current) {
      purgeIntent.current = null; setPending(false); setError(''); setPurgeTarget(null); setPurgeInfo(null);
      setAnnounce('Pending request discarded. Trash refreshed; this did not confirm a deletion.'); setReload(v => v + 1);
      return;
    }
    intent.current = null; setPending(false); onDiscard();
  }
  const purgeName = purgeTarget && purgeTarget !== 'all' ? `“${purgeTarget.title || 'Untitled'}”` : '';
  const heading = mode === 'history' ? 'Note history' : mode === 'trash' ? 'Trash' : 'Move note to trash?';
  return <dialog ref={dialog} className={'recovery-dialog' + (mode === 'trash-note' ? ' recovery-compact' : '')} aria-labelledby="recovery-heading" onCancel={event => { event.preventDefault(); close(); }}>
    <div className="recovery-head">
      <h2 id="recovery-heading" tabIndex={-1}>{heading}</h2>
      {mode === 'trash' && !purgeTarget && !!trash?.notes.length && <button type="button" disabled={pending || loading} onClick={() => { setAnnounce(''); setError(''); setPurgeTarget('all'); }}>Empty trash…</button>}
    </div>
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
    {mode === 'trash' && !purgeTarget && <>
      <p>Notes stay here until you restore or delete them. Restored notes appear at root.</p>
      {announce && <p className="recovery-status" role="status">{announce}</p>}
      {trash?.notes.length === 0 && <p>Trash is empty.</p>}
      {!!trash?.notes.length && <div className="recovery-table" role="table" aria-label="Notes in trash">
        <div className="recovery-thead" role="row"><span role="columnheader">Note</span><span role="columnheader" className="recovery-when">Moved to trash</span><span role="columnheader" className="recovery-acts">Actions</span></div>
        {trash.notes.map(item => <div className="recovery-trow" role="row" key={item.id}>
          <span role="cell" className="recovery-title">{item.title || 'Untitled'}{item.subNotes ? <span className="recovery-sub"> · {item.subNotes === 1 ? '1 sub-note' : `${item.subNotes} sub-notes`}</span> : null}<small>{date(item.deletedAt)}</small></span>
          <span role="cell" className="recovery-when">{date(item.deletedAt)}</span>
          <span role="cell" className="recovery-acts">
            <button type="button" className="recovery-icon" aria-label={`Restore “${item.title || 'Untitled'}”`} title="Restore note" disabled={pending || loading} onClick={() => void mutate('restore-trash', item)}><Icon name="restore" /></button>
            <button type="button" className="recovery-icon danger" aria-label={`Delete “${item.title || 'Untitled'}” forever…`} title="Delete forever…" disabled={pending || loading} onClick={() => { setAnnounce(''); setError(''); setPurgeTarget(item); }}><Icon name="trash" /></button>
          </span>
        </div>)}
      </div>}
      {trash?.nextCursor && <button disabled={loading || pending} onClick={() => void more()}>Load more</button>}
    </>}
    {mode === 'trash' && purgeTarget && <section aria-labelledby="purge-heading">
      <h3 id="purge-heading">{purgeTarget === 'all' ? 'Empty trash?' : `Delete ${purgeName} forever?`}</h3>
      {!purgeInfo && !purgeReadError && <p role="status">Loading what will be removed…</p>}
      {purgeReadError && <p className="recovery-error" role="alert">{purgeReadError} <button type="button" onClick={() => setPurgeLoad(v => v + 1)}>Retry</button></p>}
      {purgeInfo && purgeTarget === 'all' && purgeInfo.notes === 0 && <p>Trash is empty.</p>}
      {purgeInfo && (purgeTarget !== 'all' || !!purgeInfo.notes) && <>
        <p>{purgeTarget === 'all' ? 'Everything in Trash right now:' : 'This removes from the server:'}</p>
        <ul className="recovery-facts">{purgeFacts(purgeInfo.preview, purgeTarget === 'all' ? purgeInfo.notes : undefined, purgeTarget === 'all' ? 0 : Math.max(0, (purgeInfo.notes ?? 1) - 1)).map(f => <li key={f}>{f}</li>)}</ul>
        {purgeTarget === 'all' && <p>Notes moved to trash after you opened this aren't included.</p>}
        <p className="recovery-notice">This can't be undone. Copies in backups, exports and Git history are not removed.</p>
      </>}
      {!pending && <div className="recovery-actions">
        <button type="button" autoFocus disabled={busy} onClick={() => { setPurgeTarget(null); setError(''); }}>Cancel</button>
        <button type="button" className="recovery-danger" disabled={busy || !purgeInfo || (purgeTarget === 'all' && !purgeInfo.notes)} onClick={() => void purge()}>
          {purgeTarget === 'all' ? `Delete ${plural(purgeInfo?.notes ?? 0, 'note')} forever` : 'Delete forever'}
        </button>
      </div>}
    </section>}
    {mode === 'trash-note' && <>
      <p>“{note?.title || 'Untitled'}” and all of its sub-notes move to trash.</p>
      <p>Restoring it from Trash brings its sub-notes back in place.</p>
    </>}
    {loading && <p role="status">{mode === 'trash' ? 'Loading trash…' : 'Loading previous versions…'}</p>}
    {readError && <p role="alert">{readError}</p>}
    {readError && !selected && !trash?.nextCursor && <button disabled={pending || loading} onClick={() => setReload(v => v + 1)}>Retry loading</button>}
    {busy && <p role="status">Waiting for server acknowledgement…</p>}
    {error && <p className="recovery-error" role="alert">{error}</p>}
    <div className="recovery-actions">
      {pending ? <><button disabled={busy} onClick={discard}>Discard pending request…</button><button disabled={busy} onClick={() => void (purgeIntent.current ? purge() : mutate())}>Retry same request</button></> : !purgeTarget && <>
        <button onClick={close}>{mode === 'trash-note' ? 'Cancel' : 'Close'}</button>
        {mode === 'trash-note' && <button className="recovery-primary" disabled={pending} onClick={() => void mutate('trash', note!)}>Move to trash</button>}
      </>}
    </div>
  </dialog>;
}
