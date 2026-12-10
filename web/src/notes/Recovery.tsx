import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react';
import type { Note, Summary } from './api';
import { historyList, historyPreview, trashPage, prepareRecovery, sendRecovery, notePurgePreview, trashPurgePreview, preparePurge, prepareEmpty, sendPurge, type RecoveryAction, type RecoveryIntent, type TrashPage, type TrashSummary, type PurgePreview, type PurgeIntent, type HistoryPage } from './recovery-api';
import { formatBytes } from '../meetings/format';
import { plural, purgeFacts } from './recovery-api';
import { Icon } from '../ui/icons';
import { describeBlock, historyChanges, type BlockRestore } from './history-diff';
import './recovery.css';
export type RecoveryProps = {
  mode: 'history' | 'trash' | 'trash-note';
  note: Summary | null;
  current?: Note | null;
  renderPreview: (note: Note) => ReactNode;
  onApplied: (action: RecoveryAction, note: Note) => void;
  onClose: () => void;
  onDiscard: () => void;
};
const date = (value: string) => new Date(value).toLocaleString();
export function Recovery({ mode, note, current, renderPreview, onApplied, onClose, onDiscard }: RecoveryProps) {
  const dialog = useRef<HTMLDialogElement>(null);
  const intent = useRef<RecoveryIntent | null>(null), flight = useRef(false);
  const [history, setHistory] = useState<HistoryPage | null>(null);
  const [trash, setTrash] = useState<TrashPage | null>(null);
  const [selected, setSelected] = useState(0), [compare, setCompare] = useState(0);
  const [comparison, setComparison] = useState<{ before: Note; after: Note } | null>(null);
  const [showVersion, setShowVersion] = useState(false);
  const [stale, setStale] = useState(false);
  const changes = useMemo(() => comparison ? historyChanges(comparison.before, comparison.after) : [], [comparison]);
  const [error, setError] = useState(''), [readError, setReadError] = useState('');
  const [loading, setLoading] = useState(mode !== 'trash-note'), [previewLoading, setPreviewLoading] = useState(false);
  const [pending, setPending] = useState(false), [busy, setBusy] = useState(false), [reload, setReload] = useState(0);
  const [confirmRestore, setConfirmRestore] = useState<'version' | BlockRestore | null>(null);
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
      if ('versions' in result) {
        setHistory(result);
        setSelected(result.versions[0]?.revision ?? 0);
      } else setTrash(result);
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
  useEffect(() => {
    if (!current || !selected) return;
    const token = ++previewGeneration.current;
    setComparison(null); setPreviewLoading(true); setReadError('');
    const earlier = historyPreview(current.id, selected);
    const later = compare === 0 ? Promise.resolve(current) : historyPreview(current.id, compare);
    Promise.all([earlier, later]).then(([before, after]) => {
      if (token === previewGeneration.current) setComparison({ before, after });
    }).catch(() => {
      if (token === previewGeneration.current) setReadError('Could not load the selected versions. Change a selection or reopen History.');
    }).finally(() => { if (token === previewGeneration.current) setPreviewLoading(false); });
    return () => { previewGeneration.current++; };
  }, [current, selected, compare]);
  async function moreHistory() {
    if (!history?.nextCursor || !note || loading) return;
    const token = ++generation.current;
    setLoading(true); setReadError('');
    try {
      const page = await historyList(note.id, history.nextCursor);
      if (token === generation.current) setHistory({ ...page, versions: [...history.versions, ...page.versions] });
    } catch {
      if (token === generation.current) setReadError('Could not load more versions. Try again.');
    } finally { if (token === generation.current) setLoading(false); }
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
  async function mutate(action?: RecoveryAction, target?: Summary, revision?: number, block?: BlockRestore) {
    if (flight.current) return;
    if (!intent.current) {
      if (!action || !target) return;
      intent.current = prepareRecovery(action, target, revision, block);
    }
    const original = intent.current;
    flight.current = true; setPending(true); setBusy(true); setError('');
    try {
      const result = await sendRecovery(original);
      intent.current = null; setPending(false);
      onApplied(original.action, result);
    } catch (reason) {
      const status = (reason as { status?: number }).status;
      if (action === 'restore-version' && [404, 409, 422].includes(status ?? 0)) {
        intent.current = null; setPending(false); setConfirmRestore(null);
        setStale(true);
        setError(status === 422 ? 'This version or block could not be restored.' : 'The note or its history changed. Close History and reopen it to compare again.');
        return;
      }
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
      {history?.versions.length === 0 && <p>No earlier versions yet. The next content change will keep the current version here.</p>}
      {!!history?.versions.length && <>
        <div className="history-selectors">
          <label>Earlier version<select value={selected} disabled={pending} onChange={event => {
            const value = Number(event.target.value);
            setSelected(value); setConfirmRestore(null);
            if (compare && compare <= value) setCompare(0);
          }}>
            {history.versions.map(item => <option key={item.revision} value={item.revision}>
              {date(item.updatedAt)} (rev {item.revision}{item.source === 'outside' ? ', outside edit' : ''})
            </option>)}
          </select></label>
          <label>Compare with<select value={compare} disabled={pending} onChange={event => {
            setCompare(Number(event.target.value)); setConfirmRestore(null);
          }}>
            <option value={0}>Current version</option>
            {history.versions.filter(item => item.revision > selected).map(item => (
              <option key={item.revision} value={item.revision}>{date(item.updatedAt)} (rev {item.revision})</option>
            ))}
          </select></label>
          {history.nextCursor && <button disabled={loading || pending} onClick={() => void moreHistory()}>Load earlier versions</button>}
        </div>
        <section className="history-comparison" aria-label="Version comparison" aria-busy={previewLoading}>
          {previewLoading ? <p role="status">Loading versions…</p> : comparison && <>
            <h3>{showVersion ? 'Earlier version' : 'Changes'}</h3>
            {showVersion ? <div className="notes-page">{renderPreview(comparison.before)}</div> : <>
              {comparison.before.title !== comparison.after.title && <dl className="history-changes">
                <dt>Earlier title</dt><dd className="history-removed">{comparison.before.title || 'Untitled'}</dd>
                <dt>Later title</dt><dd className="history-added">{comparison.after.title || 'Untitled'}</dd>
              </dl>}
              {!changes.length && comparison.before.title === comparison.after.title && <p>These versions have the same title and content.</p>}
              {changes.map((change, index) => <div className="history-change" key={index}>
                {change.removed.map(item => <div className="history-removed" key={item.index}>
                  <strong>Removed block</strong><div className="history-text">{describeBlock(item.block)}</div>
                  {compare === 0 && item.restore && !current?.readOnly &&
                    <button disabled={pending || stale} onClick={() => setConfirmRestore(item.restore!)}>Restore block {item.index + 1}…</button>}
                </div>)}
                {change.added.map(item => <div className="history-added" key={item.index}>
                  <strong>Added block</strong><div className="history-text">{describeBlock(item.block)}</div>
                </div>)}
              </div>)}
            </>}
            <div className="recovery-actions">
              <button disabled={pending} onClick={() => { setShowVersion(!showVersion); setConfirmRestore(null); }}>{showVersion ? 'Show changes' : 'Preview earlier version'}</button>
              {!current?.readOnly && <button disabled={pending || stale} onClick={() => setConfirmRestore('version')}>Restore earlier version…</button>}
            </div>
            {confirmRestore && <div className="recovery-confirm">
              <h3>{confirmRestore === 'version' ? `Restore revision ${selected}?` : `Restore block ${confirmRestore.from + 1}?`}</h3>
              <p>{confirmRestore === 'version' ? 'Restore the title and text. Attachments stay as they are.' : confirmRestore.replace ?
                `Replace block ${confirmRestore.at + 1} in the current note with this earlier block.` :
                `Insert this earlier block at position ${confirmRestore.at + 1} in the current note.`}</p>
              <div className="recovery-actions">
                <button disabled={pending} onClick={() => setConfirmRestore(null)}>Cancel restore</button>
                <button disabled={pending} onClick={() => void mutate('restore-version', note!, selected, confirmRestore === 'version' ? undefined : confirmRestore)}>Confirm restore</button>
              </div>
            </div>}
          </>}
        </section>
      </>}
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
