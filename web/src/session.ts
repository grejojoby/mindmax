export type Session = {
  setupRequired: boolean;
  defaultNotesFolder?: string;
  notesInFolder?: boolean;
  localFolderPicker?: boolean;
  user: { id: string; name: string; email: string; admin?: boolean; mustChangePassword?: boolean } | null;
  workspace: { id: string; name: string } | null;
};

export class SessionError extends Error {
  status?: number;
  constructor(message: string, status?: number) { super(message); this.status = status; }
}

async function boundedFetch(fetcher: typeof fetch, path: string, options: RequestInit, signal?: AbortSignal, timeoutMs = 10_000): Promise<{ response: Response; body: unknown }> {
  const timeout = new AbortController();
  const timer = setTimeout(() => timeout.abort(), timeoutMs);
  try {
    const response = await fetcher(path, { ...options, signal: signal ? AbortSignal.any([signal, timeout.signal]) : timeout.signal });
    const body: unknown = await response.json().catch(error => {
      if (timeout.signal.aborted || signal?.aborted) throw error;
      return null;
    });
    return { response, body };
  } finally { clearTimeout(timer); }
}

export async function requestSession(path: string, data?: Record<string, string>, fetcher: typeof fetch = fetch, signal?: AbortSignal, timeoutMs = 10_000): Promise<Session> {
  const { response, body } = await boundedFetch(fetcher, path, data === undefined ? {
    credentials: 'same-origin', cache: 'no-store', headers: { Accept: 'application/json' },
  } : {
    method: 'POST', credentials: 'same-origin', headers: { Accept: 'application/json', 'Content-Type': 'application/json', 'X-Mindmax-Request': '1' }, body: JSON.stringify(data),
  }, signal, timeoutMs);
  if (response.status !== (path === '/api/v1/setup' ? 201 : 200)) {
    const message = body && typeof body === 'object' && 'error' in body && typeof body.error === 'string' ? body.error : 'Something went wrong. Please try again.';
    throw new SessionError(message, response.status);
  }
  if (!body || typeof body !== 'object' || !('setupRequired' in body) || typeof body.setupRequired !== 'boolean' || !('user' in body) || !('workspace' in body)) throw new SessionError('Could not read the server response. Please try again.');
  const state = body as Session;
  const nonempty = (value: unknown) => typeof value === 'string' && value.trim().length > 0;
  if (state.setupRequired ? state.user !== null || state.workspace !== null : (state.user === null) !== (state.workspace === null)) throw new SessionError('Could not read the server response. Please try again.');
  if (state.user !== null && (!state.user || typeof state.user !== 'object' || !nonempty(state.user.id) || !nonempty(state.user.name) || !nonempty(state.user.email) || !state.workspace || typeof state.workspace !== 'object' || !nonempty(state.workspace.id) || !nonempty(state.workspace.name))) throw new SessionError('Could not read the server response. Please try again.');
  if (data !== undefined && (state.setupRequired || !state.user || !state.workspace)) throw new SessionError('Could not read the server response. Please try again.');
  return state;
}

export async function logout(fetcher: typeof fetch = fetch, timeoutMs = 10_000): Promise<void> {
  const { response, body } = await boundedFetch(fetcher, '/api/v1/logout', { method: 'POST', credentials: 'same-origin', headers: { 'Content-Type': 'application/json', 'X-Mindmax-Request': '1' }, body: '{}' }, undefined, timeoutMs);
  if (response.status !== 200 || !body || typeof body !== 'object' || !('ok' in body) || body.ok !== true) throw new SessionError('Could not sign out. Please try again.');
}
