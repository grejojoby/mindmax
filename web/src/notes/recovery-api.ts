import type { BlockRestore } from './history-diff.ts';
import { formatBytes } from '../meetings/format.ts';
import { request, validID, validList, validNote, validSummary, type Note, type Summary } from './api.ts';
export type RecoveryAction = 'restore-version' | 'trash' | 'restore-trash';
/** subNotes: sub-notes that went to the trash with it (absent from older servers). */
export type TrashSummary = Summary & { deletedAt: string; subNotes?: number };
export type TrashPage = { notes: TrashSummary[]; nextCursor: string | null };
export type RecoveryIntent = Readonly<{ action: RecoveryAction; noteID: string; expectedRevision: number; body: string }>;
const timestamp = (value: unknown): value is string => typeof value === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(value) && Number.isFinite(Date.parse(value));
const positive = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value > 0;
export type VersionSummary = Summary & { source?: 'outside' };
export type HistoryPage = { versions: VersionSummary[]; limit: 20; nextCursor?: number };
export function validHistory(value: unknown, id: string, before?: number): value is HistoryPage {
  if (!value || typeof value !== 'object') return false;
  const data = value as Record<string, unknown>;
  if (data.limit !== 20 || !Array.isArray(data.versions) || data.versions.length > 20) return false;
  return data.versions.every((item, i, all) => validSummary(item) && item.id === id &&
    ((item as VersionSummary).source === undefined || (item as VersionSummary).source === 'outside') && (!before || item.revision < before) &&
    (i === 0 || all[i - 1].revision > item.revision)) &&
    (data.nextCursor === undefined || (data.versions.length === 20 && data.nextCursor === data.versions.at(-1).revision));
}
export function validTrash(value: unknown, cursor?: string): value is TrashPage {
  if (!validList(value)) return false;
  return value.notes.every(item => timestamp((item as TrashSummary).deletedAt) && (!cursor || item.id > cursor));
}
export async function historyList(id: string, before?: number): Promise<HistoryPage> {
  if (!validID(id) || (before !== undefined && !positive(before))) throw new Error('Invalid history request');
  const data = await request(`/api/v1/recovery/${id}/history` + (before ? `?before=${before}` : ''));
  if (!validHistory(data, id, before)) throw new Error('Invalid history response');
  return data;
}
export async function historyPreview(id: string, revision: number) {
  if (!validID(id) || !positive(revision)) throw new Error('Invalid version');
  const data = await request(`/api/v1/recovery/${id}/history/${revision}`);
  if (!validNote(data.note) || data.note.id !== id || data.note.revision !== revision) throw new Error('Invalid version response');
  return data.note;
}
export async function trashPage(cursor?: string) {
  if (cursor && !validID(cursor)) throw new Error('Invalid trash cursor');
  const data = await request('/api/v1/recovery/trash' + (cursor ? '?cursor=' + cursor : ''));
  if (!validTrash(data, cursor)) throw new Error('Invalid trash response');
  return data;
}
export function prepareRecovery(action: RecoveryAction, note: Summary, revision?: number, block?: BlockRestore): RecoveryIntent {
  if (!validSummary(note) || !['restore-version', 'trash', 'restore-trash'].includes(action) || (action === 'restore-version' && (!positive(revision) || revision >= note.revision))) throw new Error('Invalid recovery request');
  const payload = { mutationId: crypto.randomUUID(), expectedRevision: note.revision, ...(action === 'restore-version' ? { revision, ...(block ? { block } : {}) } : {}) };
  return Object.freeze({ action, noteID: note.id, expectedRevision: note.revision, body: JSON.stringify(payload) });
}
export async function sendRecovery(intent: RecoveryIntent): Promise<Note> {
  const data = await request(`/api/v1/recovery/${intent.noteID}/${intent.action}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: intent.body });
  if (!validNote(data.note) || data.note.id !== intent.noteID || data.note.revision !== intent.expectedRevision + 1 || (intent.action === 'trash' && !timestamp(data.deletedAt))) throw new Error('Invalid recovery acknowledgement');
  return data.note;
}

// Permanent deletion (R1.1). Previews carry counts only, never note content.
export type PurgePreview = { versions: number; files: number; fileBytes: number; meetings: number; audioBytes: number; shares: number };
const count = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value >= 0;
export function validPurgePreview(value: unknown): value is PurgePreview {
  if (!value || typeof value !== 'object') return false;
  const p = value as Record<string, unknown>;
  return ['versions', 'files', 'fileBytes', 'meetings', 'audioBytes', 'shares'].every(key => count(p[key]));
}
export async function notePurgePreview(id: string): Promise<{ note: TrashSummary; preview: PurgePreview; notes: number }> {
  if (!validID(id)) throw new Error('Invalid note ID');
  const data = await request(`/api/v1/recovery/${id}/purge-preview`);
  const note = data.note as TrashSummary;
  if (!validSummary(note) || note.id !== id || !timestamp(note.deletedAt) || !validPurgePreview(data.preview)) throw new Error('Invalid preview response');
  return { note, preview: data.preview, notes: count(data.notes) && data.notes > 0 ? data.notes : 1 };
}
export async function trashPurgePreview(): Promise<{ notes: number; preview: PurgePreview; asOf: string | null }> {
  const data = await request('/api/v1/recovery/trash/purge-preview');
  const asOf = data.asOf as unknown;
  if (!count(data.notes) || !validPurgePreview(data.preview) || (asOf !== null && !timestamp(asOf)) || (data.notes > 0) !== (asOf !== null)) throw new Error('Invalid preview response');
  return { notes: data.notes, preview: data.preview, asOf: asOf as string | null };
}
// One request's immutable intent: an unknown outcome retries the exact same body.
export type PurgeIntent = Readonly<{ kind: 'purge'; noteID: string; body: string } | { kind: 'empty'; asOf: string; body: string }>;
export type PurgeResult = { deleted: number; freedBytes: number; remaining: boolean };
export function preparePurge(note: Summary): PurgeIntent {
  if (!validSummary(note)) throw new Error('Invalid recovery request');
  return Object.freeze({ kind: 'purge', noteID: note.id, body: JSON.stringify({ mutationId: crypto.randomUUID(), expectedRevision: note.revision }) });
}
export function prepareEmpty(asOf: string): PurgeIntent {
  if (!timestamp(asOf)) throw new Error('Invalid recovery request');
  return Object.freeze({ kind: 'empty', asOf, body: JSON.stringify({ mutationId: crypto.randomUUID(), asOf }) });
}
export async function sendPurge(intent: PurgeIntent): Promise<PurgeResult> {
  const path = intent.kind === 'purge' ? `/api/v1/recovery/${intent.noteID}/purge` : '/api/v1/recovery/trash/empty';
  const data = await request(path, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: intent.body });
  if (intent.kind === 'purge') {
    if (data.noteId !== intent.noteID || !count(data.freedBytes)) throw new Error('Invalid recovery acknowledgement');
    return { deleted: 1, freedBytes: data.freedBytes, remaining: false };
  }
  if (!count(data.deleted) || !count(data.freedBytes) || typeof data.remaining !== 'boolean') throw new Error('Invalid recovery acknowledgement');
  return { deleted: data.deleted, freedBytes: data.freedBytes, remaining: data.remaining };
}

export const plural = (n: number, one: string, many = one + 's') => `${n} ${n === 1 ? one : many}`;
// What deleting forever removes, as the confirmation lists it (storyboard step 2/4).
export function purgeFacts(p: PurgePreview, notes?: number, subNotes = 0): string[] {
  const facts = [notes !== undefined ? `${plural(notes, 'note')} and their kept versions`
    : subNotes ? `The note, its ${plural(subNotes, 'sub-note')} and their kept versions`
    : p.versions ? `The note and its ${plural(p.versions, 'kept version')}` : 'The note'];
  if (p.files) facts.push(`${plural(p.files, 'file')} (${formatBytes(p.fileBytes)}); this frees that much storage`);
  if (p.meetings) facts.push(`${plural(p.meetings, 'meeting')}: audio, transcript and minutes data. Minutes notes stay.`);
  if (p.shares) facts.push(notes === undefined ? `Shared with ${plural(p.shares, 'person or link', 'people or links')}, who lose access` : `${plural(p.shares, 'share')} with people or links, who lose access`);
  return facts;
}
