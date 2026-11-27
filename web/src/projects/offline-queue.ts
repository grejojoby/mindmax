// Offline project changes (P7.5, docs/design/projects-storyboard.md §7): queued on the device, shown at once, and sent
// in order on reconnect. Every operation is idempotent on the server, so a retry after a lost reply changes nothing.
import type { ProjectCache, ProjectOp } from "../offline/device-store";

export type { ProjectOp };

/** applyOp shows a queued change in the cached projects and note map. */
export function applyOp(cache: ProjectCache, op: ProjectOp): ProjectCache {
  const projects = cache.projects.map(p => ({ ...p }));
  const notes = { ...cache.notes };
  if (op.kind === "create") {
    if (!projects.some(p => p.id === op.projectId)) projects.push({ id: op.projectId, name: op.name, archived: false, revision: 1 });
  } else if (op.kind === "update") {
    const p = projects.find(x => x.id === op.projectId);
    if (p) {
      if (op.name !== undefined) p.name = op.name;
      if (op.archived !== undefined) p.archived = op.archived;
      p.revision = (p.revision ?? 1) + 1;
    }
  } else if (op.projectId) {
    notes[op.noteId] = op.projectId;
  } else {
    delete notes[op.noteId];
  }
  return { ...cache, projects, notes };
}

/** applyQueue shows every waiting change on top of what the server sent. */
export function applyQueue(cache: ProjectCache): ProjectCache {
  return (cache.queue ?? []).reduce(applyOp, cache);
}

/** The base revision a new update to project id should carry: the cached revision, which applyOp advances. */
export function baseRevision(cache: ProjectCache, id: string): number {
  return cache.projects.find(p => p.id === id)?.revision ?? 1;
}

type Failure = { status?: number; data?: { code?: string; project?: { name?: string; archived?: boolean } } };
const failure = (e: unknown): Failure => (e && typeof e === "object" ? e as Failure : {});

export type FlushDeps = {
  create: (projectId: string, name: string) => Promise<void>;
  update: (projectId: string, revision: number, change: { name?: string; archived?: boolean }) => Promise<void>;
  assign: (noteId: string, projectId: string | null) => Promise<void>;
  /** Who would gain or lose read access ("" when nobody), checked before an offline move is sent. */
  preview: (noteId: string, projectId: string | null) => Promise<string>;
};

/**
 * flush sends waiting changes in order. A connection failure stops the pass and keeps the rest. A change the server
 * refuses (changed elsewhere, deleted, a sub-note, archived) is dropped with a notice. A move that would change who
 * can read a note waits for the person (confirm is set) and is not sent.
 */
export async function flush(queue: ProjectOp[], deps: FlushDeps, name: (projectId: string) => string): Promise<{ remaining: ProjectOp[]; notices: string[] }> {
  const remaining: ProjectOp[] = [];
  const notices: string[] = [];
  for (let i = 0; i < queue.length; i++) {
    const op = queue[i];
    if (op.kind === "assign" && op.confirm) { remaining.push(op); continue; }
    try {
      if (op.kind === "create") await deps.create(op.projectId, op.name);
      else if (op.kind === "update") {
        try {
          await deps.update(op.projectId, op.baseRevision, { ...(op.name !== undefined ? { name: op.name } : {}), ...(op.archived !== undefined ? { archived: op.archived } : {}) });
        } catch (e) {
          const f = failure(e);
          const current = f.data?.project;
          // A retry of a change that already arrived: the server already shows it.
          const already = f.status === 409 && f.data?.code === "changed" && current &&
            (op.name === undefined || current.name === op.name) && (op.archived === undefined || current.archived === op.archived);
          if (!already) throw e;
        }
      } else {
        const text = await deps.preview(op.noteId, op.projectId);
        if (text) { remaining.push({ ...op, confirm: text }); continue; }
        await deps.assign(op.noteId, op.projectId);
      }
    } catch (e) {
      const f = failure(e);
      if (!f.status) { remaining.push(...queue.slice(i)); break; } // offline again: keep the rest for later
      notices.push(refusal(op, f, name));
    }
  }
  return { remaining, notices };
}

function refusal(op: ProjectOp, f: Failure, name: (projectId: string) => string): string {
  if (op.kind === "create") return `The project “${op.name}” could not be created (${f.status === 409 ? "the limit is 500 projects" : "the server refused it"}).`;
  if (op.kind === "update") {
    const what = op.name !== undefined ? `your rename to “${op.name}”` : op.archived ? "archiving it" : "restoring it";
    if (f.status === 404) return `“${name(op.projectId)}” no longer exists, so ${what} was not applied.`;
    return `“${f.data?.project?.name ?? name(op.projectId)}” changed elsewhere, so ${what} was not applied.`;
  }
  const title = op.noteTitle || "Untitled";
  if (f.data?.code === "sub_note") return `“${title}” is a sub-note, so it stays with its top-level note's project.`;
  if (f.data?.code === "archived") return `“${title}” was not moved: “${op.projectId ? name(op.projectId) : ""}” was archived meanwhile.`;
  if (f.status === 404) return `“${title}” was not moved: the note or the project no longer exists.`;
  return `“${title}” was not moved (the server refused it).`;
}
