# 0012 — Single-person, local-first Mindmax with Markdown files

7 December 2026 · **Status: decided by the owner, including the five follow-up answers below.**
Changes the scope in [the plan](../../tasks/plan.md) sections 1, 4, 5, 9 and 10. Affects decisions
[0001](0001-offline-sync.md), [0004](0004-sync-feed-retention.md), [0006](0006-pgvector-halfvec.md) and
[0010](0010-team-editing-protocol.md). [0009](0009-mac-editor-in-web-view.md) is unchanged.

## Decision

- Mindmax becomes a privacy-focused, offline-first app for **one person on one device**. Mindmax itself does not
  share notes with other people, sync between devices, or support collaboration.
- Notes are plain **`.md` files in a folder the person picks** (the *notes folder*). Each note file is named after
  its title, a note with sub-notes is also a folder, and attachments sit in the folder too. **The files are the
  source of truth.**
- A local **SQLite** database replaces PostgreSQL. It holds what can be rebuilt from the folder (search index, tasks,
  decisions, backlinks, semantic vectors) and what the files cannot hold (version history, AI settings, meeting jobs).
- The same Go binary and web UI run in two ways:
  - **Local app.** The Mac app starts the binary on loopback and shows the UI in its web view. On Linux and Windows
    the binary opens in the browser. There is no sign-in.
  - **Server variant.** Installed with Docker or as a Linux service on the person's own always-on machine and used
    from a browser. Still one person (see question 3 for sign-in).
- **Cloud sync is the person's own tool over the folder**: the built-in Git sync (P2.8), Google Drive, iCloud Drive,
  Dropbox or Syncthing. Mindmax notices changes those tools and other editors make.
- **Export** downloads the whole notes folder as a zip.

| Kept | Set aside (hidden in the UI, code and tables kept, not deleted) |
| --- | --- |
| Editor and every block, nested notes, favorites, recents, attachments, trash, history (improved by F5), Markdown and Notion import, export, Git sync, Projects (without grants), Tasks, Decisions, journal, templates, keyword search, opt-in external AI (meeting transcription and minutes, Ask AI, meaning search, agents), the Mac recorder and on-device engines | People and extra accounts, read-only and edit shares, secret links, Shared with me, project grants, the server change feed and two-device sync, team editing (L3), owner-to-person links (D7), sign-in on the local app, paid hosting (L6) |

## Why

The owner's direction on 7 December 2026, after comparing Mindmax with a native Markdown notes app they liked: real
folders and files, Markdown that formats as you type, version history on every note, and opening any `.md` file in
place. Plain files keep notes readable and portable without Mindmax and let any sync tool carry them. SQLite removes
Docker and a database server for one person.

## Consequences

- **File format.** Every block needs a Markdown form that round-trips exactly: task owner and due, toggles,
  callouts (`> [!NOTE]`), decision blocks, tables, code with a language, meeting blocks, links between notes, images,
  note icons. The note's stable ID goes in front matter, and unknown front matter is kept. Markdown that Mindmax
  cannot represent is kept as source, never dropped. The [files contract](../files-contract.md) (F1) defines all of
  this before any code changes.
- **Saves become file writes.** Write a temporary file and rename it. Before writing, compare the file's hash with
  the one last read, so a change made outside Mindmax is never overwritten silently. This replaces server revision
  checks for the local app.
- **Offline layer.** The IndexedDB outbox and service worker matter only for the server variant used from a
  browser. The local app's server is always on the same machine.
- **Search.** Keyword search moves to SQLite FTS5, and Hindi and Hinglish tokenisation must be checked again. Vectors
  move off pgvector `halfvec`, so the 371 ms p95 from decision 0006 no longer applies and must be re-measured.
- **Migrations.** A new SQLite migration line keeps the ledger rules (append-only, checksummed, fail closed).
  Existing PostgreSQL installs move into a notes folder through F11.
- **Parity.** The Mac app keeps the web UI in its web view. Opening any `.md` file in place is full on the Mac and
  Chromium-only on the web ([parity](../parity.md)).

## Owner's answers (7 December 2026)

1. **Sub-note layout: `Title/index.md`.** A note with sub-notes is a folder named after its title, and its own text
   is that folder's `index.md`. The [files contract](../files-contract.md) says when a note becomes a folder.
2. **Projects on disk: top-level folders** inside the notes folder.
3. **Server variant sign-in: yes.** It keeps one password when it listens beyond 127.0.0.1.
4. **Version history: in the app's own data folder**, not inside the notes folder, so a sync tool never touches
   the SQLite file. History does not travel with the notes. (The answer was "yes" to the proposal; confirm if the
   intent was `.mindmax/history/` instead.)
5. **Meeting audio: inside the notes folder**, so it travels with the notes and their sync. Large recordings count
   against the person's cloud storage; meeting retention (P4.8) still deletes audio when it expires.
