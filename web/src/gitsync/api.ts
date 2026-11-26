// Client for /api/v1/gitsync (docs/gitsync-contract.md). The token is sent once and never returned.
export type GitConfig = {
  repoUrl: string; branch: string; directory: string; username: string; hasToken: boolean;
  intervalMinutes: number; paused: boolean; lastRunAt: string | null; lastSuccessAt: string | null;
  lastError: string; lastCommit: string; lastReport: Partial<GitReport> | null;
};
export type GitReport = { at: string; notes: number; files: number; added: number; modified: number; deleted: number; renamed: number; committed: boolean; commit?: string; problems: string[] };
export type GitState = { connected: boolean; canStoreToken: boolean; config?: GitConfig };
export type GitSettings = { repoUrl: string; branch: string; directory: string; username: string; token: string; intervalMinutes: number; paused: boolean; acknowledged: boolean };

export class GitSyncError extends Error {
  status: number; code: string;
  constructor(message: string, status: number, code = '') { super(message); this.status = status; this.code = code; }
}

const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);

async function call(path: string, init: RequestInit, fetcher: typeof fetch): Promise<Record<string, unknown>> {
  let response: Response;
  try {
    response = await fetcher(path, { ...init, credentials: 'same-origin', cache: 'no-store', headers: { Accept: 'application/json', ...(init.body ? { 'Content-Type': 'application/json' } : {}) } });
  } catch { throw new GitSyncError('Git sync needs a connection. Try again when you are online.', 0, 'offline'); }
  const body: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    const b = object(body) ? body : {};
    throw new GitSyncError(typeof b.error === 'string' ? b.error : 'Something went wrong. Please try again.', response.status, typeof b.code === 'string' ? b.code : '');
  }
  if (!object(body)) throw new GitSyncError('Could not read the server response.', 0, 'bad_response');
  return body;
}

const state = (b: Record<string, unknown>): GitState => ({ connected: b.connected === true, canStoreToken: b.canStoreToken === true, config: object(b.config) ? b.config as GitConfig : undefined });

export function gitSyncApi(fetcher: typeof fetch = fetch) {
  return {
    get: async () => state(await call('/api/v1/gitsync', {}, fetcher)),
    save: async (s: GitSettings) => state(await call('/api/v1/gitsync', { method: 'PUT', body: JSON.stringify(s) }, fetcher)),
    disconnect: async () => state(await call('/api/v1/gitsync', { method: 'DELETE' }, fetcher)),
    test: async () => { await call('/api/v1/gitsync/test', { method: 'POST' }, fetcher); },
    run: async () => (await call('/api/v1/gitsync/run', { method: 'POST' }, fetcher)).report as GitReport,
  };
}
export type GitSyncApi = ReturnType<typeof gitSyncApi>;

/** One line describing a run, for the status area. */
export function reportText(r: Partial<GitReport> | null | undefined): string {
  if (!r || typeof r.notes !== 'number') return '';
  if (!r.committed) return `No changes: ${r.notes} notes and ${r.files ?? 0} files already up to date.`;
  const parts = [[r.added, 'added'], [r.modified, 'changed'], [r.renamed, 'renamed'], [r.deleted, 'removed']].filter(([n]) => (n as number) > 0).map(([n, w]) => `${n} ${w}`);
  return `Pushed ${(r.commit ?? '').slice(0, 7)}: ${parts.join(', ') || 'updated'} (${r.notes} notes, ${r.files ?? 0} files).`;
}
