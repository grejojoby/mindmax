import { request, validNote, type Note, type Payload } from '../notes/api.ts';
import { requestSession, type Session } from '../session.ts';
import * as device from './device-store.ts';
import type { DeviceRecord, Profile } from './device-store.ts';

export type SyncOutcome = { id: string; status: 'saved' | 'conflict' | 'missing' | 'rejected' | 'retry' };
type SyncStorage = {
  list(scope: string): Promise<DeviceRecord[]>;
  prepare(scope: string, id: string): Promise<{ record: DeviceRecord; payload: Payload } | null>;
  acknowledge(scope: string, id: string, payload: Payload, saved: Note): Promise<DeviceRecord>;
  conflict(scope: string, id: string, payload: Payload, saved: Note): Promise<DeviceRecord>;
};
type SyncOptions = {
  profile: Profile;
  // The caller holds the writer lock and must stop the pass before releasing it.
  active: () => boolean;
  selectedId?: () => string | null;
  excludeId?: (id: string) => boolean;
  maxItems?: number;
  storage?: SyncStorage;
  session?: () => Promise<Pick<Session, 'user' | 'workspace'>>;
  send?: (path: string, init: RequestInit) => Promise<Record<string, unknown>>;
};
export type SyncResult = { status: 'complete' | 'more' | 'stopped' | 'identity' | 'retry'; outcomes: SyncOutcome[] };

// A single finite pass. The caller schedules retries with backoff and must not
// run multiple passes or foreground saves concurrently under the writer lock.
export async function syncDeviceNotes(options: SyncOptions): Promise<SyncResult> {
  const { profile, active } = options;
  const storage: SyncStorage = options.storage ?? {
    list: device.listRecords,
    prepare: device.prepareRecordSave,
    acknowledge: device.acknowledgeRecordSave,
    conflict: device.conflictRecordSave,
  };
  const session = options.session ?? (() => requestSession('/api/v1/session'));
  const send = options.send ?? request;
  const outcomes: SyncOutcome[] = [];
  const limit = Number.isSafeInteger(options.maxItems) && options.maxItems! > 0 ? Math.min(options.maxItems!, 5) : 5;
  if (!active()) return { status: 'stopped', outcomes };
  try {
    const state = await session();
    if (!active()) return { status: 'stopped', outcomes };
    if (!state.user || !state.workspace || state.user.id !== profile.user.id || state.workspace.id !== profile.workspace.id) return { status: 'identity', outcomes };
    const records = await storage.list(profile.scope);
    for (const record of records) {
      if (!active()) return { status: 'stopped', outcomes };
      if ((!record.dirty && !record.pending) || record.conflict) continue;
      const id = record.note.id;
      if (options.selectedId?.() === id || options.excludeId?.(id)) continue;
      if (outcomes.length >= limit) return { status: 'more', outcomes };
      const prepared = await storage.prepare(profile.scope, id);
      if (!prepared) continue;
      if (!active()) return { status: 'stopped', outcomes };
      if (options.selectedId?.() === id || options.excludeId?.(id)) continue;
      const payload = prepared.payload;
      try {
        const result = await send('/api/v1/notes/' + id, {
          method: 'PUT', headers: { 'Content-Type': 'application/json', 'X-Mindmax-User': profile.user.id, 'X-Mindmax-Workspace': profile.workspace.id },
          body: JSON.stringify(payload),
        });
        const saved = result.note;
        if (!validNote(saved) || saved.id !== id || saved.revision !== payload.expectedRevision + 1) throw new Error('Invalid save acknowledgement.');
        await storage.acknowledge(profile.scope, id, payload, saved);
        outcomes.push({ id, status: 'saved' });
      } catch (reason: unknown) {
        const error = reason as { status?: number; data?: { note?: unknown } };
        if (error.status === 409 && validNote(error.data?.note) && error.data.note.id === id) {
          await storage.conflict(profile.scope, id, payload, error.data.note);
          outcomes.push({ id, status: 'conflict' });
          continue;
        }
        if (error.status === 404) { outcomes.push({ id, status: 'missing' }); continue; }
        if (error.status === 400 || error.status === 413 || error.status === 422) { outcomes.push({ id, status: 'rejected' }); continue; }
        outcomes.push({ id, status: 'retry' });
        return { status: error.status === 401 || error.status === 403 ? 'identity' : 'retry', outcomes };
      }
    }
    return { status: 'complete', outcomes };
  } catch (reason: unknown) {
    const status = (reason as { status?: number } | null)?.status;
    return { status: status === 401 || status === 403 ? 'identity' : 'retry', outcomes };
  }
}
