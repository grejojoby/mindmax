import { prepareSave, acknowledgeSave } from '../notes/save-state.ts';
import { mergeDeferred, validateDeferred, validFeedCursor, type DeferredChange } from './deferred.ts';
import type { Note, Payload } from '../notes/api';
import { isSchemaVersion, schemaVersionFor, validTaskDue, validTaskOwner } from '../notes/schema-version.ts';

export type Profile = {
  scope: string;
  user: { id: string; name: string };
  workspace: { id: string; name: string };
  enabled: boolean;
  locked: boolean;
};
export type DeviceRecord = {
  note: Note;
  dirty: boolean;
  pending: Payload | null;
  conflict: Note | null;
  storedAt?: string;
};
type StoredRecord = DeviceRecord & { schemaVersion: 1; scope: string; id: string; storedAt: string };
export const DEVICE_LIMITS = { records: 200, totalBytes: 64 * 1024 * 1024, recordBytes: 8 * 1024 * 1024 } as const;
const DATABASE = 'mindmax-device-notes';
const stores = ['profiles', 'records', 'meta'];
const fail = (message = 'Device storage is unavailable. Keep this note open and download a copy.') => new Error(message);
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v) && Object.getPrototypeOf(v) === Object.prototype;
const id = (v: unknown): v is string => typeof v === 'string' && v.trim().length > 0 && v.length <= 512;
const uuid = (v: unknown): v is string => typeof v === 'string' && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(v);
const title = (v: unknown): v is string => typeof v === 'string' && Array.from(v).length <= 300;
const date = (v: unknown): v is string => typeof v === 'string' && Number.isFinite(Date.parse(v));
const revision = (v: unknown): v is number => Number.isSafeInteger(v) && (v as number) >= 0;
function exact(value: Record<string, unknown>, keys: string[]) {
  if (Object.keys(value).some(key => !keys.includes(key))) throw fail('Device data has an unsupported shape. Download your open note.');
}
export function profileScope(userID: string, workspaceID: string): string {
  if (!id(userID) || !id(workspaceID)) throw fail('Device profile identity is invalid.');
  return JSON.stringify([userID, workspaceID]);
}
function validateScope(scope: string) {
  try {
    const parts: unknown = JSON.parse(scope);
    if (!Array.isArray(parts) || parts.length !== 2 || !id(parts[0]) || !id(parts[1]) || profileScope(parts[0], parts[1]) !== scope) throw fail();
  } catch { throw fail('Device profile identity is invalid.'); }
}
// Reject values JSON would silently drop or change, including cycles. Bound depth
// independently of bytes. The visit budget also bounds shared-graph expansion
// before editor validation and avoids allocating a complete object-values array.
function json(value: unknown, ancestors = new Set<object>(), depth = 0, budget = { remaining: 2000000 }): void {
  if (--budget.remaining < 0) throw fail('Device note exceeds the JSON validation limit. Download a copy.');
  if (depth > 128) throw fail('Device note content is too deeply nested. Download a copy.');
  if (value === null || typeof value === 'string' || typeof value === 'boolean') return;
  if (typeof value === 'number' && Number.isFinite(value)) return;
  if (typeof value !== 'object' || !value || ancestors.has(value) || (!Array.isArray(value) && !object(value))) throw fail('Device note contains invalid JSON content.');
  ancestors.add(value);
  if (Array.isArray(value)) {
    for (let index = 0; index < value.length; index++) json(value[index], ancestors, depth + 1, budget);
  } else {
    for (const key in value) {
      if (Object.hasOwn(value, key)) json((value as Record<string, unknown>)[key], ancestors, depth + 1, budget);
    }
  }
  ancestors.delete(value);
}
const nodeAttrs: Record<string, string[]> = {
  doc: [], text: [], hardBreak: [], paragraph: ['id'], heading: ['id', 'level'],
  blockquote: ['id'], listItem: ['id'], bulletList: ['id'], orderedList: ['id', 'start', 'type'],
  codeBlock: ['id', 'language'], horizontalRule: ['id'], taskList: ['id'], taskItem: ['id', 'checked', 'owner', 'due'],
  table: [], tableRow: [], tableHeader: ['colspan', 'rowspan', 'colwidth'], tableCell: ['colspan', 'rowspan', 'colwidth'], meetingBlock: ['meetingId'], toggle: ['id'],
  callout: ['id', 'kind'], decision: ['id', 'kind', 'condition', 'replaces', 'date'], markdownSource: ['id'],
};
const MAX_NODES = 200000, MAX_TABLE_COLUMNS = 8, MAX_TABLE_ROWS = 5000, MAX_TABLES = 20;
const editorMarks = new Set(['bold', 'italic', 'strike', 'code', 'link', 'underline']);
function content(value: unknown) {
  if (!object(value) || value.type !== 'doc' || !Array.isArray(value.content)) throw fail('Device note content is invalid.');
  json(value);
  let nodes = 0, text = 0, tables = 0;
  const blockIDs = new Set<string>();
  const invalid = () => fail('Device note contains unsupported or invalid editor content. Download a copy.');
  function walk(node: unknown, depth: number, parent: string) {
    if (++nodes > MAX_NODES || depth > 32) throw fail('Device note exceeds the editor node or depth limit. Download a copy.');
    if (!object(node) || typeof node.type !== 'string' || !Object.hasOwn(nodeAttrs, node.type)) throw invalid();
    exact(node, ['type', 'attrs', 'content', 'text', 'marks']);
    const type = node.type;
    const inline = type === 'text' || type === 'hardBreak';
    if ((parent === '' && type !== 'doc') ||
        (['doc', 'blockquote', 'listItem', 'taskItem', 'toggle'].includes(parent) && (inline || ['doc', 'listItem', 'taskItem'].includes(type))) ||
        (['paragraph', 'heading', 'decision'].includes(parent) && !inline) ||
        (parent === 'callout' && !['paragraph', 'bulletList', 'orderedList', 'taskList'].includes(type)) ||
        (type === 'callout' && !['doc', 'toggle'].includes(parent)) ||
        ((parent === 'codeBlock' || parent === 'markdownSource') && type !== 'text') ||
        (['bulletList', 'orderedList'].includes(parent) && type !== 'listItem') ||
        (parent === 'taskList' && type !== 'taskItem') ||
        (parent === 'table' && type !== 'tableRow') ||
        (parent === 'tableRow' && type !== 'tableHeader' && type !== 'tableCell') ||
        ((parent === 'tableHeader' || parent === 'tableCell') && type !== 'paragraph')) throw invalid();
    const attrs = node.attrs === undefined ? {} : node.attrs;
    if (!object(attrs)) throw invalid();
    exact(attrs, nodeAttrs[type]);
    if ('id' in attrs && !uuid(attrs.id)) throw invalid();
    if (nodeAttrs[type].includes('id')) {
      if (!uuid(attrs.id) || blockIDs.has(attrs.id)) throw invalid();
      blockIDs.add(attrs.id);
    }
    if ('level' in attrs && (!Number.isInteger(attrs.level) || (attrs.level as number) < 1 || (attrs.level as number) > 6)) throw invalid();
    if ('start' in attrs && (!Number.isInteger(attrs.start) || (attrs.start as number) < 1 || (attrs.start as number) > 2147483647)) throw invalid();
    if ('type' in attrs && attrs.type !== null) throw invalid();
    if ('language' in attrs && attrs.language !== null && (typeof attrs.language !== 'string' || new TextEncoder().encode(attrs.language).byteLength > 100 || /[\p{Cc}]/u.test(attrs.language))) throw invalid();
    if ('checked' in attrs && typeof attrs.checked !== 'boolean') throw invalid();
    if ('owner' in attrs && attrs.owner !== null && !validTaskOwner(attrs.owner)) throw invalid();
    if ('due' in attrs && attrs.due !== null && !validTaskDue(attrs.due)) throw invalid();
    for (const span of ['colspan', 'rowspan']) {
      if (span in attrs && (!Number.isInteger(attrs[span]) || (attrs[span] as number) < 1 || (attrs[span] as number) > 8)) throw invalid();
    }
    if ('colwidth' in attrs && attrs.colwidth !== null && (!Array.isArray(attrs.colwidth) || attrs.colwidth.length < 1 || attrs.colwidth.length > MAX_TABLE_COLUMNS ||
        attrs.colwidth.some(w => !Number.isInteger(w) || w < 1 || w > 10000))) throw invalid();
    if (type === 'callout' && !['note', 'tip', 'warning', 'risk'].includes(attrs.kind as string)) throw invalid();
    if (type === 'decision') {
      if (!['decision', 'conditional', 'rejected', 'proposal', 'open'].includes(attrs.kind as string)) throw invalid();
      const text = (v: unknown, min: number) => typeof v === 'string' && Array.from(v).length >= min && Array.from(v).length <= 500 && !/[\p{Cc}]/u.test(v);
      if (attrs.condition != null && !text(attrs.condition, 1)) throw invalid();
      if (attrs.replaces != null && !text(attrs.replaces, 0)) throw invalid();
      if (attrs.date != null && !validTaskDue(attrs.date)) throw invalid();
    }
    if ('meetingId' in attrs && attrs.meetingId !== null && !uuid(attrs.meetingId)) throw invalid();
    if (type === 'table' || type === 'tableRow') {
      const kids = Array.isArray(node.content) ? node.content : [];
      if (!kids.length) throw invalid();
      if (type === 'table') {
        if (++tables > MAX_TABLES || kids.length > MAX_TABLE_ROWS) throw fail('Device note exceeds the table limit (20 tables, 5,000 rows). Download a copy.');
        for (const row of kids) {
          const cells = object(row) && Array.isArray(row.content) ? row.content : [];
          const width = cells.reduce((sum: number, cell: unknown) => sum + (object(cell) && object(cell.attrs) && Number.isInteger(cell.attrs.colspan) ? (cell.attrs.colspan as number) : 1), 0);
          if (width > MAX_TABLE_COLUMNS) throw fail('Device note exceeds the table limit (8 columns). Download a copy.');
        }
      }
    }
    if ((type === 'tableHeader' || type === 'tableCell') && !(Array.isArray(node.content) && node.content.length)) throw invalid();
    if ((type === 'toggle' || type === 'callout') && !(Array.isArray(node.content) && node.content.length && object(node.content[0]) && node.content[0].type === 'paragraph')) throw invalid();
    if (node.content !== undefined && !Array.isArray(node.content)) throw invalid();
    const children = (node.content ?? []) as unknown[];
    if (type === 'text') {
      if (typeof node.text !== 'string' || !node.text || node.text.includes('\0') || children.length) throw invalid();
      text += Array.from(node.text).length;
      if (text > 200000) throw fail('Device note exceeds the 200,000 character editor text limit. Download a copy.');
    } else if (node.text !== undefined) throw invalid();
    if (['hardBreak', 'horizontalRule'].includes(type) && children.length) throw invalid();
    if (node.marks !== undefined && !Array.isArray(node.marks)) throw invalid();
    const marks = (node.marks ?? []) as unknown[];
    if ((type !== 'text' || parent === 'codeBlock' || parent === 'markdownSource') && marks.length) throw invalid();
    const seenMarks = new Set<string>();
    for (const mark of marks) {
      if (!object(mark) || typeof mark.type !== 'string' || !editorMarks.has(mark.type) || seenMarks.has(mark.type)) throw invalid();
      seenMarks.add(mark.type);
      exact(mark, ['type', 'attrs']);
      const attributes = mark.attrs === undefined ? {} : mark.attrs;
      if (!object(attributes)) throw invalid();
      exact(attributes, mark.type === 'link' ? ['href', 'target', 'rel', 'class'] : []);
      if (mark.type === 'link') {
        if (typeof attributes.href !== 'string' || !attributes.href || new TextEncoder().encode(attributes.href).byteLength > 4096 ||
            /[\u0000-\u0020\u007f\\]/.test(attributes.href) ||
            (/^(?:\/\/|[a-z][a-z0-9+.-]*:)/i.test(attributes.href) && !/^(?:https?:|mailto:|tel:)/i.test(attributes.href))) throw invalid();
        if (attributes.target !== undefined && attributes.target !== null && !['_blank', '_self'].includes(attributes.target as string)) throw invalid();
        if (attributes.rel !== undefined && attributes.rel !== null && (typeof attributes.rel !== 'string' || attributes.rel.split(/\s+/).filter(Boolean).some(part => !['noopener', 'noreferrer', 'nofollow'].includes(part)))) throw invalid();
        if (attributes.class !== undefined && attributes.class !== null && attributes.class !== '') throw invalid();
      }
    }
    for (const child of children) walk(child, depth + 1, type);
  }
  walk(value, 1, '');
}
function note(value: unknown, accepted = false): asserts value is Note {
  if (!object(value) || !uuid(value.id) || !title(value.title) || !revision(value.revision) || !isSchemaVersion(value.schemaVersion) ||
      (value.revision === 0 ? accepted || value.updatedAt !== '' : !date(value.updatedAt))) throw fail('Device note identity or revision is invalid.');
  exact(value, ['id', 'title', 'revision', 'updatedAt', 'schemaVersion', 'content', 'readOnly', 'fileConflictDraft', 'changedOnDisk', 'diskConflict']);
  if (value.readOnly !== undefined && typeof value.readOnly !== 'boolean') throw fail('Device note file state is invalid.');
  if (value.changedOnDisk !== undefined && typeof value.changedOnDisk !== 'boolean') throw fail('Device note file state is invalid.');
  if (value.diskConflict !== undefined && value.diskConflict !== 'copy' && value.diskConflict !== 'merge') throw fail('Device note file state is invalid.');
  if (value.fileConflictDraft !== undefined && (typeof value.fileConflictDraft !== 'string' ||
      !/^\.mindmax\/conflicts\/[0-9a-f-]{36}\.md$/i.test(value.fileConflictDraft))) throw fail('Device conflict copy path is invalid.');
  content(value.content);
  if (value.schemaVersion !== schemaVersionFor(value.content as never)) throw fail('Device note schema version does not match its content.');
}
function bytes(value: unknown): number { return new TextEncoder().encode(JSON.stringify(value)).byteLength; }
export function validateRecord(value: unknown): DeviceRecord {
  if (!object(value) || typeof value.dirty !== 'boolean') throw fail('Device record is invalid.');
  exact(value, ['note', 'dirty', 'pending', 'conflict', 'storedAt']);
  note(value.note);
  if (value.storedAt !== undefined && !date(value.storedAt)) throw fail('Device record timestamp is invalid.');
  if (value.pending !== null) {
    const pending = value.pending;
    if (!object(pending) || !uuid(pending.mutationId) || !revision(pending.expectedRevision) || pending.expectedRevision !== value.note.revision ||
        !title(pending.title) || !isSchemaVersion(pending.schemaVersion) || !value.dirty) throw fail('Device pending save is invalid.');
    // P7.1: a note's first save may name the project it starts in.
    if (pending.projectId !== undefined && (!uuid(pending.projectId) || pending.expectedRevision !== 0)) throw fail('Device pending save is invalid.');
    exact(pending, pending.projectId === undefined ? ['mutationId', 'expectedRevision', 'title', 'schemaVersion', 'content'] : ['mutationId', 'expectedRevision', 'title', 'schemaVersion', 'content', 'projectId']);
    content(pending.content);
    if (pending.schemaVersion !== schemaVersionFor(pending.content as never)) throw fail('Device pending save schema version does not match its content.');
  }
  if (value.conflict !== null) {
    note(value.conflict, true);
    if (value.conflict.id !== value.note.id || !value.dirty) throw fail('Device conflict belongs to another note or has no local draft.');
  }
  if (value.note.revision === 0 && !value.dirty) throw fail('A new device note must retain its unsent state.');
  if (bytes(value) > DEVICE_LIMITS.recordBytes) throw fail('Device note exceeds the 8 MiB record limit. Download a copy.');
  return value as DeviceRecord;
}
export function checkCapacity(count: number, totalBytes: number, oldBytes: number, newBytes: number): void {
  if (![count, totalBytes, oldBytes, newBytes].every(v => Number.isSafeInteger(v) && v >= 0) ||
      count + (oldBytes ? 0 : 1) > DEVICE_LIMITS.records || totalBytes - oldBytes + newBytes > DEVICE_LIMITS.totalBytes || newBytes > DEVICE_LIMITS.recordBytes) {
    throw fail('Device storage limit reached (200 notes, 64 MiB total, 8 MiB per note). Download a copy or explicitly clear device data.');
  }
}
function validateProfile(value: unknown): Profile {
  if (!object(value) || !object(value.user) || !object(value.workspace) || !id(value.user.id) || !id(value.workspace.id) ||
      !title(value.user.name) || !title(value.workspace.name) || value.scope !== profileScope(value.user.id, value.workspace.id) ||
      typeof value.enabled !== 'boolean' || typeof value.locked !== 'boolean') throw fail('Stored device profile is invalid.');
  exact(value, ['scope', 'user', 'workspace', 'enabled', 'locked']);
  exact(value.user, ['id', 'name']); exact(value.workspace, ['id', 'name']);
  return value as Profile;
}
function validateStored(value: unknown): StoredRecord {
  if (!object(value) || value.schemaVersion !== 1 || typeof value.scope !== 'string' || !uuid(value.id) || !date(value.storedAt)) throw fail('Stored device record is invalid.');
  validateScope(value.scope);
  const { schemaVersion: _version, scope: _scope, id: storedID, ...record } = value;
  const valid = validateRecord(record);
  if (storedID !== valid.note.id || bytes(value) > DEVICE_LIMITS.recordBytes) throw fail('Stored device record identity or size is invalid.');
  return value as StoredRecord;
}
function publicRecord(value: StoredRecord): DeviceRecord {
  return { note: value.note, dirty: value.dirty, pending: value.pending, conflict: value.conflict, storedAt: value.storedAt };
}
function request<T>(r: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => { r.onsuccess = () => resolve(r.result); r.onerror = () => reject(fail()); });
}
function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    if (!globalThis.indexedDB) { reject(fail('This browser cannot save device notes. Keep this note open and download a copy.')); return; }
    let settled = false;
    const r = indexedDB.open(DATABASE, 1);
    r.onupgradeneeded = event => {
      if (event.oldVersion !== 0) { r.transaction?.abort(); return; }
      const db = r.result;
      db.createObjectStore('profiles', { keyPath: 'scope' });
      db.createObjectStore('records', { keyPath: ['scope', 'id'] });
      db.createObjectStore('meta');
    };
    r.onblocked = () => { settled = true; reject(fail('Device storage is blocked by another tab. Close other Mindmax tabs and retry.')); };
    r.onerror = () => { settled = true; reject(fail('Device storage could not open. It may be disabled or use an unsupported version. Download a copy.')); };
    r.onsuccess = () => {
      if (settled) { r.result.close(); return; }
      const db = r.result;
      if (db.version !== 1 || stores.some(name => !db.objectStoreNames.contains(name)) || db.objectStoreNames.length !== stores.length) {
        db.close(); reject(fail('Device storage uses an unsupported schema.')); return;
      }
      try {
        const tx = db.transaction(stores, 'readonly');
        if (tx.objectStore('profiles').keyPath !== 'scope' ||
            JSON.stringify(tx.objectStore('records').keyPath) !== JSON.stringify(['scope', 'id']) ||
            tx.objectStore('meta').keyPath !== null || stores.some(name => tx.objectStore(name).autoIncrement)) throw fail();
      } catch { db.close(); reject(fail('Device storage uses an unsupported schema.')); return; }
      resolve(db);
    };
  });
}
let queue: Promise<unknown> = Promise.resolve();
function transaction<T>(mode: IDBTransactionMode, work: (tx: IDBTransaction) => Promise<T>): Promise<T> {
  const run = async () => {
    const db = await open();
    try {
      return await new Promise<T>((resolve, reject) => {
        const tx = db.transaction(stores, mode);
        let result: T, workDone = false, invalidated = false;
        db.onversionchange = () => { invalidated = true; db.close(); try { tx.abort(); } catch { /* already finished */ } };
        tx.oncomplete = () => workDone && !invalidated ? resolve(result) : reject(fail());
        tx.onerror = tx.onabort = () => reject(fail('Device save did not complete. Keep this note open and download a copy.'));
        work(tx).then(value => { result = value; workDone = true; }, error => {
          try { tx.abort(); } catch { /* transaction already failed */ }
          reject(error instanceof Error ? error : fail());
        });
      });
    } finally { db.close(); }
  };
  const next = queue.then(run);
  queue = next.catch(() => {});
  return next;
}
async function profiles(tx: IDBTransaction): Promise<Profile[]> {
  return scan(tx.objectStore('profiles'), value => validateProfile(value), 200);
}
function scan<T>(store: IDBObjectStore, validate: (value: unknown) => T, limit: number): Promise<T[]> {
  return new Promise((resolve, reject) => {
    const result: T[] = [];
    const r = store.openCursor();
    r.onerror = () => reject(fail());
    r.onsuccess = () => {
      const cursor = r.result;
      if (!cursor) { resolve(result); return; }
      try {
        if (result.length >= limit) throw fail('Device storage exceeds its supported limit.');
        const value = validate(cursor.value);
        if (store.name === 'records') {
          const record = value as StoredRecord;
          if (JSON.stringify(cursor.primaryKey) !== JSON.stringify([record.scope, record.id])) throw fail('Stored device key does not match its note.');
        } else if ((value as Profile).scope !== cursor.primaryKey) throw fail('Stored profile key does not match its identity.');
        result.push(value); cursor.continue();
      } catch (error) { reject(error); }
    };
  });
}
async function records(tx: IDBTransaction): Promise<StoredRecord[]> {
  let total = 0;
  return scan(tx.objectStore('records'), value => {
    const record = validateStored(value);
    total += bytes(record);
    if (total > DEVICE_LIMITS.totalBytes) throw fail('Device storage exceeds its 64 MiB limit.');
    return record;
  }, DEVICE_LIMITS.records);
}
async function requireProfile(tx: IDBTransaction, scope: string): Promise<Profile> {
  validateScope(scope);
  const value = await request(tx.objectStore('profiles').get(scope));
  if (value === undefined) throw fail('Enable device notes for this account first.');
  const profile = validateProfile(value);
  if (profile.scope !== scope || !profile.enabled || profile.locked) throw fail('This device profile is locked. Sign in to the matching account.');
  return profile;
}
async function lastScope(tx: IDBTransaction): Promise<string | null> {
  const scope: unknown = await request(tx.objectStore('meta').get('lastProfile'));
  if (scope === undefined) return null;
  if (typeof scope !== 'string') throw fail('Stored device entry is invalid.');
  validateScope(scope); return scope;
}
export async function profileFor(userID: string, workspaceID: string): Promise<Profile | null> {
  const scope = profileScope(userID, workspaceID);
  return transaction('readonly', async tx => {
    const value: unknown = await request(tx.objectStore('profiles').get(scope));
    return value === undefined ? null : validateProfile(value);
  });
}
export async function lastProfile(): Promise<Profile | null> {
  return transaction('readonly', async tx => {
    const scope = await lastScope(tx);
    if (scope === null) return null;
    const value: unknown = await request(tx.objectStore('profiles').get(scope));
    if (value === undefined) throw fail('Stored device entry has no matching profile.');
    return validateProfile(value);
  });
}
export async function enableProfile(user: Profile['user'], workspace: Profile['workspace']): Promise<Profile> {
  const profile = validateProfile({ scope: profileScope(user.id, workspace.id), user: { id: user.id, name: user.name }, workspace: { id: workspace.id, name: workspace.name }, enabled: true, locked: false });
  return transaction('readwrite', async tx => {
    const previous = await profiles(tx);
    if (!previous.some(p => p.scope === profile.scope) && previous.length >= 200) throw fail('Device profile limit reached. Explicitly clear an unused profile.');
    for (const item of previous) if (item.scope !== profile.scope) await request(tx.objectStore('profiles').put({ ...item, locked: true }));
    await request(tx.objectStore('profiles').put(profile));
    await request(tx.objectStore('meta').put(profile.scope, 'lastProfile'));
    return profile;
  });
}
export async function verifyProfile(userID: string, workspaceID: string): Promise<Profile | null> {
  const scope = profileScope(userID, workspaceID);
  return transaction('readwrite', async tx => {
    let matching: Profile | null = null;
    for (const item of await profiles(tx)) {
      const next = { ...item, locked: item.scope !== scope };
      await request(tx.objectStore('profiles').put(next));
      if (next.scope === scope && next.enabled) matching = next;
    }
    if (matching) await request(tx.objectStore('meta').put(scope, 'lastProfile'));
    return matching;
  });
}
export async function lockLastProfile(): Promise<void> {
  return transaction('readwrite', async tx => {
    // A known signed-out session locks every retained entry, including an older
    // enabled profile that might otherwise be reachable through a stale view.
    for (const profile of await profiles(tx)) await request(tx.objectStore('profiles').put({ ...profile, locked: true }));
  });
}
export async function clearProfile(scope: string): Promise<void> {
  validateScope(scope);
  return transaction('readwrite', async tx => {
    // Clearing is explicit and scoped; it is also available for locked copies.
    for (const record of await records(tx)) if (record.scope === scope) await request(tx.objectStore('records').delete([scope, record.id]));
    await request(tx.objectStore('profiles').delete(scope));
    await request(tx.objectStore('meta').delete(['syncCursor', scope]));
    await request(tx.objectStore('meta').delete(['syncDeferred', scope]));
    await request(tx.objectStore('meta').delete(['taskQueue', scope]));
    await request(tx.objectStore('meta').delete(['projects', scope]));
    if (await lastScope(tx) === scope) await request(tx.objectStore('meta').delete('lastProfile'));
  });
}

