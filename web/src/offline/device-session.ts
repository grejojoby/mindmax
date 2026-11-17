import { requestSession, SessionError, type Session } from '../session.ts';
import * as device from './device-store.ts';

export class DeviceIdentityChangedError extends Error {
  constructor() {
    super('Your account changed. Your open draft is kept here for download. Verify the matching account before using server actions.');
    this.name = 'DeviceIdentityChangedError';
  }
}

export function canOfferOffline(error: unknown): boolean {
  return !(error instanceof SessionError && error.status !== undefined && error.status >= 400 && error.status < 500);
}
export async function verifyDeviceSession(state: Session, storage: Pick<typeof device, 'verifyProfile' | 'lockLastProfile'> = device) {
  if (!state.user || !state.workspace) { await storage.lockLastProfile(); return null; }
  return storage.verifyProfile(state.user.id, state.workspace.id);
}
export async function enableForSession(userID: string, workspaceID: string,
  read: () => Promise<Session> = () => requestSession('/api/v1/session'),
  storage: Pick<typeof device, 'enableProfile' | 'lockLastProfile'> = device) {
  const state = await read();
  if (!state.user || !state.workspace || state.user.id !== userID || state.workspace.id !== workspaceID) {
    await storage.lockLastProfile();
    throw new DeviceIdentityChangedError();
  }
  return storage.enableProfile(state.user, state.workspace);
}
export async function clearForSignOut(userID: string, workspaceID: string,
  storage: Pick<typeof device, 'profileFor' | 'listRecords' | 'clearProfile'> = device): Promise<void> {
  const profile = await storage.profileFor(userID, workspaceID);
  if (!profile) return;
  const records = await storage.listRecords(profile.scope);
  if (records.some(record => record.dirty || record.pending || record.conflict)) {
    throw new Error('Save your unsent device notes, or export them and explicitly clear device copies before signing out.');
  }
  await storage.clearProfile(profile.scope);
}
