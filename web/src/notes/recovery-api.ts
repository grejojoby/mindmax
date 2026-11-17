import { request, validID, validList, validNote, validSummary, type Note, type Summary } from './api.ts';
export type RecoveryAction = 'restore-version' | 'trash' | 'restore-trash';
export type TrashSummary = Summary & { deletedAt: string };
export type TrashPage = { notes: TrashSummary[]; nextCursor: string | null };
export type RecoveryIntent = Readonly<{ action: RecoveryAction; noteID: string; expectedRevision: number; body: string }>;
const timestamp = (value: unknown): value is string => typeof value === 'string' && /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/.test(value) && Number.isFinite(Date.parse(value));
const positive = (value: unknown): value is number => typeof value === 'number' && Number.isSafeInteger(value) && value > 0;
export function validHistory(value: unknown, id: string): value is { versions: Summary[]; limit: 20 } {
  if (!value || typeof value !== 'object') return false;
  const data = value as Record<string, unknown>;
  if (data.limit !== 20 || !Array.isArray(data.versions) || data.versions.length > 20) return false;
  return data.versions.every((item, i, all) => validSummary(item) && item.id === id && (i === 0 || all[i - 1].revision > item.revision));
}
export function validTrash(value: unknown, cursor?: string): value is TrashPage {
  if (!validList(value)) return false;
  return value.notes.every(item => timestamp((item as TrashSummary).deletedAt) && (!cursor || item.id > cursor));
}
export async function historyList(id: string) {
  if (!validID(id)) throw new Error('Invalid note ID');
  const data = await request(`/api/v1/recovery/${id}/history`);
  if (!validHistory(data, id)) throw new Error('Invalid history response');
  return data.versions;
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
export function prepareRecovery(action: RecoveryAction, note: Summary, revision?: number): RecoveryIntent {
  if (!validSummary(note) || !['restore-version', 'trash', 'restore-trash'].includes(action) || (action === 'restore-version' && (!positive(revision) || revision >= note.revision))) throw new Error('Invalid recovery request');
  const payload = { mutationId: crypto.randomUUID(), expectedRevision: note.revision, ...(action === 'restore-version' ? { revision } : {}) };
  return Object.freeze({ action, noteID: note.id, expectedRevision: note.revision, body: JSON.stringify(payload) });
}
export async function sendRecovery(intent: RecoveryIntent): Promise<Note> {
  const data = await request(`/api/v1/recovery/${intent.noteID}/${intent.action}`, { method: 'POST', headers: { 'Content-Type': 'application/json' }, body: intent.body });
  if (!validNote(data.note) || data.note.id !== intent.noteID || data.note.revision !== intent.expectedRevision + 1 || (intent.action === 'trash' && !timestamp(data.deletedAt))) throw new Error('Invalid recovery acknowledgement');
  return data.note;
}
