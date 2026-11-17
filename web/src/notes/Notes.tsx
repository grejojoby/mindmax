import { DeviceIdentityChangedError } from '../offline/device-session';
import { DevicePanel } from '../offline/DevicePanel';
import { useDeviceNotes } from '../offline/useDeviceNotes';
import { useDeviceWriter } from '../offline/useDeviceWriter';
import { registerOfflineShell } from '../offline/shell';
import type { DeviceRecord, Profile } from '../offline/device-store';
import { SlashMenu } from './SlashMenu';
import { Attachments } from './Attachments';
import { Recovery, type RecoveryProps } from './Recovery';
import type { RecoveryAction } from './recovery-api';
import { ExportMenu } from './ExportMenu';
import { downloadNote } from './export';
import { SidebarNavigation, NoteNavigationActions } from './navigation';
import { recordView } from './navigation-api';
import { prepareSave, acknowledgeSave, retainSaveIntent } from "./save-state";
import {
  request,
  validNote,
  type Note,
  type Summary,
  type Payload,
} from "./api";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "react";
import { EditorContent, useEditor } from "@tiptap/react";
import UniqueID from "@tiptap/extension-unique-id";
import StarterKit from "@tiptap/starter-kit";
import TaskList from "@tiptap/extension-task-list";
import TaskItem from "@tiptap/extension-task-item";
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
const blocks = [
  "paragraph",
  "heading",
  "bulletList",
  "orderedList",
  "listItem",
  "taskList",
  "taskItem",
  "blockquote",
  "codeBlock",
  "horizontalRule",
];
const safeLink = (url: string) =>
  !/[\u0000-\u0020\u007f]/.test(url) &&
  (!/^(?:\/\/|[a-z][a-z0-9+.-]*:)/i.test(url) ||
    /^(?:https?:|mailto:|tel:)/i.test(url));
