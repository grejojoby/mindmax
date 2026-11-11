import React, { useCallback, useEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { EditorContent, useEditor } from '@tiptap/react'
import StarterKit from '@tiptap/starter-kit'
import type { JSONContent } from '@tiptap/react'
import { blank, list, mergeServerNotes, resolveConflict, save, sync, type Note, type ServerNote } from './store'
import './style.css'

function Editor({ note, onChange, locked }: {
  note: Note;
  onChange: (content: JSONContent) => void;
  locked: boolean
}) {
  const editor = useEditor({ extensions: [StarterKit.configure({ link: { openOnClick: false } })], content: note.content, editorProps: { attributes: { 'aria-label': 'Note body' } }, onUpdate: ({ editor }) => onChange(editor.getJSON()) })
  useEffect(() => { editor?.setEditable(!locked, false) }, [editor, locked])
  return <>
    <div className="toolbar" aria-label="Text formatting">
      <button disabled={locked} onClick={() => editor?.chain().focus().toggleBold().run()} aria-label="Bold">
        <b>B</b>
      </button>
      <button disabled={locked} onClick={() => editor?.chain().focus().toggleItalic().run()} aria-label="Italic">
        <i>I</i>
      </button>
      <button disabled={locked} onClick={() => editor?.chain().focus().toggleBulletList().run()}>• List</button>
    </div>
    <EditorContent editor={editor} />
  </>
}
function App() {
  const [notes, setNotes] = useState<Note[]>([]), [selected, setSelected] = useState<string>(), [status, setStatus] = useState('Opening device storage…'), [busy, setBusy] = useState(false), [online, setOnline] = useState(navigator.onLine), [saving, setSaving] = useState(false), [storageError, setStorageError] = useState(false)
  const current = notes.find(n => n.id === selected), latest = useRef<Note[]>([]), chain = useRef<Promise<void>>(Promise.resolve()), saveFailed = useRef(false), writes = useRef(0)
  const show = useCallback((items: Note[]) => {
    latest.current = items;
    setNotes(items)
  }, [])
  const replace = useCallback((n: Note) => { show([...latest.current.filter(x => x.id !== n.id), n]) }, [show])
  useEffect(() => {
    list().then(items => {
      show(items);
      setSelected(items[0]?.id);
      setStatus('Ready')
    }).catch(() => setStatus('Device storage unavailable. Changes cannot be saved.'))
  }, [show])
  useEffect(() => {
    const update = () => setOnline(navigator.onLine);
    window.addEventListener('online', update);
    window.addEventListener('offline', update);
    return () => {
      window.removeEventListener('online', update);
      window.removeEventListener('offline', update)
    }
  }, [])
  function change(patch: Partial<Note>) {
    if (!current) return;
    const n = { ...current, ...patch, dirty: true };
    replace(n);
    setStatus('Saving on device…');
    writes.current++;
    setSaving(true);
    chain.current = chain.current.catch(() => { }).then(() => save(n)).then(() => {
      saveFailed.current = false;
      setStorageError(false);
      if (--writes.current === 0) {
        setSaving(false);
        setStatus('Saved on device')
      }
    }).catch(() => {
      saveFailed.current = true;
      setStorageError(true);
      if (--writes.current === 0) setSaving(false);
      setStatus('Could not save on device. Keep this page open.')
    })
  }
  async function create() {
    setBusy(true);
    try {
      await chain.current;
      if (saveFailed.current) throw Error('Unsaved changes');
      const n = blank();
      await save(n);
      replace(n);
      setSelected(n.id);
      setStatus('Saved on device')
    }
    catch { setStatus('Could not save on device.') }
    finally { setBusy(false) }
  }
  async function doSync() {
    if (!current) return;
    setBusy(true);
    try {
      await chain.current;
      if (saveFailed.current) throw Error('Unsaved changes');
      const n = latest.current.find(x => x.id === current.id)!;
      setStatus('Syncing…');
      const result = await sync(n);
      replace(result);
      setStatus(result.conflict ? 'Needs attention' : result.dirty ? 'Saved on device · Sync again to send newer edits' : 'Saved to server')
    }
    catch {
      if (!saveFailed.current) {
        const persisted = (await list().catch(() => [])).find(n => n.id === current.id);
        const memory = latest.current.find(n => n.id === current.id);
        if (memory && persisted?.pending) replace({ ...memory, pending: persisted.pending })
      } setStatus(saveFailed.current ? 'Could not save on device. Keep this page open.' : 'Sync failed. Your saved changes remain on this device. Retry to send the same request.')
    }
    finally { setBusy(false) }
  }
  async function choose(choice: 'device' | 'server' | 'copy') {
    if (!current) return;
    setBusy(true);
    try {
      const n = await resolveConflict(current, choice);
      replace(n);
      setSelected(n.id);
      setStatus(choice === 'server' ? 'Saved to server' : 'Saved on device · Sync to send')
    }
    catch { setStatus('Could not save resolution. Both versions remain available.') }
    finally { setBusy(false) }
  }
  async function getServer() {
    setBusy(true);
    try {
      await chain.current;
      if (saveFailed.current) throw Error('Unsaved changes');
      const response = await fetch('/api/notes');
      if (!response.ok) throw Error();
      const data = await response.json() as { notes: ServerNote[] };
      show(await mergeServerNotes(latest.current, data.notes));
      setStatus('Server notes loaded. Existing local notes were kept.')
    }
    catch { setStatus('Could not load server notes. Local notes remain available.') }
    finally { setBusy(false) }
  }
  return <div className="app">
    <aside>
      <div className="brand">
        <span className="mark">m</span>
        <div>
          <strong>Mindmax</strong>
          <small>Editor prototype</small>
        </div>
      </div>
      <p className="navlabel">WORKSPACE</p>
      <div className="navactive">▤ <span>Notes</span>
      </div>
      <div className="sidehead">
        <span>YOUR NOTES</span>
        <button onClick={create} disabled={busy} aria-label="New note">＋</button>
      </div>
      <nav aria-label="Notes">{notes.map(n => <button disabled={saving || storageError} key={n.id} className={n.id === selected ? 'active' : ''} onClick={() => {
        setSelected(n.id);
        setStatus(n.conflict ? 'Needs attention' : n.dirty ? 'Saved on device' : 'Saved to server')
      }}>{n.title || 'Untitled note'}{n.conflict ? ' · !' : ''}</button>)}</nav>
      <button className="load" onClick={getServer} disabled={busy}>Load server notes</button>
      <div className="sidefoot">
        <a href="/design/index.html">View design gallery ↗</a>
        <p>Synthetic content only. This is a disposable local prototype.</p>
      </div>
    </aside>
    <main>
      <header>
        <span>Notes <span className="slash">/</span> {current?.title || 'Untitled'}</span>
        <span className="header-right">
          <span className="connection">{online ? '● Online' : '○ Offline'}</span>
          <button className="sync" disabled={!current || busy || !!current.conflict} onClick={doSync}>Sync</button>
        </span>
      </header>
      <div className="notice">EDITOR PROTOTYPE <span>Local data and explicit sync · No production account or sharing</span>
      </div>{current ? <article>
        <div className="status" role="status">{busy ? status : current.conflict ? 'Needs attention' : status === 'Ready' ? (current.dirty ? 'Saved on device' : 'Saved to server') : status}</div>{storageError && <button onClick={() => {
          const blob = new Blob([`${current.title}\n\n${textContent(current.content)}`], { type: "text/plain;charset=utf-8" });
          const url = URL.createObjectURL(blob);
          const a = document.createElement("a");
          a.href = url;
          a.download = "mindmax-recovery.txt";
          a.click();
          URL.revokeObjectURL(url)
        }}>Export text</button>}<input className="title" aria-label="Note title" placeholder="Untitled" maxLength={300} value={current.title} disabled={busy || !!current.conflict} onChange={e => change({ title: e.target.value })} />{current.conflict ? <section className="conflict">
          <h2>Review conflicting changes</h2>
          <p>Both versions are saved on this device. Choose what to keep.</p>
          <div className="versions">
            <div>
              <h3>This device</h3>
              <strong>{current.title || 'Untitled'}</strong>
              <pre>{textContent(current.content)}</pre>
            </div>
            <div>
              <h3>Server version</h3>
              <strong>{current.conflict.title || 'Untitled'}</strong>
              <pre>{textContent(current.conflict.content)}</pre>
            </div>
          </div>
          <div className="actions">
            <button disabled={busy} onClick={() => choose('device')}>Keep this device version</button>
            <button disabled={busy} onClick={() => choose('server')}>Keep server version</button>
            <button disabled={busy} onClick={() => choose('copy')}>Save this version as a copy</button>
          </div>
          <p>Keeping this device version requires another Sync. Saving a copy leaves the original conflict available.</p>
        </section> : <Editor key={`${current.id}-${current.baseRevision}`} note={current} locked={busy} onChange={content => change({ content })} />}</article> : <article className="empty">
        <p className="eyebrow">A LITTLE SPACE TO THINK</p>
        <h1>Your notes start here.</h1>
        <p>Create a note to try saving on this device and syncing with the local server.</p>
        <button className="sync" onClick={create} disabled={busy}>New note</button>
      </article>}</main>
  </div>
}
function textContent(node: JSONContent): string { return [node.text ?? '', ...(node.content ?? []).map(textContent)].filter(Boolean).join('\n') }
const root = createRoot(document.getElementById('root')!)
function blocked(message: string) {
  root.render(<main><article className="empty" role="alert">
    <h1>Editor unavailable</h1>
    <p>{message}</p>
    <button className="sync" onClick={() => window.location.reload()}>Reload editor</button>
  </article></main>)
}

// Hold the exclusive lock for this page's lifetime. A blocked tab must reload
// and acquire it before reading storage, so it never writes a stale snapshot.
if (!navigator.locks) {
  blocked('This browser cannot coordinate editor tabs. Use a browser that supports Web Locks.')
} else {
  navigator.locks.request('mindmax-editor-writer', { ifAvailable: true }, async lock => {
    if (!lock) {
      blocked('This workspace is open in another tab. Close that tab, then reload this editor.')
      return
    }
    root.render(<React.StrictMode><App /></React.StrictMode>)
    await new Promise<void>(() => {})
  }).catch(() => blocked('The editor could not coordinate tabs. Reload to try again.'))
}
