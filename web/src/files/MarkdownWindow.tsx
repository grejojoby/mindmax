import { useEffect, useMemo, useRef, useState } from 'react';
import { EditorContent, useEditor } from '@tiptap/react';
import type { JSONContent } from '@tiptap/core';
import { buildExtensions } from '../notes/editor-extensions';
import { savedContent } from '../notes/schema-version';
import { parseMarkdownFile, rewriteMarkdownFile } from './markdown-codec';
import { canOpenMarkdown, nativeMarkdownFile, pickMarkdownFile, sameFile, type FileSnapshot, type LocalMarkdownFile } from './local-markdown-file';
import { writeNote } from './note-writer';

type OpenFile = { source: FileSnapshot; doc?: JSONContent; reason?: string };
const cancelled = (error: unknown) => error instanceof DOMException && error.name === 'AbortError';
const message = (error: unknown, fallback: string) => error instanceof Error && error.message ? error.message : fallback;
const load = async (source: FileSnapshot): Promise<OpenFile> => ({
  source,
  ...await parseMarkdownFile(source.bytes, source.name),
});

function blockID(): string {
  const bytes = crypto.getRandomValues(new Uint8Array(16));
  bytes[6] = (bytes[6] & 15) | 64;
  bytes[8] = (bytes[8] & 63) | 128;
  const hex = [...bytes].map(n => n.toString(16).padStart(2, '0')).join('');
  return [hex.slice(0, 8), hex.slice(8, 12), hex.slice(12, 16), hex.slice(16, 20), hex.slice(20)].join('-');
}

export function MarkdownWindow() {
  const native = useMemo(nativeMarkdownFile, []);
  const [file, setFile] = useState<LocalMarkdownFile | null>(null);
  const [opened, open] = useState<OpenFile | null>(null);
  const [generation, next] = useState(0);
  const [error, setError] = useState('');
  const [busy, working] = useState(false);
  const install = (value: OpenFile) => {
    document.title = `${value.source.name} · Mindmax`;
    open(value);
    next(n => n + 1);
  };
  async function openFile(backend: LocalMarkdownFile) {
    working(true);
    setError('');
    try {
      const source = await backend.read();
      if (!source) throw new Error('The selected file is unavailable.');
      install(await load(source));
      setFile(backend);
    } catch (reason) { setError(message(reason, 'Could not open the file.')); }
    finally { working(false); }
  }
  useEffect(() => { if (native) void openFile(native); }, [native]);
  async function choose() {
    try { await openFile(await pickMarkdownFile()); }
    catch (reason) { if (!cancelled(reason)) setError(message(reason, 'Could not open the file.')); }
  }
  if (opened && file) return <DocumentFile key={generation} opened={opened} backend={file} install={install} />;
  return <main className="markdown-start">
    <h1>Open Markdown</h1>
    {busy && <p role="status">Opening file…</p>}
    {error && <p role="alert">{error}</p>}
    {native ? error && <button onClick={() => void openFile(native)}>Try again</button> : canOpenMarkdown()
      ? <><p>Choose a Markdown file to edit in place.</p><button disabled={busy} onClick={() => void choose()}>Open Markdown file…</button></>
      : <p>Use Mindmax on Mac or a Chromium browser to edit a local Markdown file in place.</p>}
  </main>;
}

