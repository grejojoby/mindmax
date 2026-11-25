import type { ImportStatus } from './api.ts';
import { LIMITS } from './api.ts';

export const mib = (bytes: number) => `${(bytes / 1048576).toFixed(bytes < 10485760 ? 1 : 0)} MiB`;

/** Client-side check of the chosen file; the server still verifies everything. */
export function checkChoice(name: string, size: number): string {
  if (!/\.zip$/i.test(name)) return 'Choose a .zip file. Zip the folder that holds your Markdown files first.';
  if (size <= 0) return 'That file is empty.';
  if (size > LIMITS.maxBytes) return `That zip is ${mib(size)}. The limit is ${mib(LIMITS.maxBytes)}.`;
  return '';
}

/** One plain sentence for the live status region. */
export function progressText(s: ImportStatus): string {
  if (s.state !== 'running') return '';
  if (s.queued && s.total === 0 && s.created === 0) return 'Waiting for another import to finish.';
  if (s.total === 0) return 'Checking the zip…';
  if (s.created < s.total) return `Creating notes ${s.created} of ${s.total}`;
  return `Filling in notes ${s.converted} of ${s.total}`;
}

export function summaryText(s: ImportStatus): string {
  const r = s.report;
  if (!r) return 'Import finished.';
  const review = Object.values(r.counts).reduce((a, b) => a + b, 0);
  const notes = `${r.notes} ${r.notes === 1 ? 'note' : 'notes'}`;
  return `Imported ${notes} · ${review === 0 ? 'nothing needs review' : `${review} ${review === 1 ? 'item needs' : 'items need'} review`}`;
}

export const stateLabel = (s: ImportStatus): string =>
  s.state === 'done' ? 'Done' : s.state === 'failed' ? 'Stopped' : s.state === 'rolled-back' ? 'Undone' : s.queued && s.total === 0 ? 'Waiting' : 'Importing';

/** Messages for server codes whose text the person needs in their own words. */
export function failureText(code: string, message: string): string {
  switch (code) {
    case 'upload_missing': return 'The uploaded zip was removed. Undo this import, or import the zip again as a new import.';
    case 'busy': return message;
    case 'interrupted': return 'Upload interrupted. Try again; it will not create a duplicate.';
    default: return message;
  }
}

export const UNDO_CONFIRM = (count: number) =>
  `Move ${count} ${count === 1 ? 'note' : 'notes'} from this import to Trash? Notes you created yourself are not touched. Notes you added under imported notes move to the top level. You can restore them from Trash.`;
