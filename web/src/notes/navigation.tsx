import type { DeviceRecord } from '../offline/device-store';
import { useEffect, useRef, useState, type DragEvent, type ReactNode } from "react";
import { moveBy, placeBefore } from "./order.ts";
import { MenuButton, type MenuItem } from "../ui/Menu";
import { toasts } from "../ui/toast.ts";
import {
  navigationPage,
  navigationDetail,
  navigationMutation,
  showLocalRecord,
  showDisclosure,
  readCollapsed,
  type NavigationItem,
  type NavigationDetail,
} from "./navigation-api";
import { projectBranch, projectQuery, projectTree } from "../projects/api";
import { collapsePath, movePreview, previewLines } from "./navigation-api";

type Page = { items: NavigationItem[]; nextCursor: string | null };
type Open = (item: NavigationItem) => void;
export type RowAction = "rename" | "favorite" | "move" | "copy-link" | "trash";
/** Drag type for a top-level sidebar note, dropped on a project section (review, 30 Nov 2026). */
const NOTE_DRAG = "application/x-mindmax-note";
/** Set as well for a top-level note: only those can move between projects (sub-notes follow their parent). */
const TOP_NOTE_DRAG = "application/x-mindmax-top-note";
/** A project section's heading, dragged to reorder projects. */
const PROJECT_DRAG = "application/x-mindmax-project";
type RowProps = {
  open: Open;
  selected: string | null;
  /** ＋ on a row: a new sub-note, opened at once. Omitted where it cannot work (offline). */
  createChild?: (parent: NavigationItem) => void;
  rowAction?: (item: NavigationItem, action: RowAction) => void;
};
/** One sidebar row: disclosure (only with sub-notes), title, and ＋ / ⋯ on hover or focus. */
function Row({ item, depth, expanded, toggle, open, selected, createChild, rowAction }: RowProps & {
  item: NavigationItem; depth: number; expanded?: boolean; toggle?: () => void;
}) {
  const title = item.title || "Untitled";
  return <div className={"navigation-row" + (selected === item.id ? " is-selected" : "")} style={{ paddingLeft: Math.min(depth, 6) * 12 }}>
    {toggle && showDisclosure(item)
      ? <button className="navigation-disclosure" aria-label={`${expanded ? "Collapse" : "Expand"} ${title}`} aria-expanded={!!expanded} onClick={toggle}>{expanded ? "▾" : "▸"}</button>
      : <span className="navigation-disclosure-space" aria-hidden="true" />}
    <button data-note-entry className={selected === item.id ? "selected" : ""} aria-current={selected === item.id ? "page" : undefined} onClick={() => open(item)}
      draggable={!!rowAction} onDragStart={rowAction ? e => { e.dataTransfer.setData(NOTE_DRAG, item.id); if (depth === 0) e.dataTransfer.setData(TOP_NOTE_DRAG, item.id); e.dataTransfer.setData("text/plain", title); e.dataTransfer.effectAllowed = "copyMove"; } : undefined}>{item.icon && <span className="nav-icon" aria-hidden="true">{item.icon}</span>}{title}</button>
    {(createChild || rowAction) && <span className="navigation-row-tools">
      {createChild && <button className="navigation-row-tool" aria-label={`New sub-note in ${title}`} title="New sub-note" onClick={() => createChild(item)}>＋</button>}
      {rowAction && <MenuButton label={`Actions for ${title}`} className="navigation-row-menu" items={[
        { label: "Rename", onSelect: () => rowAction(item, "rename") },
        { label: item.favorite ? "Remove from favorites" : "Add to favorites", onSelect: () => rowAction(item, "favorite") },
        { label: "Move to…", onSelect: () => rowAction(item, "move") },
        { label: "Copy link", onSelect: () => rowAction(item, "copy-link") },
        { label: "Move to Trash", onSelect: () => rowAction(item, "trash"), danger: true, separatorBefore: true },
      ]} />}
    </span>}
  </div>;
}
function TreeLevel({
  parent,
  refresh,
  depth = 0,
  project = "",
  ...rows
}: RowProps & {
  parent: string | null;
  refresh: number;
  depth?: number;
  // Only the top level is filtered by project (P7.1); sub-notes follow their parent.
  project?: string;
}) {
  const scope = parent ? "" : projectQuery(project);
  const [page, setPage] = useState<Page | null>(null),
    [error, setError] = useState(false),
    [expanded, setExpanded] = useState<Set<string>>(new Set());
  const generation = useRef(0);
  async function load(cursor?: string) {
    const token = ++generation.current;
    try {
      const result = await navigationPage("parentId=" + (parent || "root") + scope, cursor);
      if (token !== generation.current) return;
      setPage((old) => cursor && old ? { items: [...old.items, ...result.items], nextCursor: result.nextCursor } : result);
      setError(false);
    } catch {
      if (token === generation.current) setError(true);
    }
  }
  useEffect(() => {
    const token = ++generation.current;
    let active = true;
    navigationPage("parentId=" + (parent || "root") + scope)
      .then((result) => { if (active && token === generation.current) { setPage(result); setError(false); } })
      .catch(() => { if (active && token === generation.current) setError(true); });
    return () => { active = false; generation.current++; };
  }, [parent, refresh, scope]);
  return (
    <div className="navigation-level">
      {page?.items.map((item) => (
        <div key={item.id}>
          <Row item={item} depth={depth} expanded={expanded.has(item.id)} {...rows}
            toggle={() => setExpanded((old) => { const next = new Set(old); next.has(item.id) ? next.delete(item.id) : next.add(item.id); return next; })} />
          {expanded.has(item.id) && <TreeLevel parent={item.id} refresh={refresh} depth={depth + 1} {...rows} />}
        </div>
      ))}
      {!parent && page && !page.items.length && (
        <p className="navigation-hint">{project === "none" ? "Notes outside a project appear here." : project ? "No notes in this project yet." : "No notes yet."}</p>
      )}
      {error && <button className="navigation-more" onClick={() => void load()}>Retry loading notes</button>}
      {page?.nextCursor && <button className="navigation-more" onClick={() => void load(page.nextCursor!)}>Load more</button>}
    </div>
  );
}
/** A titled sidebar section that collapses; the choice is remembered on this device. */
function Section({ id, title, collapsed, toggle, action, children, onDropNote, topNotesOnly = false, projectId, onDropProject }: {
  id: string; title: string; collapsed: boolean; toggle: () => void; action?: ReactNode; children: ReactNode;
  /** Accepts a dragged note; topNotesOnly limits it to top-level notes (project sections). */
  onDropNote?: (noteId: string) => void; topNotesOnly?: boolean;
  /** A project section: its heading can be dragged, and another project dropped on it goes just before it. */
  projectId?: string; onDropProject?: (draggedId: string) => void;
}) {
  const [over, setOver] = useState(false);
  const accepts = (e: DragEvent) => (!!onDropNote && e.dataTransfer.types.includes(topNotesOnly ? TOP_NOTE_DRAG : NOTE_DRAG))
    || (!!onDropProject && e.dataTransfer.types.includes(PROJECT_DRAG));
  return <section className={"navigation-section" + (over ? " is-drop-target" : "")} aria-labelledby={`nav-section-${id}`}
    onDragOver={e => { if (!accepts(e)) return; e.preventDefault(); e.dataTransfer.dropEffect = "move"; if (!over) setOver(true); }}
    onDragLeave={e => { if (!e.currentTarget.contains(e.relatedTarget as Node | null)) setOver(false); }}
    onDrop={e => {
      if (!accepts(e)) return;
      e.preventDefault(); setOver(false);
      const project = e.dataTransfer.getData(PROJECT_DRAG);
      if (project) { if (project !== projectId) onDropProject?.(project); return; }
      const noteId = e.dataTransfer.getData(NOTE_DRAG);
      if (noteId) onDropNote?.(noteId);
    }}>
    <div className="navigation-section-head">
      <button id={`nav-section-${id}`} className="navigation-section-title" aria-expanded={!collapsed} onClick={toggle}
        draggable={!!projectId && !!onDropProject} onDragStart={projectId && onDropProject ? e => { e.dataTransfer.setData(PROJECT_DRAG, projectId); e.dataTransfer.effectAllowed = "move"; } : undefined}>{title}</button>
      {action}
    </div>
    {!collapsed && children}
  </section>;
}
export function SidebarNavigation({
  open,
  selected,
  refresh, localRecords = [], localOnly = false, openLocal, busy = false, retainedIds = new Set<string>(), project = "", localFilter,
  createChild, createTop, rowAction, collapsedKey, projects = [], createInProject, searchProject, manageProjects, moveToProject,
  reorderProjects, favoriteNote, openProject, newSubProject, setProjectParent,
}: {
  project?: string;
  // Offline, the project filter applies to saved notes through this (P7.5).
  localFilter?: (noteId: string) => boolean;
  open: Open;
  selected: string | null;
  refresh: number;
  localRecords?: DeviceRecord[];
  localOnly?: boolean;
  openLocal?: (id: string) => void;
  busy?: boolean;
  retainedIds?: ReadonlySet<string>;
  createChild?: (parent: NavigationItem) => void;
  createTop?: () => void;
  rowAction?: (item: NavigationItem, action: RowAction) => void;
  /** localStorage key for collapsed sections. */
  collapsedKey: string;
  /** Active projects, each shown as its own collapsible section (like Notion's teamspaces). */
  projects?: { id: string; name: string; parentId?: string | null }[];
  createInProject?: (projectId: string) => void;
  searchProject?: (projectId: string) => void;
  manageProjects?: () => void;
  /** Drop a top-level note on a project section (null: Other notes). */
  moveToProject?: (noteId: string, projectId: string | null) => void;
  /** Saves a new project order (all active project IDs, first to last). */
  reorderProjects?: (ids: string[]) => void;
  /** Stars a note dropped on Favorites. */
  favoriteNote?: (noteId: string) => void;
  /** Opens a project's page. */
  openProject?: (projectId: string) => void;
  /** Creates a sub-project of a project (asks for its name). */
  newSubProject?: (parentId: string) => void;
  /** Moves a project under another (null: top level); order, when given, is saved too. */
  setProjectParent?: (projectId: string, parentId: string | null, order?: string[]) => void;
}) {
  const [favorites, setFavorites] = useState<NavigationItem[]>([]);
  // Nested projects (30 November 2026): sections sit inside their parent's; siblings keep the stored order.
  const [moving, setMoving] = useState<{ id: string; name: string; parentId?: string | null } | null>(null);
  const ids = new Set(projects.map(p => p.id));
  const children = new Map<string | null, typeof projects>();
  for (const p of projects) {
    const parent = p.parentId && ids.has(p.parentId) ? p.parentId : null;
    children.set(parent, [...(children.get(parent) ?? []), p]);
  }
  const siblingsOf = (p: { parentId?: string | null }) => children.get(p.parentId && ids.has(p.parentId) ? p.parentId : null) ?? [];
  // Reorders p among its siblings and keeps every other project's slot in the stored order.
  const reorderSiblings = (p: { id: string; parentId?: string | null }, step: -1 | 1) => {
    const sib = siblingsOf(p).map(x => x.id);
    const next = moveBy(sib, p.id, step);
    const slots = projects.map(x => x.id);
    let k = 0;
    reorderProjects?.(slots.map(id => sib.includes(id) ? next[k++] : id));
  };
  const renderProject = (p: (typeof projects)[number], depth = 0): ReactNode => {
    const sib = siblingsOf(p), at = sib.findIndex(x => x.id === p.id);
    const kids = children.get(p.id) ?? [];
    return <Section key={p.id} id={"project-" + p.id} title={p.name} collapsed={collapsed.has("project:" + p.id)} toggle={() => toggle("project:" + p.id)}
      onDropNote={moveToProject && (noteId => moveToProject(noteId, p.id))} topNotesOnly projectId={p.id}
      onDropProject={reorderProjects && (dragged => {
        // A heading dropped on a project lands just before it, as its sibling (same parent).
        const d = projects.find(x => x.id === dragged);
        if (d && (d.parentId ?? null) !== (p.parentId ?? null)) setProjectParent?.(dragged, p.parentId ?? null, placeBefore(projects.map(x => x.id), dragged, p.id));
        else reorderProjects(placeBefore(projects.map(x => x.id), dragged, p.id));
      })}
      action={<span className="navigation-section-tools">
        {createInProject && <button className="navigation-row-tool navigation-section-add" aria-label={`New note in ${p.name}`} title={`New note in ${p.name}`} disabled={busy} onClick={() => createInProject(p.id)}>＋</button>}
        <MenuButton label={`Actions for ${p.name}`} className="navigation-row-menu" items={[
          ...(openProject ? [{ label: "Open project", onSelect: () => openProject(p.id) }] : []),
          ...(createInProject ? [{ label: "New note", onSelect: () => createInProject(p.id) }] : []),
          ...(newSubProject && depth < 5 ? [{ label: "New sub-project…", onSelect: () => newSubProject(p.id) }] : []),
          ...(searchProject ? [{ label: "Search in this project", onSelect: () => searchProject(p.id) }] : []),
          ...(reorderProjects && sib.length > 1 ? [
            { label: "Move up", disabled: at === 0, separatorBefore: true, onSelect: () => reorderSiblings(p, -1) },
            { label: "Move down", disabled: at === sib.length - 1, onSelect: () => reorderSiblings(p, 1) },
          ] : []),
          ...(setProjectParent ? [
            { label: "Move into…", separatorBefore: !(reorderProjects && sib.length > 1), onSelect: () => setMoving(p) },
            ...(p.parentId ? [{ label: "Move to top level", onSelect: () => setProjectParent(p.id, null) }] : []),
          ] : []),
          ...(manageProjects ? [{ label: "Manage projects…", onSelect: manageProjects, separatorBefore: true }] : []),
        ]} />
      </span>}>
      <TreeLevel parent={null} refresh={refresh} project={p.id} {...rows} />
      {kids.length > 0 && <div className="navigation-subprojects">{kids.map(k => renderProject(k, depth + 1))}</div>}
    </Section>;
  };
  const [collapsed, setCollapsed] = useState<Set<string>>(() => readCollapsed(globalThis.localStorage, collapsedKey));
  const toggle = (id: string) => setCollapsed(old => {
    const next = new Set(old);
    next.has(id) ? next.delete(id) : next.add(id);
    try { localStorage.setItem(collapsedKey, JSON.stringify([...next])); } catch { /* per-device convenience */ }
    return next;
  });
  useEffect(() => {
    if (localOnly) { setFavorites([]); return; }
    let active = true;
    navigationPage("view=favorites").then(data => { if (active) setFavorites(data.items); }).catch(() => { /* keep the last list */ });
    return () => { active = false; };
  }, [refresh, localOnly]);
  const rows: RowProps = { open, selected, createChild: localOnly || busy ? undefined : createChild, rowAction: localOnly || busy ? undefined : rowAction };
  const local = localRecords.filter(record => showLocalRecord(record, localOnly, retainedIds) && (!localFilter || localFilter(record.note.id)));
  return (
    <nav
      aria-label="Notes navigation"
      onKeyDown={(event) => {
        if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key)) return;
        const entries = Array.from(event.currentTarget.querySelectorAll<HTMLButtonElement>("[data-note-entry]"));
        const index = entries.indexOf(document.activeElement as HTMLButtonElement);
        if (index < 0 || !entries.length) return;
        event.preventDefault();
        const next = event.key === "Home" ? 0 : event.key === "End" ? entries.length - 1 : event.key === "ArrowDown" ? Math.min(index + 1, entries.length - 1) : Math.max(index - 1, 0);
        entries[next].focus();
      }}
    >
      {/* Always shown, so there is somewhere to drop a note to star it (review, 30 Nov 2026). */}
      {(favorites.length > 0 || (!localOnly && favoriteNote)) && <Section id="favorites" title="Favorites" collapsed={collapsed.has("favorites")} toggle={() => toggle("favorites")}
        onDropNote={favoriteNote}>
        {favorites.map(item => <Row key={item.id} item={item} depth={0} {...rows} createChild={undefined} />)}
        {!favorites.length && <p className="navigation-hint">Star a note with ☆, or drag it here.</p>}
      </Section>}
      {/* With no projects yet, a Projects section still shows where they live and how to start one (review, 30 Nov 2026). */}
      {!localOnly && !projects.length && manageProjects && <Section id="projects" title="Projects" collapsed={collapsed.has("projects")} toggle={() => toggle("projects")}
        action={<button className="navigation-row-tool navigation-section-add" aria-label="New project" title="New project" disabled={busy} onClick={manageProjects}>＋</button>}>
        <p className="navigation-hint">Group notes and meetings. <button type="button" className="navigation-hint-link" disabled={busy} onClick={manageProjects}>New project</button></p>
      </Section>}
      {!localOnly && (children.get(null) ?? []).map(p => renderProject(p))}
      {moving && <ProjectParentPicker project={moving} projects={projects} busy={busy}
        onClose={() => setMoving(null)} onPick={parent => { setMoving(null); setProjectParent?.(moving.id, parent); }} />}
      <Section id="notes" title={!localOnly && projects.length ? "Other notes" : "Notes"} collapsed={collapsed.has("notes")} toggle={() => toggle("notes")}
        onDropNote={!localOnly && projects.length && moveToProject ? (noteId => moveToProject(noteId, null)) : undefined} topNotesOnly
        action={createTop && <button className="navigation-row-tool navigation-section-add" aria-label="New note" title="New note" disabled={busy} onClick={createTop}>＋</button>}>
        {local.map(record => <div className="navigation-row" key={record.note.id}>
          <span className="navigation-disclosure-space" aria-hidden="true" />
          <button data-note-entry className={selected === record.note.id ? "selected" : ""} disabled={busy} onClick={() => openLocal?.(record.note.id)}>
            {record.note.title || "Untitled"}{retainedIds.has(record.note.id) ? " · Needs attention" : record.conflict ? " · Conflict" : record.dirty || record.pending ? " · Pending" : ""}
          </button>
        </div>)}
        {localOnly ? (!localRecords.length && <p className="navigation-hint">No saved notes are available yet.</p>)
          : <TreeLevel parent={null} refresh={refresh} project={projects.length ? "none" : project} {...rows} />}
      </Section>
    </nav>
  );
}
/** The quiet note header (ui-refresh storyboard, frame 2): path, status, ☆, Share and a ⋯ menu. */
export function NoteNavigationActions({
  id,
  title,
  refresh,
  onChanged,
  onOpen,
  onActivityChange,
  status,
  onShare,
  menuItems,
  menuExtra,
  disabled = false,
  moveRequest = false,
  onMoveRequestHandled,
  onIcon,
  onDetail,
}: {
  id: string | null;
  title: string;
  refresh: number;
  onChanged: () => void;
  onOpen: Open;
  onActivityChange?: (active: boolean) => void;
  status?: ReactNode;
  onShare?: () => void;
  menuItems: MenuItem[];
  menuExtra?: ReactNode;
  /** Favorite and Move wait while the note has edits that are not saved yet. */
  disabled?: boolean;
  /** The sidebar's ⋯ ▸ Move to… asked for the Move dialog of this note. */
  moveRequest?: boolean;
  onMoveRequestHandled?: () => void;
  /** Reports the note's icon whenever its navigation detail loads (UI refresh 7). */
  onIcon?: (icon: string | null) => void;
  /** Reports the note's navigation item whenever its detail loads (D4: parent and Templates marker). */
  onDetail?: (item: NavigationItem) => void;
}) {
  const [detail, setDetail] = useState<NavigationDetail | null>(null),
    [error, setError] = useState(""),
    [moving, setMoving] = useState(false),
    [destination, setDestination] = useState<NavigationItem[]>([]),
    [page, setPage] = useState<Page | null>(null),
    [busy, setBusyState] = useState(false),
    [reload, setReload] = useState(0),
    [preview, setPreview] = useState<{ key: string; lines: string[] } | null>(null);
  const setBusy = (active: boolean) => { onActivityChange?.(active); setBusyState(active); };
  const previewKey = (id ?? "") + ">" + (destination.at(-1)?.id ?? "root");
  useEffect(() => {
    if (!moving || !id) return;
    let active = true;
    setPreview(null);
    movePreview(id, destination.at(-1)?.id ?? null)
      .then(p => { if (active) setPreview({ key: previewKey, lines: previewLines(p) }); })
      .catch(() => { if (active) setPreview({ key: previewKey, lines: [] }); });
    return () => { active = false; };
  }, [moving, previewKey]);
  const destinationGeneration = useRef(0);
  const dialog = useRef<HTMLDialogElement>(null),
    trigger = useRef<HTMLButtonElement>(null);
  useEffect(() => {
    setDetail(null);
    setError("");
    if (!id) return;
    let active = true;
    navigationDetail(id)
      .then((data) => {
        if (active) setDetail(data);
      })
      .catch(() => {
        if (active) setError("Could not load note navigation.");
      });
    return () => {
      active = false;
    };
  }, [id, refresh]);
  useEffect(() => {
    if (!moving) return;
    dialog.current?.showModal();
    return () => {
      dialog.current?.close();
      trigger.current?.focus();
    };
  }, [moving]);
  useEffect(() => {
    if (!moving) return;
    let active = true;
    const token = ++destinationGeneration.current;
    setPage(null);
    const parent = destination.at(-1)?.id || "root";
    navigationPage("parentId=" + parent)
      .then((data) => {
        if (active && token === destinationGeneration.current) {
          setPage(data);
          setError("");
        }
      })
      .catch(() => {
        if (active && token === destinationGeneration.current)
          setError("Could not load destinations.");
      });
    return () => {
      active = false;
      destinationGeneration.current++;
    };
  }, [moving, destination, refresh, reload]);
  async function favorite() {
    if (!id || !detail) return;
    setBusy(true);
    try {
      const favorite = !detail.item.favorite;
      setDetail(await navigationMutation(id, "/favorite", "PUT", { favorite }));
      setError("");
      onChanged();
      const target = id;
      toasts.show(favorite ? "Added to favorites" : "Removed from favorites", async () => {
        const back = await navigationMutation(target, "/favorite", "PUT", { favorite: !favorite });
        setDetail(old => old?.item.id === target ? back : old);
        onChanged();
      });
    } catch {
      setError("Could not update favorite.");
    } finally {
      setBusy(false);
    }
  }
  async function move() {
    if (!id || !detail) return;
    setBusy(true);
    try {
      const from = detail.item.parentId;
      const to = destination.at(-1) ?? null;
      const result = await navigationMutation(id, "", "PATCH", {
        expectedParentId: from,
        parentId: to?.id || null,
      });
      setDetail(result);
      setMoving(false);
      setError("");
      onChanged();
      const target = id;
      toasts.show(to ? `Moved to “${to.title || "Untitled"}”` : "Moved to the top level", async () => {
        const back = await navigationMutation(target, "", "PATCH", { expectedParentId: to?.id ?? null, parentId: from });
        setDetail(old => old?.item.id === target ? back : old);
        onChanged();
      });
    } catch (e: any) {
      setError(
        e.status === 422
          ? "A note can't move inside itself or one of its own sub-notes."
          : e.status === 409
            ? "The note moved elsewhere. Close and reopen Move to refresh."
            : "Could not move this note.",
      );
    } finally {
      setBusy(false);
    }
  }
  async function more() {
    if (!page?.nextCursor) return;
    const token = ++destinationGeneration.current;
    try {
      const result = await navigationPage(
        "parentId=" + (destination.at(-1)?.id || "root"),
        page.nextCursor,
      );
      if (token !== destinationGeneration.current) return;
      setPage({
        items: [...page.items, ...result.items],
        nextCursor: result.nextCursor,
      });
      setError("");
    } catch {
      if (token === destinationGeneration.current)
        setError("Could not load more destinations.");
    }
  }
  const openMove = async () => {
    if (!id) return;
    setBusy(true);
    try {
      const fresh = await navigationDetail(id);
      setDetail(fresh);
      setDestination([]);
      setPage(null);
      setError("");
      setMoving(true);
    } catch {
      setError("Could not load note navigation.");
    } finally {
      setBusy(false);
    }
  };
  const ready = !!id && !!detail && !busy && !disabled;
  useEffect(() => { if (detail && detail.item.id === id) { onIcon?.(detail.item.icon ?? null); onDetail?.(detail.item); } }, [detail, id]);
  useEffect(() => {
    if (!moveRequest || !id || !detail || busy) return;
    onMoveRequestHandled?.();
    void openMove();
  }, [moveRequest, id, detail, busy]);
  const items: MenuItem[] = [...menuItems];
  if (id) items.splice(Math.min(2, items.length), 0, { label: "Move to…", onSelect: () => void openMove(), disabled: !ready });
  if (onShare) items.unshift({ label: "Share", onSelect: onShare, narrowOnly: true });
  const path = collapsePath(id ? detail?.ancestors ?? [] : []);
  // The note being moved is never offered as a destination: it cannot go inside itself, and hiding it also hides its sub-notes.
  const targets = (page?.items ?? []).filter(item => item.id !== id);
  return (
    <div className="note-navigation">
      <nav className="navigation-breadcrumb" aria-label="Note location">
        {path.map((item, index) => item === "…"
          ? <span key={"gap" + index} className="navigation-crumb-gap">… / </span>
          : <span key={item.id} className="navigation-crumb">
            <button onClick={() => onOpen(item)}>{item.icon && <span className="nav-icon" aria-hidden="true">{item.icon}</span>}{item.title || "Untitled"}</button> /{" "}
          </span>)}
        <span className="navigation-current" aria-current="page">{detail?.item.icon && <span className="nav-icon" aria-hidden="true">{detail.item.icon}</span>}{title || "Untitled"}</span>
      </nav>
      <div className="navigation-actions">
        {status}
        {id && <button ref={trigger} className="navigation-favorite" disabled={!ready} aria-pressed={!!detail?.item.favorite}
          aria-label={detail?.item.favorite ? "Remove from favorites" : "Add to favorites"} title={detail?.item.favorite ? "Remove from favorites" : "Add to favorites"}
          onClick={() => void favorite()}>
          {detail?.item.favorite ? "★" : "☆"}
        </button>}
        {onShare && <button className="navigation-share" onClick={onShare}>Share</button>}
        <MenuButton label="More actions" items={items} extra={menuExtra} />
      </div>
      {error && !moving && <p role="alert">{error}</p>}
      {moving && (
        <dialog
          ref={dialog}
          className="navigation-dialog"
          onCancel={(event) => {
            event.preventDefault();
            if (!busy) setMoving(false);
          }}
        >
          <h2>Move “{title || "Untitled"}”</h2>
          <p className="navigation-move-lead">Choose where this note belongs. Open a note to move inside it.</p>
          <nav className="navigation-move-path" aria-label="Destination">
            <button type="button" aria-current={destination.length ? undefined : "location"} onClick={() => { setPage(null); setDestination([]); }}>Top level</button>
            {destination.map((item, index) => (
              <span key={item.id}>
                <span className="navigation-move-sep" aria-hidden="true">/</span>
                <button type="button" aria-current={index === destination.length - 1 ? "location" : undefined}
                  onClick={() => (setPage(null), setDestination(destination.slice(0, index + 1)))}>{item.title || "Untitled"}</button>
              </span>
            ))}
          </nav>
          <div className="navigation-destinations" aria-label="Notes here">
            {!page && !error && <p className="navigation-move-empty" role="status">Loading…</p>}
            {page && !targets.length && <p className="navigation-move-empty">No other notes here. Move here to place it at this level.</p>}
            {targets.map((item) => (
              <button
                type="button"
                key={item.id}
                aria-label={`Open ${item.title || "Untitled"}`}
                onClick={() => {
                  setPage(null);
                  setError("");
                  setDestination([...destination, item]);
                }}
              >
                <span className="navigation-move-title">{item.icon && <span className="nav-icon" aria-hidden="true">{item.icon}</span>}{item.title || "Untitled"}</span>
                <span className="navigation-move-open" aria-hidden="true">›</span>
              </button>
            ))}
            {page?.nextCursor && (
              <button type="button" className="navigation-move-more" onClick={() => void more()}>Load more</button>
            )}
          </div>
          {error && (
            <>
              <p role="alert">{error}</p>
              {!page && (
                <button onClick={() => setReload((v) => v + 1)}>
                  Retry loading destinations
                </button>
              )}
            </>
          )}
          {preview?.key === previewKey && preview.lines.length > 0 && (
            <div className="navigation-hint" role="status">{preview.lines.map((line, i) => <p key={i}>{line}</p>)}</div>
          )}
          <div className="navigation-dialog-actions">
            <button disabled={busy} onClick={() => setMoving(false)}>
              Cancel
            </button>
            <button
              className="navigation-move-primary"
              disabled={busy || !page || !!error}
              onClick={() => void move()}
            >
              Move here
            </button>
          </div>
        </dialog>
      )}
    </div>
  );
}

