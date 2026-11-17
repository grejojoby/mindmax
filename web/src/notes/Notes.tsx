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
  pending,
}: {
  user: string;
  workspace: string;
  onSignOut: () => void;
  signOutError: string;
  pending: boolean;
}) {
  const [note, setNote] = useState<Note | null>(null),
    [status, setStatus] = useState(""),
    [error, setError] = useState(""),
    [conflict, setConflict] = useState<Note | null>(null),
    [drawer, setDrawer] = useState(false);
  const current = useRef<Note | null>(null),
    dirty = useRef(false),
    flight = useRef(false),
    pendingPayload = useRef<Payload | null>(null),
    expired = useRef(false);
  const [version, setVersion] = useState(0);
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
      setVersion((v) => v + 1);
    },
  });
  useEffect(() => { editor?.setEditable(!recoveryMode && !reconciling, false); }, [editor, recoveryMode, reconciling]);
  const install = useCallback(
    (n: Note, isDirty = false) => {
      if (attachmentPending.current) { setError(attachmentWarning); return; }
      current.current = n;
      dirty.current = isDirty;
      pendingPayload.current = null;
      setConflict(null);
      setNote(n);
      setStatus(isDirty ? "Unsaved changes" : "Saved to server");
      editor?.commands.setContent(n.content, { emitUpdate: false });
      setVersion((v) => v + 1);
    },
    [editor],
  );
  useEffect(() => {
    mounted.current = true;
    return () => { mounted.current = false; openGeneration.current++; };
  }, []);
  useEffect(() => {
    const handler = (e: BeforeUnloadEvent) => {
      if (dirty.current || flight.current || pendingPayload.current || attachmentPending.current) {
        e.preventDefault();
        e.returnValue = "";
      }
    };
    window.addEventListener("beforeunload", handler);
    return () => window.removeEventListener("beforeunload", handler);
  }, []);
  const save = useCallback(async () => {
    const n = current.current;
    if (
      !n ||
      flight.current ||
      conflict ||
      expired.current ||
      composing.current ||
      recoveryOpen.current ||
      (!dirty.current && !pendingPayload.current)
    )
      return;
    const payload = prepareSave(n, pendingPayload.current);
    pendingPayload.current = payload;
    flight.current = true;
    setStatus("Saving…");
    setError("");
    try {
      const data = await request("/api/v1/notes/" + n.id, {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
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
        setNote({ ...current.current });
        setStatus(dirty.current ? "Unsaved changes" : "Saved to server");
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
        setConflict(e.data.note);
        setStatus("Conflict");
      } else {
        if (e.status === 401) expired.current = true;
        const retain = retainSaveIntent(e.status);
        if (!retain) pendingPayload.current = null;
        setStatus("Failed to save");
        const reason = typeof e.data?.error === "string" ? e.data.error.slice(0, 300) : "The server rejected this note.";
        setError(
          e.status === 401
            ? "Your session expired. Download your copy before leaving."
            : !retain
              ? `${reason} Correct the note and save again, or download your copy.`
              : "Save failed. Retry the same save or download your copy.",
        );
      }
    } finally {
      flight.current = false;
    }
  }, [conflict]);
  useEffect(() => {
    if (
      !note ||
      !dirty.current ||
      pendingPayload.current ||
      conflict ||
      expired.current ||
      composing.current
    )
      return;
    const timer = setTimeout(() => void save(), 800);
    return () => clearTimeout(timer);
  }, [version, note, save, conflict]);
  const allow = () => {
    if (recoveryOpen.current) return false;
    if (attachmentPending.current) { setError(attachmentWarning); return false; }
    return !(dirty.current || flight.current || pendingPayload.current) ||
      (!flight.current && window.confirm("Discard unsaved changes? This cannot be undone."));
  };
  async function open(n: Summary) {
    if (!allow()) return;
    const generation = ++openGeneration.current;
    const previous = current.current;
    try {
      const data = await request("/api/v1/notes/" + n.id);
      if (!mounted.current || generation !== openGeneration.current) return;
      if (flight.current) { setError("Wait for the current save before opening another note."); return; }
      if (current.current !== previous && !window.confirm("Discard changes made while opening this note?")) return;
      if (!validNote(data.note) || data.note.id !== n.id)
        throw new Error("Invalid note");
      install(data.note);
      void recordView(n.id).then(() => setNavigationRevision(v => v + 1)).catch(() => { if (mounted.current) setError("Note opened, but could not record the recent visit."); });
      setDrawer(false);
      setError("");
    } catch (e: any) {
      if (!mounted.current || generation !== openGeneration.current) return;
      if (e.status === 401) expired.current = true;
      setError("Could not open this note.");
    }
  }
  function create() {
    if (!allow()) return;
    openGeneration.current++;
    install(blank(), true);
    setDrawer(false);
    setError("");
  }
  function showRecovery(mode: RecoveryProps['mode']) {
    if (recoveryOpen.current) return;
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
    setConflict(null);
    setStatus('');
    editor?.commands.setContent(blank().content, { emitUpdate: false });
  }
  function appliedRecovery(action: RecoveryAction, restored: Note) {
    closeRecovery();
    setDrawer(false);
    setError('');
    if (action === 'trash') { clearNote(); setStatus('Note moved to trash.'); }
    else { install(restored); setStatus(action === 'restore-trash' ? 'Note restored at top level.' : 'Previous version restored.'); }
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
        install(data.note);
      }
      setError('Pending request discarded. Current state refreshed; this did not undo a server change.');
    } catch (error: unknown) {
      if (error && typeof error === 'object' && 'status' in error && error.status === 404) {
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
  return (
    <div className="notes-workspace" onKeyDown={(event) => { if (event.key === "Escape" && drawer) { setDrawer(false); menuButton.current?.focus(); } }}>
      <aside
        id="notes-sidebar"
        className={"notes-sidebar " + (drawer ? "open" : "")}
      >
        <div className="notes-brand">
          <span>m</span> Mindmax
        </div>
        <button className="notes-new" onClick={create}>
          ＋ New note
        </button>
        <SidebarNavigation open={item => void open(item)} selected={note?.id || null} refresh={navigationRevision} />
        <button className="recovery-sidebar" onClick={() => showRecovery('trash')}>Trash</button>
        <div className="notes-account">
          <strong>{workspace}</strong>
          <span>{user}</span>
          <button
            disabled={pending}
            onClick={() => {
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
                onClick={() => void save()}
                disabled={flight.current || !!conflict || !!recoveryMode || reconciling}
              >
                {pendingPayload.current ? "Retry save" : "Save"}
              </button>
            )}
          </div>
        </header>
        <div className="notes-navigation-slot">
          <NoteNavigationActions key={note?.id || "none"} id={note && note.revision > 0 ? note.id : null} title={note?.title || ''} refresh={navigationRevision} onChanged={() => setNavigationRevision(v => v + 1)} onOpen={item => void open(item)} onActivityChange={onNavigationActivity}>
            <button onClick={() => showRecovery('history')}>History</button>
            <button onClick={() => showRecovery('trash-note')}>Move to trash</button>
          </NoteNavigationActions>
        </div>
        <main id="workspace" tabIndex={-1} className="notes-page">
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
              <button onClick={create}>New note</button>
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
                  <button
                    onClick={() => {
                      const copy = { ...note, id: id(), revision: 0 };
                      install(copy, true);
                    }}
                  >
                    Save as a separate note
                  </button>
                  <button
                    onClick={() => {
                      if (
                        window.confirm(
                          "Discard your edits and load the server version?",
                        )
                      )
                        install(conflict);
                    }}
                  >
                    Discard edits and load server version
                  </button>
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
                      setNote({ ...current.current });
                      setVersion((v) => v + 1);
                    }}
                    placeholder="Untitled"
                    readOnly={!!recoveryMode || reconciling}
                    value={note.title}
                    onChange={(e) => {
                      const title = composing.current
                        ? e.target.value
                        : Array.from(e.target.value.replace(/[\r\n]+/g, ' ')).slice(0, 300).join("");
                      current.current = { ...current.current!, title };
                      dirty.current = true;
                      setNote({ ...current.current });
                      setStatus("Unsaved changes");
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
              <Attachments key={`${note.id}:${attachmentRefresh}`} noteId={note.revision > 0 ? note.id : null} onPendingChange={onAttachmentPending} />
              <div className="notes-export">
                <ExportMenu note={note} />
              </div>
            </>
          )}
        </main>
      </section>
      {recoveryMode && <Recovery mode={recoveryMode} note={note} renderPreview={n => <ReadOnly note={n} />} onApplied={appliedRecovery} onClose={closeRecovery} onDiscard={() => void discardRecovery()} />}
    </div>
  );
}
