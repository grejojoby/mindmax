// Client for /api/v1/imports (docs/import-contract.md). The zip is sent as soon as it is chosen;
// the server checks it before keeping anything. Upload IDs are chosen here so a retry after a lost
// response returns the existing import instead of creating a second one.

export type ImportState = 'running' | 'done' | 'failed' | 'rolled-back';
export type Report = {
  importId: string; reportNoteId: string; firstNoteId: string; notes: number; folders: number; converted: number; attached: number;
  counts: Record<string, number>; needsReview: number; skippedCount: number;
};
export type ImportStatus = {
  id: string; sourceName: string; state: ImportState; queued: boolean; createdAt: string; updatedAt: string;
  total: number; created: number; converted: number; report: Report | null;
};

export const LIMITS = { maxBytes: 200 * 1024 * 1024, maxFiles: 20000, maxFileBytes: 25 * 1024 * 1024 };

export class ImportError extends Error {
  status: number; code: string;
  constructor(message: string, status: number, code = '') { super(message); this.status = status; this.code = code; }
}

const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v: unknown): v is string => typeof v === 'string';
const num = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);
const when = (v: unknown): v is string => str(v) && Number.isFinite(Date.parse(v));
const uuid = (v: unknown): v is string => str(v) && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(v);
const STATES = ['running', 'done', 'failed', 'rolled-back'];

function reportOf(v: unknown): Report | null {
  if (!object(v)) return null;
  const counts: Record<string, number> = {};
  if (object(v.counts)) for (const [k, n] of Object.entries(v.counts)) if (num(n)) counts[k] = n;
  if (!num(v.notes) || !num(v.folders) || !num(v.converted) || !num(v.attached)) return null;
  return {
    importId: str(v.importId) ? v.importId : '', reportNoteId: uuid(v.reportNoteId) ? v.reportNoteId : '', firstNoteId: uuid(v.firstNoteId) ? v.firstNoteId : '',
    notes: v.notes, folders: v.folders, converted: v.converted, attached: v.attached, counts,
    needsReview: num(v.needsReview) ? v.needsReview : Object.values(counts).reduce((a, b) => a + b, 0),
    skippedCount: Array.isArray(v.skipped) ? v.skipped.length : 0,
  };
}

export function parseStatus(v: unknown): ImportStatus | null {
  if (!object(v) || !uuid(v.id) || !str(v.sourceName) || !STATES.includes(v.state as string) || !when(v.createdAt) || !when(v.updatedAt)) return null;
  if (!num(v.total) || !num(v.created) || !num(v.converted)) return null;
  return {
    id: v.id, sourceName: v.sourceName, state: v.state as ImportState, queued: v.queued === true, createdAt: v.createdAt, updatedAt: v.updatedAt,
    total: v.total, created: v.created, converted: v.converted, report: v.report === undefined || v.report === null ? null : reportOf(v.report),
  };
}

const bad = () => new ImportError('Could not read the server response. Please try again.', 0, 'bad_response');
const base = '/api/v1/imports';
/** Where an import's notes go (P7.6): an existing project, a new project with this name, or neither. */
export type ImportTarget = { project?: string; newProject?: string };
export function uploadURL(id: string, into: ImportTarget = {}): string {
  if (into.project) return `${base}/${id}?project=${encodeURIComponent(into.project)}`;
  const name = into.newProject?.trim().replace(/\s+/g, ' ');
  return name ? `${base}/${id}?newProject=${encodeURIComponent(Array.from(name).slice(0, 200).join(''))}` : `${base}/${id}`;
}
/** A new project's default name: the zip's name without its extension and export date. */
export function projectNameFor(fileName: string): string {
  const name = fileName.replace(/\.zip$/i, '').replace(/^mindmax-(project-)?(archive|export)-\d{4}-\d{2}-\d{2}$/, 'Imported project').replace(/[_]+/g, ' ').trim();
  return Array.from(name || 'Imported project').slice(0, 200).join('');
}

