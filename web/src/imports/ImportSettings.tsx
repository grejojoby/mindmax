import { useCallback, useEffect, useRef, useState } from 'react';
import { ImportError, LIMITS, importsApi, projectNameFor, type ImportStatus, type ImportsApi } from './api.ts';
import { UNDO_CONFIRM, checkChoice, failureText, mib, progressText, stateLabel, summaryText } from './text.ts';
import '../meetings/meetings.css';
import './imports.css';

type Upload = { name: string; size: number; loaded: number };
const POLL_MS = 1500, POLL_SLOW_MS = 5000;

const newId = () => crypto.randomUUID();
const when = (iso: string) => new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' });
const messageOf = (e: unknown) => e instanceof ImportError ? failureText(e.code, e.message) : 'Something went wrong. Please try again.';

/** Settings → Import (docs/design/import-storyboard.md). The zip uploads as soon as it is chosen. */
export function ImportSettings({ api: given, offline = false, openNote, projects = [], onFinished }: { api?: ImportsApi; offline?: boolean; openNote: (id: string) => void; projects?: { id: string; name: string; archived: boolean }[]; onFinished?: () => void }) {
  const api = useRef(given ?? importsApi()).current;
  // P7.6: where the imported notes go: "" no project, "new" a new project named after the zip, or a project id.
  const [into, setInto] = useState('');
  const [earlier, setEarlier] = useState<ImportStatus[]>([]);
  const [current, setCurrent] = useState<ImportStatus | null>(null);
  const [upload, setUpload] = useState<Upload | null>(null);
  const [error, setError] = useState('');
  const [retry, setRetry] = useState<{ id: string; file: File } | null>(null);
  const [busy, setBusy] = useState(false);
  const [announce, setAnnounce] = useState('');
  const [notice, setNotice] = useState('');
  const [over, setOver] = useState(false);
  const cancel = useRef<(() => void) | null>(null);
  const heading = useRef<HTMLHeadingElement>(null);
  const live = useRef({ at: 0 });

  const refresh = useCallback(async (signal?: AbortSignal) => {
    try { setEarlier(await api.list(signal)); } catch (e) { if (!signal?.aborted) setError(messageOf(e)); }
  }, [api]);

  // On open: load earlier imports and follow one that is still running.
  useEffect(() => {
    const controller = new AbortController();
    api.list(controller.signal).then(items => {
      setEarlier(items);
      const running = items.find(i => i.state === 'running');
      if (running) setCurrent(running);
    }, e => { if (!controller.signal.aborted) setError(messageOf(e)); });
    return () => { controller.abort(); cancel.current?.(); };
  }, [api]);

  // Poll while an import runs. Slower once the tab is hidden.
  const id = current?.id, running = current?.state === 'running';
  useEffect(() => {
    if (!id || !running) return;
    const controller = new AbortController();
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const next = await api.status(id, controller.signal);
        setCurrent(next);
        if (next.state !== 'running') { void refresh(); onFinished?.(); return; }
      } catch (e) { if (controller.signal.aborted) return; setError(messageOf(e)); }
      timer = setTimeout(tick, document.hidden ? POLL_SLOW_MS : POLL_MS);
    };
    timer = setTimeout(tick, POLL_MS);
    return () => { controller.abort(); clearTimeout(timer); };
  }, [api, id, running, refresh]);

  // Update the screen-reader text at most every 4 seconds, and always when the step changes.
  const text = current ? progressText(current) : '';
  useEffect(() => {
    const now = Date.now();
    if (!text) { setAnnounce(''); return; }
    if (now - live.current.at > 4000 || !announce.startsWith(text.split(' ')[0])) { live.current.at = now; setAnnounce(text); }
  }, [text, announce]);

  // Move focus to the heading when the step changes, so keyboard and screen-reader users follow along.
  const step = upload ? 'upload' : current ? current.state : 'choose';
  const first = useRef(true);
  useEffect(() => { if (first.current) { first.current = false; return; } heading.current?.focus(); }, [step]);

  async function start(file: File, existingId?: string) {
    const problem = checkChoice(file.name, file.size);
    if (problem) { setError(problem); return; }
    const importId = existingId ?? newId();
    setError(''); setNotice(''); setRetry(null); setCurrent(null);
    setUpload({ name: file.name, size: file.size, loaded: 0 });
    const target = into === 'new' ? { newProject: projectNameFor(file.name) } : into ? { project: into } : {};
    const run = api.upload(importId, file, file.name, (loaded) => setUpload(u => u && { ...u, loaded }), target);
    cancel.current = run.cancel;
    try {
      setCurrent(await run.done);
    } catch (e) {
      if (e instanceof ImportError && e.code === 'cancelled') setError('');
      else {
        setError(messageOf(e));
        // The same ID is reused, so retrying after a lost response never duplicates the import.
        if (e instanceof ImportError && (e.code === 'interrupted' || e.status >= 500 || e.status === 0)) setRetry({ id: importId, file });
      }
    } finally { cancel.current = null; setUpload(null); void refresh(); }
  }

  const pick = (files: FileList | null) => { const f = files?.[0]; if (f) void start(f); };

  async function resume() {
    if (!current) return;
    setBusy(true); setError('');
    try { setCurrent(await api.resume(current.id)); } catch (e) { setError(messageOf(e)); } finally { setBusy(false); }
  }
  async function undo() {
    if (!current) return;
    const count = (current.report?.notes ?? current.created) + (current.report?.reportNoteId ? 1 : 0);
    if (!window.confirm(UNDO_CONFIRM(count))) return;
    setBusy(true); setError('');
    try {
      const trashed = await api.rollback(current.id);
      setCurrent(await api.status(current.id));
      setNotice(`${trashed} ${trashed === 1 ? 'note' : 'notes'} moved to Trash.`);
      void refresh();
    } catch (e) { setError(messageOf(e)); } finally { setBusy(false); }
  }
  const back = () => { setCurrent(null); setError(''); setAnnounce(''); setNotice(''); void refresh(); };

  const report = current?.report;
  return <div className="mt">
    <h2 tabIndex={-1} ref={heading} className="im-title">Import notes</h2>
    <p className="mt-hint">A zipped Markdown folder, a Notion export (Markdown &amp; CSV), or a Mindmax complete archive to restore (notes with their history, meetings and files).</p>

    {!upload && !current && <div className={`im-card im-drop${over ? ' over' : ''}`}
      onDragOver={e => { if (!offline) { e.preventDefault(); setOver(true); } }} onDragLeave={() => setOver(false)}
      onDrop={e => { e.preventDefault(); setOver(false); if (!offline) pick(e.dataTransfer.files); }}>
      <p>Zip the folder that holds your Markdown files, then choose the zip. Folders become nested notes. Links between files, images and other files are kept where Mindmax can. Your original files are not changed.</p>
      <p className="mt-hint">Up to {mib(LIMITS.maxBytes)} and {LIMITS.maxFiles.toLocaleString()} files. Files over {mib(LIMITS.maxFileBytes)} are skipped.</p>
      <label className="im-into">
        <span>Put the notes in</span>
        <select value={into} disabled={offline} onChange={e => setInto(e.target.value)}>
          <option value="">No project</option>
          <option value="new">A new project (named after the archive)</option>
          {projects.filter(p => !p.archived).map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
        </select>
      </label>
      <label className="mt-actions">
        <input type="file" accept=".zip,application/zip" hidden id="im-file" disabled={offline} onChange={e => { pick(e.target.files); e.target.value = ''; }} />
        <button type="button" className="primary" disabled={offline} onClick={() => document.getElementById('im-file')?.click()}>Choose zip file</button>
      </label>
      {offline && <p className="mt-hint">Importing needs a connection to the server.</p>}
    </div>}

    {upload && <div className="im-card">
      <h2>Uploading</h2>
      <p>{upload.name} · {mib(upload.size)}</p>
      <progress max={upload.size} value={upload.loaded} aria-label="Upload progress" />
      <p className="mt-hint">Uploading {mib(upload.loaded)} of {mib(upload.size)}</p>
      <div className="mt-actions"><button type="button" className="secondary" onClick={() => cancel.current?.()}>Cancel</button></div>
    </div>}

    {current && <div className="im-card">
      <h2>{current.state === 'running' ? `Importing ${current.sourceName}` : current.state === 'done' ? current.sourceName : current.state === 'failed' ? 'Import stopped' : 'Import undone'}</h2>
      {current.state === 'running' && <>
        <progress max={Math.max(current.total * 2, 1)} value={current.created + current.converted} aria-label="Import progress" />
        <p>{progressText(current)}</p>
        <p className="mt-hint">You can leave this screen. The import continues on the server.</p>
      </>}
      {current.state === 'done' && <>
        <p><strong>{summaryText(current)}</strong></p>
        {report && <p className="mt-hint">{report.folders} {report.folders === 1 ? 'folder' : 'folders'} · {report.attached} attached {report.attached === 1 ? 'file' : 'files'}{report.skippedCount > 0 ? ` · ${report.skippedCount} skipped` : ''}</p>}
        <div className="mt-actions">
          {report?.reportNoteId && <button type="button" className="primary" onClick={() => openNote(report.reportNoteId)}>Open report</button>}
          {report?.firstNoteId && <button type="button" className="secondary" onClick={() => openNote(report.firstNoteId)}>Open imported notes</button>}
        </div>
        <details className="im-more"><summary>More</summary>
          <div className="mt-actions"><button type="button" className="secondary" disabled={busy} onClick={() => void undo()}>Undo import</button></div>
        </details>
      </>}
      {current.state === 'failed' && <>
        <p>Import stopped. Your zip is kept on this server for 14 days. Notes already created stay until you undo the import.</p>
        <div className="mt-actions">
          <button type="button" className="primary" disabled={busy} onClick={() => void resume()}>Resume</button>
          <button type="button" className="secondary" disabled={busy} onClick={() => void undo()}>Undo import</button>
        </div>
      </>}
      {current.state === 'rolled-back' && <p>Undone. The notes from this import are in Trash. You can import the same zip again as a new import.</p>}
      {current.state !== 'running' && <div className="mt-actions"><button type="button" className="secondary" onClick={back}>Import another</button></div>}
    </div>}

    {error && <p role="alert" className="mt-alert">{error}</p>}
    {retry && !upload && <div className="mt-actions"><button type="button" className="primary" onClick={() => void start(retry.file, retry.id)}>Try again</button></div>}
    <p role="status" className="mt-hint">{notice || announce}</p>

    {earlier.length > 0 && !upload && <>
      <h2>Earlier imports</h2>
      <ul className="im-list">
        {earlier.map(i => <li key={i.id}>
          <button type="button" aria-label={`${i.sourceName}, ${stateLabel(i)}, ${when(i.createdAt)}`} onClick={() => { setError(''); setCurrent(i); void api.status(i.id).then(setCurrent, () => {}); }}>{i.sourceName}</button>
          <span className="im-when">{stateLabel(i)} · {when(i.createdAt)}</span>
        </li>)}
      </ul>
    </>}
  </div>;
}
