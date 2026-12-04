import type { Decision, DecisionKind } from './api.ts';
import { localDate } from '../tasks/logic.ts';

export type Range = 'any' | '7' | '30' | 'custom';
export const DEFAULT_KINDS: DecisionKind[] = ['decision', 'conditional', 'rejected'];

/** The identity the server uses for duplicates and chains: trimmed, whitespace collapsed, case ignored. */
export const norm = (s: string) => s.split(/\s+/).filter(Boolean).join(' ').toLowerCase();

/** The inclusive from/to days of a date choice, in the person's local calendar. */
export function rangeDays(range: Range, custom: { from: string; to: string }, now: Date = new Date()): { from: string; to: string } {
  if (range === 'custom') return custom;
  if (range === 'any') return { from: '', to: '' };
  const back = new Date(now.getFullYear(), now.getMonth(), now.getDate() - (Number(range) - 1));
  return { from: localDate(back), to: localDate(now) };
}

/** Newest first, then marks each decision replaced by the newest later decision whose `replaces` equals its text (exact, normalised). */
export function linkChains(rows: Decision[]): Decision[] {
  const sorted = rows.map((r, i) => ({ r, i })).sort((a, b) => (a.r.date < b.r.date ? 1 : a.r.date > b.r.date ? -1 : a.i - b.i)).map(x => ({ ...x.r, replacedBy: null as Decision['replacedBy'] }));
  const at = new Map<string, number[]>();
  sorted.forEach((d, i) => at.set(norm(d.text), [...(at.get(norm(d.text)) ?? []), i]));
  sorted.forEach((d, i) => {
    if (!d.replaces || !norm(d.replaces)) return;
    for (const j of at.get(norm(d.replaces)) ?? []) if (j > i && !sorted[j].replacedBy) sorted[j].replacedBy = { id: d.id, text: d.text, date: d.date };
  });
  return sorted;
}

/** The decisions a row replaced, oldest first (follows the chain; a cycle stops). */
export function earlier(row: Decision, rows: Decision[]): Decision[] {
  const seen = new Set<string>([row.id]);
  const out: Decision[] = [];
  const visit = (id: string) => {
    for (const d of rows) if (d.replacedBy?.id === id && !seen.has(d.id)) { seen.add(d.id); out.push(d); visit(d.id); }
  };
  visit(row.id);
  return out.sort((a, b) => (a.date < b.date ? -1 : a.date > b.date ? 1 : 0));
}

export type Month = { key: string; title: string; rows: Decision[] };
/** Rows are already newest first; a heading per month keeps their order. */
export function groupByMonth(rows: Decision[]): Month[] {
  const groups: Month[] = [];
  for (const d of rows) {
    const key = d.date.slice(0, 7);
    let g = groups[groups.length - 1];
    if (!g || g.key !== key) {
      const [y, m] = key.split('-').map(Number);
      g = { key, title: new Date(Date.UTC(y, m - 1, 1)).toLocaleDateString('en-GB', { month: 'long', year: 'numeric', timeZone: 'UTC' }), rows: [] };
      groups.push(g);
    }
    g.rows.push(d);
  }
  return groups;
}

/** "3 Dec", with the year when it is not this year. */
export function dateLabel(date: string, today: string): string {
  const [y, m, d] = date.split('-').map(Number);
  return new Date(Date.UTC(y, m - 1, d)).toLocaleDateString('en-GB', { day: 'numeric', month: 'short', timeZone: 'UTC', ...(date.slice(0, 4) !== today.slice(0, 4) ? { year: 'numeric' } : {}) });
}

/** Offline filtering of the device copy: kinds and dates (the project of a cached note is not known on the device). */
export function keep(d: Decision, kinds: DecisionKind[], from: string, to: string): boolean {
  return (kinds.length === 0 || kinds.includes(d.kind)) && (!from || d.date >= from) && (!to || d.date <= to);
}

export const errorText = (status: number, message: string): string =>
  status === 0 ? 'Decisions need a connection. Try again when you are online.' : message;
