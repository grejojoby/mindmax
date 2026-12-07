// ⌘K palette logic (docs/design/ui-refresh-storyboard.md, frame 1). Pure, so it is unit-tested.
import { words } from '../search/api.ts';

export type Command = {
  id: string;
  label: string;
  /** Extra words the command is found by ("dark", "theme"). */
  keywords?: string;
  /** Shown at the right, e.g. "⌘N". */
  shortcut?: string;
  disabled?: boolean;
  /** Opens a second step in the palette instead of closing it ("New from template"). */
  opensStep?: 'templates';
  run: () => void;
};
export type PaletteNote = { id: string; title: string; icon?: string; snippet?: string; updatedAt?: string; shareId?: string; ownerName?: string; file?: string };
export type Row =
  | { kind: 'note'; key: string; note: PaletteNote }
  | { kind: 'create'; key: string; title: string }
  | { kind: 'command'; key: string; command: Command }
  | { kind: 'all'; key: string }
  | { kind: 'template'; key: string; id: string; title: string }
  | { kind: 'starters'; key: string };
export type Group = { label: string; rows: Row[] };

const lower = (s: string) => s.toLocaleLowerCase();

/** A command matches when every typed word starts a word of its label or keywords. */
export function matchesCommand(command: Command, query: string): boolean {
  const want = words(query);
  if (!want.length) return false;
  const have = lower(`${command.label} ${command.keywords ?? ''}`).match(/[\p{L}\p{M}\p{N}]+/gu) ?? [];
  return want.every(w => have.some(h => h.startsWith(w)));
}

/** Notes whose title contains every typed word come first, keeping the server's order otherwise. */
export function rankNotes(notes: PaletteNote[], query: string): PaletteNote[] {
  const want = words(query);
  const score = (n: PaletteNote) => { const t = lower(n.title); return want.filter(w => t.includes(w)).length; };
  return notes.map((n, i) => ({ n, i, s: score(n) })).sort((a, b) => b.s - a.s || a.i - b.i).map(x => x.n);
}

export function paletteGroups(query: string, recents: PaletteNote[], results: PaletteNote[], commands: Command[], suggested: Command[], options: { canCreate: boolean; seeAll: boolean }): Group[] {
  const q = query.trim();
  const groups: Group[] = [];
  const enabled = (c: Command) => !c.disabled;
  if (!q) {
    if (recents.length) groups.push({ label: 'Recent', rows: recents.slice(0, 6).map(note => ({ kind: 'note', key: 'recent:' + note.id, note })) });
    const s = suggested.filter(enabled);
    if (s.length) groups.push({ label: 'Suggested', rows: s.map(command => ({ kind: 'command', key: 'cmd:' + command.id, command })) });
    return groups;
  }
  const notes = rankNotes(results, q).slice(0, 8);
  const noteRows: Row[] = notes.map(note => ({ kind: 'note', key: 'note:' + (note.shareId ?? '') + note.id, note }));
  if (options.canCreate) noteRows.push({ kind: 'create', key: 'create', title: q.slice(0, 300) });
  if (noteRows.length) groups.push({ label: 'Notes', rows: noteRows });
  const matched = commands.filter(c => enabled(c) && matchesCommand(c, q)).slice(0, 6);
  if (matched.length) groups.push({ label: 'Commands', rows: matched.map(command => ({ kind: 'command', key: 'cmd:' + command.id, command })) });
  if (options.seeAll) groups.push({ label: 'Search', rows: [{ kind: 'all', key: 'all' }] });
  return groups;
}

export const flatRows = (groups: Group[]): Row[] => groups.flatMap(g => g.rows);

/** Moves the active row, wrapping at both ends. */
export function moveActive(active: number, delta: number, count: number): number {
  if (count <= 0) return -1;
  if (active < 0) return delta > 0 ? 0 : count - 1;
  return (active + delta + count) % count;
}

/** Splits a title into runs, marking the parts that start with a typed word. */
export function titleSegments(title: string, query: string): { text: string; hit: boolean }[] {
  const want = words(query);
  if (!want.length || !title) return [{ text: title, hit: false }];
  const marks = new Array(title.length).fill(false);
  const low = lower(title);
  for (const w of want) {
    let from = 0;
    for (;;) {
      const at = low.indexOf(w, from);
      if (at < 0) break;
      for (let i = at; i < at + w.length && i < marks.length; i++) marks[i] = true;
      from = at + w.length;
    }
  }
  const out: { text: string; hit: boolean }[] = [];
  for (let i = 0; i < title.length; i++) {
    const last = out.at(-1);
    if (last && last.hit === marks[i]) last.text += title[i];
    else out.push({ text: title[i], hit: marks[i] });
  }
  return out;
}

/** The second step of "New from template": the templates, then a link to add the starter set. */
export function templateGroups(items: { id: string; title: string }[], canAddStarters: boolean): Group[] {
  const rows: Row[] = items.map(t => ({ kind: 'template', key: 'tpl:' + t.id, id: t.id, title: t.title }));
  if (canAddStarters) rows.push({ kind: 'starters', key: 'starters' });
  return rows.length ? [{ label: 'Templates', rows }] : [];
}
