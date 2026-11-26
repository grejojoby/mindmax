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
};
export type NavigationDetail = {
  item: NavigationItem;
  ancestors: NavigationItem[];
};
export function validItem(value: unknown): value is NavigationItem {
  if (!validSummary(value)) return false;
  const item = value as unknown as Record<string, unknown>;
  return (
    (item.parentId === null || validID(item.parentId)) &&
    typeof item.favorite === "boolean"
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
