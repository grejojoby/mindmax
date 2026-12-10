import { request, validID, validNote } from '../notes/api.ts';
import { requestSession } from '../session.ts';
import { applyChangePage, listRecords, readChangeCursor, type DeviceRecord, type Profile, type RemoteUpdate } from './device-store.ts';
import type { DeferredChange } from './deferred.ts';

// The server cannot continue from this device's cursor (for example it was restored from an
// older backup). resumeCursor is the server's head; adopt it only after refreshing cached notes.
export class ResyncRequired extends Error {
  readonly resumeCursor: string;
  constructor(resumeCursor: string) { super('Synchronization position is no longer valid.'); this.resumeCursor = resumeCursor; }
}
export type RemoteChange = { cursor: string; noteId: string; kind: 'upsert' | 'trash'; revision: number };
export type PullPage = { changes: RemoteChange[]; nextCursor: string; hasMore: boolean };
const cursor = (v: unknown): v is string => typeof v === 'string' && /^[0-9a-f]{32}\.(?:0|[1-9][0-9]{0,18})$/.test(v) && BigInt(v.split('.')[1]) <= 9223372036854775807n;
export function validatePullPage(value: unknown, after: string | null = null): PullPage {
  if (!value || typeof value !== 'object' || Array.isArray(value)) throw new Error('Invalid change feed.');
  const page = value as Record<string, unknown>;
  if (!Array.isArray(page.changes) || page.changes.length > 100 || !cursor(page.nextCursor) || typeof page.hasMore !== 'boolean') throw new Error('Invalid change feed.');
  if (after !== null && !cursor(after)) throw new Error('Invalid stored change cursor.');
  const prefix = (page.nextCursor as string).split('.')[0];
  let previous = after ? BigInt(after.split('.')[1]) : 0n;
  if (after && !after.startsWith(prefix + '.')) throw new Error('Change cursor scope changed.');
  for (const item of page.changes) {
    if (!item || typeof item !== 'object' || Array.isArray(item)) throw new Error('Invalid change feed.');
    const change = item as Record<string, unknown>;
    if (!cursor(change.cursor) || !validID(change.noteId) || !['upsert', 'trash'].includes(change.kind as string) || !Number.isSafeInteger(change.revision) || (change.revision as number) < 1) throw new Error('Invalid change feed.');
    const position = (change.cursor as string).split('.');
    if (position[0] !== prefix || BigInt(position[1]) <= previous) throw new Error('Change feed is out of order.');
    previous = BigInt(position[1]);
  }
  if (page.changes.length && (page.changes.at(-1) as RemoteChange).cursor !== page.nextCursor) throw new Error('Invalid change feed cursor.');
  if (!page.changes.length && page.hasMore) throw new Error('Invalid empty change feed.');
  if (!page.changes.length && (after ? page.nextCursor !== after : !page.nextCursor.endsWith('.0'))) throw new Error('Invalid empty change cursor.');
  return page as PullPage;
}

// Recognize the server's 410 only for a cursor in this device's own scope that moves to a
// well-formed cursor of the same scope; anything else keeps its original failure.
export function resyncFrom(reason: unknown, after: string | null): ResyncRequired | null {
  const failure = reason as { status?: number; data?: { code?: unknown; resumeCursor?: unknown } } | null;
  if (!failure || failure.status !== 410 || failure.data?.code !== 'resync-required') return null;
  const next = failure.data.resumeCursor;
  if (after === null || !cursor(after) || !cursor(next) || next.split('.')[0] !== after.split('.')[0]) return null;
  return new ResyncRequired(next);
}

// The caller must hold the device writer lock. apply must atomically persist
// both effects and the new cursor, or reject without advancing the cursor.
export async function pullChanges(options: {
  profile: Profile;
  after: string | null;
  active: () => boolean;
  apply: (page: PullPage, expectedCursor: string | null) => Promise<void>;
  session?: typeof requestSession;
  get?: typeof request;
}): Promise<'complete' | 'more' | 'stopped' | 'identity'> {
  if (options.after !== null && !cursor(options.after)) throw new Error('Invalid stored change cursor.');
  if (!options.active()) return 'stopped';
  const session = await (options.session ?? requestSession)('/api/v1/session');
  if (!options.active()) return 'stopped';
  if (session.user?.id !== options.profile.user.id || session.workspace?.id !== options.profile.workspace.id) return 'identity';
  const query = new URLSearchParams({ limit: '100' });
  if (options.after !== null) query.set('after', options.after);
  let body: unknown;
  try {
    body = await (options.get ?? request)('/api/v1/sync/changes?' + query, {
      headers: { 'X-Mindmax-User': options.profile.user.id, 'X-Mindmax-Workspace': options.profile.workspace.id },
    });
  } catch (reason) {
    throw resyncFrom(reason, options.after) ?? reason;
  }
  const page = validatePullPage(body, options.after);
  if (!options.active()) return 'stopped';
  await options.apply(page, options.after);
  return page.hasMore ? 'more' : 'complete';
}

