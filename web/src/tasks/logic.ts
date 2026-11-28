import type { Task } from './api.ts';

export type GroupBy = 'source' | 'due';
export type Group = { key: string; title: string; tasks: Task[] };

/** The person's local calendar day as YYYY-MM-DD (the server never guesses a time zone). */
export function localDate(now: Date = new Date()): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${now.getFullYear()}-${p(now.getMonth() + 1)}-${p(now.getDate())}`;
}

/** Closed tasks are hidden unless asked for; groups keep the server's order. */
export function groupTasks(tasks: Task[], by: GroupBy, showClosed: boolean, today: string): Group[] {
  const visible = showClosed ? tasks : tasks.filter(t => !t.checked);
  const groups = new Map<string, Group>();
  const add = (key: string, title: string, t: Task) => {
    const g = groups.get(key) ?? { key, title, tasks: [] };
    g.tasks.push(t);
    groups.set(key, g);
  };
  for (const t of visible) {
    if (by === 'source') add(t.noteId, t.noteTitle || 'Untitled', t);
    else if (!t.due) add('~none', 'No date', t);
    else add(t.due, t.due < today ? `Overdue · ${t.due}` : t.due === today ? 'Today' : t.due, t);
  }
  const list = [...groups.values()];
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
