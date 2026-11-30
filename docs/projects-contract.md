# Projects contract (P7.1)

26 November 2026. Personal projects group notes, and with them the meetings inside those notes. A project belongs to
one person in one workspace; there is no project sharing or team membership yet (P7.4). UI:
[projects-storyboard.md](design/projects-storyboard.md) (awaiting review). Schema: migration `0027_projects.sql`.

## Model

- `mindmax_projects(id, owner_id, workspace_id, name, revision, archived_at, created_at, updated_at)`. The name is
  trimmed, 1–200 characters, no control characters. At most 500 projects per person and workspace.
- `mindmax_notes.project_id` (nullable). **A note's project is its top-level note's project.** The server keeps this
  true: a new sub-note takes its parent's project; a moved note (and its sub-notes) takes its new parent's project;
  a note moved to the top level keeps the project it had. `NULL` is *No project*. Existing notes migrate to No project
  with their IDs, revisions and history unchanged.
- Archived projects keep their notes and can be restored, but take no new notes.

## API (`/api/v1/projects`, session and same-origin JSON like the rest of `/api/v1`)

| Request | Result |
| --- | --- |
| `GET /api/v1/projects` | `{projects: Project[]}` sorted by name; `Project = {id, name, revision, archived, noteCount, createdAt, updatedAt}`; `noteCount` counts notes not in the Trash, at every level |
| `POST /api/v1/projects {id, name}` | 200 with the project. Idempotent on the client-chosen `id`: repeating it returns the same project; the same id with another name, or an id used by someone else, is 409 `conflict`; 409 `limit` at 500 |
| `PATCH /api/v1/projects/{id} {expectedRevision, name?, archived?}` | 200 with the project (revision +1 when something changed). Stale revision: 409 `{code: "changed", project}` with the current project |
| `GET /api/v1/projects/{id}/delete-preview` | `{project, meetingNotes, titles}`: the notes it holds, how many hold meetings, up to five top-level titles |
| `POST /api/v1/projects/{id}/delete {expectedRevision, contents}` | `contents` is required: `unassign` moves its notes to No project; `trash` moves each note (sub-notes first) to the Trash, where each can be restored. Returns `{deleted, contents, notes}`. Notes already in the Trash just leave the project. Stale revision: 409 `changed` |
| `POST /api/v1/projects/assign {noteId, projectId \| null}` | Moves a top-level note and its sub-notes into an active project or to No project. A sub-note: 409 `sub_note`; an archived project: 409 `archived` |

A note can also start in a project: `PUT /api/v1/notes/{id}` accepts an optional `projectId` on the note's first save
(`expectedRevision` 0). An unknown, archived or someone else's project leaves the note in No project. The field is part
of the save's receipt hash, so a retry must repeat it exactly; the web client keeps it inside the immutable pending
save (also on the device).

`GET /api/v1/navigation?parentId=root&project=<id>|none` filters the top level of the tree; without `project` every
note is listed as before. Navigation items include `projectId`.

Unknown or another person's project or note is 404 everywhere; cross-account access is tested in
`internal/projects/integration_test.go`.

## Web

Sidebar **Project** selector (All notes, No project, active projects, Manage projects…), remembered per device and
account; **＋ New note** and **＋ New meeting** start in the selected project; **Project** selector in a top-level
note's action row; Settings → **Projects** (create, rename, archive/restore, delete with a preview and a required
choice). Offline the selector shows "All notes (offline)" and is disabled.

## Read-only project grants (P7.4)

Migration `0028_project_shares.sql`. A grant lets one named person (not a link) read every live note of the project,
with sub-notes and files, including notes added or moved in later. Archiving keeps grants; deleting the project
ends them; revoking takes effect on the next request.

| Request | Result |
| --- | --- |
| `GET /api/v1/projects/{id}/shares` | `{people: [{shareId, id, name, email, createdAt}]}` |
| `POST /api/v1/projects/{id}/shares {recipientId}` | 200 with the people; repeating changes nothing; yourself 422; unknown or disabled person 404 |
| `DELETE /api/v1/projects/{id}/shares/{shareId}` | revokes |
| `GET /api/v1/projects/assign-preview?noteId=&projectId=` | `{lost, gained}`: who would stop or start reading a top-level note moved to that project (or none) |

The recipient reads through the grant's id like a note share: `GET /api/v1/shared` lists it as `kind: "project"`
(`projectId`, `projectName`, `ownerName`); `GET /api/v1/shared/{grant}/project` lists its top-level notes;
`GET /api/v1/shared/{grant}/notes|files/{id}` reads any live note or file of the project. Search, Ask AI and agents'
`read_note` accept the grant id as the share id. `GET /api/v1/shares?noteId=` adds `project: {projectId, projectName,
people}` so the note's Share panel names inherited access. The move preview (`/navigation/{id}/move-preview`) and the
Project selector count grants; the selector asks to confirm when someone would gain or lose access.

## Projects on the device (P7.5)

