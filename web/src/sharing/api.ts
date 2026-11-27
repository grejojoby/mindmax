// Clients for sharing (read-only, or editable by a named person: L3) (/api/v1/shares, /api/v1/shared, /api/v1/links) and people
// (/api/v1/people, /api/v1/password). See docs/sharing-contract.md.
import type { JSONContent } from '@tiptap/core';
import { schemaVersionFor } from '../notes/schema-version.ts';

export type Share = { id: string; noteId: string; noteTitle: string; kind: 'person' | 'link' | 'project'; recipientId?: string; recipientName?: string; recipientEmail?: string; ownerName?: string; includeChildren: boolean; canEdit?: boolean; createdAt: string; projectId?: string; projectName?: string };
/** Who can read a note through its project's grants (P7.4). */
export type Inherited = { projectId: string; projectName: string; people: string[] };
export type SharedProject = { projectId: string; name: string; ownerName: string; notes: Item[]; truncated: boolean };
export type Item = { id: string; title: string; files?: number };
export type SharedFile = { id: string; name: string; mediaType: string; size: number };
export type SharedNote = { id: string; title: string; schemaVersion: number; updatedAt: string; content: JSONContent; children: Item[]; files: SharedFile[]; rootId: string; parentId?: string; revision?: number; canEdit?: boolean };
/** A saved shared note as the save endpoint returns it. */
export type SavedNote = { id: string; title: string; revision: number; updatedAt: string; schemaVersion: number; content: JSONContent };
export type SharedSave = { mutationId: string; expectedRevision: number; title: string; schemaVersion: number; content: JSONContent };
export type Person = { id: string; name: string; email: string; admin: boolean; mustChangePassword: boolean; disabledAt: string | null; createdAt: string };
export type Contact = { id: string; name: string; email: string };

export const LINK_HEADER = 'X-Mindmax-Share';

export class ShareError extends Error {
  status: number; code: string; note?: SavedNote;
  constructor(message: string, status: number, code = '', note?: SavedNote) { super(message); this.status = status; this.code = code; this.note = note; }
}
const object = (v: unknown): v is Record<string, unknown> => !!v && typeof v === 'object' && !Array.isArray(v);

async function call(path: string, init: RequestInit = {}, fetcher: typeof fetch = fetch): Promise<Record<string, unknown>> {
  let response: Response;
  try {
    response = await fetcher(path, { ...init, credentials: 'same-origin', cache: 'no-store', headers: { Accept: 'application/json', ...(init.method && init.method !== 'GET' ? { 'Content-Type': 'application/json', 'X-Mindmax-Request': '1' } : {}), ...(init.headers as Record<string, string> | undefined) } });
  } catch { throw new ShareError('This needs a connection. Try again when you are online.', 0, 'offline'); }
  const body: unknown = await response.json().catch(() => null);
  if (!response.ok) {
    const b = object(body) ? body : {};
    throw new ShareError(typeof b.error === 'string' ? b.error : 'Something went wrong. Please try again.', response.status, typeof b.code === 'string' ? b.code : '', object(b.note) ? b.note as SavedNote : undefined);
  }
  if (!object(body)) throw new ShareError('Could not read the server response.', 0, 'bad_response');
  return body;
}
const post = (body: unknown) => ({ method: 'POST', body: JSON.stringify(body) });