function DocumentFile({ opened, backend, install }: {
  opened: OpenFile; backend: LocalMarkdownFile; install(next: OpenFile): void;
}) {
  const source = useRef(opened.source);
  const saved = useRef('');
  const draft = useRef('');
  const composing = useRef(false);
  const dirty = useRef(false);
  const busy = useRef(false);
  const mounted = useRef(true);
  const observation = useRef<FileSnapshot | null | undefined>(undefined);
  const polling = useRef(false);
  const [edited, setEdited] = useState(false);
  const [working, setWorking] = useState(false);
  const [error, setError] = useState('');
  const [conflict, setConflict] = useState<'changed' | 'missing' | null>(null);
  const [confirm, setConfirm] = useState(false);
  const extensions = useMemo(() => buildExtensions(blockID), []);

  function dirtyState(value: boolean) {
    dirty.current = value;
    setEdited(value);
    backend.dirty?.(value);
  }
  const editor = useEditor({
    extensions,
    content: opened.doc ?? { type: 'doc', content: [{ type: 'paragraph' }] },
    editable: !!opened.doc,
    editorProps: {
      attributes: { 'aria-label': 'Markdown document', role: 'textbox', 'aria-multiline': 'true' },
      handleDOMEvents: {
        compositionstart: () => { composing.current = true; return false; },
        compositionend: () => { composing.current = false; return false; },
      },
    },
    onCreate: ({ editor }) => {
      saved.current = draft.current = JSON.stringify(savedContent(editor.getJSON()));
      dirtyState(false);
    },
    onUpdate: ({ editor }) => {
      if (!saved.current) return;
      draft.current = JSON.stringify(savedContent(editor.getJSON()));
      dirtyState(draft.current !== saved.current);
    },
  });

  async function save() {
    if (!editor || !dirty.current || busy.current || composing.current || conflict) return;
    busy.current = true;
    setWorking(true);
    setError('');
    const original = source.current;
    const document = draft.current;
    try {
      const bytes = await rewriteMarkdownFile(original.bytes, saved.current, document);
      if (!(await backend.write(original, bytes))) {
        setConflict('changed');
        return;
      }
      source.current = { ...original, bytes, size: bytes.length };
      saved.current = document;
      dirtyState(draft.current !== document);
    } catch (reason) { setError(message(reason, 'Could not save the file. Your draft is still open.')); }
    finally { busy.current = false; setWorking(false); }
  }

  useEffect(() => {
    mounted.current = true;
    const warn = (event: BeforeUnloadEvent) => {
      if (dirty.current) { event.preventDefault(); event.returnValue = ''; }
    };
    const check = async () => {
      if (busy.current || polling.current || (!backend.dirty && document.visibilityState === 'hidden')) return;
      polling.current = true;
      const baseline = source.current;
      try {
        const latest = await backend.read();
        if (!mounted.current || busy.current || source.current !== baseline) return;
        if (sameFile(baseline, latest)) {
          observation.current = undefined;
          setConflict(null);
          setConfirm(false);
          return;
        }
        if (observation.current === undefined || !sameFile(observation.current, latest)) {
          observation.current = latest;
          return;
        }
        if (dirty.current || composing.current || !latest) { setConflict(latest ? 'changed' : 'missing'); return; }
        const next = await load(latest);
        if (mounted.current && !dirty.current && !busy.current && !composing.current && source.current === baseline) install(next);
      } catch { /* a temporary read failure leaves the open editor alone */ }
      finally { polling.current = false; }
    };
    const focus = () => { void check(); };
    window.addEventListener('beforeunload', warn);
    window.addEventListener('focus', focus);
    const timer = window.setInterval(focus, 1200);
    return () => {
      mounted.current = false;
      window.clearInterval(timer);
      window.removeEventListener('focus', focus);
      window.removeEventListener('beforeunload', warn);
    };
  }, [backend, install]);

  useEffect(() => {
    const onKey = (event: KeyboardEvent) => {
      if (event.key.toLowerCase() === 's' && (event.metaKey || event.ctrlKey) && !event.shiftKey && !event.altKey) {
        event.preventDefault();
        if (!event.isComposing) void save();
      }
    };
    window.addEventListener('keydown', onKey);
    window.addEventListener('mindmax-save-markdown', save);
    return () => {
      window.removeEventListener('keydown', onKey);
      window.removeEventListener('mindmax-save-markdown', save);
    };
  });

  async function useDisk() {
    if (busy.current || composing.current) return;
    busy.current = true;
    setWorking(true);
    const draftAtConfirmation = draft.current;
    try {
      const latest = await backend.read();
      if (!latest) throw new Error('The file is unavailable. You can still save a draft copy.');
      const next = await load(latest);
      if (composing.current || draft.current !== draftAtConfirmation) {
        setConfirm(false);
        return;
      }
      backend.dirty?.(false);
      install(next);
    } catch (reason) { setError(message(reason, 'Could not read the file.')); }
    finally { busy.current = false; setWorking(false); }
  }

  async function copy() {
    if (busy.current || !draft.current) return;
    busy.current = true;
    setWorking(true);
    setError('');
    try {
      let bytes;
      try { bytes = await rewriteMarkdownFile(source.current.bytes, saved.current, draft.current); }
      catch { bytes = new TextEncoder().encode(writeNote({}, JSON.parse(draft.current) as JSONContent)); }
      await backend.copy(opened.source.name.replace(/\.(md|markdown)$/i, '') + ' draft.md', bytes);
    } catch (reason) { if (!cancelled(reason)) setError(message(reason, 'Could not save the draft copy.')); }
    finally { busy.current = false; setWorking(false); }
  }

  return <div className="notes-workspace markdown-window">
    <header className="markdown-window-header">
      <h1>{opened.source.name}</h1>
      <span role="status">{opened.reason ? 'Read only' : working ? 'Working…' : edited ? 'Unsaved changes' : 'Saved to file'}</span>
      {!opened.reason && <button onClick={() => void save()} disabled={!edited || working || !!conflict}>Save</button>}
    </header>
    <main className="notes-page markdown-page">
      {error && <p role="alert">{error} {edited && !conflict && <button disabled={working} onClick={() => void copy()}>Save draft copy…</button>}</p>}
      {conflict && <section className="markdown-conflict" aria-label="Outside file change">
        <p role="alert">{conflict === 'missing' ? 'The file was moved or removed.' : 'The file changed outside Mindmax.'}{edited && ' Your draft is still open.'}</p>
        {confirm ? <>
          <p>Open the disk version and discard the draft in this window?</p>
          <button disabled={working} onClick={() => setConfirm(false)}>Keep editing</button>
          <button disabled={working} onClick={() => void useDisk()}>Discard draft and open file</button>
        </> : <>
          {edited && <button disabled={working} onClick={() => void copy()}>Save draft copy…</button>}
          {conflict !== 'missing' && <button disabled={working} onClick={() => edited ? setConfirm(true) : void useDisk()}>Open disk version…</button>}
        </>}
      </section>}
      {opened.reason ? <>
        <p role="status">{opened.reason}</p>
        <pre className="markdown-read-only" tabIndex={0} aria-label="Markdown source preview">{new TextDecoder().decode(opened.source.bytes.subarray(0, 65536))}</pre>
        {opened.source.bytes.length > 65536 && <p>Showing the first 64 KiB.</p>}
      </> : <EditorContent editor={editor} />}
    </main>
  </div>;
}
