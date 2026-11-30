// Projects API (P7.1, docs/projects-contract.md).
import { request, validID } from "../notes/api.ts";

export type Project = {
  id: string;
  name: string;
  revision: number;
  archived: boolean;
  noteCount: number;
  createdAt: string;
  updatedAt: string;
  /** The project this one sits in, or null at the top level (nested projects). Absent from older servers. */
  parentId?: string | null;
};
export type DeletePreview = { project: Project; meetingNotes: number; titles: string[] };
/** The sidebar filter: "" every note, "none" notes in no project, or a project id. */
export type ProjectFilter = string;

export function validProject(value: unknown): value is Project {
  if (!value || typeof value !== "object") return false;
  const p = value as Record<string, unknown>;
  return validID(p.id) && typeof p.name === "string" && p.name.length > 0 && Array.from(p.name).length <= 200 &&
    Number.isSafeInteger(p.revision) && (p.revision as number) > 0 && typeof p.archived === "boolean" &&
    Number.isSafeInteger(p.noteCount) && (p.noteCount as number) >= 0 && typeof p.createdAt === "string" && typeof p.updatedAt === "string" &&
    (p.parentId === undefined || p.parentId === null || validID(p.parentId));
}

/** cleanName mirrors the server: trimmed, 1–200 characters, no control characters. */
export function cleanName(name: string): string | null {
  const trimmed = name.trim();
  const length = Array.from(trimmed).length;
  // eslint-disable-next-line no-control-regex
  return length >= 1 && length <= 200 && !/[\u0000-\u001f\u007f-\u009f]/.test(trimmed) ? trimmed : null;
}

/** The navigation query suffix for a filter ("" when every note is shown). */
export function projectQuery(filter: ProjectFilter): string {
  return filter === "none" ? "&project=none" : validID(filter) ? "&project=" + filter.toLowerCase() : "";
}

/** A remembered filter stays only while it names an active project (or one of the two fixed choices). */
type Choice = Pick<Project, "id" | "archived">;
export function resolveFilter(stored: string | null, projects: Choice[] | null): ProjectFilter {
  if (!stored || stored === "none") return stored === "none" ? "none" : "";
  if (!projects) return validID(stored) ? stored : "";
  return projects.some(p => p.id === stored && !p.archived) ? stored : "";
}

/** The project a new note starts in: the selected active project, otherwise none. */
export function newNoteProject(filter: ProjectFilter, projects: Choice[] | null): string | undefined {
  return validID(filter) && projects?.some(p => p.id === filter && !p.archived) ? filter : undefined;
}

export const filterKey = (userId: string, workspaceId: string) => `mindmax.projectFilter.${userId}.${workspaceId}`;

const json = (method: string, body: unknown): RequestInit => ({ method, headers: { "Content-Type": "application/json" }, body: JSON.stringify(body) });

/** The project of each of the person's notes that is in one (P7.5), cached on the device for offline use. */
export async function projectNoteMap(): Promise<Record<string, string>> {
  const data = await request("/api/v1/projects/note-map");
  const notes = data.notes as Record<string, unknown> | null;
  if (!notes || typeof notes !== "object" || Object.entries(notes).some(([k, v]) => !validID(k) || !validID(v))) throw new Error("Invalid response");
  return notes as Record<string, string>;
}

/** Whether a saved note belongs in the sidebar's filter while offline. */
export function inProjectFilter(filter: ProjectFilter, project: string | undefined): boolean {
  return filter === "" || (filter === "none" ? !project : project === filter);
}

export async function listProjects(): Promise<Project[]> {
  const data = await request("/api/v1/projects");
  if (!Array.isArray(data.projects) || !data.projects.every(validProject)) throw new Error("Invalid projects response");
  return data.projects;
}

export async function createProject(id: string, name: string, parentId?: string | null): Promise<Project> {
  const data = await request("/api/v1/projects", json("POST", { id, name, ...(parentId ? { parentId } : {}) }));
  if (!validProject(data) || data.id !== id) throw new Error("Invalid project response");
  return data;
}

export async function updateProject(project: Project, change: { name?: string; archived?: boolean; parentId?: string | null }): Promise<Project> {
  const data = await request("/api/v1/projects/" + project.id, json("PATCH", { expectedRevision: project.revision, ...change }));
  if (!validProject(data) || data.id !== project.id) throw new Error("Invalid project response");
  return data;
}

export async function deletePreview(id: string): Promise<DeletePreview> {
  const data = await request("/api/v1/projects/" + id + "/delete-preview");
  if (!validProject(data.project) || !Number.isSafeInteger(data.meetingNotes) || !Array.isArray(data.titles) || !data.titles.every((t: unknown) => typeof t === "string"))
    throw new Error("Invalid preview response");
  return data as DeletePreview;
}