const validCursor = (value: unknown): value is string => typeof value === 'string' && value.length > 0 && value.length <= 256 && /^[A-Za-z0-9._-]+$/.test(value);
export async function readChangeCursor(scope: string): Promise<string | null> {
  validateScope(scope);
  return transaction('readonly', async tx => {
    await requireProfile(tx, scope);
    const value: unknown = await request(tx.objectStore('meta').get(['syncCursor', scope]));
    if (value === undefined) return null;
    if (!validCursor(value)) throw fail('Stored synchronization cursor is invalid.');
    return value;
  });
}

export type RemoteUpdate = { outside?: boolean; noteId: string; kind: 'upsert' | 'trash'; revision: number; cursor?: string; note?: Note };
async function deferred(tx: IDBTransaction, scope: string): Promise<DeferredChange[]> {
  const value: unknown = await request(tx.objectStore('meta').get(['syncDeferred', scope]));
  return value === undefined ? [] : validateDeferred(value);
}
export async function readDeferred(scope: string): Promise<DeferredChange[]> {
  validateScope(scope);
  return transaction('readonly', async tx => { await requireProfile(tx, scope); return deferred(tx, scope); });
}
// Apply only already-cached, clean records. Dirty copies retain their original
// base so the existing revision-checked upload and conflict flow stays authoritative.
// reset is for a server-requested resynchronization: the whole cache is reconciled at once and
// every stored marker is rebuilt from `updates`, because old markers may name cursors the server no longer has.
export async function applyChangePage(scope: string, expected: string | null, next: string, updates: RemoteUpdate[], active: () => boolean, selectedId: () => string | null = () => null, options: { reset?: boolean } = {}): Promise<void> {
  validateScope(scope);
  if ((expected !== null && !validCursor(expected)) || !validCursor(next) || updates.length > (options.reset ? DEVICE_LIMITS.records : 100)) throw fail('Invalid synchronization page.');
  const snapshots = structuredClone(updates);
  for (const update of snapshots) {
    if (!uuid(update.noteId) || !Number.isSafeInteger(update.revision) || update.revision < 1 || !['upsert', 'trash'].includes(update.kind)) throw fail('Invalid synchronization change.');
    if (update.kind === 'upsert' && update.note !== undefined) {
      note(update.note, true);
      if (update.note.id !== update.noteId || update.note.revision < update.revision) throw fail('Invalid synchronization note.');
    } else if (update.kind === 'trash' && update.note !== undefined) throw fail('Invalid synchronization change.');
  }
  return transaction('readwrite', async tx => {
    await requireProfile(tx, scope);
    const previous: unknown = await request(tx.objectStore('meta').get(['syncCursor', scope]));
    if ((previous === undefined ? null : previous) !== expected) throw fail('Synchronization cursor changed. Retry.');
    const all = await records(tx);
    let markers = options.reset ? [] : await deferred(tx, scope);
    const nextParts = next.split('.');
    if (!validFeedCursor(next) || markers.some(item => item.cursor.split('.')[0] !== nextParts[0] || BigInt(item.cursor.split('.')[1]) > BigInt(nextParts[1]))) throw fail('Stored pending update cursor is invalid.');
    let total = all.reduce((sum, item) => sum + bytes(item), 0);
    for (const update of snapshots) {
      if (!active()) throw fail('Synchronization was interrupted.');
      if (update.cursor !== undefined && (!validFeedCursor(update.cursor) || update.cursor.split('.')[0] !== nextParts[0] || BigInt(update.cursor.split('.')[1]) > BigInt(nextParts[1]))) throw fail('Invalid synchronization change cursor.');
      const index = all.findIndex(item => item.scope === scope && item.id === update.noteId);
      const existing = index < 0 ? null : all[index];
      if (selectedId() === update.noteId || (existing && (existing.dirty || existing.pending || existing.conflict))) {
        if (!validFeedCursor(update.cursor)) throw fail('Invalid pending synchronization change.');
        if (existing && !existing.dirty && !existing.pending && !existing.conflict && update.kind === 'upsert' && existing.note.revision >= update.revision) {
          markers = markers.filter(item => item.noteId !== update.noteId || BigInt(item.cursor.split('.')[1]) > BigInt(update.cursor!.split('.')[1]));
        } else markers = mergeDeferred(markers, { noteId: update.noteId, kind: update.kind, revision: update.revision, cursor: update.cursor });
        continue;
      }
      if (!existing) {
        if (update.cursor && validFeedCursor(update.cursor)) markers = markers.filter(item => item.noteId !== update.noteId || BigInt(item.cursor.split('.')[1]) > BigInt(update.cursor!.split('.')[1]));
        continue;
      }
      if (update.kind === 'trash') {
        if (existing.note.revision >= update.revision) {
          if (update.cursor && validFeedCursor(update.cursor)) markers = markers.filter(item => item.noteId !== update.noteId || BigInt(item.cursor.split('.')[1]) > BigInt(update.cursor!.split('.')[1]));
          continue;
        }
        await request(tx.objectStore('records').delete([scope, update.noteId]));
        total -= bytes(existing); all.splice(index, 1);
      } else {
        if (!update.note) throw fail('A cached note could not be refreshed.');
        if (existing.note.revision >= update.note.revision) {
          if (update.cursor && validFeedCursor(update.cursor)) markers = markers.filter(item => item.noteId !== update.noteId || BigInt(item.cursor.split('.')[1]) > BigInt(update.cursor!.split('.')[1]));
          continue;
        }
        const stored: StoredRecord = { note: update.note, dirty: false, pending: null, conflict: null, schemaVersion: 1, scope, id: update.noteId, storedAt: new Date().toISOString() };
        validateStored(stored);
        checkCapacity(all.length, total, bytes(existing), bytes(stored));
        await request(tx.objectStore('records').put(stored));
        total += bytes(stored) - bytes(existing); all[index] = stored;
      }
      if (update.cursor && validFeedCursor(update.cursor)) markers = markers.filter(item => item.noteId !== update.noteId || BigInt(item.cursor.split('.')[1]) > BigInt(update.cursor!.split('.')[1]));
    }
    if (!active()) throw fail('Synchronization was interrupted.');
    await request(tx.objectStore('meta').put(markers, ['syncDeferred', scope]));
    await request(tx.objectStore('meta').put(next, ['syncCursor', scope]));
  });
}

