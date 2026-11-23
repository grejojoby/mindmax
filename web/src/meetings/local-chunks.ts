import type { LocalChunks } from './uploader.ts';

// IndexedDB-backed LocalChunks. Recording chunks live here, unencrypted, until the
// meeting is finalized on the server (see the storyboard: "saved in this browser first").
const DATABASE = 'mindmax-meeting-audio';
const STORE = 'chunks';

function open(): Promise<IDBDatabase> {
  return new Promise((resolve, reject) => {
    const request = indexedDB.open(DATABASE, 1);
    request.onupgradeneeded = () => {
      const store = request.result.createObjectStore(STORE);
      store.createIndex('meeting', 'meetingId');
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(new Error('Browser storage is unavailable.'));
  });
}
function done<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => { request.onsuccess = () => resolve(request.result); request.onerror = () => reject(request.error); });
}
const key = (meetingId: string, part: number, index: number) => `${meetingId}/${part}/${index}`;

export const indexedDbChunks = (): LocalChunks => ({
  async put(meetingId, part, index, blob) {
    const db = await open();
    try {
      const tx = db.transaction(STORE, 'readwrite');
      tx.objectStore(STORE).put({ meetingId, part, index, blob }, key(meetingId, part, index));
      await new Promise<void>((resolve, reject) => { tx.oncomplete = () => resolve(); tx.onerror = () => reject(tx.error); tx.onabort = () => reject(tx.error); });
    } finally { db.close(); }
  },
  async list(meetingId) {
    const db = await open();
    try {
      const rows = await done(db.transaction(STORE).objectStore(STORE).index('meeting').getAll(meetingId)) as { part: number; index: number }[];
      return rows.map(r => ({ part: r.part, index: r.index }));
    } finally { db.close(); }
  },
  async get(meetingId, part, index) {
    const db = await open();
    try {
      const row = await done(db.transaction(STORE).objectStore(STORE).get(key(meetingId, part, index))) as { blob: Blob } | undefined;
      return row?.blob;
    } finally { db.close(); }
  },
  async clear(meetingId) {
    const db = await open();
    try {
      const tx = db.transaction(STORE, 'readwrite');
      const keys = await done(tx.objectStore(STORE).index('meeting').getAllKeys(meetingId));
      for (const k of keys) tx.objectStore(STORE).delete(k);
      await new Promise<void>((resolve, reject) => { tx.oncomplete = () => resolve(); tx.onerror = () => reject(tx.error); });
    } finally { db.close(); }
  },
  async meetings() {
    const db = await open();
    try {
      const rows = await done(db.transaction(STORE).objectStore(STORE).getAll()) as { meetingId: string }[];
      return [...new Set(rows.map(r => r.meetingId))];
    } finally { db.close(); }
  },
});