// State lookup deliberately resolves both event kinds against the current
// server state. A page may end before a later trash/restore event.
export async function resolveChanges(changes: RemoteChange[], records: DeviceRecord[], selectedId: () => string | null, active: () => boolean, getState: (id: string) => Promise<Record<string, unknown>>): Promise<RemoteUpdate[]> {
  const latest = new Map<string, RemoteChange>();
  for (const change of changes) latest.set(change.noteId, change);
  const updates: RemoteUpdate[] = [];
  for (const change of latest.values()) {
    if (!active()) throw new Error('Synchronization was interrupted.');
    const existing = records.find(record => record.note.id === change.noteId);
    if (selectedId() === change.noteId || !existing || existing.dirty || existing.pending || existing.conflict) { updates.push(change); continue; }
    const state = await getState(change.noteId);
    if (!active()) throw new Error('Synchronization was interrupted.');
    updates.push(resolveCurrentState(change, state));
  }
  return updates;
}
export function resolveCurrentState(change: DeferredChange, state: Record<string, unknown>): RemoteUpdate {
  if (state.kind === 'upsert') {
    if (!validNote(state.note) || state.note.id !== change.noteId || state.note.revision < change.revision) throw new Error('Cannot refresh changed note.');
    return { noteId: change.noteId, kind: 'upsert', revision: state.note.revision, note: state.note, cursor: change.cursor };
  }
  if (state.kind === 'trash') {
    if (state.noteId !== change.noteId || !Number.isSafeInteger(state.revision) || (state.revision as number) < change.revision) throw new Error('Cannot refresh changed note.');
    return { noteId: change.noteId, kind: 'trash', revision: state.revision as number, cursor: change.cursor, ...(state.outside === true ? { outside: true } : {}) };
  }
  throw new Error('Cannot refresh changed note.');
}
export async function fetchDeferredState(profile: Profile, marker: DeferredChange): Promise<RemoteUpdate> {
  const state = await request('/api/v1/sync/state/' + marker.noteId, { headers: { 'X-Mindmax-User': profile.user.id, 'X-Mindmax-Workspace': profile.workspace.id } });
  return resolveCurrentState(marker, state);
}
// Selected and dirty updates are stored as durable markers in the same
// transaction as the checkpoint, so they never stall unrelated pages.
// Reconcile every cached note against the server, then adopt resumeCursor, in one local
// transaction. Dirty, pending, conflicting and selected notes are never overwritten: they get
// a durable marker and keep the existing revision-checked upload/conflict flow. A note the
// server no longer has (404) keeps its local copy untouched. The cursor is the server's head
// captured before these lookups, so anything that changes meanwhile arrives in the feed again.
export async function resyncCachedChanges(profile: Profile, after: string | null, resumeCursor: string, active: () => boolean, selectedId: () => string | null, deps: {
  list?: typeof listRecords; getState?: (id: string) => Promise<Record<string, unknown>>; apply?: typeof applyChangePage;
} = {}): Promise<void> {
  const records = await (deps.list ?? listRecords)(profile.scope);
  const headers = { 'X-Mindmax-User': profile.user.id, 'X-Mindmax-Workspace': profile.workspace.id };
  const getState = deps.getState ?? ((id: string) => request('/api/v1/sync/state/' + id, { headers }));
  // Revision 1 is the floor on purpose: a restored server may hold an OLDER revision than this device, and
  // that must not fail the resync. A newer local copy is kept; saving it later goes through the normal 409 recovery.
  const synthetic: RemoteChange[] = records.map(record => ({ cursor: resumeCursor, noteId: record.note.id, kind: 'upsert', revision: 1 }));
  const updates = await resolveChanges(synthetic, records, selectedId, active, async id => {
    try { return await getState(id); } catch (reason) {
      if ((reason as { status?: number } | null)?.status !== 404) throw reason;
      const local = records.find(record => record.note.id === id);
      return { kind: 'upsert', note: local!.note };
    }
  });
  await (deps.apply ?? applyChangePage)(profile.scope, after, resumeCursor, updates, active, selectedId, { reset: true });
}

export async function pullCachedChanges(profile: Profile, active: () => boolean, selectedId: () => string | null): Promise<{ status: 'complete' | 'changed' | 'more' | 'stopped' | 'identity'; upserts: string[] }> {
  const after = await readChangeCursor(profile.scope);
  let changed = false;
  let upserts: string[] = [];
  let result: Awaited<ReturnType<typeof pullChanges>>;
  try {
    result = await pullChanges({ profile, after, active, apply: async (page, expected) => {
      if (!page.changes.length && expected === page.nextCursor) return;
      const records = await listRecords(profile.scope);
      const updates = await resolveChanges(page.changes, records, selectedId, active, noteID => request('/api/v1/sync/state/' + noteID, { headers: { 'X-Mindmax-User': profile.user.id, 'X-Mindmax-Workspace': profile.workspace.id } }));
      await applyChangePage(profile.scope, expected, page.nextCursor, updates, active, selectedId);
      changed = page.changes.length > 0;
      upserts = page.changes.filter(change => change.kind === 'upsert').map(change => change.noteId);
    }});
  } catch (reason) {
    if (!(reason instanceof ResyncRequired)) throw reason;
    await resyncCachedChanges(profile, after, reason.resumeCursor, active, selectedId);
    return { status: 'more', upserts: [] }; // pull again soon from the adopted cursor
  }
  return { status: result === 'complete' && changed ? 'changed' : result, upserts };
}
