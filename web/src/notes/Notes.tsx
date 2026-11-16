import { plainText } from './plain-text';
import { prepareSave, acknowledgeSave, retainSaveIntent } from "./save-state";
import {
  request,
  validList,
  validNote,
  type Note,
  type Summary,
  type Payload,
} from "./api";
import { useCallback, useEffect, useRef, useState } from "react";
import { EditorContent, useEditor } from "@tiptap/react";
import UniqueID from "@tiptap/extension-unique-id";
import StarterKit from "@tiptap/starter-kit";
import TaskList from "@tiptap/extension-task-list";
import TaskItem from "@tiptap/extension-task-item";
const id = () => crypto.randomUUID();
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
function download(note: Note, plain = false) {
  const content = plain
    ? `${note.title}\n\n${plainText(note.content)}`
    : JSON.stringify(note, null, 2);
  const url = URL.createObjectURL(
    new Blob([content], { type: plain ? "text/plain" : "application/json" }),
  );
  const a = document.createElement("a");
  a.href = url;
  a.download = `${note.title || "untitled"}.${plain ? "txt" : "json"}`;
  a.click();
  setTimeout(() => URL.revokeObjectURL(url), 1000);
}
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
  const [list, setList] = useState<Summary[]>([]),
    [cursor, setCursor] = useState<string | null>(null),
    [note, setNote] = useState<Note | null>(null),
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
  const [listError, setListError] = useState(false);
  const composing = useRef(false);
  const mounted = useRef(true);
  const openGeneration = useRef(0);
  const menuButton = useRef<HTMLButtonElement>(null);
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
      if (!current.current) return;
      current.current = { ...current.current, content: editor.getJSON() };
      dirty.current = true;
      setNote({ ...current.current });
      setStatus("Unsaved changes");
      setVersion((v) => v + 1);
    },
  });
  const install = useCallback(
    (n: Note, isDirty = false) => {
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
  const loadList = useCallback(async (next?: string) => {
    try {
      const data = await request(
        "/api/v1/notes" + (next ? "?cursor=" + encodeURIComponent(next) : ""),
      );
      if (!mounted.current) return;
      if (!validList(data)) throw new Error("Invalid list");
      setList((old) => (next ? [...old, ...data.notes] : data.notes));
      setCursor(data.nextCursor);
      setListError(false);
      setError(previous => previous === "Could not load notes." ? "" : previous);
    } catch (e: any) {
      if (!mounted.current) return;
      setListError(true);
      if (e.status === 401) expired.current = true;
      setError(
        e.status === 401
          ? "Your session expired. Download your copy before leaving."
          : "Could not load notes.",
      );
    }
  }, []);
  useEffect(() => {
    mounted.current = true;
    void loadList();
    return () => { mounted.current = false; openGeneration.current++; };
  }, [loadList]);
  useEffect(() => {
    const handler = (e: BeforeUnloadEvent) => {
      if (dirty.current || flight.current || pendingPayload.current) {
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
        setList((old) =>
          [...old.filter((x) => x.id !== n.id), saved].sort((a, b) =>
            a.id.localeCompare(b.id),
          ),
        );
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
  const allow = () =>
    !(dirty.current || flight.current || pendingPayload.current) ||
    (!flight.current &&
      window.confirm("Discard unsaved changes? This cannot be undone."));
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
        <nav aria-label="Notes">
          <p className="notes-label">NOTES</p>
          {list.map((n) => (
            <button
              key={n.id}
              className={note?.id === n.id ? "selected" : ""}
              onClick={() => void open(n)}
            >
              {n.title || "Untitled"}
            </button>
          ))}
          {listError && <button onClick={() => void loadList(cursor ?? undefined)}>Retry loading notes</button>}
          {cursor && !listError && (
            <button onClick={() => void loadList(cursor)}>Load more</button>
          )}
        </nav>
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
          <span>Notes {note && <> / {note.title || "Untitled"}</>}</span>
          <div className="notes-actions">
            <span role="status">{status}</span>
            {note && (
              <button
                onClick={() => void save()}
                disabled={flight.current || !!conflict}
              >
                {pendingPayload.current ? "Retry save" : "Save"}
              </button>
            )}
          </div>
        </header>
        <main id="workspace" tabIndex={-1} className="notes-page">
          {error && (
            <p role="alert" className="notes-error">
              {error}
            </p>
          )}
          {!note ? (
            <div className="notes-empty">
              <p className="notes-label">YOUR WORKSPACE</p>
              <h1>{list.length ? "Choose a note." : "Make space for your ideas."}</h1>
              <p>{list.length ? "Open a note from the sidebar or create a new one." : "Start with a note and make it your own."}</p>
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
                  <button onClick={() => download(note)}>Download copy</button>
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
                  <div
                    className="notes-toolbar"
                    role="toolbar"
                    aria-label="Text formatting"
                  >
                    {editor && (
                      <>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleBold().run()
                          }
                          aria-label="Bold"
                          aria-pressed={editor.isActive("bold")}
                        >
                          B
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleItalic().run()
                          }
                          aria-label="Italic"
                          aria-pressed={editor.isActive("italic")}
                        >
                          I
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleStrike().run()
                          }
                          aria-label="Strikethrough"
                        >
                          S
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleCode().run()
                          }
                        >
                          Code
                        </button>
                        <button
                          onClick={() =>
                            editor
                              .chain()
                              .focus()
                              .toggleHeading({ level: 1 })
                              .run()
                          }
                        >
                          H1
                        </button>
                        <button
                          onClick={() =>
                            editor
                              .chain()
                              .focus()
                              .toggleHeading({ level: 2 })
                              .run()
                          }
                        >
                          H2
                        </button>
                        <button
                          onClick={() =>
                            editor
                              .chain()
                              .focus()
                              .toggleHeading({ level: 3 })
                              .run()
                          }
                        >
                          H3
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleBulletList().run()
                          }
                        >
                          Bullets
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleOrderedList().run()
                          }
                        >
                          Numbered
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleTaskList().run()
                          }
                        >
                          Checklist
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleBlockquote().run()
                          }
                        >
                          Quote
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().toggleCodeBlock().run()
                          }
                        >
                          Code block
                        </button>
                        <button
                          onClick={() =>
                            editor.chain().focus().setHorizontalRule().run()
                          }
                        >
                          Divider
                        </button>
                        <button
                          onClick={() => {
                            const url = window.prompt(
                              "Link URL (http, https, mailto, tel or relative)",
                            );
                            if (url && safeLink(url))
                              editor
                                .chain()
                                .focus()
                                .setLink({ href: url })
                                .run();
                            else if (url)
                              setError(
                                "Enter a safe link: http, https, mailto, tel, or a relative address.",
                              );
                          }}
                        >
                          Link
                        </button>
                      </>
                    )}
                  </div>
                  <input
                    className="notes-title"
                    aria-label="Note title"
                    onCompositionStart={() => {
                      composing.current = true;
                    }}
                    onCompositionEnd={(e) => {
                      composing.current = false;
                      const title = Array.from(e.currentTarget.value)
                        .slice(0, 300)
                        .join("");
                      current.current = { ...current.current!, title };
                      setNote({ ...current.current });
                      setVersion((v) => v + 1);
                    }}
                    placeholder="Untitled"
                    value={note.title}
                    onChange={(e) => {
                      const title = composing.current
                        ? e.target.value
                        : Array.from(e.target.value).slice(0, 300).join("");
                      current.current = { ...current.current!, title };
                      dirty.current = true;
                      setNote({ ...current.current });
                      setStatus("Unsaved changes");
                      setVersion((v) => v + 1);
                    }}
                  />
                  <EditorContent editor={editor} />
                </>
              )}
              <div className="notes-export">
                <button onClick={() => download(note)}>Download JSON</button>
                <button onClick={() => download(note, true)}>
                  Download text
                </button>
              </div>
            </>
          )}
        </main>
      </section>
    </div>
  );
}
