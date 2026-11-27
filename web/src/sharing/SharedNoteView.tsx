import { useCallback, useEffect, useState } from 'react';
import { ShareError, type SavedNote, type SharedFile, type SharedNote, type SharedSave } from './api.ts';
import { ReadOnlyNote } from './ReadOnlyNote';
import { EditableSharedNote } from './EditableSharedNote';

const size = (n: number) => n < 1024 ? `${n} B` : n < 1 << 20 ? `${Math.round(n / 1024)} KB` : `${(n / (1 << 20)).toFixed(1)} MB`;

/** One shared note with its visible sub-notes and files. `read` fetches a note in this share; with `save`, a note the
 * person may edit opens in the editor (L3). */
export function SharedNoteView({ rootId, ownerName, read, download, onBack, backLabel = 'All shared notes', save }: {
  rootId: string; ownerName: string; backLabel?: string;
  read: (noteId: string) => Promise<{ note: SharedNote }>;
  download: (f: SharedFile) => void;
  onBack?: () => void;
  save?: (noteId: string, body: SharedSave) => Promise<SavedNote>;
}) {
  const [note, setNote] = useState<SharedNote | null>(null);
  const [error, setError] = useState('');
  const open = useCallback((id: string) => {
    setError('');
    read(id).then(r => setNote(r.note), e => setError(e instanceof ShareError && e.status === 404 ? 'That note is not part of this share.' : e instanceof Error ? e.message : 'Could not open the note.'));
  }, [read]);
  useEffect(() => { open(rootId); }, [open, rootId]);

  return <article className="shared-view" aria-label="Shared note">
    <p className="mt-hint">Shared by {ownerName} · {note?.canEdit && save ? 'you can edit' : 'read-only'}{onBack ? <> · <button type="button" className="sh-textlink" onClick={onBack}>{backLabel}</button></> : null}</p>
    {note && note.id !== rootId && <p><button type="button" className="sh-textlink" onClick={() => open(note.parentId || rootId)}>← Back</button></p>}
    {error && <p role="alert" className="mt-alert">{error}</p>}
    {!note && !error && <p role="status">Loading…</p>}
    {note && <>
      {note.canEdit && save ? <EditableSharedNote key={note.id} note={note} save={body => save(note.id, body)} openNote={open} /> : <>
        <h1>{note.title || 'Untitled'}</h1>
        <ReadOnlyNote content={note.content} openNote={open} />
      </>}
      {note.children.length > 0 && <section aria-label="Sub-notes"><h2>Sub-notes</h2><ul>{note.children.map(c => <li key={c.id}><button type="button" className="sh-textlink" onClick={() => open(c.id)}>{c.title || 'Untitled'}</button></li>)}</ul></section>}
      {note.files.length > 0 && <section aria-label="Files"><h2>Files</h2><ul>{note.files.map(f => <li key={f.id}><button type="button" className="sh-textlink" onClick={() => download(f)}>{f.name}</button> <span className="mt-hint">{size(f.size)}</span></li>)}</ul></section>}
    </>}
  </article>;
}
