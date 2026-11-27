import type { DeviceRecord } from '../offline/device-store';
import { useEffect, useRef, useState, type ReactNode } from "react";
import { MenuButton, type MenuItem } from "../ui/Menu";
import {
  navigationPage,
  navigationDetail,
  navigationMutation,
  showLocalRecord,
  type NavigationItem,
  type NavigationDetail,
} from "./navigation-api";
import { projectQuery } from "../projects/api";
import { collapsePath, movePreview, previewLines } from "./navigation-api";

type Page = { items: NavigationItem[]; nextCursor: string | null };
type Open = (item: NavigationItem) => void;
function TreeLevel({
  parent,
  open,
  selected,
  refresh,
  depth = 0,
  project = "",
}: {
  parent: string | null;
  open: Open;
  selected: string | null;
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
      const result = await navigationPage(
        "parentId=" + (parent || "root") + scope,
        cursor,
      );
      if (token !== generation.current) return;
      setPage((old) =>
        cursor && old
          ? {
              items: [...old.items, ...result.items],
              nextCursor: result.nextCursor,
            }
          : result,
      );
      setError(false);
    } catch {
      if (token === generation.current) setError(true);
    }
  }
  useEffect(() => {
    const token = ++generation.current;
    let active = true;
    navigationPage("parentId=" + (parent || "root") + scope)
      .then((result) => {
        if (active && token === generation.current) {
          setPage(result);
          setError(false);
        }
      })
      .catch(() => {
        if (active && token === generation.current) setError(true);
      });
    return () => {
      active = false;
      generation.current++;
    };
  }, [parent, refresh, scope]);
  return (
    <div className="navigation-level">
      {page?.items.map((item) => (
        <div key={item.id}>
          <div
            className="navigation-row"
            style={{ paddingLeft: Math.min(depth, 6) * 12 }}
          >
            <button
              aria-label={`${expanded.has(item.id) ? "Collapse" : "Expand"} ${item.title || "Untitled"}`}
              aria-expanded={expanded.has(item.id)}
              onClick={() =>
                setExpanded((old) => {
                  const next = new Set(old);
                  next.has(item.id) ? next.delete(item.id) : next.add(item.id);
                  return next;
                })
              }
            >
              {expanded.has(item.id) ? "▾" : "▸"}
            </button>
            <button
              data-note-entry
              className={selected === item.id ? "selected" : ""}
              onClick={() => open(item)}
            >
              {item.title || "Untitled"}
            </button>
          </div>
          {expanded.has(item.id) && (
            <TreeLevel
              parent={item.id}
              open={open}
              selected={selected}
              refresh={refresh}
              depth={depth + 1}
            />
          )}
        </div>
      ))}
      {!parent && project && page && !page.items.length && (
        <p className="navigation-hint">{project === "none" ? "Every note is in a project." : "No notes in this project yet."}</p>
      )}
      {error && (
        <button onClick={() => void load()}>Retry loading notes</button>
      )}
      {page?.nextCursor && (
        <button onClick={() => void load(page.nextCursor!)}>Load more</button>
      )}
    </div>
  );
}
export function SidebarNavigation({
  open,
  selected,
  refresh, localRecords = [], localOnly = false, openLocal, busy = false, retainedIds = new Set<string>(), project = "", localFilter,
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
}) {
  const [mode, setMode] = useState<"all" | "favorites" | "recent">("all"),
    [page, setPage] = useState<Page | null>(null),
    [error, setError] = useState(false);
  const generation = useRef(0);
  useEffect(() => {
    const token = ++generation.current;
    if (mode === "all" || localOnly) return;
    let active = true;
    navigationPage("view=" + mode)
      .then((data) => {
        if (active && token === generation.current) {
          setPage(data);
          setError(false);
        }
      })
      .catch(() => {
        if (active && token === generation.current) setError(true);
      });
    return () => {
      active = false;
      generation.current++;
    };
  }, [mode, refresh, localOnly]);
  useEffect(() => { if (localOnly) { setMode('all'); setPage(null); } }, [localOnly]);
  async function load(cursor?: string) {
    if (localOnly || busy) return;
    const token = ++generation.current;
    try {
      const data = await navigationPage("view=" + mode, cursor);
      if (token !== generation.current) return;
      setPage((old) =>
        cursor && old
          ? {
              items: [...old.items, ...data.items],
              nextCursor: data.nextCursor,
            }
          : data,
      );
      setError(false);
    } catch {
      if (token === generation.current) setError(true);
    }
  }
  return (
    <nav
      aria-label="Notes navigation"
      onKeyDown={(event) => {
        if (!["ArrowDown", "ArrowUp", "Home", "End"].includes(event.key))
          return;
        const entries = Array.from(
          event.currentTarget.querySelectorAll<HTMLButtonElement>(
            "[data-note-entry]",
          ),
        );
        const index = entries.indexOf(
          document.activeElement as HTMLButtonElement,
        );
        if (index < 0 || !entries.length) return;
        event.preventDefault();
        const next =
          event.key === "Home"
            ? 0
            : event.key === "End"
              ? entries.length - 1
              : event.key === "ArrowDown"
                ? Math.min(index + 1, entries.length - 1)
                : Math.max(index - 1, 0);
        entries[next].focus();
      }}
    >
      <div className="navigation-modes">
        {(["all", "favorites", "recent"] as const).map((value) => (
          <button
            key={value}
            aria-pressed={mode === value}
            disabled={busy || (localOnly && value !== 'all')}
            onClick={() => {
              if (value === mode) return;
              generation.current++;
              setMode(value);
              setPage(null);
              setError(false);
            }}
          >
            {value === "all"
              ? "All notes"
              : value === "favorites"
                ? "Favorites"
                : "Recent"}
          </button>
        ))}
      </div>
      {(localOnly || mode === 'all') && localRecords.filter(record => showLocalRecord(record, localOnly, retainedIds) && (!localFilter || localFilter(record.note.id))).map(record => <div className="navigation-row" key={record.note.id}>
        <button data-note-entry className={selected === record.note.id ? 'selected' : ''} disabled={busy} onClick={() => openLocal?.(record.note.id)}>
          {record.note.title || 'Untitled'}{retainedIds.has(record.note.id) ? ' · Needs attention' : record.conflict ? ' · Conflict' : record.dirty || record.pending ? ' · Pending' : ''}
        </button>
      </div>)}
      {localOnly ? (!localRecords.length && <p className="navigation-hint">No saved notes are available yet.</p>) : mode === "all" ? (
        <TreeLevel
          parent={null}
          open={open}
          selected={selected}
          refresh={refresh}
          project={project}
        />
      ) : (
        <>
          {page?.items.map((item) => (
            <div className="navigation-row" key={item.id}>
              <button
                data-note-entry
                className={selected === item.id ? "selected" : ""}
                onClick={() => open(item)}
              >
                {item.title || "Untitled"}
              </button>
            </div>
          ))}
          {page && !page.items.length && (
            <p className="navigation-hint">No {mode} notes yet.</p>
          )}
          {error && (
            <button onClick={() => void load()}>Retry loading notes</button>
          )}
          {page?.nextCursor && (
            <button onClick={() => void load(page.nextCursor!)}>
              Load more
            </button>
          )}
        </>
      )}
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
      setDetail(
        await navigationMutation(id, "/favorite", "PUT", {
          favorite: !detail.item.favorite,
        }),
      );
      setError("");
      onChanged();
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
      const result = await navigationMutation(id, "", "PATCH", {
        expectedParentId: detail.item.parentId,
        parentId: destination.at(-1)?.id || null,
      });
      setDetail(result);
      setMoving(false);
      setError("");
      onChanged();
    } catch (e: any) {
      setError(
        e.status === 422
          ? "This destination is not valid for this note."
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
  const items: MenuItem[] = [...menuItems];
  if (id) items.splice(Math.min(2, items.length), 0, { label: "Move to…", onSelect: () => void openMove(), disabled: !ready });
  if (onShare) items.unshift({ label: "Share", onSelect: onShare, narrowOnly: true });
  const path = collapsePath(id ? detail?.ancestors ?? [] : []);
  return (
    <div className="note-navigation">
      <nav className="navigation-breadcrumb" aria-label="Note location">
        {path.map((item, index) => item === "…"
          ? <span key={"gap" + index} className="navigation-crumb-gap">… / </span>
          : <span key={item.id} className="navigation-crumb">
            <button onClick={() => onOpen(item)}>{item.title || "Untitled"}</button> /{" "}
          </span>)}
        <span className="navigation-current" aria-current="page">{title || "Untitled"}</span>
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
          <p>Choose where this note belongs.</p>
          <div className="navigation-breadcrumb">
            <button
              onClick={() => {
                setPage(null);
                setDestination([]);
              }}
            >
              Root
            </button>
            {destination.map((item, index) => (
              <span key={item.id}>
                {" "}
                /{" "}
                <button
                  onClick={() => (
                    setPage(null),
                    setDestination(destination.slice(0, index + 1))
                  )}
                >
                  {item.title || "Untitled"}
                </button>
              </span>
            ))}
          </div>
          {destination.length > 0 && (
            <button
              onClick={() => {
                setPage(null);
                setDestination(destination.slice(0, -1));
              }}
            >
              ← Back
            </button>
          )}
          <div className="navigation-destinations">
            {page?.items.map((item) => (
              <button
                key={item.id}
                onClick={() => {
                  setPage(null);
                  setError("");
                  setDestination([...destination, item]);
                }}
              >
                ▸ {item.title || "Untitled"}
              </button>
            ))}
            {page?.nextCursor && (
              <button onClick={() => void more()}>Load more</button>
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
