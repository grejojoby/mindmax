import type { JSONContent } from '@tiptap/core';

export type NoteDraft = {
  id: string;
  title: string;
  revision: number;
  updatedAt: string;
  schemaVersion: 1;
  content: JSONContent;
};

export type SavePayload = {
  mutationId: string;
  expectedRevision: number;
  title: string;
  schemaVersion: 1;
  content: JSONContent;
};

// Keep one immutable intent until its acknowledgement arrives. A timeout must
// retry this same payload even when the user continued typing in the meantime.
export function prepareSave(note: NoteDraft, pending: SavePayload | null, makeID = () => crypto.randomUUID()): SavePayload {
  return pending ?? {
    mutationId: makeID(),
    expectedRevision: note.revision,
    title: note.title,
    schemaVersion: 1,
    content: structuredClone(note.content),
  };
}

export function acknowledgeSave(current: NoteDraft, payload: SavePayload, saved: NoteDraft): { note: NoteDraft; dirty: boolean } {
  if (saved.id !== current.id || saved.revision !== payload.expectedRevision + 1) {
    throw new Error('The server acknowledgement did not match this save. Retry or download a copy.');
  }
  const dirty = current.title !== payload.title || JSON.stringify(current.content) !== JSON.stringify(payload.content);
  return {
    note: { ...current, revision: saved.revision, updatedAt: saved.updatedAt },
    dirty,
  };
}

// These API failures happen before a write. A corrected document must get a new
// intent instead of being trapped retrying the rejected snapshot indefinitely.
// A connection failure or 5xx can follow a commit, so preserve those receipts.
export function retainSaveIntent(status: unknown): boolean {
  return ![400, 404, 413, 422].includes(status as number);
}
