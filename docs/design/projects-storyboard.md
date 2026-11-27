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

## 5. Searching inside a project (P7.4)

27 November 2026 · awaiting review.

- With a project selected in the sidebar, search results show a scope line above them: **In "Launch"** ·
  *Search everywhere*. Results are the project's notes only (keyword and meaning); notes shared with you are left out.
- *Search everywhere* drops the scope for this search only; the sidebar keeps the project.
- Ask AI answers from the notes ticked in those results, so a scoped search gives a scoped answer; citations are
  unchanged. With *No project* selected, the scope line reads **Outside every project**.

## 6. Sharing a project read-only (P7.4)

27 November 2026 · awaiting review. Named people only: no secret links for projects.

- Settings → Projects, on an active project: **Share…** opens the same panel as a note's Share, listing people
  (administrator-created accounts) with **Share** and, for each grant, **Stop sharing**. A line explains: "They can
  read every note in this project, including notes added later, with their sub-notes and files. They cannot edit."
- A note's Share panel shows inherited access it cannot change there: "Also readable through the project "Launch":
  Asha, Ravi" with a link to the project's sharing.
- **Shared with me** lists a shared project as one entry (project name, owner); opening it shows its top-level notes
  as a list, each opening read-only like a shared note.
- Moving a note into or out of a shared project: the Move dialog and **Project** selector say who gains or loses
  read access (P7.2 preview), and the Project selector asks to confirm when someone would lose or gain access.
- Archiving a project keeps its grants; deleting it ends them. Stopping sharing takes effect on the next request
  (search, reading, Ask AI, agents).

## 7. Projects offline (P7.5)

27 November 2026 · awaiting review. Decisions made while the owner was away:

- **Offline, these wait and sync later:** New project, Rename, Archive / Restore (Settings → Projects), and a
  top-level note's **Project** selector. Each shows at once on this device, marked "Waiting to sync" in Settings.
- **Online only:** Share… and Delete…, because they change what other people can read or remove notes; offline
  they are disabled with "Needs a connection".
- **On reconnect**, waiting changes are sent in the order they were made; repeating one after a lost reply changes
  nothing. A note created offline in a project made offline is placed in it once the project exists.
- **Conflicts never drop work and are said plainly**, once, in the notes area:
  - renamed or archived elsewhere first → the other change is kept: "“Launch” changed elsewhere, so your rename to
    “Launch v2” was not applied";
  - the project was deleted → "“Launch” no longer exists; moves into it were not applied";
  - a note moved offline into or out of a **shared** project is not moved automatically: "Moving “Plan” to
    “Launch” would let Asha read it" with **Move** / **Don't move** (the same check as online).

## Not in this slice

Offline project structure (P7.5),
project archives (P7.6), team projects.
