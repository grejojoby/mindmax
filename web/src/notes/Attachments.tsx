import { useEffect, useRef, useState } from 'react';
import { attachmentAccept, attachmentDownloadURL, attachmentErrorMessage, createUploadIntent, defaultAttachmentLimits, formatFileSize, listAttachments, retainUploadIntent, uploadAttachment, validateFile, type AttachmentList, type UploadIntent } from './attachments-api';
import './attachments.css';

export function Attachments({ noteId, onPendingChange }: { noteId: string | null; onPendingChange: (pending: boolean) => void }) {
  const [data, setData] = useState<AttachmentList | null>(null);
  const [loading, setLoading] = useState(false);
  const [listError, setListError] = useState('');
  const [uploadError, setUploadError] = useState('');
  const [intent, setIntent] = useState<UploadIntent | null>(null);
  const [uploading, setUploading] = useState(false);
  const [status, setStatus] = useState('');
  const input = useRef<HTMLInputElement>(null);
  const section = useRef<HTMLElement>(null);
  const pending = useRef<UploadIntent | null>(null);
  const busy = useRef(false);
  const generation = useRef(0);
  const loadGeneration = useRef(0);
  const controllers = useRef(new Set<AbortController>());
  const pendingCallback = useRef(onPendingChange);
  pendingCallback.current = onPendingChange;
  const setPending = (next: UploadIntent | null) => {
    pending.current = next;
    setIntent(next);
    pendingCallback.current(!!next);
  };
  async function load(id: string, scope: number) {
    const request = ++loadGeneration.current;
    const controller = new AbortController();
    controllers.current.add(controller);
    setLoading(true);
    setListError('');
    try {
      const result = await listAttachments(id, controller.signal);
      if (generation.current !== scope || request !== loadGeneration.current) return;
      setData(result);
    } catch {
      if (generation.current === scope && request === loadGeneration.current) setListError('Could not load attachments. Your note is still here.');
    } finally {
      controllers.current.delete(controller);
      if (generation.current === scope && request === loadGeneration.current) setLoading(false);
    }
  }
  useEffect(() => {
    const scope = ++generation.current;
    setData(null);
    setUploadError('');
    setListError('');
    setStatus('');
    setLoading(false);
    busy.current = false;
    setUploading(false);
    setPending(null);
    if (noteId) void load(noteId, scope);
    const beforeUnload = (event: BeforeUnloadEvent) => {
      if (pending.current) { event.preventDefault(); event.returnValue = ''; }
    };
    window.addEventListener('beforeunload', beforeUnload);
    return () => {
      generation.current++;
      for (const controller of controllers.current) controller.abort();
      controllers.current.clear();
      pending.current = null;
      pendingCallback.current(false);
      window.removeEventListener('beforeunload', beforeUnload);
    };
  }, [noteId]);
  async function send(current: UploadIntent) {
    if (busy.current || current !== pending.current || current.noteId !== noteId) return;
    const scope = generation.current;
    const controller = new AbortController();
    controllers.current.add(controller);
    busy.current = true;
    setUploading(true);
    setUploadError('');
    setStatus('');
    try {
      const file = await uploadAttachment(current, controller.signal);
      if (scope !== generation.current) return;
      setData(previous => previous ? { ...previous, attachments: [...previous.attachments.filter(item => item.id !== file.id), file].sort((a, b) => a.id.localeCompare(b.id)) } : previous);
      setPending(null);
      setStatus('File attached.');
      void load(current.noteId, scope);
    } catch (error: unknown) {
      if (scope !== generation.current) return;
      const status = error && typeof error === 'object' && 'status' in error ? error.status : undefined;
      if (!retainUploadIntent(status)) setPending(null);
      setUploadError(attachmentErrorMessage(error));
    } finally {
      controllers.current.delete(controller);
      if (scope === generation.current) { busy.current = false; setUploading(false); }
    }
  }
  const limits = data?.limits || defaultAttachmentLimits;
  const quotaReached = !!data && (data.attachments.length >= limits.maxNoteFiles || data.usage.files >= limits.maxAccountFiles || data.usage.bytes >= limits.maxAccountBytes);
  function choose(file: File | undefined) {
    if (!file || !noteId || !data || pending.current || busy.current || quotaReached) return;
    const error = validateFile(file, limits);
    setUploadError(error);
    setStatus('');
    if (error) return;
    const next = createUploadIntent(noteId, file);
    setPending(next);
    void send(next);
  }
  function discard() {
    if (busy.current || !pending.current) return;
    if (!window.confirm('Discard this pending upload? The file may already be attached. Reload the attachment list to check before choosing it again.')) return;
    setPending(null);
    setUploadError('');
    setStatus('Pending upload discarded. Checking attachments…');
    if (noteId) void load(noteId, generation.current);
    section.current?.focus();
  }
  return (
    <section ref={section} tabIndex={-1} className="note-attachments" aria-label="Attachments">
      <div className="attachment-heading">
        <h2>Attachments{data && <span className="attachment-count">{data.attachments.length}</span>}</h2>
        <button type="button" disabled={!noteId || !data || !!intent || uploading || loading || quotaReached} onClick={() => input.current?.click()}>＋ Attach file</button>
        <input ref={input} type="file" hidden accept={attachmentAccept} aria-label="Choose attachment" onChange={event => { const file = event.target.files?.[0]; event.target.value = ''; choose(file); }} />
      </div>
      {!noteId ? <p className="attachment-hint">Save this note before attaching a file.</p> : <>
        <p className="attachment-hint">PDF, PNG, JPEG, GIF, WebP, TXT, MD or CSV · Up to {formatFileSize(limits.maxFileBytes)} each.</p>
        {loading && <p className="attachment-hint" role="status">Loading attachments…</p>}
        {listError && <div className="attachment-feedback"><p role="alert">{listError}</p><button type="button" disabled={loading || uploading} onClick={() => void load(noteId, generation.current)}>Retry loading</button></div>}
        {data && <>
          {data.attachments.length === 0 ? <p className="attachment-hint">No attachments yet.</p> : <ul className="attachment-list">{data.attachments.map(file => <li key={file.id}>
            <div className="attachment-file"><bdi>{file.name}</bdi><span>{formatFileSize(file.size)}</span></div>
            <a href={attachmentDownloadURL(file.id)} download aria-label={`Download ${file.name}`}>Download</a>
          </li>)}</ul>}
          <p className="attachment-hint">{data.attachments.length} of {limits.maxNoteFiles} files on this note.</p>
          {quotaReached && <p className="attachment-hint">The note or account attachment limit has been reached.</p>}
        </>}
        {intent && <div className="attachment-pending">
          <p className="attachment-file" role="status">{uploading ? 'Uploading ' : 'Pending upload: '}<bdi>{intent.file.name}</bdi>{uploading ? '…' : ''}</p>
          <p className="attachment-hint">{uploading ? 'Keep this note open until the upload finishes.' : 'Your selected file is kept here until you retry or discard it.'}</p>
        </div>}
        {uploadError && <p className="attachment-feedback" role="alert">{uploadError}</p>}
        {intent && !uploading && <div className="attachment-controls"><button type="button" onClick={() => void send(intent)}>Retry upload</button><button type="button" onClick={discard}>Discard pending upload</button></div>}
        <p className="attachment-hint" role="status">{status}</p>
      </>}
    </section>
  );
}
