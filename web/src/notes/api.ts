import { type JSONContent } from "@tiptap/core";
import { isSchemaVersion, schemaVersionFor, type SchemaVersion } from "./schema-version.ts";
export type Note = {
  id: string;
  title: string;
  revision: number;
  updatedAt: string;
  schemaVersion: SchemaVersion;
  content: JSONContent;
  readOnly?: boolean;
  fileConflictDraft?: string;
  changedOnDisk?: boolean;
  diskConflict?: 'copy' | 'merge';
};
export type Summary = Pick<Note, "id" | "title" | "revision" | "updatedAt">;
export type Payload = {
  mutationId: string;
  expectedRevision: number;
  title: string;
  schemaVersion: SchemaVersion;
  content: JSONContent;
  projectId?: string;
};
export const validID = (value: unknown): value is string => typeof value === "string" && /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i.test(value);
export function validSummary(value: unknown): value is Summary {
  if (!value || typeof value !== "object") return false;
  const n = value as Record<string, unknown>;
  return validID(n.id) && typeof n.title === "string" && Array.from(n.title).length <= 300 && typeof n.revision === "number" && Number.isSafeInteger(n.revision) && n.revision > 0 && typeof n.updatedAt === "string" && Number.isFinite(Date.parse(n.updatedAt));
}
export function validNote(value: unknown): value is Note {
  if (!validSummary(value)) return false;
  const n = value as unknown as Record<string, unknown>;
  const content = n.content as Record<string, unknown> | null;
  return isSchemaVersion(n.schemaVersion) && !!content && content.type === "doc" && Array.isArray(content.content) && n.schemaVersion === schemaVersionFor(content as never);
}
export function validList(value: unknown): value is {notes: Summary[]; nextCursor: string | null} {
  if (!value || typeof value !== "object") return false;
  const data = value as Record<string, unknown>;
  if (!Array.isArray(data.notes) || data.notes.length > 50 || !data.notes.every(validSummary)) return false;
  const ids = data.notes.map(n => n.id);
  if (new Set(ids).size !== ids.length || ids.some((id, i) => i > 0 && ids[i-1] >= id)) return false;
  return data.nextCursor === null || (validID(data.nextCursor) && ids.length > 0 && data.nextCursor === ids[ids.length - 1]);
}
let unsavedNotes: (() => string[]) | undefined;
export function trackUnsavedNotes(read: () => string[]) {
  unsavedNotes = read;
  return () => { if (unsavedNotes === read) unsavedNotes = undefined; };
}

export async function request(path: string, init?: RequestInit) {
  let headers = init?.headers;
  if (init?.method && init.method !== 'GET' && /^\/api\/v1\/(notes|navigation|projects|recovery)(?:\/|$)/.test(path)) {
    const ids = unsavedNotes?.().filter(validID).slice(0, 64);
    if (ids?.length) {
      headers = new Headers(headers);
      headers.set('X-Mindmax-Unsaved-Notes', ids.join(','));
    }
  }
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), 10000);
  try {
    const res = await fetch(path, {
      ...init,
      headers,
      credentials: "same-origin",
      signal: controller.signal,
    });
    const invalidResponse = (message: string) => res.status === 200 ? new Error(message) : Object.assign(new Error('Request failed'), { status: res.status, data: {} });
    const reader = res.body?.getReader();
    let bytes = 0;
    const chunks: Uint8Array[] = [];
    if (reader) {
      while (true) {
        const part = await reader.read();
        if (part.done) break;
        bytes += part.value.byteLength;
        // Accepted 1 MiB JSON can expand up to sixfold when the server safely
        // escapes HTML characters in note text and link attributes.
        if (bytes > (32 << 20)) {
          await reader.cancel();
          throw invalidResponse("Response too large");
        }
        chunks.push(part.value);
      }
    }
    const text = new TextDecoder().decode(
      new Blob(chunks).size
        ? await new Blob(chunks).arrayBuffer()
        : new ArrayBuffer(0),
    );
    let data: unknown;
    try {
      data = JSON.parse(text);
    } catch {
      throw invalidResponse("Invalid server response");
    }
    if (!data || typeof data !== "object" || Array.isArray(data)) throw invalidResponse("Invalid server response");
    const body = data as Record<string, unknown>;
    if (res.status !== 200)
      throw Object.assign(new Error(typeof body.error === "string" ? body.error : "Request failed"), {
        status: res.status,
        data: body,
      });
    return body;
  } finally {
    clearTimeout(timer);
  }
}