export type DeferredResult = { status: 'applied' | 'dirty' | 'stale' | 'missing'; note: Note | null };
// Compare the persisted marker inside the same transaction as its resolution.
// A newer event can never be erased by an older in-flight state lookup.
export async function resolveDeferred(scope: string, marker: DeferredChange, update: RemoteUpdate, active: () => boolean, selectedId: () => string | null = () => null): Promise<DeferredResult> {
  validateScope(scope); validateDeferred([marker]);
  const result = structuredClone(update);
  if (result.noteId !== marker.noteId || !['upsert', 'trash'].includes(result.kind) || !Number.isSafeInteger(result.revision) || result.revision < marker.revision) throw fail('Invalid pending update.');
  if (result.kind === 'upsert') { note(result.note, true); if (result.note.id !== marker.noteId || result.note.revision !== result.revision) throw fail('Invalid pending update.'); }
  else if (result.note !== undefined) throw fail('Invalid pending update.');
  return transaction('readwrite', async tx => {
    await requireProfile(tx, scope);
    const markers = await deferred(tx, scope);
    const current = markers.find(item => item.noteId === marker.noteId);
    if (!current || current.cursor !== marker.cursor) return { status: 'stale', note: null };
    if (current.kind !== marker.kind || current.revision !== marker.revision) throw fail('Pending synchronization change does not match.');
    const all = await records(tx);
    const existing = all.find(item => item.scope === scope && item.id === marker.noteId);
    if (!active()) throw fail('Synchronization was interrupted.');
    if (!existing) {
      if (selectedId() === marker.noteId) return { status: 'missing', note: null };
      await request(tx.objectStore('meta').put(markers.filter(item => item.noteId !== marker.noteId), ['syncDeferred', scope]));
      return { status: 'applied', note: null };
    }
    if (existing.dirty || existing.pending || existing.conflict) return { status: 'dirty', note: null };
    let finalNote: Note | null = existing.note;
    if (result.kind === 'trash' && existing.note.revision < result.revision) {
      await request(tx.objectStore('records').delete([scope, marker.noteId])); finalNote = null;
    } else if (result.kind === 'upsert' && result.note && existing.note.revision < result.note.revision) {
      const stored: StoredRecord = { note: result.note, dirty: false, pending: null, conflict: null, schemaVersion: 1, scope, id: marker.noteId, storedAt: new Date().toISOString() };
      validateStored(stored);
      checkCapacity(all.length, all.reduce((sum, item) => sum + bytes(item), 0), bytes(existing), bytes(stored));
      await request(tx.objectStore('records').put(stored)); finalNote = result.note;
    }
    if (!active()) throw fail('Synchronization was interrupted.');
    await request(tx.objectStore('meta').put(markers.filter(item => item.noteId !== marker.noteId), ['syncDeferred', scope]));
    return { status: 'applied', note: finalNote };
  });
}
export async function listRecords(scope: string): Promise<DeviceRecord[]> {
  validateScope(scope);
  return transaction('readonly', async tx => {
    await requireProfile(tx, scope);
    return (await records(tx)).filter(record => record.scope === scope).map(publicRecord);
  });
}
export async function readRecord(scope: string, noteID: string): Promise<DeviceRecord | null> {
  validateScope(scope);
  if (!uuid(noteID)) throw fail('Device note identity is invalid.');
  return transaction('readonly', async tx => {
    await requireProfile(tx, scope);
    const value = await request(tx.objectStore('records').get([scope, noteID]));
    if (value === undefined) return null;
    const record = validateStored(value);
    if (record.scope !== scope || record.id !== noteID) throw fail('Stored device note belongs to another profile.');
    return publicRecord(record);
  });
}
export async function putRecord(scope: string, value: DeviceRecord): Promise<DeviceRecord> {
  validateScope(scope);
  const record = structuredClone(validateRecord(value));
  const stored: StoredRecord = { ...record, schemaVersion: 1, scope, id: record.note.id, storedAt: new Date().toISOString() };
  validateStored(stored);
  return transaction('readwrite', async tx => {
    await requireProfile(tx, scope);
    const all = await records(tx);
    const previous = all.find(item => item.scope === scope && item.id === stored.id);
    if (previous && previous.note.revision > stored.note.revision) throw fail('A newer device revision is already saved. Reopen the note before retrying.');
    checkCapacity(all.length, all.reduce((sum, item) => sum + bytes(item), 0), previous ? bytes(previous) : 0, bytes(stored));
    await request(tx.objectStore('records').put(stored));
    return publicRecord(stored);
  });
}
export async function removeRecord(scope: string, noteID: string): Promise<void> {
  validateScope(scope);
  if (!uuid(noteID)) throw fail('Device note identity is invalid.');
  return transaction('readwrite', async tx => {
    await requireProfile(tx, scope);
    await request(tx.objectStore('records').delete([scope, noteID]));
  });
}


