import { useEffect, useMemo, useState } from 'react';
import { linkApi } from './api.ts';
import { SharedNoteView } from './SharedNoteView';
import '../meetings/meetings.css';
import './sharing.css';

/** The page a secret link opens (/#share=<token>): one shared note, read-only, without an account. */
export function PublicShare({ token }: { token: string }) {
  const api = useMemo(() => linkApi(token), [token]);
  const [info, setInfo] = useState<{ rootId: string; title: string; ownerName: string } | null>(null);
  const [error, setError] = useState('');
  useEffect(() => {
    document.title = 'Shared note · Mindmax';
    api.info().then(setInfo, () => setError('This link does not work. It may have been turned off, or copied incompletely.'));
  }, [api]);
  return <div className="public-share">
    <header className="topbar"><span><span className="brand-mark" aria-hidden="true">m</span> Mindmax</span><span className="phase-label">Shared note · read-only</span></header>
    <main id="workspace" tabIndex={-1}>
      {error && <><h1>Link unavailable</h1><p role="alert">{error}</p></>}
      {!info && !error && <p role="status">Opening the shared note…</p>}
      {info && <SharedNoteView rootId={info.rootId} ownerName={info.ownerName} read={id => api.read(id)}
        download={f => void api.file(f.id).then(blob => { const url = URL.createObjectURL(blob); const a = document.createElement('a'); a.href = url; a.download = f.name; a.click(); setTimeout(() => URL.revokeObjectURL(url), 10_000); }, () => setError('That file could not be downloaded.'))} />}
    </main>
  </div>;
}