/** Move into…: choose a new parent for a project (its own branch is not offered). */
function ProjectParentPicker({ project, projects, busy, onClose, onPick }: {
  project: { id: string; name: string; parentId?: string | null };
  projects: { id: string; name: string; parentId?: string | null }[];
  busy: boolean; onClose: () => void; onPick: (parent: string | null) => void;
}) {
  const dialog = useRef<HTMLDialogElement>(null);
  useEffect(() => { dialog.current?.showModal(); }, []);
  const branch = projectBranch(projects, project.id);
  const options = projectTree(projects).filter(p => !branch.has(p.id));
  const [choice, setChoice] = useState<string>(project.parentId ?? "");
  return <dialog ref={dialog} className="navigation-dialog" onCancel={e => { e.preventDefault(); onClose(); }}>
    <h2>Move “{project.name}”</h2>
    <p className="navigation-move-lead">Choose the project it sits in. Its sub-projects move with it.</p>
    <select className="navigation-parent-select" value={choice} onChange={e => setChoice(e.target.value)} aria-label="Parent project">
      <option value="">Top level</option>
      {options.map(p => <option key={p.id} value={p.id}>{"\u2003".repeat(p.depth) + p.name}</option>)}
    </select>
    <div className="navigation-dialog-actions">
      <button type="button" onClick={onClose}>Cancel</button>
      <button type="button" className="navigation-move-primary" disabled={busy || choice === (project.parentId ?? "")} onClick={() => onPick(choice || null)}>Move</button>
    </div>
  </dialog>;
}
