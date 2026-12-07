import { request, validID, validSummary, type Summary } from "./api.ts";
import type { DeviceRecord } from '../offline/device-store';
import type { DeferredChange } from '../offline/deferred';
export function retainedDraftIds(missing: ReadonlySet<string>, markers: DeferredChange[], records: DeviceRecord[]): Set<string> {
  const ids = new Set(missing);
  const unsent = new Set(records.filter(record => record.dirty || record.pending || record.conflict).map(record => record.note.id));
  for (const marker of markers) {
    if (marker.kind === 'trash' && unsent.has(marker.noteId)) ids.add(marker.noteId);
  }
  return ids;
}
export function showLocalRecord(record: DeviceRecord, localOnly: boolean, retainedIds: ReadonlySet<string>): boolean {
  return localOnly || record.note.revision === 0 || retainedIds.has(record.note.id);
}
export type NavigationItem = Summary & {
  parentId: string | null;
  favorite: boolean;
  projectId?: string | null;
  /** The note's emoji (UI refresh 7), or null. */
  icon?: string | null;
  /** True for the member's Templates note (D4); its direct children are the note templates. */
  templates?: boolean;
  /** List views only (UI refresh 4); undefined means unknown, so a disclosure is still offered. */
  hasChildren?: boolean;
};
/** The disclosure shows only for notes that have (or may have) sub-notes. */
export const showDisclosure = (item: Pick<NavigationItem, "hasChildren">) => item.hasChildren !== false;
/** Sidebar sections the person collapsed, remembered on this device. */
export function readCollapsed(storage: Pick<Storage, "getItem"> | undefined, key: string): Set<string> {
  try {
    const value: unknown = JSON.parse(storage?.getItem(key) ?? "[]");
    return new Set(Array.isArray(value) ? value.filter((v): v is string => typeof v === "string").slice(0, 20) : []);
  } catch { return new Set(); }
}
/** A long path keeps its first and last parent and collapses the middle to "…". */
export function collapsePath<T>(ancestors: T[]): (T | "…")[] {
  return ancestors.length <= 3 ? ancestors : [ancestors[0], "…", ancestors[ancestors.length - 1]];
}
export type NavigationDetail = {
  item: NavigationItem;
  ancestors: NavigationItem[];
};
export function validItem(value: unknown): value is NavigationItem {
  if (!validSummary(value)) return false;
  const item = value as unknown as Record<string, unknown>;
  return (
    (item.parentId === null || validID(item.parentId)) &&
    typeof item.favorite === "boolean" &&
    (item.hasChildren === undefined || typeof item.hasChildren === "boolean") &&
    (item.templates === undefined || typeof item.templates === "boolean") &&
    (item.icon === undefined || item.icon === null || (typeof item.icon === "string" && item.icon.length > 0 && item.icon.length <= 64))
  );
}
export function validPage(
  value: unknown,
  ordered = true,
): value is { items: NavigationItem[]; nextCursor: string | null } {
  if (!value || typeof value !== "object") return false;
  const page = value as Record<string, unknown>;
  if (
    !Array.isArray(page.items) ||
    page.items.length > 50 ||
    !page.items.every(validItem)
  )
    return false;
  const ids = page.items.map((item) => item.id);
  if (
    new Set(ids).size !== ids.length ||
    (ordered && ids.some((id, i) => i > 0 && ids[i - 1] >= id))
  )
    return false;
  return (
    page.nextCursor === null ||
    (ordered && validID(page.nextCursor) && ids.at(-1) === page.nextCursor)
  );
}
export function validDetail(value: unknown): value is NavigationDetail {
  if (!value || typeof value !== "object") return false;
  const detail = value as Record<string, unknown>;
  return (
    validItem(detail.item) &&
    Array.isArray(detail.ancestors) &&
    detail.ancestors.length <= 31 &&
    detail.ancestors.every(validItem)
  );
}
export async function navigationPage(query: string, cursor?: string) {
  const result = await request(
    "/api/v1/navigation?" +
      query +
      (cursor ? "&cursor=" + encodeURIComponent(cursor) : ""),
  );
  if (!validPage(result, !query.includes("view=recent")))
    throw new Error("Invalid navigation response");
  return result;
}
/** Notes that link to this one (proposal 10). */
export async function backlinks(id: string): Promise<NavigationItem[]> {
  const result = await request("/api/v1/navigation/" + id + "/backlinks");
  if (!result || typeof result !== "object" || !Array.isArray(result.items) || result.items.length > 50 || !result.items.every(validItem)) throw new Error("Invalid backlinks response");
  return result.items;
}
export async function navigationDetail(id: string) {
  const result = await request("/api/v1/navigation/" + id);
  if (!validDetail(result) || result.item.id !== id)
    throw new Error("Invalid navigation response");
  return result;
}
export async function navigationMutation(
  id: string,
  suffix: string,
  method: string,
  body: object,
) {
  const result = await request("/api/v1/navigation/" + id + suffix, {
    method,
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(body),
  });
  if (!validDetail(result) || result.item.id !== id)
    throw new Error("Invalid navigation response");
  return result;
}
export async function recordView(id: string) {
  const result = await request("/api/v1/navigation/" + id + "/view", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: "{}",
  });
  if (result.ok !== true) throw new Error("Invalid view response");
}

// Move preview (P7.2): the project change and who gains or loses read-only access if the note moves.
export type MovePreview = { projectFrom: { id: string; name: string } | null; projectTo: { id: string; name: string } | null; lost: string[]; gained: string[] };
export async function movePreview(id: string, parentId: string | null): Promise<MovePreview> {
  const r = await request("/api/v1/navigation/" + id + "/move-preview?parentId=" + (parentId ?? "root"));
  const names = (v: unknown) => Array.isArray(v) && v.every(x => typeof x === "string");
  const project = (v: unknown) => v === null || (!!v && typeof v === "object" && validID((v as Record<string, unknown>).id) && typeof (v as Record<string, unknown>).name === "string");
  if (!names(r.lost) || !names(r.gained) || !project(r.projectFrom) || !project(r.projectTo)) throw new Error("Invalid move preview");
  return r as unknown as MovePreview;
}
const list = (raw: string[]) => {
  // The server names each secret link "a link"; say what that means once.
  const links = raw.filter(n => n === "a link").length;
  const names = raw.filter(n => n !== "a link").concat(links === 1 ? ["anyone with a secret link"] : links > 1 ? [`anyone with one of ${links} secret links`] : []);
  return names.length <= 3 ? names.join(", ") : names.slice(0, 3).join(", ") + ` and ${names.length - 3} more`;
};
/** previewLines says, in plain sentences, what a move changes besides the note's place. */
export function previewLines(p: MovePreview): string[] {
  const out: string[] = [];
  if ((p.projectFrom?.id ?? null) !== (p.projectTo?.id ?? null))
    out.push(p.projectTo ? `It and its sub-notes move to the project “${p.projectTo.name}”.` : `It and its sub-notes leave the project “${p.projectFrom!.name}”.`);
  if (p.gained.length) out.push(`Will be able to read it: ${list(p.gained)}.`);
  if (p.lost.length) out.push(`Will no longer be able to read it: ${list(p.lost)}.`);
  return out;
}