// These transitions are shared by foreground/background writers. A late response
// can settle only its original durable receipt and always reads the latest draft.
export function prepareRecordState(record: DeviceRecord, projectId?: string): DeviceRecord | null {
  validateRecord(record);
  if (record.conflict || (!record.dirty && !record.pending)) return null;
  // A note's first save carries the project it was created in on this device (P7.5); prepareSave adds it only then.
  return { ...record, dirty: true, pending: prepareSave(record.note, record.pending, undefined, projectId) };
}
function matchingReceipt(record: DeviceRecord, payload: Payload): boolean {
  if (record.pending?.mutationId !== payload.mutationId) return false;
  if (JSON.stringify(record.pending) !== JSON.stringify(payload)) throw fail('The saved device receipt does not match this response.');
  return true;
}
export function acknowledgeRecordState(record: DeviceRecord, payload: Payload, saved: Note): DeviceRecord {
  validateRecord(record); note(saved, true);
  if (!matchingReceipt(record, payload)) return record;
  const acknowledged = acknowledgeSave(record.note, payload, saved);
  return validateRecord({ ...record, note: acknowledged.note, dirty: acknowledged.dirty, pending: null, conflict: null });
}
export function conflictRecordState(record: DeviceRecord, payload: Payload, server: Note): DeviceRecord {
  validateRecord(record); note(server, true);
  if (!matchingReceipt(record, payload)) return record;
  if (server.id !== record.note.id) throw fail('The conflict response belongs to another device note.');
  return validateRecord({ ...record, dirty: true, pending: null, conflict: server });
}
function updateRecord(scope: string, noteID: string, change: (record: DeviceRecord) => DeviceRecord | null): Promise<DeviceRecord | null> {
  validateScope(scope);
  if (!uuid(noteID)) return Promise.reject(fail('Device note identity is invalid.'));
  return transaction('readwrite', async tx => {
    await requireProfile(tx, scope);
    const all = await records(tx);
    const previous = all.find(record => record.scope === scope && record.id === noteID);
    if (!previous) throw fail('This device draft is no longer available.');
    const changed = change(publicRecord(previous));
    if (!changed) return null;
    const stored: StoredRecord = { ...changed, schemaVersion: 1, scope, id: noteID, storedAt: new Date().toISOString() };
    validateStored(stored);
    checkCapacity(all.length, all.reduce((sum, item) => sum + bytes(item), 0), bytes(previous), bytes(stored));
    await request(tx.objectStore('records').put(stored));
    return publicRecord(stored);
  });
}
export async function prepareRecordSave(scope: string, noteID: string): Promise<{record: DeviceRecord; payload: Payload} | null> {
  let project: string | undefined;
  try { project = (await readProjectCache(scope)).intents[noteID]; } catch { project = undefined; }
  const record = await updateRecord(scope, noteID, current => prepareRecordState(current, project));
  return record?.pending ? { record, payload: record.pending } : null;
}
export async function acknowledgeRecordSave(scope: string, noteID: string, payload: Payload, saved: Note): Promise<DeviceRecord> {
  const receipt = structuredClone(payload), accepted = structuredClone(saved);
  const record = await updateRecord(scope, noteID, current => acknowledgeRecordState(current, receipt, accepted));
  if (!record) throw fail();
  return record;
}
export async function conflictRecordSave(scope: string, noteID: string, payload: Payload, server: Note): Promise<DeviceRecord> {
  const receipt = structuredClone(payload), conflict = structuredClone(server);
  const record = await updateRecord(scope, noteID, current => conflictRecordState(current, receipt, conflict));
  if (!record) throw fail();
  return record;
}