async function call(path: string, init: RequestInit, fetcher: typeof fetch, signal?: AbortSignal): Promise<unknown> {
  const timeout = new AbortController();
  const timer = setTimeout(() => timeout.abort(), 30_000);
  try {
    const response = await fetcher(path, { ...init, credentials: 'same-origin', cache: 'no-store', signal: signal ? AbortSignal.any([signal, timeout.signal]) : timeout.signal });
    const body: unknown = await response.json().catch(() => null);
    if (!response.ok) {
      const b = object(body) ? body : {};
      throw new ImportError(str(b.error) ? b.error : 'Something went wrong. Please try again.', response.status, str(b.code) ? b.code : '');
    }
    return body;
  } finally { clearTimeout(timer); }
}
const post = (): RequestInit => ({ method: 'POST', headers: { Accept: 'application/json', 'Content-Type': 'application/json' }, body: '{}' });
const get: RequestInit = { headers: { Accept: 'application/json' } };

/** Minimal XMLHttpRequest surface used for the upload, so tests can supply a fake. */
export type Xhr = {
  open(method: string, url: string): void; setRequestHeader(name: string, value: string): void; send(body: Blob): void; abort(): void;
  upload: { onprogress: ((e: { loaded: number; total: number; lengthComputable: boolean }) => void) | null };
  onload: (() => void) | null; onerror: (() => void) | null; onabort: (() => void) | null; ontimeout: (() => void) | null;
  status: number; responseText: string; timeout: number; withCredentials: boolean;
};

export function importsApi(fetcher: typeof fetch = fetch, makeXhr: () => Xhr = () => new XMLHttpRequest() as unknown as Xhr) {
  return {
    async list(signal?: AbortSignal): Promise<ImportStatus[]> {
      const body = await call(base, get, fetcher, signal);
      if (!object(body) || !Array.isArray(body.imports)) throw bad();
      const items = body.imports.map(parseStatus);
      if (items.some(i => i === null)) throw bad();
      return items as ImportStatus[];
    },
    async status(id: string, signal?: AbortSignal): Promise<ImportStatus> {
      const s = parseStatus(await call(`${base}/${id}`, get, fetcher, signal));
      if (!s) throw bad();
      return s;
    },
    async resume(id: string): Promise<ImportStatus> {
      const s = parseStatus(await call(`${base}/${id}/resume`, post(), fetcher));
      if (!s) throw bad();
      return s;
    },
    async rollback(id: string): Promise<number> {
      const body = await call(`${base}/${id}/rollback`, post(), fetcher);
      if (!object(body) || !num(body.trashed)) throw bad();
      return body.trashed;
    },
    /** Resolves with the server's status (202 for a new import, 200 for a retry of one it has). */
    upload(id: string, file: Blob, name: string, onProgress: (loaded: number, total: number) => void, into: ImportTarget = {}): { done: Promise<ImportStatus>; cancel: () => void } {
      const xhr = makeXhr();
      const done = new Promise<ImportStatus>((resolve, reject) => {
        xhr.open('PUT', uploadURL(id, into));
        xhr.setRequestHeader('Content-Type', 'application/octet-stream');
        xhr.setRequestHeader('X-Filename', encodeURIComponent(name));
        xhr.setRequestHeader('Accept', 'application/json');
        xhr.withCredentials = true;
        xhr.timeout = 110_000;
        xhr.upload.onprogress = e => { if (e.lengthComputable) onProgress(e.loaded, e.total); };
        xhr.onload = () => {
          let body: unknown = null;
          try { body = JSON.parse(xhr.responseText); } catch { /* not JSON */ }
          if (xhr.status === 200 || xhr.status === 202) {
            const s = parseStatus(body);
            if (s) resolve(s); else reject(bad());
            return;
          }
          const b = object(body) ? body : {};
          reject(new ImportError(str(b.error) ? b.error : 'Something went wrong. Please try again.', xhr.status, str(b.code) ? b.code : ''));
        };
        const interrupted = () => reject(new ImportError('Upload interrupted.', 0, 'interrupted'));
        xhr.onerror = interrupted; xhr.ontimeout = interrupted;
        xhr.onabort = () => reject(new ImportError('Upload cancelled.', 0, 'cancelled'));
        xhr.send(file);
      });
      return { done, cancel: () => xhr.abort() };
    },
  };
}
export type ImportsApi = ReturnType<typeof importsApi>;