While online, the web app caches the person's projects and `GET /api/v1/projects/note-map` (`{notes: {noteId:
projectId}, truncated}`, at most 50,000 notes) in the device store (`meta` key `['projects', scope]`, cleared with the
profile). Offline, the sidebar's Project selector lists the cached projects and filters the notes saved on the
device. A note created offline in a project records an intent on the device; its first save, from the editor or the
background outbox, sends `projectId`, so a reload or a retry keeps it. If the project was archived or deleted before
the note reached the server, the note is saved in No project and the app says so once ("saved in No project, because
the project chosen offline was archived or deleted meanwhile"). Unsent work is never dropped. Old clients send no
`projectId` and keep working; their notes land in No project.

**Offline changes** (storyboard §7) wait in the same device entry (`queue`, at most 500): new project (client id),
rename and archive/restore (with the revision they were made against), and moving a note to a project or out of one.
They show at once ("Waiting to sync" in Settings) and are sent in order when the server is reachable; a connection
failure stops the pass and keeps the rest. Every request is idempotent: a create repeats by id, and an update whose
reply was lost is recognised when the server already shows it. Conflicts are reported once in a notice that stays
until dismissed, and the server's version is kept: renamed or archived elsewhere ("“Hiring” changed elsewhere, so
your rename to “Hiring 2026” was not applied"), deleted, a sub-note, or an archived destination. A move that would
change who can read the note is not sent; the notes area asks **Move** / **Don't move**, using the same access preview
as online. A note created offline in a project also created offline is placed in it once the project exists.

## Meetings in projects (P7.3)

A meeting has no project of its own: it belongs to the note that holds its block, so it is in that note's project,
however it was captured (recording, upload, the Mac app) and through retries. Its minutes note is a sub-note of that
note, so it is created in the same project, and a regenerated sibling too (`internal/meetings` integration test).
**＋ New meeting** creates its note in the project selected in the sidebar.

- Moving the note (or assigning it to another project) moves the meeting and its minutes with it.
- Deleting a project never deletes a meeting or its audio. With *keep*, meetings stay with their notes in No project;
  with *trash*, the meeting stays attached to its note in the Trash and returns when the note is restored. Audio
  follows the workspace retention setting either way, and **Delete meeting** remains the only way to remove a meeting.
  The delete preview says how many of the project's notes hold meetings.

## Not covered yet

- Offline: sharing and deleting projects need a connection. Notes saved on the device but never opened online are not
  in its note map until the next online refresh. The offline Project row does not know whether a cached note is a
  sub-note; the server refuses moving a sub-note and the app says so.
- A project deleted with *trash* while one of its notes is open elsewhere: the open copy's next save gets the usual
  conflict.
- Tasks are not scoped by project; agent runs search everything the person may read (no project scope); exports
  carry no project (P7.6). Project grants are read-only and for people only (no links, no editing).
- Shared projects are not available offline to the recipient, as with shared notes.

## Sidebar order (30 November 2026)

`PUT /api/v1/projects/order` `{ids:[UUID...]}` (1-500, each once) stores the owner's order (migration 0036,
`position`); it answers the project list. Projects left out lose their position and follow the listed ones by
name; other accounts' IDs are ignored. No project revision changes. `GET /api/v1/projects` sorts by position, then
name. In the sidebar a project's heading can be dragged onto another project to sit just before it, and each
project's ⋯ menu has Move up and Move down. Favorites is always shown; dropping any note on it stars the note.
Only top-level notes can be dropped on a project section or on Other notes.

## Project pages and Home cards (30 November 2026)

Home shows a Projects row of cards (name and note count, in the sidebar order). A card, or Open project in the
project's ⋯ menu, opens the project's page in place of Home: its name and note count, New note and New meeting
(both start in the project), Search in project, and its top-level notes as cards, most recently edited first.
← Home or the sidebar's Home returns. The page reads the existing navigation API (`parentId=root&project=…`);
there is no new server route. Home's card rows are now an even grid.
The project page also lists the project's open tasks (from its notes and sub-notes, dated ones first, tick to
complete) and its recent meetings (those among the workspace's 20 most recent whose note is in the project), using
the note map, tasks and meetings APIs; no new route.

## Nested projects (30 November 2026, migration 0037)

Design and rules: [storyboard](design/nested-projects-storyboard.md). Projects carry `parentId` (null at the top).
`POST /api/v1/projects` accepts `parentId`; `PATCH /api/v1/projects/{id}` accepts `parentId` (an ID or null) to
move a project with its branch. The server refuses an unknown, archived or other-owner parent (404/409), a move into
the project's own branch (409) and nesting deeper than 6 levels (409). Two SQL functions,
`mindmax_project_branch(id)` and `mindmax_project_lineage(id)`, implement the rules:

1. Read-only project grants cover the branch (shared views, Can read, Ask AI and agent reads through a grant). Move
   and assign previews count grants on the target and every parent; a project's own grant list stays its own.
2. Project-scoped search (keyword, meaning, Ask AI) covers the branch.
3. Archiving or restoring a parent does the same to its branch.
4. `POST .../delete` on a project with sub-projects needs `subprojects`: `lift` (they move to its parent) or
   `delete` (the branch, deepest first, each with the same `contents` choice); otherwise 409 `has_subprojects`.
   The answer adds `projects`, the number deleted.

Note counts, a project's sidebar section and its page list its own notes; sub-projects appear as nested sections and
cards. Not covered: creating sub-projects offline (offline creation stays top-level) and project archives, which
still export one project at a time.

## Deleting a project moves its notes to the Trash (30 November 2026)

Settings no longer offers to keep a deleted project's notes: they always go to the Trash (each top-level note with
its sub-notes), after a second confirmation that names the number of notes. The API still accepts
`contents: "unassign"`; the web app sends `"trash"`.