// Tasks typed while offline wait here until the server takes them (see web/src/tasks/queue.ts).
export type QueuedTask = { id: string; text: string; destination: 'shared' | 'today'; date: string };
export const MAX_QUEUED_TASKS = 200;
export function validQueue(value: unknown): QueuedTask[] {
  if (!Array.isArray(value) || value.length > MAX_QUEUED_TASKS) throw fail('Stored queued tasks are invalid.');
  const seen = new Set<string>();
  for (const q of value) {
    if (!object(q) || !uuid(q.id) || seen.has(q.id) || typeof q.text !== 'string' || !q.text.trim() || Array.from(q.text).length > 500 ||
        (q.destination !== 'shared' && q.destination !== 'today') || typeof q.date !== 'string' || !/^\d{4}-\d{2}-\d{2}$/.test(q.date)) throw fail('Stored queued tasks are invalid.');
    exact(q, ['id', 'text', 'destination', 'date']);
    seen.add(q.id);
  }
  return value as QueuedTask[];
}
export async function readTaskQueue(scope: string): Promise<QueuedTask[]> {
  validateScope(scope);
  return transaction('readonly', async tx => {
    await requireProfile(tx, scope);
    const value: unknown = await request(tx.objectStore('meta').get(['taskQueue', scope]));
    return value === undefined ? [] : validQueue(value);
  });
}
/** Changes the queue inside one transaction so two changes cannot lose each other. */
export async function updateTaskQueue(scope: string, change: (queue: QueuedTask[]) => QueuedTask[]): Promise<QueuedTask[]> {
  validateScope(scope);
  return transaction('readwrite', async tx => {
    await requireProfile(tx, scope);
    const value: unknown = await request(tx.objectStore('meta').get(['taskQueue', scope]));
    const next = validQueue(change(value === undefined ? [] : validQueue(value)));
    await request(tx.objectStore('meta').put(next, ['taskQueue', scope]));
    return next;
  });
}

