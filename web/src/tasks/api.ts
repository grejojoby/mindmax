// Client for /api/v1/tasks (docs/design/tasks-storyboard.md). A task lives in its note; the
// server derives this list and changes one item at a time with the note's revision check.

export type Task = {
  noteId: string; noteTitle: string; noteRevision: number; itemId: string;
  text: string; checked: boolean; owner: string | null; due: string | null;
  /** The note's project (null: none). Absent on the device copy, which does not know it. */
  projectId?: string | null;
};
/** What the server narrows the list by (docs/tasks-contract.md); empty values are not sent. */
export type ListFilter = { project?: string; owner?: string; ownerless?: boolean; due?: string; hideClosed?: boolean; today?: string };

export function tasksQuery(f: ListFilter = {}): string {
  const q = new URLSearchParams();
  if (f.project) q.set('project', f.project);
  if (f.owner) q.set('owner', f.owner);
  if (f.ownerless) q.set('ownerless', '1');
  if (f.due) { q.set('due', f.due); if (f.today) q.set('today', f.today); }
  if (f.hideClosed) q.set('closed', '0');
  const s = q.toString();
  return s ? `?${s}` : '';
}
export type Change = { checked?: boolean; owner?: string | null; due?: string | null };
export type Destination = 'shared' | 'today';

export class TaskError extends Error {
  status: number; code: string;
  constructor(message: string, status: number, code = '') { super(message); this.status = status; this.code = code; }
}

const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);
const str = (v: unknown): v is string => typeof v === 'string';
const num = (v: unknown): v is number => typeof v === 'number' && Number.isFinite(v);

export function parseTask(v: unknown): Task | null {
  if (!object(v) || !str(v.noteId) || !str(v.noteTitle) || !num(v.noteRevision) || !str(v.itemId) || !str(v.text) || typeof v.checked !== 'boolean') return null;
  if ((v.owner !== null && !str(v.owner)) || (v.due !== null && !str(v.due))) return null;
  if (v.projectId !== undefined && v.projectId !== null && !str(v.projectId)) return null;
  return { noteId: v.noteId, noteTitle: v.noteTitle, noteRevision: v.noteRevision, itemId: v.itemId, text: v.text, checked: v.checked, owner: v.owner, due: v.due, ...(v.projectId === undefined ? {} : { projectId: v.projectId }) };
}

const bad = () => new TaskError('Could not read the server response. Please try again.', 0, 'bad_response');
const JSON_HEADERS = { Accept: 'application/json', 'Content-Type': 'application/json' };

async function call(path: string, init: RequestInit, fetcher: typeof fetch, signal?: AbortSignal): Promise<unknown> {
  const timeout = new AbortController();
  const timer = setTimeout(() => timeout.abort(), 30_000);
  try {
    const response = await fetcher(path, { ...init, credentials: 'same-origin', cache: 'no-store', signal: signal ? AbortSignal.any([signal, timeout.signal]) : timeout.signal });
    const body: unknown = await response.json().catch(() => null);
    if (!response.ok) {
      const b = object(body) ? body : {};
      throw new TaskError(str(b.error) ? b.error : 'Something went wrong. Please try again.', response.status, str(b.code) ? b.code : '');
    }
    return body;
  } finally { clearTimeout(timer); }
}

export function tasksApi(fetcher: typeof fetch = fetch) {
  const one = (body: unknown): Task => {
    const t = object(body) ? parseTask(body.task) : null;
    if (!t) throw bad();
    return t;
  };
  return {
    async list(filter?: ListFilter, signal?: AbortSignal): Promise<{ tasks: Task[]; truncated: boolean }> {
      const body = await call('/api/v1/tasks' + tasksQuery(filter), { headers: { Accept: 'application/json' } }, fetcher, signal);
      if (!object(body) || !Array.isArray(body.tasks)) throw bad();
      const tasks = body.tasks.map(parseTask);
      if (tasks.some(t => t === null)) throw bad();
      return { tasks: tasks as Task[], truncated: body.truncated === true };
    },
    // `id` makes a replay idempotent: the server returns the task it already made for that id.
    async add(text: string, destination: Destination, date: string, id?: string): Promise<Task> {
      return one(await call('/api/v1/tasks', { method: 'POST', headers: JSON_HEADERS, body: JSON.stringify({ text, destination, date, ...(id ? { id } : {}) }) }, fetcher));
    },
    async update(t: Task, change: Change): Promise<Task> {
      return one(await call(`/api/v1/tasks/${t.noteId}/${t.itemId}`, { method: 'PATCH', headers: JSON_HEADERS, body: JSON.stringify({ revision: t.noteRevision, ...change }) }, fetcher));
    },
  };
}
export type TasksApi = ReturnType<typeof tasksApi>;