export async function deleteProject(project: Project, contents: "unassign" | "trash", subprojects?: "lift" | "delete"): Promise<number> {
  const data = await request("/api/v1/projects/" + project.id + "/delete", json("POST", { expectedRevision: project.revision, contents, ...(subprojects ? { subprojects } : {}) }));
  if (data.deleted !== project.id || !Number.isSafeInteger(data.notes)) throw new Error("Invalid delete response");
  return data.notes as number;
}

/** Saves the sidebar order of projects, first to last. */
export async function orderProjects(ids: string[]): Promise<void> {
  const data = await request("/api/v1/projects/order", json("PUT", { ids }));
  if (!Array.isArray(data.projects)) throw new Error("Invalid response");
}

export async function assignProject(noteId: string, projectId: string | null): Promise<void> {
  const data = await request("/api/v1/projects/assign", json("POST", { noteId, projectId }));
  if (data.noteId !== noteId) throw new Error("Invalid response");
}

// Read-only project grants (P7.4).
export type Grantee = { shareId: string; id: string; name: string; email: string; createdAt: string };
const grantees = (data: Record<string, unknown>): Grantee[] => {
  if (!Array.isArray(data.people)) throw new Error("Invalid response");
  return data.people as Grantee[];
};
export async function listGrants(projectId: string): Promise<Grantee[]> {
  return grantees(await request("/api/v1/projects/" + projectId + "/shares"));
}
export async function grantProject(projectId: string, recipientId: string): Promise<Grantee[]> {
  return grantees(await request("/api/v1/projects/" + projectId + "/shares", json("POST", { recipientId })));
}
export async function revokeGrant(projectId: string, shareId: string): Promise<void> {
  await request("/api/v1/projects/" + projectId + "/shares/" + shareId, { method: "DELETE", headers: { "Content-Type": "application/json" } });
}
export type AccessChange = { lost: string[]; gained: string[] };
export async function assignPreview(noteId: string, projectId: string | null): Promise<AccessChange> {
  const data = await request("/api/v1/projects/assign-preview?noteId=" + noteId + (projectId ? "&projectId=" + projectId : ""));
  const names = (v: unknown) => Array.isArray(v) && v.every(x => typeof x === "string");
  if (!names(data.lost) || !names(data.gained)) throw new Error("Invalid response");
  return data as unknown as AccessChange;
}
/** accessText says who gains or loses read access, or "" when nobody does. */
export function accessText(c: AccessChange): string {
  const parts: string[] = [];
  if (c.gained.length) parts.push(`${c.gained.join(", ")} will be able to read it`);
  if (c.lost.length) parts.push(`${c.lost.join(", ")} will no longer be able to read it`);
  return parts.length ? parts.join("; ") + "." : "";
}

/** A message for a failed project request. */
export function projectError(e: unknown, fallback: string): string {
  const err = e as { status?: number; data?: { error?: unknown } };
  if (err?.status && typeof err.data?.error === "string" && err.data.error) return err.data.error;
  return fallback;
}

/** A project with its depth, in tree order: each parent before its sub-projects, siblings in the given order. */
export type TreeProject<P extends Pick<Project, "id"> & { parentId?: string | null }> = P & { depth: number };
export function projectTree<P extends Pick<Project, "id"> & { parentId?: string | null }>(list: P[]): TreeProject<P>[] {
  const ids = new Set(list.map(p => p.id));
  const children = new Map<string | null, P[]>();
  for (const p of list) {
    const parent = p.parentId && ids.has(p.parentId) ? p.parentId : null; // a parent outside the list: show at the top
    children.set(parent, [...(children.get(parent) ?? []), p]);
  }
  const out: TreeProject<P>[] = [];
  const walk = (parent: string | null, depth: number) => {
    for (const p of children.get(parent) ?? []) {
      if (out.some(o => o.id === p.id)) continue;
      out.push({ ...p, depth });
      if (depth < 16) walk(p.id, depth + 1);
    }
  };
  walk(null, 0);
  return out;
}
/** The project and every project under it. */
export function projectBranch(list: Pick<Project, "id" | "parentId">[], root: string): Set<string> {
  const out = new Set([root]);
  for (let grew = true; grew;) {
    grew = false;
    for (const p of list) if (p.parentId && out.has(p.parentId) && !out.has(p.id)) { out.add(p.id); grew = true; }
  }
  return out;
}
/** Parents from the top down to (not including) the project. */
export function projectPath(list: Pick<Project, "id" | "parentId" | "name">[], id: string): { id: string; name: string }[] {
  const byId = new Map(list.map(p => [p.id, p]));
  const out: { id: string; name: string }[] = [];
  let at = byId.get(id)?.parentId ?? null;
  while (at && out.length < 16) { const p = byId.get(at); if (!p) break; out.unshift({ id: p.id, name: p.name }); at = p.parentId ?? null; }
  return out;
}