// Projects on the device (P7.5): the person's projects and which project each note is in, cached while online so the
// sidebar can filter saved notes offline, plus the project each note created on this device asked to start in
// (intents), to report a note that was saved outside a project archived or deleted meanwhile.
export type CachedProject = { id: string; name: string; archived: boolean; revision?: number };
/** A project change made offline, waiting to be sent (P7.5). */
export type ProjectOp =
  | { id: string; kind: 'create'; projectId: string; name: string }
  | { id: string; kind: 'update'; projectId: string; baseRevision: number; name?: string; archived?: boolean }
  | { id: string; kind: 'assign'; noteId: string; noteTitle: string; projectId: string | null; confirm?: string };
export type ProjectCache = { projects: CachedProject[]; notes: Record<string, string>; intents: Record<string, string>; at: string; queue?: ProjectOp[] };
const emptyProjects = (): ProjectCache => ({ projects: [], notes: {}, intents: {}, at: '', queue: [] });
const projectName = (v: unknown) => typeof v === 'string' && v.trim().length > 0 && Array.from(v).length <= 200;
function validOp(op: unknown): void {
  const bad = () => fail('Stored project changes are invalid.');
  if (!object(op) || !uuid(op.id)) throw bad();
  if (op.kind === 'create') { exact(op, ['id', 'kind', 'projectId', 'name']); if (!uuid(op.projectId) || !projectName(op.name)) throw bad(); return; }
  if (op.kind === 'update') {
    exact(op, ['id', 'kind', 'projectId', 'baseRevision', 'name', 'archived']);
    if (!uuid(op.projectId) || !Number.isSafeInteger(op.baseRevision) || (op.baseRevision as number) < 1 ||
        (op.name !== undefined && !projectName(op.name)) || (op.archived !== undefined && typeof op.archived !== 'boolean') ||
        (op.name === undefined && op.archived === undefined)) throw bad();
    return;
  }
  if (op.kind === 'assign') {
    exact(op, ['id', 'kind', 'noteId', 'noteTitle', 'projectId', 'confirm']);
    if (!uuid(op.noteId) || typeof op.noteTitle !== 'string' || op.noteTitle.length > 300 || (op.projectId !== null && !uuid(op.projectId)) ||
        (op.confirm !== undefined && (typeof op.confirm !== 'string' || op.confirm.length > 2000))) throw bad();
    return;
  }
  throw bad();
}
export function validProjectCache(value: unknown): ProjectCache {
  const bad = () => fail('Stored projects are invalid.');
  if (!object(value)) throw bad();
  exact(value, ['projects', 'notes', 'intents', 'at', 'queue']);
  if (value.queue !== undefined) {
    if (!Array.isArray(value.queue) || value.queue.length > 500) throw bad();
    value.queue.forEach(validOp);
  }
  if (!Array.isArray(value.projects) || value.projects.length > 500 || !object(value.notes) || !object(value.intents) || typeof value.at !== 'string') throw bad();
  for (const p of value.projects) {
    if (!object(p) || !uuid(p.id) || typeof p.name !== 'string' || p.name.length < 1 || Array.from(p.name).length > 200 || typeof p.archived !== 'boolean' ||
        (p.revision !== undefined && (!Number.isSafeInteger(p.revision) || (p.revision as number) < 1))) throw bad();
    exact(p, ['id', 'name', 'archived', 'revision']);
  }
  for (const map of [value.notes, value.intents]) {
    const entries = Object.entries(map as Record<string, unknown>);
    if (entries.length > 50000 || entries.some(([k, v]) => !uuid(k) || !uuid(v))) throw bad();
  }
  return value as unknown as ProjectCache;
}
export async function readProjectCache(scope: string): Promise<ProjectCache> {
  validateScope(scope);
  return transaction('readonly', async tx => {
    await requireProfile(tx, scope);
    const value: unknown = await request(tx.objectStore('meta').get(['projects', scope]));
    return value === undefined ? emptyProjects() : validProjectCache(value);
  });
}
/** Changes the cached projects inside one transaction. */
export async function updateProjectCache(scope: string, change: (cache: ProjectCache) => ProjectCache): Promise<ProjectCache> {
  validateScope(scope);
  return transaction('readwrite', async tx => {
    await requireProfile(tx, scope);
    const value: unknown = await request(tx.objectStore('meta').get(['projects', scope]));
    const next = validProjectCache(change(value === undefined ? emptyProjects() : validProjectCache(value)));
    await request(tx.objectStore('meta').put(next, ['projects', scope]));
    return next;
  });
}
/**
 * settleIntents compares the projects new notes asked for with where the server put them. A note whose project was
 * archived or deleted before it synced lands in No project: it is reported once (by title) and its intent dropped.
 * Intents for notes not yet on the server are kept.
 */
export function settleIntents(intents: Record<string, string>, serverNotes: Record<string, string>, synced: (id: string) => boolean,
  active: ReadonlySet<string> = new Set(), waiting: ReadonlySet<string> = new Set()): { intents: Record<string, string>; outside: string[]; place: string[] } {
  const keep: Record<string, string> = {};
  const outside: string[] = [];
  const place: string[] = [];
  for (const [id, project] of Object.entries(intents)) {
    if (serverNotes[id] === project) continue;
    // Not on the server yet, or its project (made offline) is still waiting to be created: check again later.
    if (!synced(id) || waiting.has(project)) { keep[id] = project; continue; }
    // The note arrived before its project did: place it now that the project exists.
    if (active.has(project) && !serverNotes[id]) { place.push(id); continue; }
    outside.push(id);
  }
  return { intents: keep, outside, place };
}
