import type { Task } from './api.ts';

export type GroupBy = 'source' | 'due' | 'project';
export type DueFilter = '' | 'overdue' | 'today' | 'week' | 'none';
/** The Tasks view's filters (docs/design/templates-task-filters-storyboard.md, D6). `project` is '', 'none' or a project id. */
export type Filters = { project: string; owner: string; ownerless: boolean; due: DueFilter; closed: boolean; group: GroupBy };
export const DUE_VALUES: DueFilter[] = ['overdue', 'today', 'week', 'none'];
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/** The Sunday on or after `today` (YYYY-MM-DD): "this week" runs from today to here. */
export function weekEnd(today: string): string {
  const [y, m, d] = today.split('-').map(Number);
  const day = new Date(Date.UTC(y, m - 1, d));
  day.setUTCDate(day.getUTCDate() + (7 - day.getUTCDay()) % 7);
  return day.toISOString().slice(0, 10);
}

/** The owner and due filters, as the server applies them (used for the device copy). */
export function keepTask(t: Task, f: Pick<Filters, 'owner' | 'ownerless' | 'due'>, today: string): boolean {
  const owner = (t.owner ?? '').trim();
  if (f.ownerless && owner) return false;
  if (f.owner && owner.toLowerCase() !== f.owner.trim().toLowerCase()) return false;
  const due = t.due ?? '';
  switch (f.due) {
    case 'overdue': return !t.checked && !!due && due < today;
    case 'today': return due === today;
    case 'week': return !!due && due >= today && due <= weekEnd(today);
    case 'none': return !due;
  }
  return true;
}

/** Filters from `#tasks?project=…&owner=…&due=…&closed=1&group=project`; null for any other address (and plain `#tasks`). */
export function parseTasksHash(hash: string): Filters | null {
  const m = /^#tasks\?(.*)$/.exec(hash);
  if (!m) return null;
  const q = new URLSearchParams(m[1]);
  const project = (q.get('project') ?? '').toLowerCase(), due = q.get('due') ?? '', group = q.get('group');
  const ownerless = q.get('ownerless') === '1';
  return {
    project: project === 'none' || UUID.test(project) ? project : '',
    owner: ownerless ? '' : [...(q.get('owner') ?? '').trim()].slice(0, 100).join(''),
    ownerless,
    due: (DUE_VALUES as string[]).includes(due) ? due as DueFilter : '',
    closed: q.get('closed') === '1',
    group: group === 'due' || group === 'project' ? group : 'source',
  };
}

/** The address for these filters; only set parameters appear. */
export function tasksHash(f: Filters): string {
  const q = new URLSearchParams();
  if (f.project) q.set('project', f.project);
  if (f.ownerless) q.set('ownerless', '1'); else if (f.owner) q.set('owner', f.owner);
  if (f.due) q.set('due', f.due);
  if (f.closed) q.set('closed', '1');
  if (f.group !== 'source') q.set('group', f.group);
  const s = q.toString();
  return s ? `#tasks?${s}` : '#tasks';
}

/** Project paths ("Payments / Billing") in tree order, from a tree with depths. */
export function projectPaths(tree: { id: string; name: string; depth: number }[]): { id: string; path: string }[] {
  const names: string[] = [];
  return tree.map(p => { names[p.depth] = p.name; names.length = p.depth + 1; return { id: p.id, path: names.join(' / ') }; });
}
export type Group = { key: string; title: string; tasks: Task[] };

/** The person's local calendar day as YYYY-MM-DD (the server never guesses a time zone). */
export function localDate(now: Date = new Date()): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}`;
}

/** Closed tasks are hidden unless asked for; groups keep the server's order. */
export function groupTasks(tasks: Task[], by: GroupBy, showClosed: boolean, today: string, projects: { id: string; path: string }[] = []): Group[] {
  const visible = showClosed ? tasks : tasks.filter(t => !t.checked);
  const groups = new Map<string, Group>();
  const add = (key: string, title: string, t: Task) => {
    const g = groups.get(key) ?? { key, title, tasks: [] };
    g.tasks.push(t);
    groups.set(key, g);
  };
  for (const t of visible) {
    if (by === 'source') add(t.noteId, t.noteTitle || 'Untitled', t);
    else if (by === 'project') add(t.projectId || '~none', t.projectId ? projects.find(p => p.id === t.projectId)?.path ?? 'Other project' : 'No project', t);
    else if (!t.due) add('~none', 'No date', t);
    else add(t.due, t.due < today ? `Overdue · ${t.due}` : t.due === today ? 'Today' : t.due, t);
  }
  const list = [...groups.values()];
  if (by === 'project') {
    const rank = (k: string) => k === '~none' ? 1e9 : projects.some(p => p.id === k) ? projects.findIndex(p => p.id === k) : 1e8;
    list.sort((a, b) => rank(a.key) - rank(b.key));
  }
  if (by === 'due') list.sort((a, b) => (a.key === '~none' ? 1 : b.key === '~none' ? -1 : a.key < b.key ? -1 : 1));
  return list;
}

/** Applies a server result to the list: replaces the task and refreshes its note's revision. */
export function applyResult(tasks: Task[], updated: Task): Task[] {
  return tasks.map(t => t.noteId !== updated.noteId ? t : t.itemId === updated.itemId ? updated : { ...t, noteRevision: updated.noteRevision });
}

export const ownerOk = (s: string) => { const t = s.trim(); return t.length > 0 && [...t].length <= 100 && !/[\u0000-\u001f\u007f-\u009f]/.test(t); };
export const dueOk = (s: string) => /^\d{4}-\d{2}-\d{2}$/.test(s) && !Number.isNaN(Date.parse(s)) && new Date(s).toISOString().startsWith(s);

export const errorText = (status: number, code: string, message: string): string =>
  code === 'conflict' ? 'This note changed. Review it, then try again.' : code === 'not_found' ? 'This task is gone. The list has been refreshed.' : status === 0 ? 'Tasks need a connection. Try again when you are online.' : message;

/** How a due date reads on its chip (UI refresh 12): Today, Tomorrow, Yesterday, a short date, and whether it is overdue. */
export function dueLabel(due: string, today: string): { text: string; overdue: boolean } {
  const day = (s: string) => { const [y, m, d] = s.split('-').map(Number); return Date.UTC(y, m - 1, d) / 86_400_000; };
  const diff = day(due) - day(today);
  const [y, m, d] = due.split('-').map(Number);
  const short = new Date(Date.UTC(y, m - 1, d)).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC', ...(due.slice(0, 4) !== today.slice(0, 4) ? { year: 'numeric' } : {}) });
  const text = diff === 0 ? 'Today' : diff === 1 ? 'Tomorrow' : diff === -1 ? 'Yesterday' : short;
  return { text: diff < 0 ? `Overdue · ${text}` : text, overdue: diff < 0 };
}
