import { useEffect, useRef, useState } from 'react';
import { EditorContent, useEditor } from '@tiptap/react';
import { buildExtensions, noteLinkTarget } from '../notes/editor-extensions';
import { savedContent } from '../notes/schema-version';
import { nextSave, ShareError, type SavedNote, type SharedNote, type SharedSave } from './api.ts';

const SAVE_DELAY = 1200;

/** A shared note the person may edit (L3 stage 1): online, revision-checked saves; a crossing save keeps both. */
export function EditableSharedNote({ note, save, openNote }: { note: SharedNote; save: (body: SharedSave) => Promise<SavedNote>; openNote: (id: string) => void }) {
  const [title, setTitle] = useState(note.title);
  const [status, setStatus] = useState('Saved');
  const [problem, setProblem] = useState<'' | 'offline' | 'read_only' | 'failed'>('');
  const [conflict, setConflict] = useState<SavedNote | null>(null);
  const revision = useRef(note.revision ?? 1);
  const dirty = useRef(false);
  const pending = useRef<SharedSave | null>(null);
  const flight = useRef(false);
  const timer = useRef<number | undefined>(undefined);
  const titleRef = useRef(note.title);
  const editor = useEditor({ extensions: buildExtensions(), content: note.content, editable: true, immediatelyRender: true,
    onUpdate: () => changed() });
  const blocked = problem === 'read_only' || !!conflict;

  useEffect(() => { editor?.setEditable(!blocked && problem !== 'offline', false); }, [editor, blocked, problem]);
  useEffect(() => {
    const warn = (e: BeforeUnloadEvent) => { if (dirty.current) e.preventDefault(); };
    const online = () => { if (dirty.current) void flush(); };
    window.addEventListener('beforeunload', warn);
    window.addEventListener('online', online);
    return () => { window.removeEventListener('beforeunload', warn); window.removeEventListener('online', online); window.clearTimeout(timer.current); };
  }, []);

  function changed() {
    dirty.current = true;
    setStatus('Unsaved changes');
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => void flush(), SAVE_DELAY);
  }

  async function flush() {
    if (!editor || flight.current || !dirty.current) return;
    const body = nextSave(pending.current, revision.current, titleRef.current, savedContent(editor.getJSON()));
    pending.current = body;
    flight.current = true;
    setStatus('Saving…');
    try {
      const saved = await save(body);
      revision.current = saved.revision;
      pending.current = null;
      setProblem('');
      // Edits made while the save was in flight need another save.
      const unchanged = saved.title === titleRef.current && JSON.stringify(savedContent(editor.getJSON())) === JSON.stringify(body.content);
      dirty.current = !unchanged;
      setStatus(unchanged ? 'Saved' : 'Unsaved changes');
      if (!unchanged) { window.clearTimeout(timer.current); timer.current = window.setTimeout(() => void flush(), SAVE_DELAY); }
    } catch (e) {
      const err = e instanceof ShareError ? e : null;
      if (err?.status === 409 && err.code === 'conflict' && err.note) { pending.current = null; setConflict(err.note); setStatus('Not saved'); }
      else if (err?.status === 403) { pending.current = null; setProblem('read_only'); setStatus('Not saved'); }
      else if (err?.status === 0) { setProblem('offline'); setStatus('Not saved'); }
      else { setProblem('failed'); setStatus('Not saved'); }
    } finally { flight.current = false; }
  }

  function useLatest() {
    if (!editor || !conflict) return;
    editor.commands.setContent(conflict.content, { emitUpdate: false });
    setTitle(conflict.title); titleRef.current = conflict.title;
    revision.current = conflict.revision;
    dirty.current = false; pending.current = null;
    setConflict(null); setStatus('Saved');
  }

  function downloadMine() {
    const blob = new Blob([JSON.stringify({ title: titleRef.current, content: editor?.getJSON() }, null, 2)], { type: 'application/json' });
    const a = document.createElement('a');
    a.href = URL.createObjectURL(blob);
    a.download = `${(titleRef.current || 'Untitled').replace(/[\\/:*?"<>|]+/g, ' ').trim() || 'Untitled'} (my version).json`;
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  }

  return <>
    <p className="mt-hint" role="status" aria-live="polite">{status}</p>
    {problem === 'offline' && <p role="alert" className="mt-alert">Editing a shared note needs a connection. Your changes are kept on this page and saved when you are back online.</p>}
    {problem === 'failed' && <div role="alert" className="mt-alert"><p>Your last changes were not saved.</p><div className="mt-actions"><button type="button" className="secondary" onClick={() => void flush()}>Try again</button></div></div>}
    {problem === 'read_only' && <div role="alert" className="mt-alert"><p>You can no longer edit this note. Your text is still on this page.</p><div className="mt-actions"><button type="button" className="secondary" onClick={downloadMine}>Download my version</button></div></div>}
    {conflict && <div role="alert" className="mt-alert"><p>This note changed while you were editing. Nothing was overwritten.</p>
      <div className="mt-actions"><button type="button" className="primary" onClick={useLatest}>Use the latest version</button><button type="button" className="secondary" onClick={downloadMine}>Download my version</button></div></div>}
    <input className="sh-title" aria-label="Note title" value={title} maxLength={300} readOnly={blocked}
      onChange={e => { setTitle(e.target.value); titleRef.current = e.target.value; changed(); }} />
    <div className="shared-note shared-note-editable" onClick={e => {
      const a = (e.target as HTMLElement).closest('a');
      if (!a || !(e.metaKey || e.ctrlKey)) return;
      const id = noteLinkTarget(a.getAttribute('href') ?? '');
      e.preventDefault();
      if (id) openNote(id); else window.open(a.href, '_blank', 'noopener,noreferrer');
    }}><EditorContent editor={editor} /></div>
    <p className="mt-hint">Saves need a connection. ⌘-click a link to follow it.</p>
  </>;
}
