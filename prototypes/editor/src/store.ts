import type { JSONContent } from '@tiptap/react'
import { getSchema } from '@tiptap/core'
import StarterKit from '@tiptap/starter-kit'
export type ServerNote = {
  id: string;
  title: string;
  content: JSONContent;
  revision: number;
  updatedAt: string
}
export type Pending = {
  title: string;
  content: JSONContent;
  expectedRevision: number;
  mutationId: string
}
export type Note = {
  id: string;
  title: string;
  content: JSONContent;
  baseRevision: number;
  dirty: boolean;
  pending?: Pending;
  conflict?: ServerNote
}
const db = new Promise<IDBDatabase>((resolve, reject) => {
  const r = indexedDB.open('mindmax-editor-spike', 1);
  r.onupgradeneeded = () => r.result.createObjectStore('notes', { keyPath: 'id' });
  r.onsuccess = () => resolve(r.result);
  r.onerror = () => reject(r.error)
})
export async function list(): Promise<Note[]> {
  const d = await db;
  return new Promise((resolve, reject) => {
    const tx = d.transaction('notes');
    const r = tx.objectStore('notes').getAll();
    r.onsuccess = () => resolve(r.result);
    r.onerror = () => reject(r.error)
  })
}
export async function save(note: Note): Promise<void> {
  const d = await db;
  return new Promise((resolve, reject) => {
    const tx = d.transaction('notes', 'readwrite');
    tx.objectStore('notes').put(note);
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error);
    tx.onabort = () => reject(tx.error)
  })
}
export const blank = (): Note => ({ id: crypto.randomUUID(), title: '', content: { type: 'doc', content: [{ type: 'paragraph' }] }, baseRevision: 0, dirty: true })
export function fromServer(n: ServerNote): Note { return { id: n.id, title: n.title, content: n.content, baseRevision: n.revision, dirty: false } }
const editorSchema = getSchema([StarterKit.configure({ link: { openOnClick: false } })])
function validServerNote(value: unknown, id?: string): value is ServerNote {
  if (!value || typeof value !== 'object') return false
  const note = value as Partial<ServerNote>
  if (typeof note.id !== 'string' || !note.id || (id !== undefined && note.id !== id) ||
      typeof note.title !== 'string' || !Number.isSafeInteger(note.revision) || (note.revision ?? 0) < 1 ||
      typeof note.updatedAt !== 'string' || !Number.isFinite(Date.parse(note.updatedAt)) ||
      !note.content || note.content.type !== 'doc') return false
  try {
    editorSchema.nodeFromJSON(note.content).check()
    return true
  } catch {
    return false
  }
}
export async function sync(note: Note, persist: (n: Note) => Promise<void> = save, request: typeof fetch = fetch): Promise<Note> {
  const pending = note.pending ?? { title: note.title, content: note.content, expectedRevision: note.baseRevision, mutationId: crypto.randomUUID() }
  const sent = { ...note, pending }
  await persist(sent)
  const response = await request(`/api/notes/${note.id}`, { method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify(pending) })
  if (response.status === 409) {
    const body: unknown = await response.json()
    if (!body || typeof body !== 'object' || !('error' in body) || body.error !== 'revision_conflict' || !('current' in body) || !validServerNote(body.current, note.id)) throw new Error('Invalid conflict response')
    const result = { ...sent, pending: undefined, conflict: body.current }
    await persist(result)
    return result
  }
  if (!response.ok) throw new Error(`Server error (${response.status})`)
  const server: unknown = await response.json()
  if (!validServerNote(server, note.id) || server.revision !== pending.expectedRevision + 1) throw new Error('Invalid server response')
  const changed = note.title !== pending.title || JSON.stringify(note.content) !== JSON.stringify(pending.content)
  const result: Note = { ...sent, baseRevision: server.revision, dirty: changed, pending: undefined, conflict: undefined }
  await persist(result)
  return result
}
export async function resolveConflict(note: Note, choice: 'device' | 'server' | 'copy', persist: (n: Note) => Promise<void> = save): Promise<Note> {
  if (!note.conflict) throw new Error('No conflict')
  let result: Note
  if (choice === 'server') result = fromServer(note.conflict)
  else if (choice === 'copy') result = { ...note, id: crypto.randomUUID(), baseRevision: 0, dirty: true, pending: undefined, conflict: undefined }
  else result = { ...note, baseRevision: note.conflict.revision, dirty: true, pending: undefined, conflict: undefined }
  await persist(result);
  return result
}

export async function mergeServerNotes(local: Note[], remote: unknown, persist: (n: Note) => Promise<void> = save): Promise<Note[]> {
  if (!Array.isArray(remote) || !remote.every(note => validServerNote(note))) throw new Error('Invalid server notes')
  const merged = [...local]
  for (const server of remote as ServerNote[]) {
    const index = merged.findIndex(note => note.id === server.id)
    if (index >= 0 && (merged[index].dirty || merged[index].pending || merged[index].conflict)) continue
    const note = fromServer(server)
    await persist(note)
    if (index < 0) merged.push(note);
    else merged[index] = note
  }
  return merged
}
