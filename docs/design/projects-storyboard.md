# Projects — storyboard (web, P7.1)

26 November 2026 · **Status: awaiting review.** Written before implementation (AGENTS.md) while the owner was away.
Text storyboard; reuses the sidebar, tokens and 720 px column. Projects are personal (no team membership); notes and
meetings without a project keep working exactly as before. Contract: [projects-contract.md](../projects-contract.md).

## 1. Sidebar

- Under **＋ New note / ＋ New meeting**, a **Project** selector: *All notes* (default, everything as today) ·
  *No project* · each active project by name · *Manage projects…*.
- With a project selected, the notes tree shows only that project's notes (and their sub-notes); **＋ New note** and
  **＋ New meeting** create their note in it. *No project* shows notes outside every project. Favorites and Recent are
  not filtered.
- The choice is remembered on this device. Offline, the selector shows "All notes (offline)" and is disabled.

## 2. Projects page (Manage projects…, or Settings → Projects)

- **New project**: name field (1–200 characters) and **Create**.
- One row per project: name (renamable inline: **Rename** → field → **Save**), note count, **Archive** (hides it from
  the selector; its notes stay where they are) / **Restore**, **Delete…**.
- Archived projects are listed under "Archived".
- If someone renamed or archived it elsewhere first: "This project changed elsewhere. Reload and try again."

## 3. Deleting a project

**Delete…** opens a confirmation inside the row: "Delete "{name}"? It holds {n} notes ({m} with meetings)", the
first titles, and a required choice:

- **Keep the notes** — they move to *No project* (nothing else changes).
- **Move the notes to Trash** — each note goes to the Trash, where it can be restored for as long as the Trash keeps it.

**Delete project** · **Cancel**. Nothing is ever deleted silently.

## 4. Moving a note into a project

Top-level notes get **Move to project…** in the note action row: a list of active projects plus *No project*. Its
sub-notes move with it. A sub-note follows its top-level note and cannot be moved to another project on its own (it is
moved out of its parent first). Moving a note under another note puts it in that note's project.

## Not in this slice

Project sharing and scoped search/AI (P7.4), meetings-in-projects polish (P7.3), offline project structure (P7.5),
project archives (P7.6), team projects.
