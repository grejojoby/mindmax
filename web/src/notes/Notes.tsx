import { sourceURL } from "../project-links";
import { DeviceIdentityChangedError } from '../offline/device-session';
import { useDeviceNotes } from '../offline/useDeviceNotes';
import { useDeviceWriter } from '../offline/useDeviceWriter';
import { registerOfflineShell } from '../offline/shell';
import { readDeferred, resolveDeferred } from '../offline/device-store';
import { fetchDeferredState, pullCachedChanges } from '../offline/pull';
import type { DeferredChange } from '../offline/deferred';
import { syncDeviceNotes } from '../offline/sync';
import { lockLastProfile } from '../offline/device-store';
import type { DeviceRecord, Profile } from '../offline/device-store';
import { buildExtensions, noteLinkTarget, safeLink } from "./editor-extensions";
import { MeetingBlock } from "../meetings/MeetingBlockView";
import { meetingHost } from "../meetings/host";
import { meetingsApi } from "../meetings/api";
import { recordingActive, watchSessions } from "../meetings/session";
import { savedContent, schemaVersionFor } from "./schema-version";
import { defaultMeetingTitle } from "../meetings/format.ts";
import { changeRecord, tasksFromRecords } from "../tasks/device";
import { flushQueue, newQueued } from "../tasks/queue";
import { tasksApi } from "../tasks/api";
import { decisionsFromRecords } from "../decisions/device";
import { readTaskQueue, updateTaskQueue, type QueuedTask } from "../offline/device-store";
import { SlashMenu } from './SlashMenu';
import { TemplatePicker } from '../templates/TemplatePicker';
import { StarterDialog } from '../templates/StarterDialog';
import { JournalTemplateSetting } from '../templates/JournalTemplateSetting';
import { fetchTemplateList, fetchTemplateNote, createTemplatesNote, addStarters, readCachedList, writeCachedList, templateIds, type TemplateList } from '../templates/api';
import { noteFromTemplate, dayFromTemplate, copyBlocks, missingStarters, readable, readSetting, writeSetting, dontOfferKey, journalTemplateKey } from '../templates/templates';
import { insertTemplateBlocks } from '../editor/block-ops';
import { caretIn, setCodeLanguage, openTaskChip } from './palette-actions';
import { Attachments } from './Attachments';
import { Recovery, type RecoveryProps } from './Recovery';
import type { RecoveryAction } from './recovery-api';
import { downloadNote, type ExportFormat } from './export';
import { lookupMeetings } from './export-meetings';
import type { MenuItem } from '../ui/Menu';
import { SidebarNavigation, NoteNavigationActions } from './navigation';
import { recordView, retainedDraftIds } from './navigation-api';
import { prepareSave, acknowledgeSave, retainSaveIntent } from "./save-state";
import {
  request,
  validNote,
  type Note,
  type Summary,
  type Payload,
} from "./api";
import { lazy, Suspense, useCallback, useEffect, useLayoutEffect, useRef, useState, useSyncExternalStore } from "react";
import { EditorContent, useEditor } from "@tiptap/react";
const AiSettings = lazy(() => import("../meetings/AiSettings").then(m => ({ default: m.AiSettings })));
const TasksView = lazy(() => import("../tasks/TasksView").then(m => ({ default: m.TasksView })));
const DecisionsView = lazy(() => import("../decisions/DecisionsView").then(m => ({ default: m.DecisionsView })));
const AgentView = lazy(() => import("../agents/AgentView").then(m => ({ default: m.AgentView })));
import { search, searchCached, searchWith, type Meaning, type SearchResult } from "../search/api";
import { SearchResults } from "../search/SearchResults";
const SharedWithMe = lazy(() => import("../sharing/SharedWithMe").then(m => ({ default: m.SharedWithMe })));
const SharePanel = lazy(() => import("../sharing/SharePanel").then(m => ({ default: m.SharePanel })));
const PeopleSettings = lazy(() => import("../sharing/PeopleSettings").then(m => ({ default: m.PeopleSettings })));
const GitSyncSettings = lazy(() => import("../gitsync/GitSyncSettings").then(m => ({ default: m.GitSyncSettings })));
const ExportSettings = lazy(() => import("../exports/ExportSettings").then(m => ({ default: m.ExportSettings })));
const ImportSettings = lazy(() => import("../imports/ImportSettings").then(m => ({ default: m.ImportSettings })));
const ProjectsSettings = lazy(() => import("../projects/ProjectsSettings").then(m => ({ default: m.ProjectsSettings })));
import { listProjects, newNoteProject, projectNoteMap, projectQuery, resolveFilter, type Project, type ProjectFilter } from "../projects/api";
import { readProjectCache, settleIntents, updateProjectCache, type ProjectCache, type ProjectOp } from "../offline/device-store";
import { applyOp, applyQueue, baseRevision, flush } from "../projects/offline-queue";
import { accessText, assignPreview, assignProject, cleanName, createProject, orderProjects, projectError, projectPath, updateProject } from "../projects/api";
import type { LocalProjects } from "../projects/ProjectsSettings";
import { NoteProject } from "../projects/NoteProject";
import "../projects/projects.css";
import { LoadBoundary } from "./LoadBoundary";
import { Icon } from "../ui/icons";
import { WeekStrip } from "../journal/WeekStrip";
import { IconPicker } from "../icons/IconPicker";
import { Toasts } from "../ui/Toasts";
import { NoteLinkMenu, type LinkCandidate } from "./NoteLinkMenu";
import { Backlinks } from "./Backlinks";
import { FormatBubble } from "../editor/FormatBubble";
import { BlockGutter } from "../editor/BlockGutter";
import { SubNotes } from "../editor/SubNotes";
import { focusEnd } from "../editor/block-ops.ts";
import "../editor/editor-ui.css";
import { trackUnsavedNotes } from "./api";
import { folderAction, readFolderActivity } from "./folder-activity";
import { toasts } from "../ui/toast.ts";
import { prepareRecovery, sendRecovery } from "./recovery-api";
import { dayId, dayKey, journalId, journalTitle, titleDay } from "../journal/journal.ts";
import { navigationDetail } from "./navigation-api";
import { navigationMutation, type NavigationItem } from "./navigation-api";
import type { RowAction } from "./navigation";
import { ProjectHome } from "../home/ProjectHome";
import { Home } from "../home/Home";
import { StartSettings } from "../home/StartSettings";
import { AppearanceSettings } from "../appearance/AppearanceSettings";
import { readAppearance, readFullWidth, saveAppearance, toggleFullWidth, toggledTheme, FULL_WIDTH_KEY } from "../appearance/appearance.ts";
import { lastNoteKey, readStartOn, startKey } from "../home/home-logic.ts";
import { CommandPalette } from "../palette/CommandPalette";
import { type Command, type PaletteNote } from "../palette/palette.ts";
import { isMac, matchShortcut, pushHistory, shortcutLabel, stepHistory, NATIVE_COMMANDS, type NativeCommand, type NoteHistory } from "../keys/keymap.ts";
import { ShortcutSheet } from "../keys/ShortcutSheet";
import { navigationPage } from "./navigation-api";
const id = () => crypto.randomUUID();
const attachmentWarning = 'Retry or discard the pending attachment before leaving this note.';
const blank = (): Note => ({
  id: id(),
  title: "",
  revision: 0,
  updatedAt: "",
  schemaVersion: 1,
  content: {
    type: "doc",
    content: [{ type: "paragraph", attrs: { id: id() } }],
  },
});
const extensions = buildExtensions(id, MeetingBlock);
function ReadOnly({ note }: { note: Note }) {
  const editor = useEditor({
    extensions,
    content: note.content,
    editable: false,
  });
  return (
    <div>
      <h3>{note.title || "Untitled"}</h3>
      <EditorContent editor={editor} />
    </div>
  );
}
export function Notes({
  user,
  workspace,
  onSignOut,
  signOutError,
  pending, profile, offline, userId, workspaceId, onReconnect, admin = false, notesInFolder = false,
}: {
  user: string;
  workspace: string;
  onSignOut: (discard?: boolean) => void | Promise<void>;
  signOutError: string;
  pending: boolean;
  profile: Profile | null;
  offline: boolean;
  userId: string;
  workspaceId: string;
  onReconnect: (quiet?: boolean) => Promise<void>;
  admin?: boolean;
  notesInFolder?: boolean;
}) {
  // L3: who saved the open note last, when that was a person with an edit share.
  const [lastEditedBy, setLastEditedBy] = useState('');
  const [note, setNote] = useState<Note | null>(null),
    [status, setStatus] = useState(""),
    [error, setError] = useState(""),
    [conflict, setConflict] = useState<Note | null>(null),
    [drawer, setDrawer] = useState(false),
    [area, setArea] = useState<"notes" | "settings" | "tasks" | "decisions" | "shared" | "search" | "agent">("notes"),
    [settingsVisited, setSettingsVisited] = useState(false),
    [tasksVisited, setTasksVisited] = useState(false),
    [decisionsVisited, setDecisionsVisited] = useState(false),
    [agentVisited, setAgentVisited] = useState(false),
    [agentContext, setAgentContext] = useState<{ id: string; title: string } | null>(null),
    [sharedVisited, setSharedVisited] = useState(false),
    [shareOpen, setShareOpen] = useState(false),
    [query, setQuery] = useState(""),
    [searchResults, setSearchResults] = useState<SearchResult[]>([]),
    // The query the shown results belong to, so Enter never opens a result of an earlier query.
    [resultsFor, setResultsFor] = useState(""),
    [searching, setSearching] = useState(false),
    [searchError, setSearchError] = useState(""),
    [meaning, setMeaning] = useState<Meaning | undefined>(undefined),
    [sharedTarget, setSharedTarget] = useState<{ shareId: string; noteId: string; ownerName: string; at: number } | undefined>(undefined);
  const recordingMeeting = useSyncExternalStore(watchSessions, recordingActive);
  const showArea = (next: "notes" | "settings" | "tasks" | "decisions" | "shared" | "search" | "agent") => { if (next === "settings") setSettingsVisited(true); if (next === "tasks") setTasksVisited(true); if (next === "decisions") setDecisionsVisited(true); if (next === "agent") setAgentVisited(true); if (next === "shared") setSharedVisited(true); setArea(next); setDrawer(false); };
  // A /#tasks?… address (Tasks filters) opens the Tasks area, on load and when the address changes.
  useEffect(() => {
    const open = () => { if (/^#tasks(\?|$)/.test(window.location.hash)) showArea("tasks"); };
    open();
    window.addEventListener("hashchange", open);
    return () => window.removeEventListener("hashchange", open);
  }, []);
  const openImport = () => {
    showArea("settings");
    // The import section loads lazily; wait for its heading, then move focus there.
    let tries = 0;
    const focus = () => {
      const h = document.querySelector<HTMLElement>(".im-title");
      if (h) { h.scrollIntoView?.({ block: "start" }); h.focus(); } else if (++tries < 40) setTimeout(focus, 50);
    };
    setTimeout(focus, 0);
  };
  const settingsApi = useRef(meetingsApi()).current;
  // Projects are sidebar sections now (UI refresh, 28 November 2026). projectFilter only scopes the Search page,
  // set by a section's ⋯ ▸ Search in this project; it is not remembered, so a search never stays narrowed unseen.
  const [projects, setProjects] = useState<Project[] | null>(null),
    [projectsRevision, setProjectsRevision] = useState(0),
    [projectFilter, setProjectFilterState] = useState<ProjectFilter>("");
  const setProjectFilter = (next: ProjectFilter) => setProjectFilterState(next);
  const openProjects = () => {
    showArea("settings");
    let tries = 0;
    const focus = () => {
      const h = document.querySelector<HTMLElement>("#pj-title");
      if (h) { h.scrollIntoView?.({ block: "start" }); h.focus(); } else if (++tries < 40) setTimeout(focus, 50);
    };
    setTimeout(focus, 0);
  };
  const writer = useDeviceWriter();
  const device = useDeviceNotes(profile, writer.ready);
  const [networkOffline, setNetworkOffline] = useState(!navigator.onLine);
  const [sessionPaused, setSessionPaused] = useState(false);
  const [syncBusy, setSyncBusy] = useState(false);
  const [signOutBlocked, setSignOutBlocked] = useState(false);
  const [accountLocked, setAccountLocked] = useState(false);
  const [remoteMarkers, setRemoteMarkers] = useState<DeferredChange[]>([]);
  const identityLocked = useRef(false), identityDurable = useRef(false);
  const syncing = useRef(false);
  const nextBackground = useRef(0), retryDelay = useRef(3000), nextForeground = useRef(0);
  const nextPull = useRef(0), nextDeferred = useRef(0), opening = useRef(false), pulling = useRef(false);
  const missingIDs = useRef(new Set<string>());
  const folderGeneration = useRef<number | null>(null);
  const folderPolling = useRef(false);
  const pollFolder = useRef<() => Promise<void>>(async () => {});
  const rejectedIDs = useRef(new Set<string>());
  const automaticPump = useRef<() => Promise<void>>(async () => {});
  const [deviceAction, setDeviceAction] = useState(false);
  const deviceActionRef = useRef(deviceAction);
  deviceActionRef.current = deviceAction;
  const manualSave = useRef(false);
  const serverMissing = useRef(false);
  const conflictRef = useRef<Note | null>(null);
  const localMode = offline || networkOffline;
  // P7.4: search follows the sidebar's project unless "Search everywhere" was chosen for this project.
  const [searchEverywhere, setSearchEverywhere] = useState(false);
  useEffect(() => setSearchEverywhere(false), [projectFilter]);
  const searchProject = localMode || searchEverywhere ? "" : projectFilter;
  const searchScope = !searchProject ? undefined : {
    label: searchProject === "none" ? "Outside every project" : `In “${projects?.find(p => p.id === searchProject)?.name ?? "this project"}”`,
    clear: () => setSearchEverywhere(true),
  };
  // Search (docs/search-contract.md): server search online, the notes saved on this device offline.
  const searchInput = useRef<HTMLInputElement>(null);
  useEffect(() => {
    if (area !== "search") return;
    setMeaning(undefined);
    if (!query.trim()) { setSearchResults([]); setResultsFor(query); setSearchError(""); setSearching(false); return; }
    if (localMode) { setSearchResults(searchCached(device.records, query)); setResultsFor(query); setSearchError(""); setSearching(false); return; }
    const controller = new AbortController();
    setSearching(true);
    const timer = setTimeout(() => {
      search(query, controller.signal, fetch, searchProject).then(r => { setSearchResults(r); setResultsFor(query); setSearchError(""); }, e => { if (!controller.signal.aborted) setSearchError(e instanceof Error ? e.message : "Search is unavailable."); })
        .finally(() => { if (!controller.signal.aborted) setSearching(false); });
    }, 200);
    return () => { clearTimeout(timer); controller.abort(); };
  }, [query, area, localMode, device.records, searchProject]);
  // ⌘K palette (ui-refresh storyboard, frame 1). ⌘K with text selected in the editor is left free.
  const [paletteOpen, setPaletteOpen] = useState(false);
  // ⌘\ hides the sidebar on wide screens (remembered on this device); ☰ brings it back.
  const sidebarKey = `mindmax.sidebarHidden.${userId}.${workspaceId}`;
  const [sidebarHidden, setSidebarHiddenState] = useState(() => { try { return localStorage.getItem(sidebarKey) === "1"; } catch { return false; } });
  const setSidebarHidden = (hidden: boolean) => { setSidebarHiddenState(hidden); try { if (hidden) localStorage.setItem(sidebarKey, "1"); else localStorage.removeItem(sidebarKey); } catch { /* per-device convenience */ } };
  const narrow = () => typeof window.matchMedia === "function" && window.matchMedia("(max-width: 700px)").matches;
  const toggleMenu = () => { if (narrow()) setDrawer(d => !d); else setSidebarHidden(!sidebarHidden); };
  const openResult = (r: SearchResult) => {
    if (r.shareId) { setSharedTarget({ shareId: r.shareId, noteId: r.noteId, ownerName: r.ownerName ?? "", at: Date.now() }); showArea("shared"); return; }
    if (localMode) { setArea("notes"); void openDevice(r.noteId); return; }
    meetingHost.openNote(r.noteId);
  };
  const writerBlocked = !!profile && !writer.ready;
  const remoteBlocked = localMode || sessionPaused || writerBlocked || pending || accountLocked;
  const live = useRef({ remoteBlocked, scope: profile?.scope, userId, workspaceId });
  live.current = { remoteBlocked, scope: profile?.scope, userId, workspaceId };
  // Projects on this device (P7.5): refreshed while online, read while offline.
  const [projectCache, setProjectCache] = useState<ProjectCache | null>(null);
  // What happened to project changes made offline (P7.5); stays until dismissed, unlike save errors.
  const [projectNotice, setProjectNotice] = useState("");
  const recordsRef = useRef(device.records);
  recordsRef.current = device.records;
  useEffect(() => {
    if (remoteBlocked) return;
    let active = true;
    listProjects().then(async list => {
      if (!active) return;
      setProjects(list);
      setProjectFilterState(old => resolveFilter(old, list));
      const scope = profile?.scope;
      if (!scope || !writer.ready) return;
      const notesMap = await projectNoteMap();
      let outside: string[] = [], place: string[] = [];
      let placeIn: Record<string, string> = {};
      const activeIds = new Set(list.filter(p => !p.archived).map(p => p.id));
      const cache = await updateProjectCache(scope, c => {
        const waiting = new Set((c.queue ?? []).flatMap(op => op.kind === "create" ? [op.projectId] : []));
        const settled = settleIntents(c.intents, notesMap, id => {
          const record = recordsRef.current.find(r => r.note.id === id);
          return !record || (record.note.revision > 0 && !record.pending && !record.dirty);
        }, activeIds, waiting);
        outside = settled.outside; place = settled.place; placeIn = c.intents;
        // What the server says, with this device's waiting changes shown on top.
        return applyQueue({ projects: list.map(p => ({ id: p.id, name: p.name, archived: p.archived, revision: p.revision })), notes: notesMap, intents: settled.intents, at: new Date().toISOString(), queue: c.queue ?? [] });
      });
      if (!active) return;
      setProjectCache(cache);
      // Notes that reached the server before the project made for them offline: place them now.
      for (const id of place) {
        try { await assignProject(id, placeIn[id]); } catch { outside.push(id); }
      }
      if (place.length) setNavigationRevision(v => v + 1);
      if (outside.length) {
        const titles = outside.map(id => `“${recordsRef.current.find(r => r.note.id === id)?.note.title || "Untitled"}”`).join(", ");
        setProjectNotice(`${titles} ${outside.length === 1 ? "was" : "were"} saved in No project, because the project chosen offline was archived or deleted meanwhile. Use Project on the note to move it.`);
      }
    }).catch(() => { /* the selector keeps its last list */ });
    return () => { active = false; };
  }, [remoteBlocked, projectsRevision, profile?.scope, writer.ready]);
  useEffect(() => {
    if (!remoteBlocked || !profile?.scope || !writer.ready) return;
    let active = true;
    readProjectCache(profile.scope).then(cache => { if (active) setProjectCache(cache); }).catch(() => { /* no cached projects */ });
    return () => { active = false; };
  }, [remoteBlocked, profile?.scope, writer.ready]);
  const projectChoices = remoteBlocked ? (projectCache?.projects ?? []) : (projects ?? []);
  const localProjectOf = (noteId: string): string | undefined => {
    const record = device.records.find(r => r.note.id === noteId);
    return projectCache?.notes[noteId] ?? projectCache?.intents[noteId] ?? startProjects.current.get(noteId) ?? record?.pending?.projectId;
  };
  const current = useRef<Note | null>(null),
    dirty = useRef(false),
    flight = useRef(false),
    pendingPayload = useRef<Payload | null>(null),
    expired = useRef(false);
  const [version, setVersion] = useState(0);
  const updateConflict = (value: Note | null) => { conflictRef.current = value; setConflict(value); };
  // Offline Tasks edit the cached note (never the one open in the editor); the note outbox syncs them.
  const deviceTasksReady = !!profile && writer.ready && !pending && !accountLocked && !deviceAction;
  const taskApi = useRef(tasksApi()).current;
  const [taskQueue, setTaskQueue] = useState<QueuedTask[]>([]);
  const [tasksReload, setTasksReload] = useState(0);
  const flushing = useRef(false);
  useEffect(() => {
    if (!profile || !writer.ready) { setTaskQueue([]); return; }
    let live = true;
    void readTaskQueue(profile.scope).then(q => { if (live) setTaskQueue(q); }).catch(() => {});
    return () => { live = false; };
  }, [profile?.scope, writer.ready]);
  // Back online: send tasks added offline, then reload the list.
  useEffect(() => {
    if (!profile || !writer.ready || localMode || sessionPaused || accountLocked || flushing.current || taskQueue.length === 0) return;
    flushing.current = true;
    const scope = profile.scope;
    void (async () => {
      try {
        const result = await flushQueue(taskQueue, q => taskApi.add(q.text, q.destination, q.date, q.id), async id => setTaskQueue(await updateTaskQueue(scope, list => list.filter(x => x.id !== id))), () => !live.current.remoteBlocked);
        if (result.sent > 0) setTasksReload(n => n + 1);
      } catch { /* the queue is kept; the next pass retries */ } finally { flushing.current = false; }
    })();
  }, [profile?.scope, writer.ready, localMode, sessionPaused, accountLocked, taskQueue.length]);
  const deviceTasks = {
    tasks: tasksFromRecords(device.records, current.current?.id ?? null, templateIds(userId, workspaceId)),
    queued: taskQueue,
    add: async (text: string, destination: "shared" | "today", date: string) => {
      if (!profile) return false;
      try { setTaskQueue(await updateTaskQueue(profile.scope, list => [...list, newQueued(text, destination, date)])); return true; } catch { return false; }
    },
    change: async (t: { noteId: string; itemId: string }, c: Parameters<typeof changeRecord>[2]) => {
      if (!profile || t.noteId === current.current?.id) return false;
      try {
        const record = await device.read(t.noteId);
        const changed = record && changeRecord(record, t.itemId, c);
        if (!changed) return false;
        await device.flush(changed);
        return true;
      } catch { return false; }
    },
  };
  const snapshot = (value = current.current): DeviceRecord => {
    if (!value) throw new Error('No note is open.');
    return { note: value, dirty: dirty.current, pending: pendingPayload.current, conflict: conflictRef.current };
  };
  const scheduleDevice = () => {
    if (current.current && rejectedIDs.current.delete(current.current.id)) { pendingPayload.current = null; nextForeground.current = 0; setError(''); }
    if (!expired.current && !serverMissing.current) manualSave.current = false;
    if (profile && current.current) { device.schedule(snapshot()); setStatus('Saving on device…'); }
  };

  const [recoveryMode, setRecoveryMode] = useState<RecoveryProps['mode'] | null>(null);
  const [reconciling, setReconciling] = useState(false);
  const [attachmentRefresh, setAttachmentRefresh] = useState(0);
  const recoveryOpen = useRef(false);
  const navigationBusy = useRef(false);
  const onNavigationActivity = useCallback((active: boolean) => { navigationBusy.current = active; }, []);
  const [navigationRevision, setNavigationRevision] = useState(0);
  // Offline project changes (P7.5): queued on the device, shown at once, sent in order when the server is back.
  const queueProjectOp = async (op: ProjectOp) => {
    if (!profile?.scope || !writer.ready) throw new Error("This device cannot keep changes right now. Reconnect and try again.");
    setProjectCache(await updateProjectCache(profile.scope, c => applyOp({ ...c, queue: [...(c.queue ?? []), op] }, op)));
  };
  const queuedOps = projectCache?.queue ?? [];
  const sendable = queuedOps.filter(op => !(op.kind === "assign" && op.confirm)).length;
  const flushingProjects = useRef(false);
  useEffect(() => {
    if (remoteBlocked || !profile?.scope || !writer.ready || !sendable || flushingProjects.current) return;
    const scope = profile.scope;
    flushingProjects.current = true;
    (async () => {
      const cache = await readProjectCache(scope);
      const snapshot = cache.queue ?? [];
      const name = (id: string) => cache.projects.find(p => p.id === id)?.name ?? "The project";
      const result = await flush(snapshot, {
        create: (id, n) => createProject(id, n).then(() => {}),
        update: (id, revision, change) => updateProject({ id, revision } as Project, change).then(() => {}),
        assign: (noteId, projectId) => assignProject(noteId, projectId),
        preview: (noteId, projectId) => assignPreview(noteId, projectId).then(accessText),
      }, name);
      const sent = new Set(snapshot.map(op => op.id));
      setProjectCache(await updateProjectCache(scope, c => ({ ...c, queue: [...result.remaining, ...(c.queue ?? []).filter(op => !sent.has(op.id))] })));
      if (result.notices.length) setProjectNotice(old => [old, ...result.notices].filter(Boolean).join(" "));
      setProjectsRevision(v => v + 1);
      setNavigationRevision(v => v + 1);
    })().catch(() => { /* kept on the device; tried again on the next change or reconnect */ }).finally(() => { flushingProjects.current = false; });
  }, [remoteBlocked, profile?.scope, writer.ready, sendable]);
  // A move made offline that would change who can read the note waits for the person (storyboard §7).
  const confirmOp = async (op: ProjectOp, yes: boolean) => {
    if (!profile?.scope || op.kind !== "assign") return;
    try {
      if (yes) await assignProject(op.noteId, op.projectId);
    } catch (e) { setError(projectError(e, "Could not move the note. Try again.")); return; }
    setProjectCache(await updateProjectCache(profile.scope, c => ({ ...c, queue: (c.queue ?? []).filter(x => x.id !== op.id) })));
    setProjectsRevision(v => v + 1);
    setNavigationRevision(v => v + 1);
  };
  const localProjects: LocalProjects | undefined = projectCache && profile?.scope && writer.ready ? {
    projects: projectCache.projects,
    waiting: new Set(queuedOps.flatMap(op => op.kind === "assign" ? [] : [op.projectId])),
    create: name => queueProjectOp({ id: id(), kind: "create", projectId: id(), name }),
    update: (projectId, change) => queueProjectOp({ id: id(), kind: "update", projectId, baseRevision: baseRevision(projectCache, projectId), ...change }),
  } : undefined;
  // Notes that asked for a project offline are checked again after syncing, until each one is on the server.
  const waitingIntents = !!projectCache && Object.keys(projectCache.intents).length > 0;
  useEffect(() => {
    if (remoteBlocked || !waitingIntents || syncBusy) return;
    const timer = setTimeout(() => setProjectsRevision(v => v + 1), 1500);
    return () => clearTimeout(timer);
  }, [remoteBlocked, waitingIntents, syncBusy, navigationRevision]);
  const composing = useRef(false);
  const mounted = useRef(true);
  const openGeneration = useRef(0);
  const attachmentPending = useRef(false);
  const onAttachmentPending = useCallback((pending: boolean) => {
    attachmentPending.current = pending;
    if (pending) openGeneration.current++;
    else setError(message => message === attachmentWarning ? '' : message);
  }, []);
  useEffect(() => {
    const changed = () => { setNetworkOffline(!navigator.onLine); nextBackground.current = 0; nextPull.current = 0; nextDeferred.current = 0; if (!navigator.onLine) { setSessionPaused(true); live.current.remoteBlocked = true; } };
    window.addEventListener('online', changed); window.addEventListener('offline', changed);
    return () => { window.removeEventListener('online', changed); window.removeEventListener('offline', changed); };
  }, []);
  useEffect(() => { void registerOfflineShell(); }, []);
  useEffect(() => {
    let active = true;
    if (!profile || !writer.ready) { setRemoteMarkers([]); return; }
    void readDeferred(profile.scope).then(value => { if (active) setRemoteMarkers(value); }).catch(() => { if (active) setError('Could not read pending updates. Your notes are still available here.'); });
    return () => { active = false; };
  }, [profile?.scope, writer.ready]);
  useEffect(() => { if (!offline) { expired.current = false; setSessionPaused(false); } }, [offline, userId, workspaceId]);
  useEffect(() => {
    if (profile && !device.busy && !device.error && current.current && !flight.current && !conflictRef.current) {
      setStatus(dirty.current || pendingPayload.current ? 'Saved on device · Unsent' : 'Saved to server · On device');
    }
  }, [profile, device.busy, device.error]);
  const menuButton = useRef<HTMLButtonElement>(null);
  const focusAfterOpen = useRef<"title" | "body" | null>(null);
  // Full width per note, on this device (frame 2's ⋯ menu).
  const [fullWidth, setFullWidth] = useState<Set<string>>(() => readFullWidth());
  const flipFullWidth = (noteID: string) => setFullWidth(old => {
    const next = toggleFullWidth(old, noteID);
    try { localStorage.setItem(FULL_WIDTH_KEY, JSON.stringify([...next])); } catch { /* per-device convenience */ }
    return next;
  });
  // ⌘[ / ⌘] move through the notes opened in this tab (frame 6).
  const history = useRef<NoteHistory>({ stack: [], index: -1 });
  const historyStep = useRef(false);
  // "Saving…" appears only once saving has taken a second; ⌘S saves now and briefly says "Saved".
  const [savingShown, setSavingShown] = useState(false);
  const [savedFlash, setSavedFlash] = useState(false);
  const titleField = useRef<HTMLTextAreaElement>(null);
  useLayoutEffect(() => {
    const field = titleField.current;
    if (!field) return;
    const resize = () => {
      field.style.height = '0px';
      field.style.height = `${field.scrollHeight}px`;
    };
    resize();
    const observer = new ResizeObserver(resize);
    observer.observe(field);
    return () => observer.disconnect();
  }, [note?.title, note?.id, conflict]);
  const editor = useEditor({
    extensions,
    content: blank().content,
    editorProps: {
      attributes: {
        "aria-label": "Note body",
        role: "textbox",
        "aria-multiline": "true",
      },
      handleDOMEvents: {
        compositionstart: () => {
          composing.current = true;
          return false;
        },
        compositionend: () => {
          composing.current = false;
          setVersion((v) => v + 1);
          return false;
        },
      },
    },
    onUpdate: ({ editor }) => {
      if (!current.current || recoveryOpen.current) return;
      { const json = savedContent(editor.getJSON()); current.current = { ...current.current, content: json, schemaVersion: schemaVersionFor(json) }; }
      dirty.current = true;
      setNote({ ...current.current });
      setStatus("Unsaved changes");
      scheduleDevice();
      setVersion((v) => v + 1);
    },
  });
  const [linkWarnings, setLinkWarnings] = useState<{id: string; title: string; reason: string}[]>([]);
  useEffect(() => {
    if (!notesInFolder) return;
    return trackUnsavedNotes(() => {
      const ids = device.records.filter(record => record.dirty || record.pending || record.conflict).map(record => record.note.id);
      if (current.current && (dirty.current || pendingPayload.current || conflictRef.current)) ids.unshift(current.current.id);
      return Array.from(new Set(ids));
    });
  }, [notesInFolder, device.records]);
  useEffect(() => {
    if (!notesInFolder || offline) return;
    let active = true;
    void request('/api/v1/notes-folder/link-warnings').then(data => {
      if (active && Array.isArray(data.warnings)) setLinkWarnings(data.warnings);
    }).catch(() => {});
    return () => { active = false; };
  }, [notesInFolder, offline, navigationRevision, projectsRevision]);
  useLayoutEffect(() => {
    editor?.setEditable(!note?.readOnly && !recoveryMode && !reconciling && !writerBlocked && !pending && !deviceAction && !accountLocked, false);
    if (titleField.current) titleField.current.readOnly = !!note?.readOnly || !!recoveryMode || reconciling || writerBlocked || pending || deviceAction || accountLocked;
  });
  const install = useCallback(
    (n: Note, isDirty = false, cache = true) => {
      if (attachmentPending.current) { setError(attachmentWarning); return; }
      if (current.current?.id !== n.id) setLastEditedBy('');
      current.current = n;
      dirty.current = isDirty;
      pendingPayload.current = null;
      updateConflict(null);
      serverMissing.current = false;
      setNote(n);
      setStatus(isDirty ? "Unsaved changes" : "Saved to server");
      if (cache && profile) {
        device.schedule({ note: n, dirty: isDirty, pending: null, conflict: null });
        setStatus('Saving on device…');
      }
      editor?.commands.setContent(n.content, { emitUpdate: false });
      setVersion((v) => v + 1);
      if (!historyStep.current) history.current = pushHistory(history.current, n.id);
      historyStep.current = false;
      if (n.revision > 0) { try { localStorage.setItem(lastNoteKey(userId, workspaceId), n.id); } catch { /* per-device convenience */ } }
      const row = pendingRow.current;
      pendingRow.current = null;
      if (row?.id === n.id) setTimeout(() => runRowAction(row.action), 0);
      // Opened from the palette: put the caret in the note (the title when it is new and empty).
      const focusTarget = focusAfterOpen.current;
      focusAfterOpen.current = null;
      if (focusTarget) {
        // The title field renders with the note; wait for it (a few frames at most) before moving the caret.
        let tries = 0;
        const place = () => {
          if (current.current?.id !== n.id) return;
          const field = titleField.current;
          if (focusTarget === "title" && !n.title) {
            if (field && field.isConnected) field.focus();
            else if (++tries < 20) setTimeout(place, 25);
          } else editor?.commands.focus("start");
        };
        setTimeout(place, 0);
      }
    },
    [editor, profile, device.schedule, userId, workspaceId],
  );
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; openGeneration.current++; };
  }, []);
  useEffect(() => {
    const handler = (e: BeforeUnloadEvent) => {
      if ((profile ? device.uncommitted() : dirty.current || pendingPayload.current) || flight.current || attachmentPending.current) {
        e.preventDefault();
        e.returnValue = "";
      }
    };
    window.addEventListener("beforeunload", handler);
    return () => window.removeEventListener("beforeunload", handler);
  }, [profile, device.uncommitted]);
  const save = useCallback(async (explicit = false) => {
    const n = current.current;
    if (
      !n ||
      remoteBlocked ||
      deviceAction ||
      syncing.current ||
      serverMissing.current ||
      (!explicit && manualSave.current) ||
      flight.current ||
      conflictRef.current ||
      expired.current ||
      composing.current ||
      recoveryOpen.current ||
      (!dirty.current && !pendingPayload.current && !device.hasFailure())
    )
      return;
    if (!dirty.current && !pendingPayload.current) {
      try { await device.flush(snapshot()); if (current.current) setNote({ ...current.current }); setStatus('Saved to server · On device'); }
      catch (reason) { setError(reason instanceof Error ? reason.message : 'Device save failed. Download a copy.'); }
      return;
    }
    const savingScope = profile?.scope;
    const savingGeneration = openGeneration.current;
    const payload = prepareSave(n, pendingPayload.current, undefined, startProjects.current.get(n.id) ?? projectCache?.intents[n.id]);
    pendingPayload.current = payload;
    flight.current = true;
    setStatus("Saving…");
    setError("");
    try {
      if (profile) await device.flush(snapshot());
      if (!mounted.current || live.current.remoteBlocked || expired.current || !navigator.onLine ||
          live.current.scope !== savingScope || live.current.userId !== userId || live.current.workspaceId !== workspaceId ||
          savingGeneration !== openGeneration.current || current.current?.id !== n.id) {
        throw new Error('Reconnect and verify the matching account before saving.');
      }
      const data = await request("/api/v1/notes/" + n.id, {
        method: "PUT",
        headers: { "Content-Type": "application/json", 'X-Mindmax-User': userId, 'X-Mindmax-Workspace': workspaceId },
        body: JSON.stringify(payload),
      });
      if (
        !validNote(data.note) ||
        data.note.id !== n.id ||
        data.note.revision !== payload.expectedRevision + 1
      )
        throw new Error("Invalid save acknowledgement");
      const saved = data.note;
      pendingPayload.current = null;
      const now = current.current;
      if (now && now.id === n.id) {
        const acknowledged = acknowledgeSave(now, payload, saved);
        current.current = acknowledged.note;
        dirty.current = acknowledged.dirty;
        if (profile) await device.flush(snapshot());
        manualSave.current = false;
        nextForeground.current = 0;
        setNote({ ...current.current });
        setStatus(profile ? (dirty.current ? "Saved on device · Unsent" : "Saved to server · On device") : dirty.current ? "Unsaved changes" : "Saved to server");
        setVersion((v) => v + 1);
        setNavigationRevision(v => v + 1);
        if (payload.expectedRevision === 0 && dayParents.current.has(n.id)) void placeDay(n.id, dayParents.current.get(n.id)!);
        if (payload.expectedRevision === 0) {
          void recordView(n.id)
            .then(() => { if (mounted.current) setNavigationRevision(v => v + 1); })
            .catch(() => { if (mounted.current && current.current?.id === n.id) setError("Note saved, but could not record the recent visit."); });
        }
      }
    } catch (e: any) {
      if (
        e.status === 409 &&
        validNote(e.data?.note) &&
        e.data.note.id === n.id
      ) {
        pendingPayload.current = null;
        updateConflict(e.data.note);
        if (profile) {
          try { await device.flush(snapshot()); }
          catch { setError('Both versions remain open, but the device save failed. Download your copy.'); }
        }
        setStatus("Conflict");
      } else {
        if (e.status === 401) await pauseIdentity();
        if (e.status === 404) { serverMissing.current = true; missingIDs.current.add(n.id); }
        if (e.status === 400 || e.status === 413 || e.status === 422) rejectedIDs.current.add(n.id);
        manualSave.current = e.status === 401 || e.status === 404 || !retainSaveIntent(e.status);
        nextForeground.current = Date.now() + 5000;
        const retain = retainSaveIntent(e.status);
        if (retain && e.status !== 401 && !device.hasFailure()) setSessionPaused(true);
        if (!retain) {
          pendingPayload.current = null;
          if (profile) { try { await device.flush(snapshot()); } catch { /* local save failure remains visible */ } }
        }
        setStatus("Failed to save");
        const reason = typeof e.data?.error === "string" ? e.data.error.slice(0, 300) : "The server rejected this note.";
        setError(
          e.status === 404
            ? "This note is no longer available on the server. Your device draft is kept. Download or copy it into a new note."
            : e.status === 401
            ? "Your session changed or expired. Your edits remain here. Reconnect to verify your account, or download a copy."
            : !retain
              ? `${reason} Correct the note and save again, or download your copy.`
              : profile && !device.hasFailure()
                ? "Connection interrupted. Your unchanged save request will retry automatically when the account can be verified."
                : "Save failed. Retry the same save or download your copy.",
        );
      }
    } finally {
      flight.current = false;
      setVersion(v => v + 1);
    }
  }, [conflict, profile, remoteBlocked, deviceAction, device.flush, userId, workspaceId]);
  useEffect(() => {
    if (
      !note ||
      remoteBlocked ||
      manualSave.current ||
      device.hasFailure() ||
      (!dirty.current && !pendingPayload.current) ||
      conflictRef.current ||
      expired.current ||
      composing.current
    )
      return;
    const timer = setTimeout(() => void save(), Math.max(800, nextForeground.current - Date.now()));
    return () => clearTimeout(timer);
  }, [version, note, save, conflict, remoteBlocked]);
  const allow = () => {
    if (opening.current) return false;
    if (syncing.current && !pulling.current) { setError('Finishing background save. Try opening the note again in a moment.'); return false; }
    if (pending || recoveryOpen.current || writerBlocked || deviceAction || accountLocked) return false;
    if (profile) {
      if (device.busy || device.uncommitted() || flight.current) { setError('Wait for the device save to finish, or download a copy if saving failed.'); return false; }
      return !attachmentPending.current;
    }
    if (attachmentPending.current) { setError(attachmentWarning); return false; }
    return !(dirty.current || flight.current || pendingPayload.current) ||
      (!flight.current && window.confirm("Discard unsaved changes? This cannot be undone."));
  };
  async function open(n: Summary) {
    if (remoteBlocked || !allow()) return;
    opening.current = true;
    const generation = ++openGeneration.current;
    const previous = current.current;
    try {
      if (profile) {
        const local = await device.read(n.id);
        if (!mounted.current || generation !== openGeneration.current) return;
        if (local && (local.dirty || local.pending || local.conflict)) {
          if (current.current !== previous || device.uncommitted() || flight.current) throw new Error('New edits must finish saving before opening another note.');
          installDevice(local); return;
        }
      }
      const data = await request("/api/v1/notes/" + n.id);
      if (!mounted.current || generation !== openGeneration.current) return;
      if (flight.current) { setError("Wait for the current save before opening another note."); return; }
      if (profile && (current.current !== previous || device.uncommitted())) { setError('Finish saving the edits made while opening this note, then open it again.'); return; }
      if (current.current !== previous && !window.confirm("Discard changes made while opening this note?")) return;
      if (!validNote(data.note) || data.note.id !== n.id)
        throw new Error("Invalid note");
      manualSave.current = false;
      install(data.note);
      setLastEditedBy(typeof data.lastEditedBy === 'string' ? data.lastEditedBy : '');
      void recordView(n.id).then(() => setNavigationRevision(v => v + 1)).catch(() => { if (mounted.current) setError("Note opened, but could not record the recent visit."); });
      setDrawer(false);
      setError("");
    } catch (e: any) {
      if (!mounted.current || generation !== openGeneration.current) return;
      if (e.status === 401) await pauseIdentity();
      if (profile && e.status === 404) {
        try { await device.removeClean(n.id); }
        catch { setError('This note is unavailable, and its saved copy could not update. Download your open note and retry after local saving recovers.'); return; }
      }
      setError(e instanceof Error && !('status' in e) ? e.message : "Could not open this note.");
    } finally { opening.current = false; }
  }
  function installDevice(record: DeviceRecord) {
    install(record.note, record.dirty, false);
    pendingPayload.current = record.pending;
    updateConflict(record.conflict);
    serverMissing.current = retainedDraftIds(missingIDs.current, remoteMarkers, device.records).has(record.note.id);
    manualSave.current = serverMissing.current || rejectedIDs.current.has(record.note.id);
    setSessionPaused(true);
    nextBackground.current = 0;
    setStatus(record.conflict ? 'Conflict · Both versions on device' : record.dirty || record.pending ? 'Saved on device · Unsent' : 'Saved copy on device');
    setDrawer(false); setError(serverMissing.current ? 'This note is no longer available on the server. Download your draft or save it as a separate note.' : manualSave.current ? 'This note could not sync. Edit it or download a copy, then save again.' : '');
  }
  async function openDevice(noteID: string) {
    if (!allow()) return;
    opening.current = true;
    const generation = ++openGeneration.current;
    const previous = current.current;
    try {
      const record = await device.read(noteID);
      if (generation !== openGeneration.current || !mounted.current) return;
      if (current.current !== previous || device.uncommitted() || flight.current) throw new Error('Finish saving the new edits before opening this device copy.');
      if (!record) throw new Error('This device copy is no longer available.');
      installDevice(record);
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Could not read this device note.'); }
    finally { opening.current = false; }
  }
  // New notes started from the sidebar while a project is selected start in it (sent with their first save).
  const startProjects = useRef(new Map<string, string>());
  /** A new note starts in `projectId` only when it is made from that project's section (UI refresh). */
  function create(title = "", projectId?: string) {
    if (!allow()) return;
    openGeneration.current++;
    manualSave.current = false;
    const fresh = { ...blank(), title: Array.from(title.replace(/[\r\n]+/g, " ")).slice(0, 300).join("") };
    const project = projectId ? newNoteProject(projectId, projectChoices) : undefined;
    if (project) {
      startProjects.current.set(fresh.id, project);
      // Kept on the device so the first save carries it even after a reload or from the background outbox.
      if (profile?.scope && writer.ready) void updateProjectCache(profile.scope, c => ({ ...c, intents: { ...c.intents, [fresh.id]: project } })).then(setProjectCache, () => {});
    }
    install(fresh, true);
    setDrawer(false);
    setError("");
  }
  // New meeting (storyboard §10): a note holding an empty meeting block, saved on the server first so the block can
  // record at once. Recording still starts only when Record is pressed.
  const [meetingStarting, setMeetingStarting] = useState(false);
  async function newMeeting(projectId?: string) {
    if (localMode || remoteBlocked || meetingStarting || !allow()) return;
    setMeetingStarting(true);
    setError("");
    const content = { type: "doc", content: [{ type: "meetingBlock", attrs: { meetingId: null } }, { type: "paragraph", attrs: { id: id() } }] };
    const noteID = id();
    try {
      const data = await request("/api/v1/notes/" + noteID, {
        method: "PUT",
        headers: { "Content-Type": "application/json", 'X-Mindmax-User': userId, 'X-Mindmax-Workspace': workspaceId },
        body: JSON.stringify({ mutationId: id(), expectedRevision: 0, title: defaultMeetingTitle(), schemaVersion: schemaVersionFor(content), content, ...(projectId ? { projectId } : {}) }),
      });
      if (!validNote(data.note) || data.note.id !== noteID) throw new Error("Invalid note");
      setNavigationRevision(v => v + 1);
      setArea("notes");
      await open(data.note);
    } catch (e: any) {
      if (e?.status === 401) await pauseIdentity();
      setError("Could not start a meeting note. Check the connection and try again.");
    } finally { setMeetingStarting(false); }
  }
  // Add meeting (storyboard §10): appends a meeting block to the open, saved note.
  function addMeeting() {
    if (!editor || !editor.isEditable || localMode || !current.current || current.current.revision === 0) return;
    editor.chain().focus("end").insertContent([{ type: "meetingBlock", attrs: { meetingId: null } }, { type: "paragraph", attrs: { id: id() } }]).scrollIntoView().run();
  }
  // target: a sidebar row's note to move to trash without opening it (the open note otherwise).
  const [recoveryTarget, setRecoveryTarget] = useState<NavigationItem | null>(null);
  function showRecovery(mode: RecoveryProps['mode'], target?: NavigationItem) {
    if (remoteBlocked || syncing.current || device.busy || device.uncommitted() || recoveryOpen.current) return;
    if (pending || navigationBusy.current || dirty.current || flight.current || pendingPayload.current || conflict || composing.current || attachmentPending.current) {
      setError('Finish the current action and save your edits before opening history or trash.');
      setDrawer(false);
      return;
    }
    if (mode === 'trash-note' && target) {
      trashedFrom.current = { id: target.id, parentId: target.parentId };
    } else if (mode !== 'trash' && (!current.current || current.current.revision === 0)) return;
    else if (mode === 'trash-note' && current.current) {
      const noteID = current.current.id;
      trashedFrom.current = null;
      void navigationDetail(noteID).then(d => { trashedFrom.current = { id: noteID, parentId: d.item.parentId }; }, () => {});
    }
    recoveryOpen.current = true;
    openGeneration.current++;
    setError('');
    setRecoveryTarget(mode === 'trash-note' && target ? target : null);
    setRecoveryMode(mode);
  }
  // Where a note sat before Move to Trash, so Undo can put it back (restore-trash returns it to the top level).
  const trashedFrom = useRef<{ id: string; parentId: string | null } | null>(null);
  async function undoTrash(trashed: Note) {
    const restored = await sendRecovery(prepareRecovery('restore-trash', trashed));
    const from = trashedFrom.current?.id === trashed.id ? trashedFrom.current.parentId : null;
    if (from) { try { await navigationMutation(trashed.id, "", "PATCH", { expectedParentId: null, parentId: from }); } catch { /* stays at the top level */ } }
    if (profile) { try { await device.flush({ note: restored, dirty: false, pending: null, conflict: null }); } catch { /* the next pull refreshes it */ } }
    setNavigationRevision(v => v + 1);
    setArea("notes");
    if (!current.current) await open(restored);
  }
  function closeRecovery() {
    recoveryOpen.current = false;
    setRecoveryMode(null);
    setRecoveryTarget(null);
  }
  function clearNote() {
    current.current = null;
    dirty.current = false;
    pendingPayload.current = null;
    setNote(null);
    updateConflict(null);
    setStatus('');
    editor?.commands.setContent(blank().content, { emitUpdate: false });
  }
  async function appliedRecovery(action: RecoveryAction, restored: Note) {
    setReconciling(true);
    let retained: DeviceRecord | null = null;
    try {
      if (profile) {
        const local = await device.read(restored.id);
        if (local && (local.dirty || local.pending || local.conflict)) retained = local;
        if (action === 'trash') await device.removeClean(restored.id);
        if (action !== 'trash' && !retained) await device.flush({ note: restored, dirty: false, pending: null, conflict: null });
      }
    } catch (reason) {
      closeRecovery();
      setSessionPaused(true);
      setError('The server action succeeded, but device copies could not update. Download your open note and retry after local saving recovers.');
      return;
    } finally { setReconciling(false); }

    closeRecovery();
    setDrawer(false);
    setError('');
    if (action === 'trash') { if (current.current?.id === restored.id) { clearNote(); setStatus(''); } toasts.show(`Moved “${restored.title || "Untitled"}” to Trash`, () => undoTrash(restored)); }
    else if (retained) installDevice(retained);
    else { install(restored, false, false); setStatus(''); toasts.show(action === 'restore-trash' ? `Restored “${restored.title || "Untitled"}”` : 'Restored an earlier version'); }
    setNavigationRevision(v => v + 1);
    setAttachmentRefresh(v => v + 1);
  }
  async function discardRecovery() {
    const previous = current.current;
    setRecoveryMode(null);
    setReconciling(true);
    try {
      if (previous) {
        const data = await request('/api/v1/notes/' + previous.id);
        if (!validNote(data.note) || data.note.id !== previous.id) throw new Error('Invalid note');
        if (profile) await device.flush({ note: data.note, dirty: false, pending: null, conflict: null });
        install(data.note, false, false);
      }
      setError('Pending request discarded. Current state refreshed; this did not undo a server change.');
    } catch (error: unknown) {
      if (error && typeof error === 'object' && 'status' in error && error.status === 404) {
        if (profile && previous) { try { await device.removeClean(previous.id); } catch { setError('Could not invalidate the device copy. Reopen after device storage recovers.'); return; } }
        clearNote();
        setError('This note is unavailable. Check Trash for its current state.');
      } else setError('Could not refresh the current state. Reopen the note before editing.');
    } finally {
      recoveryOpen.current = false;
      setReconciling(false);
      setNavigationRevision(v => v + 1);
      setAttachmentRefresh(v => v + 1);
    }
  }
  function freezeEditing() {
    editor?.setEditable(false, false);
    if (titleField.current) titleField.current.readOnly = true;
  }
  async function reconnect() {
    if (syncing.current || flight.current || device.busy || deviceAction || recoveryOpen.current) return;
    if (identityLocked.current && !identityDurable.current && !window.confirm('Download your open draft before continuing. Device saving failed, and checking another account may close this unsaved draft. Continue?')) return;
    if (!profile && (dirty.current || pendingPayload.current || conflictRef.current) && !window.confirm(
      'Download your open draft before continuing. It is not saved on this device. If a different account is signed in, checking the account will close this draft and discard these unsaved edits. Continue with the account check?',
    )) return;
    freezeEditing(); setDeviceAction(true);
    try {
      if (profile && current.current && !identityLocked.current) await device.flush(snapshot());
      await onReconnect(); identityLocked.current = false; setAccountLocked(false); expired.current = false; setSessionPaused(false); manualSave.current = !!current.current && rejectedIDs.current.has(current.current.id); setNetworkOffline(!navigator.onLine); setError(''); setStatus('Connected'); nextBackground.current = 0; setVersion(v => v + 1); }
    catch (reason) { setError(reason instanceof Error && !(reason instanceof TypeError) ? reason.message : 'Could not reconnect. Your device copies remain available. Try again when the server is reachable.'); }
    finally { setDeviceAction(false); }
  }
  async function pauseIdentity() {
    live.current.remoteBlocked = true;
    identityLocked.current = true;
    expired.current = true;
    setAccountLocked(true); setSessionPaused(true);
    freezeEditing();
    identityDurable.current = !current.current;
    try {
      if (profile && current.current) await device.flush(snapshot());
      identityDurable.current = true;
    } catch { /* keep the current draft and its export available */ }
    try { await lockLastProfile(); } catch { /* in-memory account gate remains closed */ }
    setError('Your account changed or expired. Your draft is kept here. Sign in to the matching account to continue, or download your copy.');
  }
  automaticPump.current = async () => {
    if (!profile || !writer.ready || !mounted.current || identityLocked.current || expired.current ||
        syncing.current || flight.current || pending || deviceAction || recoveryOpen.current || navigationBusy.current || opening.current ||
        !navigator.onLine || Date.now() < nextBackground.current) return;
    const hasOutbox = device.records.some(record =>
      record.note.id !== current.current?.id && (record.dirty || record.pending) && !record.conflict && !missingIDs.current.has(record.note.id) && !rejectedIDs.current.has(record.note.id),
    );
    const marker = Date.now() >= nextDeferred.current ? remoteMarkers.find(item => {
      const record = device.records.find(candidate => candidate.note.id === item.noteId);
      if (record && (record.dirty || record.pending || record.conflict)) return false;
      if (current.current?.id === item.noteId && (dirty.current || pendingPayload.current || conflictRef.current || composing.current || device.uncommitted())) return false;
      return true;
    }) : undefined;
    const isPull = !offline && !sessionPaused && !hasOutbox && !marker && Date.now() >= nextPull.current;
    if (!offline && !sessionPaused && !hasOutbox && !marker && !isPull) return;
    syncing.current = true; pulling.current = isPull;
    if (!isPull) setSyncBusy(true);
    const scope = profile.scope;
    try {
      if (offline || sessionPaused) {
        // A quiet matching check keeps typing available. A mismatched account is
        // rejected by App before changing identity, then we durably pause here.
        if (current.current) await device.flush(snapshot());
        await onReconnect(true);
        if (!mounted.current || live.current.scope !== scope) return;
        setNetworkOffline(false); setSessionPaused(false); expired.current = false;
        manualSave.current = !!current.current && rejectedIDs.current.has(current.current.id); nextForeground.current = 0;
        nextBackground.current = Date.now() + 3000;
        retryDelay.current = 3000;
        return;
      }
      if (!hasOutbox && marker) {
        const before = current.current;
        const selected = before?.id === marker.noteId;
        const cached = device.records.find(record => record.note.id === marker.noteId);
        const update = cached || selected
          ? await fetchDeferredState(profile, marker)
          : { noteId: marker.noteId, kind: 'trash' as const, revision: marker.revision };
        const unchanged = () => mounted.current && live.current.scope === scope && !live.current.remoteBlocked && !flight.current && !identityLocked.current && !opening.current &&
          (!selected || (current.current === before && !dirty.current && !pendingPayload.current && !conflictRef.current && !composing.current && !device.uncommitted()));
        if (!unchanged()) { nextDeferred.current = Date.now() + 3000; return; }
        const refreshEditor = !!selected && (update.kind === 'trash' || (update.note && before && update.note.revision > before.revision));
        const selection = refreshEditor && editor ? { from: editor.state.selection.from, to: editor.state.selection.to } : null;
        const scrollY = window.scrollY;
        if (refreshEditor) { freezeEditing(); setDeviceAction(true); }
        try {
          const result = await resolveDeferred(scope, marker, update, unchanged, () => current.current?.id ?? null);
          if (!mounted.current || live.current.scope !== scope) return;
          if (selected && refreshEditor && result.status === 'applied' && current.current === before) {
            if (result.note) {
              install(result.note, false, false);
              if (selection && editor) {
                const end = Math.max(1, editor.state.doc.content.size - 1);
                editor.commands.setTextSelection({ from: Math.min(selection.from, end), to: Math.min(selection.to, end) });
                window.scrollTo({ top: scrollY });
              }
              setStatus('Saved');
            }
            else { clearNote(); setError(update.outside ? 'This file was removed from the notes folder.' : 'This note was moved to Trash on another device.'); }
          }
          if (result.status === 'applied') { await device.refresh(); setNavigationRevision(v => v + 1); }
          setRemoteMarkers(await readDeferred(scope));
          nextDeferred.current = Date.now() + (result.status === 'applied' ? 0 : 3000);
        } finally { if (refreshEditor && mounted.current) setDeviceAction(false); }
        nextBackground.current = Date.now() + 300;
        retryDelay.current = 3000;
        return;
      }
      if (isPull) {
        const generation = openGeneration.current;
        const result = await pullCachedChanges(profile, () => mounted.current && live.current.scope === scope && !live.current.remoteBlocked && !identityLocked.current && !opening.current && openGeneration.current === generation, () => current.current?.id ?? null);
        if (result.status === 'identity') { if (mounted.current && live.current.scope === scope) await pauseIdentity(); return; }
        for (const noteID of result.upserts) {
          missingIDs.current.delete(noteID);
          if (serverMissing.current && current.current?.id === noteID) { serverMissing.current = false; manualSave.current = false; nextForeground.current = 0; setError(''); }
        }
        if (result.status === 'changed' || result.status === 'more') {
          await device.refresh();
          if (mounted.current && live.current.scope === scope) { setRemoteMarkers(await readDeferred(scope)); setNavigationRevision(v => v + 1); }
        }
        nextPull.current = Date.now() + (result.status === 'more' ? 300 : 15000);
        nextBackground.current = Date.now() + 300;
        retryDelay.current = 3000;
        return;
      }
      const result = await syncDeviceNotes({
        profile,
        active: () => mounted.current && live.current.scope === scope && !live.current.remoteBlocked && !flight.current && !identityLocked.current,
        selectedId: () => current.current?.id ?? null,
        excludeId: noteID => missingIDs.current.has(noteID) || rejectedIDs.current.has(noteID),
      });
      if (result.status === 'identity') { if (mounted.current && live.current.scope === scope) await pauseIdentity(); return; }
      for (const outcome of result.outcomes) {
        if (outcome.status === 'missing') missingIDs.current.add(outcome.id);
        if (outcome.status === 'rejected') rejectedIDs.current.add(outcome.id);
      }
      if (result.outcomes.some(outcome => outcome.status === 'saved')) setNavigationRevision(v => v + 1);
      if (result.outcomes.some(outcome => outcome.status === 'missing')) setError('A note is no longer available on the server. Its local copy is kept for download.');
      if (result.outcomes.some(outcome => outcome.status === 'rejected')) setError('A note could not sync. Open it to correct the content or download a copy.');
      if (mounted.current && live.current.scope === scope) await device.refresh();
      nextBackground.current = Date.now() + (result.status === 'retry' ? retryDelay.current : 3000);
      retryDelay.current = result.status === 'retry' ? Math.min(retryDelay.current * 2, 30000) : 3000;
    } catch (reason) {
      if ((reason instanceof DeviceIdentityChangedError || (reason && typeof reason === 'object' && 'status' in reason && (reason.status === 401 || reason.status === 403))) && mounted.current && live.current.scope === scope) await pauseIdentity();
      else {
        nextBackground.current = Date.now() + retryDelay.current;
        retryDelay.current = Math.min(retryDelay.current * 2, 30000);
      }
    } finally {
      syncing.current = false; pulling.current = false;
      if (mounted.current) { setSyncBusy(false); setVersion(v => v + 1); }
    }
  };
  useEffect(() => {
    const timer = setInterval(() => void automaticPump.current(), 1000);
    return () => clearInterval(timer);
  }, []);
  pollFolder.current = async () => {
    const available = () => mounted.current && !live.current.remoteBlocked && !flight.current && !syncing.current &&
      !opening.current && !navigationBusy.current && !recoveryOpen.current && !attachmentPending.current &&
      !identityLocked.current && !expired.current && !deviceActionRef.current;
    if (!notesInFolder || folderPolling.current || !available()) return;
    folderPolling.current = true;
    const selected = current.current && current.current.revision > 0 ? current.current : null;
    const initialOpen = openGeneration.current;
    try {
      const activity = await readFolderActivity(selected, { 'X-Mindmax-User': userId, 'X-Mindmax-Workspace': workspaceId });
      if (!available() || live.current.userId !== userId || live.current.workspaceId !== workspaceId) return;
      if (folderGeneration.current !== activity.generation) {
        folderGeneration.current = activity.generation;
        setNavigationRevision(v => v + 1);
        setProjectsRevision(v => v + 1);
      }
      if (composing.current || initialOpen !== openGeneration.current) return;
      const action = folderAction(selected, current.current, activity,
        !!(dirty.current || pendingPayload.current || conflictRef.current));
      if (action === 'conflict' && activity.note) {
        if (conflictRef.current && conflictRef.current.revision >= activity.note.revision && !serverMissing.current) return;
        serverMissing.current = false;
        missingIDs.current.delete(activity.note.id);
        dirty.current = true;
        updateConflict(activity.note);
        setStatus('Conflict');
        if (profile) {
          try { await device.flush(snapshot()); }
          catch { if (mounted.current) setError('Both versions remain open. Download your draft if device saving is unavailable.'); }
        }
      } else if (action === 'refresh' && activity.note) {
        const selection = editor?.state.selection;
        const scroll = window.scrollY;
        const fresh = { ...activity.note };
        delete fresh.changedOnDisk;
        missingIDs.current.delete(fresh.id);
        install(fresh);
        if (editor && selection) {
          const end = Math.max(1, editor.state.doc.content.size - 1);
          editor.commands.setTextSelection({from: Math.min(selection.from, end), to: Math.min(selection.to, end)});
          window.scrollTo({top: scroll});
        }
        setStatus('Updated from disk');
        setError('');
      } else if (action === 'keep-removed-draft' && selected && !serverMissing.current) {
        serverMissing.current = true;
        missingIDs.current.add(selected.id);
        updateConflict(null);
        dirty.current = true;
        setVersion(v => v + 1);
        setError('This file was removed from the notes folder. Your draft is still here.');
        if (profile) {
          try { await device.flush(snapshot()); }
          catch { if (mounted.current) setError('This file was removed. Keep this draft open or download it while device saving is unavailable.'); }
        }
      } else if (action === 'close-removed') {
        clearNote();
        setError('This file was removed from the notes folder.');
      }
    } catch {
      // Saves and session checks retain their existing error and retry paths.
    } finally {
      folderPolling.current = false;
    }
  };
  useEffect(() => {
    if (!notesInFolder || remoteBlocked) return;
    void pollFolder.current();
    const timer = setInterval(() => void pollFolder.current(), 1200);
    return () => clearInterval(timer);
  }, [notesInFolder, remoteBlocked, userId, workspaceId]);

  async function resolveConflict(choice: 'copy' | 'server') {
    if (!current.current || !conflictRef.current || deviceAction || device.busy || writerBlocked) return;
    if (choice === 'server' && !conflictRef.current.fileConflictDraft && !window.confirm(conflictRef.current.changedOnDisk ? 'Discard your draft and open the file version?' : 'Discard your edits and load the server version?')) return;
    const source = current.current;
    const diskVersion = { ...conflictRef.current };
    delete diskVersion.fileConflictDraft;
    delete diskVersion.changedOnDisk;
    const resolved = choice === 'copy' ? { ...source, id: id(), revision: 0, updatedAt: '' } : diskVersion;
    freezeEditing(); setDeviceAction(true);
    try {
      if (profile) {
        if (choice === 'copy') {
          // Keep both original versions until the new copy has committed.
          await device.flush({ note: resolved, dirty: true, pending: null, conflict: null });
          await device.flush({ note: diskVersion, dirty: false, pending: null, conflict: null });
        } else await device.flush({ note: resolved, dirty: false, pending: null, conflict: null });
      }
      install(resolved, choice === 'copy', false); manualSave.current = false; nextBackground.current = 0;
      setStatus(profile ? 'Saved on device' : choice === 'copy' ? 'Unsaved changes' : 'Saved to server');
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Conflict choice could not save on device. Both versions remain open.'); }
    finally { setDeviceAction(false); }
  }
  async function discardAndSignOut() {
    if (pending || flight.current || syncing.current || recoveryOpen.current || attachmentPending.current || navigationBusy.current || deviceAction) return;
    if (!window.confirm('Permanently discard all unsynced local changes and sign out? Download anything you want to keep first. This removes the open draft, pending saves, conflict copies and all saved copies for this account and workspace from this browser. Unsynced work cannot be recovered. Server notes are unchanged.')) return;
    freezeEditing(); setDeviceAction(true);
    try { await device.discardPending(); await onSignOut(true); }
    finally { if (mounted.current) setDeviceAction(false); }
  }
  // "Open Mindmax on: the last note" (Settings ▸ General), once per sign-in.
  const startedOn = useRef(false);
  useEffect(() => {
    if (startedOn.current || !editor || (profile && !writer.ready)) return;
    if (!localMode && remoteBlocked) return;
    startedOn.current = true;
    if (readStartOn(globalThis.localStorage, startKey(userId, workspaceId)) !== "last") return;
    let last: string | null = null;
    try { last = localStorage.getItem(lastNoteKey(userId, workspaceId)); } catch { /* none */ }
    if (!last || current.current) return;
    if (localMode) void openDevice(last); else void open({ id: last, title: "", revision: 0, updatedAt: "" });
  });
  meetingHost.savedNoteId = () => { const n = current.current; return n && n.revision > 0 && !remoteBlocked ? n.id : null; };
  meetingHost.online = () => !localMode;
  meetingHost.openNote = noteID => { setArea("notes"); void open({ id: noteID, title: "", revision: 0, updatedAt: "" }); };
  meetingHost.openSettings = () => showArea("settings");
  // A link to another imported note opens that note. Other links keep the editor's behaviour.
  function followNoteLink(e: React.MouseEvent) {
    if (e.button !== 0 || e.metaKey || e.ctrlKey || e.shiftKey || e.altKey) return;
    const a = (e.target as HTMLElement).closest?.("a[href]");
    const id = noteLinkTarget(a?.getAttribute("href"));
    if (!id || remoteBlocked) return;
    e.preventDefault();
    meetingHost.openNote(id);
  }
  useEffect(() => {
    if (!recordingMeeting) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener("beforeunload", warn);
    return () => window.removeEventListener("beforeunload", warn);
  }, [recordingMeeting]);
  const savingNow = !!note && (flight.current || dirty.current || !!pendingPayload.current || (!!profile && (device.busy || device.uncommitted())) || syncBusy);
  useEffect(() => {
    if (!savingNow) { setSavingShown(false); return; }
    const timer = setTimeout(() => setSavingShown(true), 1000);
    return () => clearTimeout(timer);
  }, [savingNow]);
  useEffect(() => {
    if (!savedFlash) return;
    const timer = setTimeout(() => setSavedFlash(false), 1500);
    return () => clearTimeout(timer);
  }, [savedFlash]);
  const retainedIds = retainedDraftIds(missingIDs.current, remoteMarkers, device.records);
  // Header status (frame 2): nothing when saved and online; "Saving…" only after a second; attention states always.
  const saveFailed = status === "Failed to save" && !!note;
  const headerStatus = <span role="status" className="notes-status">{
    accountLocked || conflict ? <button type="button" className="notes-status-attention" onClick={() => { if (accountLocked) void reconnect(); else document.querySelector<HTMLElement>(".notes-conflict h1")?.scrollIntoView?.(); }}>Needs attention</button>
    : device.error ? "Couldn't save on this device"
    : saveFailed ? <>Couldn't save · <button type="button" className="notes-status-retry" disabled={remoteBlocked || syncBusy || flight.current || !!recoveryMode || reconciling || deviceAction || serverMissing.current} onClick={() => void save(true)}>Retry</button></>
    : localMode ? (profile && note ? "Offline · saved on this device" : "Offline")
    : status === 'Updated from disk' ? status
    : savingShown ? "Saving…"
    : savedFlash ? "Saved" : ""}</span>;
  const download = (format: ExportFormat) => { if (note) void (format === "json" ? Promise.resolve(undefined) : lookupMeetings(note)).then(meetings => downloadNote(note, format, meetings)); };
  // Note templates (D4, docs/design/templates-task-filters-storyboard.md).
  const slashRange = useRef<{ from: number; to: number } | null>(null);
  const [templatePicker, setTemplatePicker] = useState(false);
  const [starterOffer, setStarterOffer] = useState<{ templatesId: string | null; existing: string[]; origin: "palette" | "slash" | null } | null>(null);
  const [noteDetailItem, setNoteDetailItem] = useState<NavigationItem | null>(null);
  const [paletteStep, setPaletteStep] = useState<"templates" | null>(null);
  const [templateRevision, setTemplateRevision] = useState(0);
  const writeHeaders = { "Content-Type": "application/json", 'X-Mindmax-User': userId, 'X-Mindmax-Workspace': workspaceId };
  const loadTemplates = useCallback(async (): Promise<TemplateList> => {
    if (localMode) {
      const cached = readCachedList(userId, workspaceId);
      if (!cached) throw new Error("Templates are not saved on this device.");
      return cached;
    }
    const list = await fetchTemplateList();
    writeCachedList(userId, workspaceId, list);
    return list;
  }, [localMode, userId, workspaceId]);
  // The list is kept on this device so templates work offline and the offline Tasks and Decisions views leave them out.
  useEffect(() => {
    if (localMode) return;
    fetchTemplateList().then(list => writeCachedList(userId, workspaceId, list), () => {});
  }, [localMode, userId, workspaceId, templateRevision]);
  async function readTemplateNote(templateId: string) {
    if (localMode) {
      const record = recordsRef.current.find(r => r.note.id === templateId);
      if (!record) throw new Error("This template is not saved on this device.");
      return { title: record.note.title, content: record.note.content, schemaVersion: record.note.schemaVersion };
    }
    return fetchTemplateNote(templateId);
  }
  /** The first-use offer (frame 3). False when it is not offered (the person chose not to be asked on this device). */
  function offerStarters(origin: "palette" | "slash" | null, list?: TemplateList): boolean {
    if (!list) {
      if (readSetting(dontOfferKey(userId, workspaceId)) === "1") return false;
      if (localMode) { setError("Starter templates need a connection. Reconnect to add them."); return true; }
    }
    setStarterOffer({ templatesId: list?.templatesId ?? null, existing: list?.items.map(i => i.title) ?? [], origin });
    return true;
  }
  async function runStarterOffer(titles: string[]) {
    const offer = starterOffer;
    setStarterOffer(null);
    if (!offer || localMode || remoteBlocked) return;
    try {
      const parent = offer.templatesId ?? await createTemplatesNote(writeHeaders);
      await addStarters(parent, missingStarters(offer.existing).filter(s => titles.includes(s.title)), writeHeaders);
      setTemplateRevision(v => v + 1); setNavigationRevision(v => v + 1);
      if (offer.origin === "palette") { setPaletteStep("templates"); setPaletteOpen(true); }
      else if (offer.origin === "slash" && slashRange.current) setTemplatePicker(true);
    } catch { setError("Could not add the templates. Check the connection and try again."); }
  }
  async function newFromTemplate(template: { id: string; title: string }, typed: string) {
    if (!allow()) return;
    try {
      const src = await readTemplateNote(template.id);
      if (!readable(src.schemaVersion, src.content)) { setError("This template needs a newer version of Mindmax."); return; }
      const made = noteFromTemplate({ title: template.title, content: src.content }, typed);
      openGeneration.current++;
      manualSave.current = false;
      setArea("notes");
      focusAfterOpen.current = "body";
      install({ ...blank(), title: made.title, content: made.content, schemaVersion: made.schemaVersion }, true);
      setDrawer(false);
      setError("");
      if (!typed.trim()) setTimeout(() => titleField.current?.focus(), 50);
    } catch (e) { setError(e instanceof Error ? e.message : "Could not make a note from that template."); }
  }
  async function insertTemplate(template: { id: string }, range: { from: number; to: number } | null) {
    if (!editor || !editor.isEditable) return;
    try {
      const src = await readTemplateNote(template.id);
      if (!readable(src.schemaVersion, src.content)) { setError("This template needs a newer version of Mindmax."); return; }
      const blocks = copyBlocks(src.content, { date: journalTitle(dayKey(new Date())), title: current.current?.title?.trim() || "Untitled" });
      if (!insertTemplateBlocks(editor, blocks, range ?? undefined)) setError("Could not insert that template here.");
      else editor.commands.focus();
    } catch (e) { setError(e instanceof Error ? e.message : "Could not insert the template."); }
  }
  async function toggleTemplates() {
    const item = noteDetailItem;
    if (!note || !item || item.id !== note.id) return;
    if (dirty.current || flight.current || pendingPayload.current) { setError("Wait for the note to save, then try again."); return; }
    const on = !item.templates;
    const other = readCachedList(userId, workspaceId)?.templatesId;
    if (on && other && other !== note.id && !window.confirm("Another note is already your Templates note. Use this one instead?")) return;
    try {
      await navigationMutation(note.id, "/templates", "PUT", { templates: on, expectedRevision: note.revision });
      setTemplateRevision(v => v + 1); setNavigationRevision(v => v + 1);
      toasts.show(on ? "This note is now your Templates note" : "This note is no longer your Templates note");
    } catch (e: any) { setError(e?.status === 409 ? "This note changed. Reload it and try again." : e?.status === 422 ? "Templates must stay at the top level." : "Could not change that. Check the connection and try again."); }
  }
  const saved = !!note && note.revision > 0;
  const fullOn = !!note && fullWidth.has(note.id);
  const noteMenu: MenuItem[] = [
    { label: "Add meeting", onSelect: addMeeting, disabled: localMode || !saved || remoteBlocked },
    { label: "Ask agent", onSelect: () => { if (note) { setAgentContext({ id: note.id, title: note.title }); showArea("agent"); } }, disabled: localMode || !saved || remoteBlocked },
    { label: fullOn ? "Normal width" : "Full width", onSelect: () => { if (note) flipFullWidth(note.id); } },
    { label: noteDetailItem?.templates ? "Stop using as templates" : "Use as templates", onSelect: () => void toggleTemplates(), disabled: localMode || !saved || remoteBlocked || serverMissing.current || !note || noteDetailItem?.id !== note.id || (!noteDetailItem?.templates && noteDetailItem?.parentId !== null) },
    { label: "History", onSelect: () => showRecovery("history"), disabled: !saved || remoteBlocked || serverMissing.current },
    { label: "Download Markdown", onSelect: () => download("markdown"), separatorBefore: true },
    { label: "Download text", onSelect: () => download("text") },
    { label: "Download JSON", onSelect: () => download("json") },
    { label: "Move to Trash", onSelect: () => showRecovery("trash-note"), danger: true, separatorBefore: true, disabled: !saved || remoteBlocked || serverMissing.current },
  ];
  const toPalette = (r: SearchResult): PaletteNote => ({ id: r.noteId, title: r.title, snippet: r.snippet, updatedAt: r.updatedAt, shareId: r.shareId, ownerName: r.ownerName, file: r.file });
  const loadRecents = useCallback(async (): Promise<PaletteNote[]> => {
    if (localMode) return [...recordsRef.current].filter(r => r.note.revision > 0 || r.dirty).sort((a, b) => (b.note.updatedAt > a.note.updatedAt ? 1 : -1)).slice(0, 6).map(r => ({ id: r.note.id, title: r.note.title, updatedAt: r.note.updatedAt }));
    const page = await navigationPage("view=recent");
    return page.items.slice(0, 6).map(item => ({ id: item.id, title: item.title, updatedAt: item.updatedAt, icon: item.icon ?? undefined }));
  }, [localMode]);
  // Home (frame 3): stable loaders, so Home reloads only when navigation changes.
  const deviceTasksRef = useRef(deviceTasks);
  deviceTasksRef.current = deviceTasks;
  const loadHomeTasks = useCallback(async () => localMode ? tasksFromRecords(recordsRef.current, null, templateIds(userId, workspaceId)) : (await taskApi.list()).tasks, [localMode]);
  const toggleHomeTask = useCallback(async (t: Parameters<typeof taskApi.update>[0]) => {
    if (localMode) return deviceTasksRef.current.change(t, { checked: !t.checked });
    await taskApi.update(t, { checked: !t.checked });
    setTasksReload(n => n + 1);
    return true;
  }, [localMode]);
  const loadHomeMeetings = useCallback(() => settingsApi.recent(3), []);
  // Sidebar rows (frame 4): ＋ makes a sub-note at once; ⋯ acts on the row's note, opening it first where needed.
  const pendingRow = useRef<{ id: string; action: RowAction } | null>(null);
  const [moveRequest, setMoveRequest] = useState<string | null>(null);
  async function createChild(parent: NavigationItem) {
    if (localMode || remoteBlocked || !allow()) return;
    const noteID = id();
    const content = { type: "doc", content: [{ type: "paragraph", attrs: { id: id() } }] };
    try {
      const data = await request("/api/v1/notes/" + noteID, {
        method: "PUT",
        headers: { "Content-Type": "application/json", 'X-Mindmax-User': userId, 'X-Mindmax-Workspace': workspaceId },
        body: JSON.stringify({ mutationId: id(), expectedRevision: 0, title: "", schemaVersion: 1, content }),
      });
      if (!validNote(data.note) || data.note.id !== noteID) throw new Error("Invalid note");
      await navigationMutation(noteID, "", "PATCH", { expectedParentId: null, parentId: parent.id });
      setNavigationRevision(v => v + 1);
      setArea("notes");
      focusAfterOpen.current = "title";
      await open(data.note);
    } catch (e: any) {
      if (e?.status === 401) await pauseIdentity();
      setError("Could not add a sub-note. Check the connection and try again.");
      setNavigationRevision(v => v + 1);
    }
  }
  // Drag a top-level note onto a project section. A move that changes who can read the note asks first (P7.4).
  async function dropOnProject(noteId: string, projectId: string | null) {
    const name = projectId ? projectChoices.find(p => p.id === projectId)?.name ?? "the project" : "Other notes";
    try {
      const text = accessText(await assignPreview(noteId, projectId));
      if (text && !window.confirm(`${text} Move the note to ${name}?`)) return;
      const before = (await navigationDetail(noteId)).item.projectId ?? null;
      if (before === projectId) return;
      await assignProject(noteId, projectId);
      setProjectsRevision(v => v + 1); setNavigationRevision(v => v + 1);
      toasts.show(`Moved to ${name}`, async () => { await assignProject(noteId, before); setProjectsRevision(v => v + 1); setNavigationRevision(v => v + 1); });
    } catch (e) { setError(projectError(e, "Could not move the note to that project. Try again.")); }
  }
  function runRowAction(action: RowAction) {
    if (action === "rename") titleField.current?.focus();
    else if (action === "move" && current.current) setMoveRequest(current.current.id);
    else if (action === "trash") showRecovery("trash-note");
  }
  async function rowAction(item: NavigationItem, action: RowAction) {
    if (action === "favorite") {
      const favorite = !item.favorite;
      try {
        await navigationMutation(item.id, "/favorite", "PUT", { favorite });
        setNavigationRevision(v => v + 1);
        toasts.show(favorite ? "Added to favorites" : "Removed from favorites", async () => {
          await navigationMutation(item.id, "/favorite", "PUT", { favorite: !favorite });
          setNavigationRevision(v => v + 1);
        });
      } catch { setError("Could not update favorite."); }
      return;
    }
    if (action === "copy-link") {
      // Plain text keeps the full address (for chat or email); HTML carries a titled note link, so pasting into a note
      // makes a link tag that opens the note.
      const url = `${location.origin}/#note=${item.id}`;
      const title = (item.title || "Untitled").replace(/[&<>"]/g, c => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]!);
      try {
        if (typeof ClipboardItem !== "undefined" && navigator.clipboard.write) {
          await navigator.clipboard.write([new ClipboardItem({ "text/plain": new Blob([url], { type: "text/plain" }), "text/html": new Blob([`<a href="#note=${item.id}">${title}</a>`], { type: "text/html" }) })]);
        } else await navigator.clipboard.writeText(url);
        toasts.show("Link copied · paste it into a note to link it");
      } catch { setError("Could not copy the link."); }
      return;
    }

    // Move to Trash acts on the row's note itself; opening it first raced its device save and did nothing.
    if (action === "trash" && current.current?.id !== item.id) { setDrawer(false); showRecovery("trash-note", item); return; }
    setArea("notes"); setDrawer(false);
    if (current.current?.id === item.id) { runRowAction(action); return; }
    pendingRow.current = { id: item.id, action };
    await open(item);
  }
  // Daily journal (frame 5): one note per day under a Journal note, made only once you type in it.
  const dayParents = useRef(new Map<string, string>());
  // The Journal note: the derived one if it exists, else a top-level note already titled "Journal", else a new one.
  async function journalParent(derived: string): Promise<string | null> {
    try { await request("/api/v1/notes/" + derived); return derived; } catch (e: any) { if (e?.status !== 404) throw e; }
    let cursor: string | undefined;
    for (let pages = 0; pages < 20; pages++) {
      const page = await navigationPage("parentId=root", cursor);
      const found = page.items.find(item => item.title.trim() === "Journal");
      if (found) return found.id;
      if (!page.nextCursor) break;
      cursor = page.nextCursor;
    }
    return null;
  }
  async function placeDay(noteID: string, derivedParent: string) {
    try {
      const existing = await journalParent(derivedParent);
      const parentID = existing ?? derivedParent;
      if (!existing) try {
        await request("/api/v1/notes/" + parentID, {
          method: "PUT",
          headers: { "Content-Type": "application/json", 'X-Mindmax-User': userId, 'X-Mindmax-Workspace': workspaceId },
          body: JSON.stringify({ mutationId: id(), expectedRevision: 0, title: "Journal", schemaVersion: 1, content: { type: "doc", content: [{ type: "paragraph", attrs: { id: id() } }] } }),
        });
      } catch (e: any) { if (e?.status !== 409) return; /* 409: made meanwhile on another device */ }
      const detail = await navigationDetail(noteID);
      if (detail.item.parentId === parentID) return;
      await navigationMutation(noteID, "", "PATCH", { expectedParentId: detail.item.parentId, parentId: parentID });
      dayParents.current.delete(noteID);
      if (mounted.current) setNavigationRevision(v => v + 1);
    } catch { /* placement is retried the next time the day is opened online */ }
  }
  async function openDay(key = dayKey(new Date())) {
    const [noteID, parentID] = await Promise.all([dayId(userId, workspaceId, key), journalId(userId, workspaceId)]);
    setArea("notes"); setDrawer(false);
    if (current.current?.id === noteID) { editor?.commands.focus("end"); return; }
    if (localMode || remoteBlocked) {
      if (device.records.some(r => r.note.id === noteID)) { focusAfterOpen.current = "body"; void openDevice(noteID); return; }
    } else {
      try {
        await request("/api/v1/notes/" + noteID);
        focusAfterOpen.current = "body";
        await open({ id: noteID, title: "", revision: 0, updatedAt: "" });
        void placeDay(noteID, parentID);
        return;
      } catch (e: any) {
        if (e?.status === 401) { await pauseIdentity(); return; }
        if (e?.status !== 404) { setError("Could not open today's note. Check the connection and try again."); return; }
      }
    }
    // Not written yet: open an empty, unsaved day. The first edit saves it; the first save files it under Journal.
    // With a journal template chosen on this device (D4) the day opens pre-filled; a missing template means a blank day.
    const day = { ...blank(), id: noteID, title: journalTitle(key) };
    const journalTemplate = readSetting(journalTemplateKey(userId, workspaceId));
    if (journalTemplate) {
      try {
        const src = await readTemplateNote(journalTemplate);
        if (readable(src.schemaVersion, src.content)) { day.content = dayFromTemplate(src.content, key); day.schemaVersion = schemaVersionFor(day.content); }
      } catch { /* the Settings page says the template is missing */ }
    }
    if (!allow()) return;
    openGeneration.current++;
    manualSave.current = false;
    dayParents.current.set(noteID, parentID);
    focusAfterOpen.current = "body";
    install(day, false, false);
    setStatus("");
    setError("");
  }
  const weekHasNotes = useCallback(async (keys: string[]) => {
    const ids = await Promise.all(keys.map(k => dayId(userId, workspaceId, k)));
    const found = new Set<string>();
    const local = new Set(recordsRef.current.map(r => r.note.id));
    await Promise.all(ids.map(async (noteID, i) => {
      if (local.has(noteID)) { found.add(keys[i]); return; }
      if (localMode) return;
      try { await navigationDetail(noteID); found.add(keys[i]); } catch { /* no note that day */ }
    }));
    return found;
  }, [userId, workspaceId, localMode]);
  const [journalDay, setJournalDay] = useState<string | null>(null);
  // Note icons (frame 2): read from the note's navigation detail, set with PUT …/icon.
  const [noteIcon, setNoteIcon] = useState<{ id: string; icon: string | null } | null>(null);
  const [iconPicker, setIconPicker] = useState(false);
  const shownIcon = note && noteIcon?.id === note.id ? noteIcon.icon : null;
  async function setIcon(icon: string | null) {
    const target = current.current;
    setIconPicker(false);
    if (!target || target.revision === 0 || remoteBlocked) return;
    try {
      await navigationMutation(target.id, "/icon", "PUT", { icon });
      setNoteIcon({ id: target.id, icon });
      setNavigationRevision(v => v + 1);
    } catch { setError("Could not change the icon. Check the connection and try again."); }
  }
  useEffect(() => {
    const base = area === "notes" && note ? `${shownIcon ? shownIcon + " " : ""}${note.title || "Untitled"} · Mindmax` : "Mindmax · Workspace";
    document.title = base;
  }, [area, note?.id, note?.title, shownIcon]);
  useEffect(() => {
    const day = note ? titleDay(note.title) : null;
    if (!note || !day) { setJournalDay(null); return; }
    let live = true;
    void dayId(userId, workspaceId, day).then(expected => { if (live) setJournalDay(expected === note.id ? day : null); });
    return () => { live = false; };
  }, [note?.id, note?.title, userId, workspaceId]);
  const goHome = () => {
    if (note && !allow()) return;
    if (note) { openGeneration.current++; clearNote(); }
    setProjectHome(null);
    setError(""); setArea("notes"); setDrawer(false);
  };
  // A project's own page (review, 30 November 2026), shown where Home is while no note is open.
  const [projectHome, setProjectHome] = useState<string | null>(null);
  const openProject = (projectId: string) => {
    if (note && !allow()) return;
    if (note) { openGeneration.current++; clearNote(); }
    setProjectHome(projectId);
    setError(""); setArea("notes"); setDrawer(false);
  };
  const loadProjectNotes = useCallback(async () => {
    if (!projectHome) return [];
    const out: NavigationItem[] = [];
    let cursor: string | undefined;
    for (let pages = 0; pages < 10; pages++) {
      const page = await navigationPage("parentId=root" + projectQuery(projectHome), cursor);
      out.push(...page.items);
      if (!page.nextCursor) break;
      cursor = page.nextCursor;
    }
    return out;
  }, [projectHome]);
  // Tasks and meetings on a project page: the note map says which notes (sub-notes too) are in the project.
  const projectNotes = useCallback(async () => {
    const map = await projectNoteMap();
    return new Set(Object.keys(map).filter(id => map[id] === projectHome));
  }, [projectHome]);
  const loadProjectTasks = useCallback(async () => {
    const [inProject, all] = await Promise.all([projectNotes(), loadHomeTasks()]);
    return all.filter(t => inProject.has(t.noteId));
  }, [projectNotes, loadHomeTasks]);
  const loadProjectMeetings = useCallback(async () => {
    const [inProject, recent] = await Promise.all([projectNotes(), settingsApi.recent(20)]);
    return recent.filter(m => m.noteId && inProject.has(m.noteId)).slice(0, 5);
  }, [projectNotes]);
  const runPaletteSearch = useCallback(async (q: string, signal: AbortSignal): Promise<PaletteNote[]> =>
    (localMode ? searchCached(device.records, q) : await search(q, signal, fetch)).map(toPalette), [localMode, device.records]);
  // [[ / @ links (proposal 10): recent notes before typing, then search; a new note is saved before it is linked.
  const findLinkTargets = useCallback(async (q: string, signal: AbortSignal): Promise<LinkCandidate[]> => {
    if (!q.trim()) return (await loadRecents()).map(n => ({ id: n.id, title: n.title, icon: n.icon }));
    const found = localMode ? searchCached(recordsRef.current, q) : await search(q, signal, fetch);
    return found.filter(r => !r.shareId).map(r => ({ id: r.noteId, title: r.title }));
  }, [localMode, loadRecents]);
  const createLinkedNote = async (title: string): Promise<LinkCandidate | null> => {
    const noteID = id();
    try {
      const data = await request("/api/v1/notes/" + noteID, {
        method: "PUT",
        headers: { "Content-Type": "application/json", 'X-Mindmax-User': userId, 'X-Mindmax-Workspace': workspaceId },
        body: JSON.stringify({ mutationId: id(), expectedRevision: 0, title: Array.from(title).slice(0, 300).join(""), schemaVersion: 1, content: { type: "doc", content: [{ type: "paragraph", attrs: { id: id() } }] } }),
      });
      if (!validNote(data.note)) throw new Error("Invalid note");
      setNavigationRevision(v => v + 1);
      toasts.show(`Created “${data.note.title || "Untitled"}”`);
      return { id: data.note.id, title: data.note.title };
    } catch { setError("Could not create the note to link. Check the connection and try again."); return null; }
  };
  const editorWrap = useRef<HTMLDivElement>(null);
  const requestLink = () => {
    const url = window.prompt("Link URL (http, https, mailto, tel or relative)");
    if (!url) return null;
    if (safeLink(url)) return url;
    setError("Enter a safe link: http, https, mailto, tel, or a relative address.");
    return null;
  };
  const editBlocked = writerBlocked || deviceAction || pending || syncBusy || accountLocked;
  const paletteCommands: Command[] = [
    { id: "new-note", label: "New note", keywords: "create page add", shortcut: shortcutLabel("new-note", isMac()), disabled: editBlocked, run: () => { focusAfterOpen.current = "title"; setArea("notes"); create(); } },
    { id: "new-from-template", label: "New from template…", keywords: "template create outline boilerplate", opensStep: "templates", disabled: editBlocked, run: () => {} },
    { id: "code-language", label: "Set code language…", keywords: "highlight syntax", disabled: editBlocked || !caretIn(editor, "codeBlock"), run: () => { setTimeout(() => { if (editor) setCodeLanguage(editor); }, 60); } },
    { id: "task-owner", label: "Set owner…", keywords: "task assign", disabled: editBlocked || !caretIn(editor, "taskItem"), run: () => { setTimeout(() => { if (editor) openTaskChip(editor, "owner"); }, 60); } },
    { id: "task-due", label: "Set due date…", keywords: "task deadline", disabled: editBlocked || !caretIn(editor, "taskItem"), run: () => { setTimeout(() => { if (editor) openTaskChip(editor, "due"); }, 60); } },
    { id: "today", label: "Today's note", keywords: "journal daily diary", shortcut: shortcutLabel("today", isMac()), disabled: editBlocked, run: () => void openDay() },
    { id: "go-home", label: "Go to Home", keywords: "start dashboard", shortcut: shortcutLabel("home", isMac()), run: goHome },
    { id: "toggle-sidebar", label: "Show or hide the sidebar", keywords: "panel navigation", shortcut: shortcutLabel("sidebar", isMac()), run: () => { if (narrow()) setDrawer(d => !d); else setSidebarHidden(!sidebarHidden); } },
    { id: "theme-dark", label: "Change theme to Dark", keywords: "appearance night", run: () => setTheme("dark") },
    { id: "theme-light", label: "Change theme to Light", keywords: "appearance day", run: () => setTheme("light") },
    { id: "theme-system", label: "Change theme to System", keywords: "appearance auto", run: () => setTheme("system") },
    { id: "full-width", label: note && fullWidth.has(note.id) ? "Use normal width for this note" : "Full width for this note", keywords: "wide layout", disabled: !note, run: () => { if (note) flipFullWidth(note.id); } },
    { id: "shortcuts", label: "Keyboard shortcuts", keywords: "keys help hotkeys", shortcut: shortcutLabel("shortcuts", isMac()), run: () => setSheetOpen(true) },
    { id: "new-meeting", label: "New meeting", keywords: "record call", disabled: localMode || meetingStarting || editBlocked, run: () => void newMeeting() },
    { id: "go-tasks", label: "Go to Tasks", keywords: "todo checklist", disabled: remoteBlocked && !deviceTasksReady, run: () => showArea("tasks") },
    { id: "go-decisions", label: "Go to Decisions", keywords: "decision log agreed adr", disabled: remoteBlocked && !deviceTasksReady, run: () => showArea("decisions") },
    { id: "go-shared", label: "Go to Shared with me", keywords: "sharing", disabled: remoteBlocked, run: () => showArea("shared") },
    { id: "go-agent", label: "Go to Agent", keywords: "ai assistant", disabled: remoteBlocked, run: () => showArea("agent") },
    { id: "go-settings", label: "Go to Settings", keywords: "preferences options", disabled: remoteBlocked, run: () => showArea("settings") },
    { id: "open-trash", label: "Open Trash", keywords: "deleted restore", disabled: remoteBlocked, run: () => showRecovery("trash") },
    { id: "import", label: "Import notes", keywords: "markdown notion zip", disabled: remoteBlocked, run: openImport },
  ];
  const settingsSections: [string, string][] = [["settings-general", "General"], ["settings-appearance", "Appearance"], ["settings-projects", "Projects"], ["settings-ai", "AI"], ["settings-import", "Import and export"], ["settings-gitsync", "Git sync"], ...(admin ? [["settings-people", "People"] as [string, string]] : [])];
  const flipTheme = () => saveAppearance(toggledTheme(readAppearance(), typeof window.matchMedia === "function" && window.matchMedia("(prefers-color-scheme: dark)").matches));
  const setTheme = (theme: "system" | "light" | "dark") => saveAppearance({ ...readAppearance(), theme });
  const mac = isMac();
  const [sheetOpen, setSheetOpen] = useState(false);
  const step = (delta: -1 | 1) => {
    const next = stepHistory(history.current, delta);
    if (!next || !allow()) return;
    history.current = next.history;
    historyStep.current = true;
    setArea("notes");
    if (localMode) void openDevice(next.id); else void open({ id: next.id, title: "", revision: 0, updatedAt: "" });
  };
  const shortcutActions: Record<string, (() => void) | undefined> = {
    palette: () => setPaletteOpen(o => !o),
    "new-note": editBlocked ? undefined : () => { focusAfterOpen.current = "title"; setArea("notes"); create(); },
    today: editBlocked ? undefined : () => void openDay(),
    sidebar: () => { if (narrow()) setDrawer(d => !d); else setSidebarHidden(!sidebarHidden); },
    save: () => { if (current.current) void save(true).then(() => { if (current.current && !dirty.current && !pendingPayload.current) setSavedFlash(true); }); },
    shortcuts: () => setSheetOpen(o => !o),
    theme: flipTheme,
    back: () => step(-1),
    forward: () => step(1),
    home: goHome,
  };
  const shortcutRef = useRef(shortcutActions);
  shortcutRef.current = shortcutActions;
  // The Mac app's menus and Dock run these (UI refresh 13); they never reach the page from anywhere else.
  const nativeActions: Record<NativeCommand, (() => void) | undefined> = {
    save: shortcutActions.save, palette: shortcutActions.palette, "new-note": shortcutActions["new-note"], today: shortcutActions.today, sidebar: shortcutActions.sidebar,
    back: shortcutActions.back, forward: shortcutActions.forward, home: shortcutActions.home, shortcuts: shortcutActions.shortcuts,
    "theme-light": () => setTheme("light"), "theme-dark": () => setTheme("dark"), "theme-system": () => setTheme("system"),
    "go-tasks": remoteBlocked && !deviceTasksReady ? undefined : () => showArea("tasks"),
    "go-settings": remoteBlocked ? undefined : () => showArea("settings"),
    "new-meeting": localMode || meetingStarting || editBlocked ? undefined : () => void newMeeting(),
  };
  const nativeRef = useRef(nativeActions);
  nativeRef.current = nativeActions;
  useEffect(() => {
    const w = window as unknown as { mindmaxCommand?: (id: string) => boolean };
    w.mindmaxCommand = (cmd: string) => {
      if (!(NATIVE_COMMANDS as readonly string[]).includes(cmd)) return false;
      const run = nativeRef.current[cmd as NativeCommand];
      if (!run) return false;
      run();
      return true;
    };
    return () => { delete w.mindmaxCommand; };
  }, []);
  useEffect(() => {
    const key = (e: KeyboardEvent) => {
      const idFor = matchShortcut(e, isMac());
      if (!idFor) return;
      // ⌘K with text selected in the editor is left free (a later "add link" command).
      if (idFor === "palette") {
        const selection = window.getSelection();
        const node = selection?.anchorNode;
        if (selection && !selection.isCollapsed && (node instanceof Element ? node : node?.parentElement)?.closest?.(".tiptap")) return;
      }
      const run = shortcutRef.current[idFor];
      if (!run) return;
      e.preventDefault();
      run();
    };
    window.addEventListener("keydown", key);
    return () => window.removeEventListener("keydown", key);
  }, []);
  const paletteSuggested = paletteCommands.filter(c => c.id === "new-note" || c.id === "today" || c.id === "new-meeting");
  return (
    <div className={"notes-workspace" + (sidebarHidden ? " sidebar-hidden" : "")} onKeyDown={(event) => { if (event.key === "Escape" && drawer) { setDrawer(false); menuButton.current?.focus(); } }}>
      <aside
        id="notes-sidebar"
        className={"notes-sidebar " + (drawer ? "open" : "")}
      >
        <div className="notes-brand-row">
          <button type="button" className="notes-brand" onClick={goHome} aria-label="Mindmax, Home">
            <span aria-hidden="true">m</span> Mindmax
          </button>
          <button type="button" className="notes-icon-button" aria-label="New note" title="New note" disabled={editBlocked} onClick={() => { focusAfterOpen.current = "title"; setArea("notes"); create(); }}><Icon name="edit" /></button>
          <button type="button" className="notes-icon-button notes-hide-sidebar" aria-label="Hide sidebar" title={"Hide sidebar (⌘\\)"} onClick={() => setSidebarHidden(true)}><Icon name="sidebar" /></button>
        </div>
        <button type="button" className="notes-search-button" aria-haspopup="dialog" onClick={() => { setDrawer(false); setPaletteOpen(true); }}>
          <span>Search</span><kbd aria-hidden="true">⌘K</kbd>
        </button>
        <div className="notes-links">
          <button type="button" className="notes-link" aria-current={area === "notes" && !note && !projectHome ? "page" : undefined} onClick={goHome}><Icon name="home" />Home</button>
          <button type="button" className="notes-link" aria-current={area === "notes" && !!journalDay && journalDay === dayKey(new Date()) ? "page" : undefined} disabled={editBlocked} onClick={() => void openDay()}><Icon name="today" />Today</button>
          <button type="button" className="notes-link" aria-current={area === "tasks" ? "page" : undefined} disabled={remoteBlocked && !deviceTasksReady} onClick={() => showArea("tasks")}><Icon name="tasks" />Tasks</button>
          <button type="button" className="notes-link" aria-current={area === "decisions" ? "page" : undefined} disabled={remoteBlocked && !deviceTasksReady} onClick={() => showArea("decisions")}><Icon name="decisions" />Decisions</button>
          <button type="button" className="notes-link" aria-current={area === "shared" ? "page" : undefined} disabled={remoteBlocked} onClick={() => showArea("shared")}><Icon name="shared" />Shared with me</button>
          <button type="button" className="notes-link" aria-current={area === "agent" ? "page" : undefined} disabled={remoteBlocked} onClick={() => showArea("agent")}><Icon name="agent" />Agent</button>
        </div>
        <fieldset disabled={syncBusy} onClickCapture={() => setArea("notes")} style={{ border: 0, padding: 0, margin: 0, minWidth: 0 }}>
          <SidebarNavigation open={item => void open(item)} selected={note?.id || null} refresh={navigationRevision}
            localRecords={device.records} localOnly={remoteBlocked} openLocal={noteID => void openDevice(noteID)} busy={syncBusy || pending || accountLocked} retainedIds={retainedIds} project=""
            collapsedKey={`mindmax.sidebar.${userId}.${workspaceId}`} createTop={editBlocked ? undefined : () => { focusAfterOpen.current = "title"; create(); }}
            createChild={parent => void createChild(parent)} rowAction={(item, action) => void rowAction(item, action)}
            projects={projectChoices.filter(p => !p.archived).map(p => ({ id: p.id, name: p.name, parentId: (p as Project).parentId ?? null }))}
            newSubProject={remoteBlocked ? undefined : parent => {
              const name = cleanName(window.prompt("Name of the new sub-project") ?? "");
              if (!name) return;
              void createProject(id(), name, parent).then(() => { setProjectsRevision(v => v + 1); setNavigationRevision(v => v + 1); toasts.show(`Created “${name}”`); },
                e => setError(projectError(e, "Could not create the sub-project. Try again.")));
            }}
            setProjectParent={remoteBlocked ? undefined : (projectId, parent, order) => {
              const current = projectChoices.find(p => p.id === projectId) as Project | undefined;
              if (!current) return;
              void updateProject(current, { parentId: parent }).then(() => order ? orderProjects(order) : undefined)
                .then(() => { setProjectsRevision(v => v + 1); setNavigationRevision(v => v + 1); }, e => setError(projectError(e, "Could not move the project. Try again.")));
            }}
            moveToProject={remoteBlocked || editBlocked ? undefined : (noteId, projectId) => void dropOnProject(noteId, projectId)}
            openProject={remoteBlocked ? undefined : openProject}
            reorderProjects={remoteBlocked ? undefined : ids => void orderProjects(ids).then(() => setProjectsRevision(v => v + 1), e => setError(projectError(e, "Could not reorder projects. Try again.")))}
            favoriteNote={remoteBlocked ? undefined : noteId => void navigationMutation(noteId, "/favorite", "PUT", { favorite: true }).then(() => {
              setNavigationRevision(v => v + 1);
              toasts.show("Added to favorites", async () => { await navigationMutation(noteId, "/favorite", "PUT", { favorite: false }); setNavigationRevision(v => v + 1); });
            }, () => setError("Could not add the note to favorites."))}
            createInProject={editBlocked ? undefined : projectId => { focusAfterOpen.current = "title"; setArea("notes"); create("", projectId); }}
            searchProject={remoteBlocked ? undefined : projectId => { setProjectFilter(projectId); setSearchEverywhere(false); showArea("search"); setTimeout(() => searchInput.current?.focus(), 0); }}
            manageProjects={remoteBlocked && !localProjects ? undefined : openProjects} />
        </fieldset>
        <div className="notes-sidebar-footer">
          <button type="button" className="notes-link" aria-current={area === "settings" ? "page" : undefined} disabled={remoteBlocked} onClick={() => showArea("settings")}><Icon name="settings" />Settings{recordingMeeting ? " · ● Recording" : ""}</button>
          {!remoteBlocked && <button type="button" className="notes-link" onClick={() => showRecovery('trash')}><Icon name="trash" />Trash</button>}
          <div className="notes-account">
          <span className="notes-account-name"><strong>{workspace}</strong><span>{user}</span></span>
          <button
            disabled={pending || remoteBlocked || device.busy || deviceAction || syncBusy || recordingMeeting}
            onClick={() => {
              if (dirty.current || pendingPayload.current || conflictRef.current || (profile && (device.uncommitted() || device.records.some(record => record.dirty || record.pending || record.conflict)))) {
                setSignOutBlocked(true);
                setError('Some changes have not synced. Resolve them or download your copies. You can explicitly discard local changes and sign out when you are ready.'); return;
              }
              if (allow()) { openGeneration.current++; onSignOut(); }
            }}
          >
            Sign out
          </button>
          {signOutBlocked && <button disabled={pending || syncBusy || flight.current || deviceAction || !!recoveryMode || attachmentPending.current || navigationBusy.current} onClick={() => void discardAndSignOut()}>Discard local changes and sign out…</button>}
          {signOutError && <p role="alert">{signOutError}</p>}
          </div>
        </div>
      </aside>
      {settingsVisited && <section className="notes-main" hidden={area !== "settings"} aria-label="Settings">
        <header className="notes-top">
          <button className="notes-menu" aria-label="Toggle notes list" aria-expanded={drawer} aria-controls="notes-sidebar" onClick={toggleMenu}>☰</button>
          <span>Settings</span>
        </header>
        <main tabIndex={-1} className="notes-page meetings-page settings-page">
          <h1 className="settings-title">Settings</h1>
          <div className="settings-layout">
            <nav className="settings-nav" aria-label="Settings sections">
              {settingsSections.map(([sid, label]) => <button key={sid} type="button" onClick={() => {
                const el = document.getElementById(sid);
                el?.scrollIntoView?.({ block: "start" });
                el?.querySelector<HTMLElement>("h1, h2")?.focus?.({ preventScroll: true });
              }}>{label}</button>)}
            </nav>
            <div className="settings-content">
              <LoadBoundary what="Settings"><Suspense fallback={<p role="status">Loading settings…</p>}>
                <section id="settings-general"><StartSettings userId={userId} workspaceId={workspaceId} /><JournalTemplateSetting userId={userId} workspaceId={workspaceId} load={loadTemplates} />{'showOpenFilePicker' in window && <p><a href="/markdown.html" target="_blank" rel="noreferrer">Open Markdown file</a></p>}<p><a href={sourceURL} target="_blank" rel="noreferrer">Mindmax source code</a></p></section>
                <section id="settings-appearance"><AppearanceSettings /></section>
                <section id="settings-projects"><ProjectsSettings offline={localMode} local={localMode ? localProjects : undefined} onChanged={() => { setProjectsRevision(v => v + 1); setNavigationRevision(v => v + 1); }} /></section>
                <section id="settings-ai"><AiSettings api={settingsApi} /></section>
                <section id="settings-import"><ImportSettings offline={localMode} openNote={id => meetingHost.openNote(id)} projects={projectChoices} onFinished={() => { setProjectsRevision(v => v + 1); setNavigationRevision(v => v + 1); }} /><ExportSettings offline={localMode} /></section>
                <section id="settings-gitsync"><GitSyncSettings offline={localMode} /></section>
                {admin && <section id="settings-people"><PeopleSettings offline={localMode} /></section>}
              </Suspense></LoadBoundary>
            </div>
          </div>
        </main>
      </section>}
      {tasksVisited && <section className="notes-main" hidden={area !== "tasks"} aria-label="Tasks">
        <header className="notes-top">
          <button className="notes-menu" aria-label="Toggle notes list" aria-expanded={drawer} aria-controls="notes-sidebar" onClick={toggleMenu}>☰</button>
          <span>Tasks</span>
        </header>
        <main tabIndex={-1} className="notes-page">
          <LoadBoundary what="Tasks"><Suspense fallback={<p role="status">Loading tasks…</p>}><TasksView active={area === "tasks"} offline={localMode} device={deviceTasksReady ? deviceTasks : undefined} reloadKey={tasksReload}
            projects={projectChoices.filter(p => !p.archived).map(p => ({ id: p.id, name: p.name, parentId: (p as Project).parentId ?? null }))}
            openNote={id => meetingHost.openNote(id)} /></Suspense></LoadBoundary>
        </main>
      </section>}
      {decisionsVisited && <section className="notes-main" hidden={area !== "decisions"} aria-label="Decisions">
        <header className="notes-top">
          <button className="notes-menu" aria-label="Toggle notes list" aria-expanded={drawer} aria-controls="notes-sidebar" onClick={toggleMenu}>☰</button>
          <span>Decisions</span>
        </header>
        <main tabIndex={-1} className="notes-page">
          <LoadBoundary what="Decisions"><Suspense fallback={<p role="status">Loading decisions…</p>}><DecisionsView active={area === "decisions"} offline={localMode}
            device={deviceTasksReady ? { decisions: decisionsFromRecords(device.records, current.current?.id ?? null, templateIds(userId, workspaceId)) } : undefined}
            projects={projectChoices.filter(p => !p.archived).map(p => ({ id: p.id, name: p.name, parentId: (p as Project).parentId ?? null }))}
            openNote={id => meetingHost.openNote(id)} /></Suspense></LoadBoundary>
        </main>
      </section>}
      {agentVisited && <section className="notes-main" hidden={area !== "agent"} aria-label="Agent">
        <header className="notes-top">
          <button className="notes-menu" aria-label="Toggle notes list" aria-expanded={drawer} aria-controls="notes-sidebar" onClick={toggleMenu}>☰</button>
          <span>Agent</span>
        </header>
        <main tabIndex={-1} className="notes-page">
          <LoadBoundary what="The agent area"><Suspense fallback={<p role="status">Loading agent…</p>}><AgentView active={area === "agent"} context={agentContext} clearContext={() => setAgentContext(null)}
            openNote={id => meetingHost.openNote(id)} openSettings={() => showArea("settings")} loadSettings={() => settingsApi.settings()} onChanged={() => setNavigationRevision(v => v + 1)} /></Suspense></LoadBoundary>
        </main>
      </section>}
      {area === "search" && <section className="notes-main" aria-label="Search results">
        <header className="notes-top">
          <button className="notes-menu" aria-label="Toggle notes list" aria-expanded={drawer} aria-controls="notes-sidebar" onClick={toggleMenu}>☰</button>
          <span>Search</span>
        </header>
        <main tabIndex={-1} className="notes-page">
          <label className="sr-field">
            <span className="sh-sr">Search notes</span>
            <input ref={searchInput} type="search" placeholder="Search notes" value={query} maxLength={500} autoComplete="off" spellCheck={false}
              onChange={e => setQuery(e.target.value)}
              onKeyDown={e => {
                if (e.key === "Escape") { setQuery(""); setArea("notes"); }
                if (e.key === "Enter" && resultsFor === query && searchResults[0]) { e.preventDefault(); openResult(searchResults[0]); }
              }} />
          </label>
          <SearchResults query={query} results={searchResults} loading={searching} error={searchError} offline={localMode} open={r => { setDrawer(false); openResult(r); }}
            scope={searchScope} meaning={meaning} searchByMeaning={() => { setSearching(true); searchWith(query, true, undefined, fetch, searchProject).then(r => { setSearchResults(r.results); setResultsFor(query); setMeaning(r.meaning ?? { status: "unavailable", reason: "Meaning search is not available on this server." }); setSearchError(""); }, e => setSearchError(e instanceof Error ? e.message : "Search is unavailable.")).finally(() => setSearching(false)); }} />
        </main>
      </section>}
      {sharedVisited && <section className="notes-main" hidden={area !== "shared"} aria-label="Shared with me">
        <header className="notes-top">
          <button className="notes-menu" aria-label="Toggle notes list" aria-expanded={drawer} aria-controls="notes-sidebar" onClick={toggleMenu}>☰</button>
          <span>Shared with me</span>
        </header>
        <main tabIndex={-1} className="notes-page">
          <LoadBoundary what="Shared with me"><Suspense fallback={<p role="status">Loading…</p>}><SharedWithMe active={area === "shared"} offline={localMode} target={sharedTarget} /></Suspense></LoadBoundary>
        </main>
      </section>}
      {shareOpen && note && note.revision > 0 && <LoadBoundary what="Sharing"><Suspense fallback={null}><SharePanel noteId={note.id} noteTitle={note.title} onClose={() => setShareOpen(false)} /></Suspense></LoadBoundary>}
      <section className="notes-main" hidden={area !== "notes"}>
        <header className="notes-top">
          <button
            ref={menuButton}
            className="notes-menu"
            aria-label="Toggle notes list"
            aria-expanded={drawer}
            aria-controls="notes-sidebar"
            onClick={toggleMenu}
          >
            ☰
          </button>
          {note ? <NoteNavigationActions key={note.id} id={!remoteBlocked && !serverMissing.current && note.revision > 0 ? note.id : null} title={note.title} refresh={navigationRevision}
            onChanged={() => setNavigationRevision(v => v + 1)} onOpen={item => void open(item)} onActivityChange={onNavigationActivity}
            disabled={!!profile && (device.busy || device.uncommitted() || syncBusy || dirty.current || flight.current || !!pendingPayload.current || !!conflict)}
            status={headerStatus} onShare={!remoteBlocked && !serverMissing.current && note.revision > 0 ? () => setShareOpen(true) : undefined}
            onIcon={icon => setNoteIcon({ id: note.id, icon })} onDetail={setNoteDetailItem}
            moveRequest={moveRequest === note.id} onMoveRequestHandled={() => setMoveRequest(null)}
            menuItems={noteMenu} menuExtra={note.revision > 0 && !localMode && !remoteBlocked && projects ? <NoteProject noteId={note.id} projects={projects} refresh={navigationRevision} disabled={remoteBlocked || syncBusy}
              onChanged={() => setNavigationRevision(v => v + 1)} onError={setError} /> : undefined} />
            : <><span>{projectHome ? projectChoices.find(p => p.id === projectHome)?.name ?? "Home" : "Home"}</span><div className="notes-actions">{headerStatus}</div></>}
        </header>
        {note && localMode && localProjects && <div className="notes-navigation-slot"><label className="note-project-move">
              <span>Project</span>
              <select value={localProjectOf(note.id) ?? ""} disabled={syncBusy} onChange={e => {
                const next = e.target.value || null;
                if (note.revision === 0) {
                  // Not on the server yet: change the project its first save will ask for.
                  if (next) startProjects.current.set(note.id, next); else startProjects.current.delete(note.id);
                  void updateProjectCache(profile!.scope, c => {
                    const intents = { ...c.intents };
                    if (next) intents[note.id] = next; else delete intents[note.id];
                    return { ...c, intents };
                  }).then(setProjectCache, () => setError("This device could not keep that change."));
                  return;
                }
                void queueProjectOp({ id: id(), kind: "assign", noteId: note.id, noteTitle: note.title, projectId: next }).catch(err => setError(err instanceof Error ? err.message : "This device could not keep that change."));
              }}>
                <option value="">No project</option>
                {projectChoices.filter(p => !p.archived).map(p => <option key={p.id} value={p.id}>{p.name}</option>)}
              </select>
            </label></div>}
        <main id="workspace" tabIndex={-1} className={"notes-page" + (note && fullWidth.has(note.id) ? " full-width" : "")}>
          {writerBlocked && <div role="alert"><p>{writer.unsupported ? 'This browser cannot coordinate device saving. Device editing is unavailable. Download your open note.' : writer.checking ? 'Checking device writer…' : 'This workspace is open in another tab. Editing continues here as soon as that tab closes.'}</p><button onClick={writer.retry} disabled={writer.checking}>Retry device access</button></div>}
          {!profile && writer.unsupported && <p role="status">Device saving is unavailable in this browser. Online editing remains available.</p>}
          {(accountLocked || (sessionPaused && expired.current)) && !localMode && <button onClick={() => void reconnect()} disabled={deviceAction || syncBusy}>{accountLocked ? 'Sign in to continue' : 'Retry connection'}</button>}
          {device.error && <p role="alert">{device.error}</p>}
          {device.error && note && <button disabled={!writer.ready || device.busy || deviceAction || pending} onClick={async () => {
            try { await device.flush(snapshot()); if (current.current) setNote({ ...current.current }); setStatus('Saved on device'); }
            catch { setError('Device saving failed again. Download your copy.'); }
          }}>Retry device save</button>}
          {reconciling && <p role="status">Refreshing current state…</p>}
          {projectNotice && <div role="status" className="note-project-confirm">
            <span>{projectNotice}</span>
            <button type="button" onClick={() => setProjectNotice("")}>Dismiss</button>
          </div>}
          {!remoteBlocked && queuedOps.filter(op => op.kind === "assign" && op.confirm).map(op => op.kind === "assign" && <div key={op.id} role="alert" className="note-project-confirm">
            <span>Moving “{op.noteTitle || "Untitled"}” {op.projectId ? `to “${projectChoices.find(p => p.id === op.projectId)?.name ?? "a project"}”` : "out of its project"} (changed offline): {op.confirm}</span>
            <button type="button" onClick={() => void confirmOp(op, true)}>Move</button>
            <button type="button" onClick={() => void confirmOp(op, false)}>Don't move</button>
          </div>)}
          {error && (
            <p role="alert" className="notes-error">
              {error}
            </p>
          )}
          {!note && projectHome && projectChoices.some(p => p.id === projectHome) ? (() => {
            const p = projectChoices.find(x => x.id === projectHome)!;
            const live = projectChoices.filter(x => !x.archived) as Project[];
            return <ProjectHome project={{ id: p.id, name: p.name, noteCount: Math.max(0, (p as Project).noteCount ?? 0) }} loadNotes={loadProjectNotes} refresh={navigationRevision}
              path={projectPath(live, p.id)} subprojects={live.filter(x => x.parentId === p.id).map(x => ({ id: x.id, name: x.name, noteCount: x.noteCount, subprojects: live.filter(y => y.parentId === x.id).length }))}
              openProject={openProject}
              loadTasks={localMode ? undefined : loadProjectTasks} toggleTask={toggleHomeTask} loadMeetings={localMode ? undefined : loadProjectMeetings}
              openNote={id => meetingHost.openNote(id)} back={goHome} canCreate={!editBlocked}
              createNote={() => { focusAfterOpen.current = "title"; create("", p.id); }}
              createMeeting={localMode ? undefined : () => void newMeeting(p.id)}
              search={remoteBlocked ? undefined : () => { setProjectFilter(p.id); setSearchEverywhere(false); showArea("search"); setTimeout(() => searchInput.current?.focus(), 0); }} />;
          })() : !note ? (
            <Home user={user} offline={localMode} refresh={navigationRevision} loadRecents={loadRecents} loadTasks={loadHomeTasks} toggleTask={toggleHomeTask}
              loadMeetings={localMode ? undefined : loadHomeMeetings} openNote={id => meetingHost.openNote(id)} createNote={() => { focusAfterOpen.current = "title"; create(); }}
              importNotes={openImport} canCreate={!editBlocked} today={{ label: "Today's note", open: () => void openDay() }}
              projects={localMode ? [] : (projectChoices.filter(p => !p.archived) as Project[]).filter(p => !p.parentId || !projectChoices.some(x => x.id === p.parentId && !x.archived))
                .map(p => ({ id: p.id, name: p.name, noteCount: Math.max(0, p.noteCount ?? 0), subprojects: projectChoices.filter(x => !x.archived && (x as Project).parentId === p.id).length }))} openProject={openProject} />
          ) : (
            <>
              {!!linkWarnings.length && <details className="notes-link-warnings">
                <summary>{linkWarnings.length === 1 ? 'One note has links that could not be updated' : `${linkWarnings.length} notes have links that could not be updated`}</summary>
                <ul>{linkWarnings.map(warning => <li key={warning.id}><button type="button" onClick={() => meetingHost.openNote(warning.id)}>{warning.title || 'Untitled'}</button> {warning.reason}.</li>)}</ul>
              </details>}
              {conflict ? (
                <section className="notes-conflict">
                  <h1>{(conflict.changedOnDisk || conflict.fileConflictDraft) ? 'This file changed on disk' : 'Two versions need your attention'}</h1>
                  {conflict.fileConflictDraft
                    ? <p>Mindmax saved your draft in <code style={{ overflowWrap: 'anywhere' }}>{conflict.fileConflictDraft}</code>.</p>
                    : <p>Your edits are still here. Choose what to keep.</p>}
                  <div className="notes-versions">
                    <section>
                      <h2>{(conflict.changedOnDisk || conflict.fileConflictDraft) ? 'Your draft' : 'Your version'}</h2>
                      <ReadOnly note={note} />
                    </section>
                    <section>
                      <h2>{(conflict.changedOnDisk || conflict.fileConflictDraft) ? 'File on disk' : 'Server version'}</h2>
                      <ReadOnly note={conflict} />
                    </section>
                  </div>
                  <button onClick={() => downloadNote(note)}>Download copy</button>
                  <button disabled={deviceAction || device.busy || writerBlocked} onClick={() => void resolveConflict('copy')}>Save as a separate note</button>
                  {!serverMissing.current && <button disabled={deviceAction || device.busy || writerBlocked} onClick={() => void resolveConflict('server')}>{(conflict.changedOnDisk || conflict.fileConflictDraft) ? 'Open file version' : 'Discard edits and load server version'}</button>}
                </section>
              ) : (
                <>
                  {note.revision > 0 && !remoteBlocked && !serverMissing.current && (shownIcon
                    ? <button type="button" className="note-icon" aria-label={`Change icon (${shownIcon})`} onClick={() => setIconPicker(true)}>{shownIcon}</button>
                    : <div className="note-icon-row"><button type="button" className="note-add-icon" onClick={() => setIconPicker(true)}>☺ Add icon</button></div>)}
                  {journalDay && <WeekStrip day={journalDay} refresh={`${navigationRevision}:${note.revision}`} hasNote={weekHasNotes} openDay={key => void openDay(key)} />}
                  <textarea
                    ref={titleField}
                    rows={1}
                    className="notes-title"
                    aria-label="Note title"
                    onKeyDown={(e) => {
                      if (e.key === 'Enter' && !e.nativeEvent.isComposing && !composing.current) {
                        e.preventDefault();
                        editor?.commands.focus('start');
                      }
                    }}
                    onCompositionStart={() => {
                      composing.current = true;
                    }}
                    onCompositionEnd={(e) => {
                      composing.current = false;
                      const title = Array.from(e.currentTarget.value.replace(/[\r\n]+/g, ' '))
                        .slice(0, 300)
                        .join("");
                      current.current = { ...current.current!, title };
                      dirty.current = true;
                      scheduleDevice();
                      setNote({ ...current.current });
                      setVersion((v) => v + 1);
                    }}
                    placeholder="Untitled"
                    readOnly={!!note.readOnly || !!recoveryMode || reconciling || writerBlocked || deviceAction || pending || accountLocked}
                    value={note.title}
                    onChange={(e) => {
                      const title = composing.current
                        ? e.target.value
                        : Array.from(e.target.value.replace(/[\r\n]+/g, ' ')).slice(0, 300).join("");
                      current.current = { ...current.current!, title };
                      dirty.current = true;
                      setNote({ ...current.current });
                      setStatus("Unsaved changes");
                      scheduleDevice();
                      setVersion((v) => v + 1);
                    }}
                  />
                  {note.diskConflict === 'copy' && <p className="notes-edited-by">This is a sync conflict copy. Review it alongside the original.</p>}
                  {note.readOnly && <p className="notes-edited-by">{note.diskConflict === 'merge' ? 'Resolve the Git merge markers on disk to edit this note.' : 'This Markdown file is read-only.'}</p>}
                  {lastEditedBy && <p className="notes-edited-by">Last edited by {lastEditedBy}</p>}
                  <div className="notes-editor-wrap" ref={editorWrap}>
                    <EditorContent editor={editor} className="notes-editor" data-empty={editor?.isEmpty ? "true" : "false"} onClick={followNoteLink} />
                    <BlockGutter editor={editor} wrap={editorWrap} mac={mac} />
                  </div>
                  <div className="notes-editor-tail" aria-hidden="true" onMouseDown={e => { if (editor?.isEditable) { e.preventDefault(); if (focusEnd(editor)) editor.commands.focus(); } }} />
                  <FormatBubble editor={editor} requestLink={requestLink} />
                  <NoteLinkMenu editor={editor} find={findLinkTargets} createNote={localMode || remoteBlocked ? undefined : createLinkedNote} currentId={note.id} />
                  <SlashMenu editor={editor} requestLink={requestLink} onTemplate={editBlocked ? undefined : range => { slashRange.current = range; setTemplatePicker(true); }} />
                </>
              )}
              {!conflict && !remoteBlocked && !serverMissing.current && note.revision > 0 && <SubNotes noteId={note.id} refresh={navigationRevision} open={item => void open(item)}
                add={editBlocked || localMode ? undefined : () => void createChild({ id: note.id, title: note.title, revision: note.revision, updatedAt: note.updatedAt, parentId: null, favorite: false })} />}
              {!conflict && !remoteBlocked && !serverMissing.current && note.revision > 0 && <Backlinks noteId={note.id} refresh={navigationRevision} open={item => void open(item)} />}
              {!remoteBlocked && !serverMissing.current && <Attachments key={`${note.id}:${attachmentRefresh}`} noteId={note.revision > 0 ? note.id : null} onPendingChange={onAttachmentPending} />}
              {serverMissing.current && !conflict && <button disabled={device.busy || deviceAction || writerBlocked} onClick={async () => {
                const copied = { ...current.current!, id: id(), revision: 0, updatedAt: '' };
                try { if (profile) await device.flush({ note: copied, dirty: true, pending: null, conflict: null }); install(copied, true, false); manualSave.current = false; }
                catch { setError('The new device copy could not save. Your original draft remains open.'); }
              }}>Copy into a new note</button>}
              {serverMissing.current && !conflict && <button onClick={() => downloadNote(note)}>Download copy</button>}
              {serverMissing.current && !conflict && <button disabled={device.busy || deviceAction || writerBlocked} onClick={async () => {
                if (!window.confirm('Discard your unsent changes to this note? They exist only on this device and cannot be recovered.')) return;
                const gone = current.current!.id;
                try { if (profile) await device.removeDiscarded(gone); }
                catch { setError('The device copy could not be discarded. It is kept; try again after device storage recovers.'); return; }
                missingIDs.current.delete(gone); serverMissing.current = false;
                clearNote(); setError(''); setNavigationRevision(v => v + 1); toasts.show('Discarded the unsent changes');
              }}>Discard…</button>}
            </>
          )}
        </main>
      </section>
      {/* Phone bottom bar (UI refresh 14): one thumb reaches Home, Search, New and Tasks; ☰ keeps the tree. */}
      <nav className="phone-bar" aria-label="Quick actions">
        <button type="button" aria-current={area === "notes" && !note && !projectHome ? "page" : undefined} onClick={goHome}><Icon name="home" /><span>Home</span></button>
        <button type="button" aria-haspopup="dialog" onClick={() => { setDrawer(false); setPaletteOpen(true); }}><Icon name="search" /><span>Search</span></button>
        <button type="button" disabled={editBlocked} onClick={() => { focusAfterOpen.current = "title"; setArea("notes"); setDrawer(false); create(); }}><Icon name="plus" /><span>New</span></button>
        <button type="button" aria-current={area === "tasks" ? "page" : undefined} disabled={remoteBlocked && !deviceTasksReady} onClick={() => showArea("tasks")}><Icon name="tasks" /><span>Tasks</span></button>
      </nav>
      <Toasts />
      <IconPicker open={iconPicker} current={shownIcon} recentKey={`mindmax.recentIcons.${userId}.${workspaceId}`} onPick={icon => void setIcon(icon)} onClose={() => setIconPicker(false)} />
      <ShortcutSheet open={sheetOpen} onClose={() => setSheetOpen(false)} mac={mac} available={idFor => !!shortcutActions[idFor] || idFor === "new-note" || idFor === "today"} />
      <TemplatePicker open={templatePicker} load={loadTemplates} onClose={() => setTemplatePicker(false)}
        onPick={t => void insertTemplate(t, slashRange.current)} onNone={() => offerStarters("slash")} onStarters={localMode ? undefined : list => offerStarters("slash", list)} />
      <StarterDialog open={!!starterOffer} exists={!!starterOffer?.templatesId} onAdd={titles => void runStarterOffer(titles)} onCreateEmpty={() => void runStarterOffer([])}
        onNotNow={() => setStarterOffer(null)} onNever={() => { writeSetting(dontOfferKey(userId, workspaceId), "1"); setStarterOffer(null); }} />
      <CommandPalette open={paletteOpen} onClose={() => { setPaletteOpen(false); setPaletteStep(null); }}
        loadTemplates={loadTemplates} newFromTemplate={(t, title) => void newFromTemplate(t, title)} startersOffer={() => offerStarters("palette")}
        openStarters={list => offerStarters("palette", list)} canAddStarters={!localMode} startStep={paletteStep} offline={localMode} loadRecents={loadRecents} runSearch={runPaletteSearch}
        commands={paletteCommands} suggested={paletteSuggested} canCreate={!editBlocked}
        openNote={n => { focusAfterOpen.current = "body"; openResult({ noteId: n.id, title: n.title, snippet: "", updatedAt: "", shareId: n.shareId, ownerName: n.ownerName }); }}
        createNote={title => { focusAfterOpen.current = "body"; setArea("notes"); create(title); }}
        seeAll={q => { setQuery(q); showArea("search"); setTimeout(() => searchInput.current?.focus(), 0); }} />
      {recoveryMode && <Recovery mode={recoveryMode} note={recoveryTarget ?? note} current={recoveryMode === 'history' ? note : null} renderPreview={n => <ReadOnly note={n} />} onApplied={(action, restored) => void appliedRecovery(action, restored)} onClose={closeRecovery} onDiscard={() => void discardRecovery()} />}
    </div>
  );
}
