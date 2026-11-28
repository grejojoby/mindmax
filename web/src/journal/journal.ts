// Daily journal (docs/design/ui-refresh-storyboard.md, frame 5). Pure helpers, unit-tested.
//
// Each day's note, and the Journal note that holds them, has an ID derived from the account,
// workspace and date. Two devices that start the same day therefore write the same note: the
// second first-save meets the existing note (409 with the note) instead of making a duplicate.
const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'];
const DAYS = ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'];

/** A local calendar day as YYYY-MM-DD. */
export function dayKey(date: Date): string {
  const p = (n: number) => String(n).padStart(2, '0');
  return `${date.getFullYear()}-${p(date.getMonth() + 1)}-${p(date.getDate())}`;
}
export function fromKey(key: string): Date | null {
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(key);
  if (!m) return null;
  const d = new Date(Number(m[1]), Number(m[2]) - 1, Number(m[3]));
  return dayKey(d) === key ? d : null;
}
/** "27 November 2026": the day note's title, the same on every device whatever its language. */
export function journalTitle(key: string): string {
  const d = fromKey(key);
  return d ? `${d.getDate()} ${MONTHS[d.getMonth()]} ${d.getFullYear()}` : key;
}
/** The day a journal title names, or null for any other title. */
export function titleDay(title: string): string | null {
  const m = /^(\d{1,2}) ([A-Z][a-z]+) (\d{4})$/.exec(title.trim());
  if (!m) return null;
  const month = MONTHS.indexOf(m[2]);
  if (month < 0) return null;
  const d = new Date(Number(m[3]), month, Number(m[1]));
  return d.getDate() === Number(m[1]) ? dayKey(d) : null;
}
/** Monday-to-Sunday days of the week holding `key`, with short labels. */
export function weekOf(key: string): { key: string; label: string; date: number }[] {
  const d = fromKey(key) ?? new Date();
  const monday = new Date(d.getFullYear(), d.getMonth(), d.getDate() - ((d.getDay() + 6) % 7));
  return DAYS.map((label, i) => {
    const day = new Date(monday.getFullYear(), monday.getMonth(), monday.getDate() + i);
    return { key: dayKey(day), label, date: day.getDate() };
  });
}
export function shiftWeek(key: string, weeks: number): string {
  const d = fromKey(key) ?? new Date();
  return dayKey(new Date(d.getFullYear(), d.getMonth(), d.getDate() + 7 * weeks));
}

/** A UUID (version 4 layout) from SHA-256 of the parts. Stable across devices. */
export async function derivedId(...parts: string[]): Promise<string> {
  const bytes = new Uint8Array(await crypto.subtle.digest('SHA-256', new TextEncoder().encode(['mindmax-journal-v1', ...parts].join('\u0000')))).slice(0, 16);
  bytes[6] = (bytes[6] & 0x0f) | 0x40;
  bytes[8] = (bytes[8] & 0x3f) | 0x80;
  const hex = [...bytes].map(b => b.toString(16).padStart(2, '0')).join('');
  return `${hex.slice(0, 8)}-${hex.slice(8, 12)}-${hex.slice(12, 16)}-${hex.slice(16, 20)}-${hex.slice(20)}`;
}
export const journalId = (userId: string, workspaceId: string) => derivedId(userId, workspaceId, 'journal');
export const dayId = (userId: string, workspaceId: string, key: string) => derivedId(userId, workspaceId, 'day', key);
