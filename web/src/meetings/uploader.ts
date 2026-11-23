import type { MeetingsApi, Part } from './api.ts';
import { ApiError } from './api.ts';

// Where a chunk lives in this browser until the meeting is finalized on the server.
export interface LocalChunks {
  put(meetingId: string, part: number, index: number, blob: Blob): Promise<void>;
  list(meetingId: string): Promise<{ part: number; index: number }[]>;
  get(meetingId: string, part: number, index: number): Promise<Blob | undefined>;
  clear(meetingId: string): Promise<void>;
  meetings(): Promise<string[]>;
}
export const memoryChunks = (): LocalChunks => {
  const data = new Map<string, Blob>();
  const key = (m: string, p: number, i: number) => `${m}/${p}/${i}`;
  return {
    async put(m, p, i, b) { data.set(key(m, p, i), b); },
    async list(m) { return [...data.keys()].filter(k => k.startsWith(m + '/')).map(k => { const [, p, i] = k.split('/'); return { part: Number(p), index: Number(i) }; }); },
    async get(m, p, i) { return data.get(key(m, p, i)); },
    async clear(m) { for (const k of [...data.keys()]) if (k.startsWith(m + '/')) data.delete(k); },
    async meetings() { return [...new Set([...data.keys()].map(k => k.split('/')[0]))]; },
  };
};

export async function sha256Hex(blob: Blob): Promise<string> {
  const digest = await crypto.subtle.digest('SHA-256', await blob.arrayBuffer());
  return [...new Uint8Array(digest)].map(b => b.toString(16).padStart(2, '0')).join('');
}

// 400, 404, 409, 413 will not succeed on a retry.
export const retryable = (error: unknown) => !(error instanceof ApiError) || ![400, 401, 403, 404, 409, 413].includes(error.status);

export type UploadState = { saved: number; total: number; stalled: string };
type Item = { part: number; index: number; blob: Blob };

// Chunks are written to the local store first, then sent in order, one at a time. A
// failed send is retried with backoff; after the attempts run out the uploader stalls
// (keeping every chunk) until resume() is called. Acknowledged chunks stay local
// until clear() so a reload can finish the upload.
export class ChunkUploader {
  private queue: Item[] = [];
  private total = 0;
  private saved = 0;
  private stalled = '';
  private running: Promise<void> | null = null;
  private waiters: { resolve: () => void; reject: (e: Error) => void }[] = [];
  private readonly opts: {
    meetingId: string; api: Pick<MeetingsApi, 'putChunk'>; store: LocalChunks; sleep?: (ms: number) => Promise<void>;
    onState?: (s: UploadState) => void; attempts?: number; backoffMs?: number; hash?: (b: Blob) => Promise<string>;
  };
  constructor(opts: ChunkUploader['opts']) { this.opts = opts; }
  get state(): UploadState { return { saved: this.saved, total: this.total, stalled: this.stalled }; }
  private emit() { this.opts.onState?.(this.state); }
  private sleep(ms: number) { return (this.opts.sleep ?? (m => new Promise<void>(r => setTimeout(r, m))))(ms); }

  /** Persist locally, then queue for upload. Rejects only if local persistence fails. */
  async add(part: number, index: number, blob: Blob, alreadyLocal = false): Promise<void> {
    if (!alreadyLocal) await this.opts.store.put(this.opts.meetingId, part, index, blob);
    this.queue.push({ part, index, blob });
    this.total++;
    this.emit();
    this.start();
  }
  /** Mark chunks the server already holds so progress counts them. */
  markSaved(count: number) { this.total += count; this.saved += count; this.emit(); }
  resume() { this.stalled = ''; this.emit(); this.start(); }
  private start() {
    if (this.running || this.stalled) return;
    this.running = this.pump().finally(() => { this.running = null; });
  }
  private async pump() {
    const attempts = this.opts.attempts ?? 5, hash = this.opts.hash ?? sha256Hex;
    while (this.queue.length) {
      const item = this.queue[0];
      let sent = false, last: unknown;
      for (let n = 0; n < attempts && !sent; n++) {
        if (n > 0) await this.sleep((this.opts.backoffMs ?? 1000) * 2 ** (n - 1));
        try { await this.opts.api.putChunk(this.opts.meetingId, item.part, item.index, item.blob, await hash(item.blob)); sent = true; }
        catch (error) { last = error; if (!retryable(error)) break; }
      }
      if (!sent) {
        this.stalled = last instanceof ApiError ? last.message : 'Could not reach the server. Your recording is safe in this browser.';
        this.emit();
        this.settle(new Error(this.stalled));
        return;
      }
      this.queue.shift();
      this.saved++;
      this.emit();
    }
    this.settle();
  }
  private settle(error?: Error) {
    const waiters = this.waiters.splice(0);
    for (const w of waiters) error ? w.reject(error) : w.resolve();
  }
  /** Resolves when every queued chunk is on the server; rejects if the uploader stalls. */
  drain(): Promise<void> {
    if (this.stalled) return Promise.reject(new Error(this.stalled));
    if (!this.queue.length && !this.running) return Promise.resolve();
    return new Promise((resolve, reject) => this.waiters.push({ resolve, reject }));
  }
}

export function splitFile(file: Blob, chunkSize = 2 * 1024 * 1024): Blob[] {
  const out: Blob[] = [];
  for (let at = 0; at < file.size; at += chunkSize) out.push(file.slice(at, Math.min(at + chunkSize, file.size)));
  return out;
}

/** Parts for finalize: every part must be contiguous from index 0. */
export function partsFrom(chunks: { part: number; index: number }[]): Part[] {
  const byPart = new Map<number, Set<number>>();
  for (const c of chunks) (byPart.get(c.part) ?? byPart.set(c.part, new Set()).get(c.part)!).add(c.index);
  return [...byPart.entries()].sort((a, b) => a[0] - b[0]).map(([part, set]) => {
    for (let i = 0; i < set.size; i++) if (!set.has(i)) throw new Error('A recording part has a gap. Upload cannot be completed from this browser.');
    return { part, chunks: set.size };
  });
}

/** Upload whatever the server lacks from the local store, then return the parts to finalize. */
export async function resumeFromLocal(meetingId: string, api: Pick<MeetingsApi, 'chunks' | 'putChunk'>, store: LocalChunks, uploader: ChunkUploader): Promise<Part[]> {
  const local = await store.list(meetingId);
  const parts = partsFrom(local);
  const held = new Set((await api.chunks(meetingId)).chunks.map(c => `${c.part}/${c.index}`));
  const ordered = [...local].sort((a, b) => a.part - b.part || a.index - b.index);
  for (const c of ordered) {
    if (held.has(`${c.part}/${c.index}`)) { uploader.markSaved(1); continue; }
    const blob = await store.get(meetingId, c.part, c.index);
    if (!blob) throw new Error('A saved chunk is missing from this browser.');
    await uploader.add(c.part, c.index, blob, true);
  }
  await uploader.drain();
  return parts;
}