export function sharesApi(fetcher: typeof fetch = fetch) {
  return {
    preview: async (noteId: string, includeChildren: boolean) => (await call(`/api/v1/shares/preview?noteId=${noteId}&includeChildren=${includeChildren}`, {}, fetcher)) as { notes: Item[]; truncated: boolean },
    list: async (noteId: string) => (await call(`/api/v1/shares?noteId=${noteId}`, {}, fetcher)).shares as Share[],
    listWithProject: async (noteId: string) => { const b = await call(`/api/v1/shares?noteId=${noteId}`, {}, fetcher); return { shares: b.shares as Share[], project: (b.project ?? null) as Inherited | null }; },
    sharedProject: async (shareId: string) => (await call(`/api/v1/shared/${shareId}/project`, {}, fetcher)) as unknown as SharedProject,
    shareWith: async (noteId: string, recipientId: string, includeChildren: boolean, canEdit = false) => (await call('/api/v1/shares', post({ noteId, recipientId, includeChildren, canEdit }), fetcher)).share as Share,
    /** Saves an editable shared note (L3). A 409 ShareError carries the server's copy in `note`. */
    save: async (shareId: string, noteId: string, body: SharedSave) => (await call(`/api/v1/shared/${shareId}/notes/${noteId}`, post(body), fetcher)).note as SavedNote,
    createLink: async (noteId: string, includeChildren: boolean) => { const b = await call('/api/v1/shares', post({ noteId, link: true, includeChildren }), fetcher); return { share: b.share as Share, token: b.linkToken as string }; },
    revoke: async (id: string) => { await call(`/api/v1/shares/${id}`, { method: 'DELETE' }, fetcher); },
    sharedWithMe: async () => (await call('/api/v1/shared', {}, fetcher)).shares as Share[],
    read: async (shareId: string, noteId: string) => { const b = await call(`/api/v1/shared/${shareId}/notes/${noteId}`, {}, fetcher); return { note: b.note as SharedNote, ownerName: b.ownerName as string }; },
    fileURL: (shareId: string, fileId: string) => `/api/v1/shared/${shareId}/files/${fileId}`,
    directory: async () => (await call('/api/v1/people/directory', {}, fetcher)).people as Contact[],
  };
}
export type SharesApi = ReturnType<typeof sharesApi>;

/** A secret link's reader. The secret travels in a header, never in a URL the server logs. */
export function linkApi(token: string, fetcher: typeof fetch = fetch) {
  const headers = { [LINK_HEADER]: token };
  return {
    info: async () => (await call('/api/v1/links/share', { headers }, fetcher)) as { rootId: string; title: string; ownerName: string; includeChildren: boolean },
    read: async (noteId: string) => { const b = await call(`/api/v1/links/notes/${noteId}`, { headers }, fetcher); return { note: b.note as SharedNote, ownerName: b.ownerName as string }; },
    file: async (fileId: string): Promise<Blob> => {
      const r = await fetcher(`/api/v1/links/files/${fileId}`, { headers, cache: 'no-store', credentials: 'omit' });
      if (!r.ok) throw new ShareError('This file is not available.', r.status);
      return r.blob();
    },
  };
}

export function peopleApi(fetcher: typeof fetch = fetch) {
  return {
    list: async () => (await call('/api/v1/people', {}, fetcher)).people as Person[],
    add: async (name: string, email: string) => { const b = await call('/api/v1/people', post({ name, email }), fetcher); return { person: b.person as Person, oneTimePassword: b.oneTimePassword as string }; },
    reset: async (id: string) => (await call(`/api/v1/people/${encodeURIComponent(id)}/reset`, post({}), fetcher)).oneTimePassword as string,
    remove: async (id: string) => { await call(`/api/v1/people/${encodeURIComponent(id)}/remove`, post({}), fetcher); },
    changePassword: async (currentPassword: string, newPassword: string) => { await call('/api/v1/password', post({ currentPassword, newPassword }), fetcher); },
  };
}

/** The link token from a page address like https://host/#share=<token>, or null. */
export function shareToken(hash: string): string | null {
  const m = /^#share=([A-Za-z0-9_-]{43})$/.exec(hash);
  return m ? m[1] : null;
}
export const shareURL = (origin: string, token: string) => `${origin}/#share=${token}`;

/** The next save of a shared note: its identifier stays the same until the server answers, so a lost answer is
 * replayed exactly (docs/sharing-contract.md#edit-shares-l3-stage-1). */
export function nextSave(pending: SharedSave | null, revision: number, title: string, content: JSONContent, newId: () => string = () => crypto.randomUUID()): SharedSave {
  const same = pending && pending.expectedRevision === revision && pending.title === title && JSON.stringify(pending.content) === JSON.stringify(content);
  return same ? pending : { mutationId: newId(), expectedRevision: revision, title, schemaVersion: schemaVersionFor(content), content };
}