const extensions = [
  StarterKit.configure({
    heading: { levels: [1, 2, 3] },
    underline: false,
    link: {
      openOnClick: false,
      HTMLAttributes: { target: null, rel: null, class: null },
      isAllowedUri: safeLink,
    },
  }),
  TaskList,
  TaskItem.configure({ nested: false }),
  UniqueID.configure({ types: blocks, generateID: id }),
];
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
  pending, profile, offline, userId, workspaceId, onEnableOffline, onClearDevice, onReconnect,
}: {
  user: string;
  workspace: string;
  onSignOut: () => void;
  signOutError: string;
  pending: boolean;
  profile: Profile | null;
  offline: boolean;
  userId: string;
  workspaceId: string;
  onEnableOffline: () => Promise<Profile>;
  onClearDevice: () => Promise<void>;
  onReconnect: () => Promise<void>;
}) {
  const [note, setNote] = useState<Note | null>(null),
    [status, setStatus] = useState(""),
    [error, setError] = useState(""),
    [conflict, setConflict] = useState<Note | null>(null),
    [drawer, setDrawer] = useState(false);
  const writer = useDeviceWriter();
  const device = useDeviceNotes(profile, writer.ready);
  const [networkOffline, setNetworkOffline] = useState(!navigator.onLine);
  const [sessionPaused, setSessionPaused] = useState(false);
  const [shellStatus, setShellStatus] = useState<'checking' | 'ready' | 'not-ready'>('checking');
  const [deviceAction, setDeviceAction] = useState(false);
  const manualSave = useRef(!!profile || offline);
  const serverMissing = useRef(false);
  const conflictRef = useRef<Note | null>(null);
  const localMode = offline || networkOffline;
  const writerBlocked = !!profile && !writer.ready;
  const remoteBlocked = localMode || sessionPaused || writerBlocked || pending;
  const live = useRef({ remoteBlocked, scope: profile?.scope, userId, workspaceId });
  live.current = { remoteBlocked, scope: profile?.scope, userId, workspaceId };
  const current = useRef<Note | null>(null),
    dirty = useRef(false),
    flight = useRef(false),
    pendingPayload = useRef<Payload | null>(null),
    expired = useRef(false);
  const [version, setVersion] = useState(0);
  const updateConflict = (value: Note | null) => { conflictRef.current = value; setConflict(value); };
  const snapshot = (value = current.current): DeviceRecord => {
    if (!value) throw new Error('No note is open.');
    return { note: value, dirty: dirty.current, pending: pendingPayload.current, conflict: conflictRef.current };
  };
  const scheduleDevice = () => { if (profile && current.current) { device.schedule(snapshot()); setStatus('Saving on device…'); } };
  async function checkShell() {
    setShellStatus('checking');
    const result = await registerOfflineShell();
    if (mounted.current) setShellStatus(result.ready ? 'ready' : 'not-ready');
  }

  const [recoveryMode, setRecoveryMode] = useState<RecoveryProps['mode'] | null>(null);
  const [reconciling, setReconciling] = useState(false);
  const [attachmentRefresh, setAttachmentRefresh] = useState(0);
  const recoveryOpen = useRef(false);
  const navigationBusy = useRef(false);
  const onNavigationActivity = useCallback((active: boolean) => { navigationBusy.current = active; }, []);
  const [navigationRevision, setNavigationRevision] = useState(0);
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
    const changed = () => { setNetworkOffline(!navigator.onLine); if (!navigator.onLine) { manualSave.current = true; setSessionPaused(true); live.current.remoteBlocked = true; } };
    window.addEventListener('online', changed); window.addEventListener('offline', changed);
    return () => { window.removeEventListener('online', changed); window.removeEventListener('offline', changed); };
  }, []);
  useEffect(() => {
    const changed = () => { void checkShell(); };
    void checkShell(); navigator.serviceWorker?.addEventListener('controllerchange', changed);
    return () => navigator.serviceWorker?.removeEventListener('controllerchange', changed);
  }, []);
  useEffect(() => { if (!offline) { expired.current = false; setSessionPaused(false); } else manualSave.current = true; }, [offline, userId, workspaceId]);
  useEffect(() => {
    if (profile && !device.busy && !device.error && current.current && !flight.current && !conflictRef.current) {
      setStatus(dirty.current || pendingPayload.current ? 'Saved on device · Unsent' : 'Saved to server · On device');
    }
  }, [profile, device.busy, device.error]);
  const menuButton = useRef<HTMLButtonElement>(null);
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
      current.current = { ...current.current, content: editor.getJSON() };
      dirty.current = true;
      setNote({ ...current.current });
      setStatus("Unsaved changes");
      scheduleDevice();
      setVersion((v) => v + 1);
    },
  });
  useLayoutEffect(() => {
    editor?.setEditable(!recoveryMode && !reconciling && !writerBlocked && !pending && !deviceAction, false);
    if (titleField.current) titleField.current.readOnly = !!recoveryMode || reconciling || writerBlocked || pending || deviceAction;
  });
  const install = useCallback(
    (n: Note, isDirty = false, cache = true) => {
      if (attachmentPending.current) { setError(attachmentWarning); return; }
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
    },
    [editor, profile, device.schedule],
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
      serverMissing.current ||
      (!explicit && manualSave.current) ||
      flight.current ||
      conflict ||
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
    const payload = prepareSave(n, pendingPayload.current);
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
        setNote({ ...current.current });
        setStatus(profile ? (dirty.current ? "Saved on device · Unsent" : "Saved to server · On device") : dirty.current ? "Unsaved changes" : "Saved to server");
        setVersion((v) => v + 1);
        setNavigationRevision(v => v + 1);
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
        if (e.status === 401) { expired.current = true; setSessionPaused(true); }
        if (e.status === 404) serverMissing.current = true;
        manualSave.current = true;
        const retain = retainSaveIntent(e.status);
        if (!retain) {
          pendingPayload.current = null;
          if (profile) { try { await device.flush(snapshot()); } catch { /* failure stays visible in the device panel */ } }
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
      !dirty.current ||
      pendingPayload.current ||
      conflict ||
      expired.current ||
      composing.current
    )
      return;
    const timer = setTimeout(() => void save(), 800);
    return () => clearTimeout(timer);
  }, [version, note, save, conflict, remoteBlocked]);
  const allow = () => {
    if (pending || recoveryOpen.current || writerBlocked || deviceAction) return false;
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
      void recordView(n.id).then(() => setNavigationRevision(v => v + 1)).catch(() => { if (mounted.current) setError("Note opened, but could not record the recent visit."); });
      setDrawer(false);
      setError("");
    } catch (e: any) {
      if (!mounted.current || generation !== openGeneration.current) return;
      if (e.status === 401) { expired.current = true; setSessionPaused(true); }
      if (profile && e.status === 404) {
        try { await device.removeClean(n.id); }
        catch { setError('This note is unavailable, and its device copy could not be invalidated. Export and clear device copies before using them.'); return; }
      }
      setError(e instanceof Error && !('status' in e) ? e.message : "Could not open this note.");
    }
  }
  function installDevice(record: DeviceRecord) {
    install(record.note, record.dirty, false);
    pendingPayload.current = record.pending;
    updateConflict(record.conflict);
    manualSave.current = true;
    setSessionPaused(true);
    setStatus(record.conflict ? 'Conflict · Both versions on device' : record.dirty || record.pending ? 'Saved on device · Unsent' : 'Saved copy on device');
    setDrawer(false); setError('');
  }
  async function openDevice(noteID: string) {
    if (!allow()) return;
    const generation = ++openGeneration.current;
    const previous = current.current;
    try {
      const record = await device.read(noteID);
      if (generation !== openGeneration.current || !mounted.current) return;
      if (current.current !== previous || device.uncommitted() || flight.current) throw new Error('Finish saving the new edits before opening this device copy.');
      if (!record) throw new Error('This device copy is no longer available.');
      installDevice(record);
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Could not read this device note.'); }
  }
  function create() {
    if (!allow()) return;
    openGeneration.current++;
    manualSave.current = localMode;
    install(blank(), true);
    setDrawer(false);
    setError("");
  }
  function showRecovery(mode: RecoveryProps['mode']) {
    if (remoteBlocked || device.busy || device.uncommitted() || recoveryOpen.current) return;
    if (pending || navigationBusy.current || dirty.current || flight.current || pendingPayload.current || conflict || composing.current || attachmentPending.current) {
      setError('Finish the current action and save your edits before opening history or trash.');
      setDrawer(false);
      return;
    }
    if (mode !== 'trash' && (!current.current || current.current.revision === 0)) return;
    recoveryOpen.current = true;
    openGeneration.current++;
    setError('');
    setRecoveryMode(mode);
  }
  function closeRecovery() {
    recoveryOpen.current = false;
    setRecoveryMode(null);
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
      setError('The server action succeeded, but device copies could not update. Export your open note and clear device copies before using them again.');
      return;
    } finally { setReconciling(false); }

    closeRecovery();
    setDrawer(false);
    setError('');
    if (action === 'trash') { clearNote(); setStatus('Note moved to trash.'); }
    else if (retained) installDevice(retained);
    else { install(restored, false, false); setStatus(action === 'restore-trash' ? 'Note restored at top level.' : 'Previous version restored.'); }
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
  async function enableDevice() {
    if (!writer.ready || deviceAction || flight.current || recoveryOpen.current) return;
    freezeEditing(); setDeviceAction(true); setError('');
    try {
      const enabled = await onEnableOffline();
      if (current.current) await device.flush(snapshot(), enabled);
      void navigator.storage?.persist?.().catch(() => false);
    } catch (reason) {
      if (reason instanceof DeviceIdentityChangedError) {
        live.current.remoteBlocked = true;
        expired.current = true;
        manualSave.current = true;
        setSessionPaused(true);
      }
      setError(reason instanceof Error ? reason.message : 'Could not enable device saving.');
    }
    finally { setDeviceAction(false); }
  }
  async function clearDevice() {
    if (flight.current || recoveryOpen.current || device.busy || deviceAction) return;
    freezeEditing(); setDeviceAction(true);
    try { await device.wait().catch(() => {}); await onClearDevice(); setStatus(dirty.current ? 'Unsaved changes' : 'Saved to server'); }
    catch (reason) { setError(reason instanceof Error ? reason.message : 'Device copies could not be cleared.'); }
    finally { setDeviceAction(false); }
  }
  async function reconnect() {
    if (flight.current || device.busy || deviceAction || recoveryOpen.current) return;
    if (!profile && (dirty.current || pendingPayload.current || conflictRef.current) && !window.confirm(
      'Download your open draft before continuing. It is not saved on this device. If a different account is signed in, checking the account will close this draft and discard these unsaved edits. Continue with the account check?',
    )) return;
    freezeEditing(); setDeviceAction(true);
    try {
      if (profile && current.current) await device.flush(snapshot());
      await onReconnect(); expired.current = false; setSessionPaused(false); manualSave.current = true; setNetworkOffline(!navigator.onLine); setError(''); setStatus('Account verified'); }
    catch (reason) { setError(reason instanceof Error && !(reason instanceof TypeError) ? reason.message : 'Could not reconnect. Your device copies remain available. Try again when the server is reachable.'); }
    finally { setDeviceAction(false); }
  }
  async function resolveConflict(choice: 'copy' | 'server') {
    if (!current.current || !conflictRef.current || deviceAction || device.busy || writerBlocked) return;
    if (choice === 'server' && !window.confirm('Discard your edits and load the server version?')) return;
    const source = current.current;
    const resolved = choice === 'copy' ? { ...source, id: id(), revision: 0, updatedAt: '' } : conflictRef.current;
    freezeEditing(); setDeviceAction(true);
    try {
      if (profile) {
        if (choice === 'copy') {
          // Keep both original versions until the new copy has committed.
          await device.flush({ note: resolved, dirty: true, pending: null, conflict: null });
          await device.flush({ note: conflictRef.current, dirty: false, pending: null, conflict: null });
        } else await device.flush({ note: resolved, dirty: false, pending: null, conflict: null });
      }
      install(resolved, choice === 'copy', false); manualSave.current = true;
      setStatus(profile ? 'Saved on device' : choice === 'copy' ? 'Unsaved changes' : 'Saved to server');
    } catch (reason) { setError(reason instanceof Error ? reason.message : 'Conflict choice could not save on device. Both versions remain open.'); }
    finally { setDeviceAction(false); }
  }
  return (
    <div className="notes-workspace" onKeyDown={(event) => { if (event.key === "Escape" && drawer) { setDrawer(false); menuButton.current?.focus(); } }}>
      <aside
        id="notes-sidebar"
        className={"notes-sidebar " + (drawer ? "open" : "")}
      >
        <div className="notes-brand">
          <span>m</span> Mindmax
        </div>
        <button className="notes-new" onClick={create} disabled={writerBlocked || deviceAction || pending}>
          ＋ New note
        </button>
        {!remoteBlocked && <SidebarNavigation open={item => void open(item)} selected={note?.id || null} refresh={navigationRevision} />}
        {!remoteBlocked && <button className="recovery-sidebar" onClick={() => showRecovery('trash')}>Trash</button>}
        <DevicePanel enabled={!!profile} records={device.records} selectedId={note?.id || null}
          busy={pending || device.busy || deviceAction || writerBlocked || (!profile && !writer.ready) || flight.current || !!recoveryMode}
          shellStatus={shellStatus} offline={localMode} needsVerification={sessionPaused} uncommitted={device.uncommitted()} error={device.error}
          onEnable={() => void enableDevice()} onClear={() => void clearDevice()} onOpen={noteID => void openDevice(noteID)}
          onReconnect={() => void reconnect()} onCheckShell={() => void checkShell()} />
        <div className="notes-account">
          <strong>{workspace}</strong>
          <span>{user}</span>
          <button
            disabled={pending || remoteBlocked || device.busy || deviceAction}
            onClick={() => {
              if (profile && device.records.some(record => record.dirty || record.pending || record.conflict)) {
                setError('Save or export your unsent device notes, or explicitly clear device copies before signing out.'); return;
              }
              if (allow()) { openGeneration.current++; onSignOut(); }
            }}
          >
            Sign out
          </button>
          {signOutError && <p role="alert">{signOutError}</p>}
        </div>
      </aside>
      <section className="notes-main">
        <header className="notes-top">
          <button
            ref={menuButton}
            className="notes-menu"
            aria-label="Toggle notes list"
            aria-expanded={drawer}
            aria-controls="notes-sidebar"
            onClick={() => setDrawer(!drawer)}
          >
            ☰
          </button>
          <span>Notes</span>
          <div className="notes-actions">
            <span role="status">{status}</span>
            {note && (
              <button
                onClick={() => void save(true)}
                disabled={remoteBlocked || flight.current || !!conflict || !!recoveryMode || reconciling || deviceAction || serverMissing.current}
              >
                {pendingPayload.current ? "Retry save" : "Save"}
              </button>
            )}
          </div>
        </header>
        {!remoteBlocked && <div className="notes-navigation-slot">
          <fieldset disabled={!!profile && (device.busy || device.uncommitted() || dirty.current || flight.current || !!pendingPayload.current || !!conflict)} style={{ border: 0, padding: 0, margin: 0, minWidth: 0 }}>
          <NoteNavigationActions key={note?.id || "none"} id={note && note.revision > 0 ? note.id : null} title={note?.title || ''} refresh={navigationRevision} onChanged={() => setNavigationRevision(v => v + 1)} onOpen={item => void open(item)} onActivityChange={onNavigationActivity}>
            <button onClick={() => showRecovery('history')}>History</button>
            <button onClick={() => showRecovery('trash-note')}>Move to trash</button>
          </NoteNavigationActions>
          </fieldset>
        </div>}
        <main id="workspace" tabIndex={-1} className="notes-page">
          {writerBlocked && <div role="alert"><p>{writer.unsupported ? 'This browser cannot coordinate device saving. Device editing is unavailable. Download your open note.' : writer.checking ? 'Checking device writer…' : 'This workspace is open elsewhere. Close the other tab before editing device notes.'}</p><button onClick={writer.retry} disabled={writer.checking}>Retry device access</button></div>}
          {!profile && writer.unsupported && <p role="status">Device saving is unavailable in this browser. Online editing remains available.</p>}
          {sessionPaused && !localMode && <button onClick={() => void reconnect()} disabled={deviceAction}>Verify account to reconnect</button>}
          {device.error && note && <button disabled={!writer.ready || device.busy || deviceAction || pending} onClick={async () => {
            try { await device.flush(snapshot()); if (current.current) setNote({ ...current.current }); setStatus('Saved on device'); }
            catch { setError('Device saving failed again. Download your copy.'); }
          }}>Retry device save</button>}
          {reconciling && <p role="status">Refreshing current state…</p>}
          {error && (
            <p role="alert" className="notes-error">
              {error}
            </p>
          )}
          {!note ? (
            <div className="notes-empty">
              <p className="notes-label">YOUR WORKSPACE</p>
              <h1>Choose a note.</h1>
              <p>Open a note from the sidebar or create a new one.</p>
              <button onClick={create} disabled={writerBlocked || deviceAction || pending}>New note</button>
            </div>
          ) : (
            <>
              {conflict ? (
                <section className="notes-conflict">
                  <h1>Two versions need your attention</h1>
                  <p>Your edits are still here. Choose what to keep.</p>
                  <div className="notes-versions">
                    <section>
                      <h2>Your version</h2>
                      <ReadOnly note={note} />
                    </section>
                    <section>
                      <h2>Server version</h2>
                      <ReadOnly note={conflict} />
                    </section>
                  </div>
                  <button onClick={() => downloadNote(note)}>Download copy</button>
                  <button disabled={deviceAction || device.busy || writerBlocked} onClick={() => void resolveConflict('copy')}>Save as a separate note</button>
                  <button disabled={deviceAction || device.busy || writerBlocked} onClick={() => void resolveConflict('server')}>Discard edits and load server version</button>
                </section>
              ) : (
                <>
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
                    readOnly={!!recoveryMode || reconciling || writerBlocked || deviceAction || pending}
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
                  <EditorContent editor={editor} className="notes-editor" data-empty={editor?.isEmpty ? "true" : "false"} />
                  <SlashMenu editor={editor} requestLink={() => {
                    const url = window.prompt("Link URL (http, https, mailto, tel or relative)");
                    if (!url) return null;
                    if (safeLink(url)) return url;
                    setError("Enter a safe link: http, https, mailto, tel, or a relative address.");
                    return null;
                  }} />
                </>
              )}
              {!remoteBlocked && <Attachments key={`${note.id}:${attachmentRefresh}`} noteId={note.revision > 0 ? note.id : null} onPendingChange={onAttachmentPending} />}
              {serverMissing.current && <button disabled={device.busy || deviceAction || writerBlocked} onClick={async () => {
                const copied = { ...current.current!, id: id(), revision: 0, updatedAt: '' };
                try { if (profile) await device.flush({ note: copied, dirty: true, pending: null, conflict: null }); install(copied, true, false); manualSave.current = true; }
                catch { setError('The new device copy could not save. Your original draft remains open.'); }
              }}>Copy into a new note</button>}
              <div className="notes-export">
                <ExportMenu note={note} />
              </div>
            </>
          )}
        </main>
      </section>
      {recoveryMode && <Recovery mode={recoveryMode} note={note} renderPreview={n => <ReadOnly note={n} />} onApplied={(action, restored) => void appliedRecovery(action, restored)} onClose={closeRecovery} onDiscard={() => void discardRecovery()} />}
    </div>
  );
}
