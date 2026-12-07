# Nested notes and navigation

16 November 2026 · P1.4 implementation contract

Follow the existing notes mockup and storyboard, adding personal nested notes,
favorites, recent notes and safe moves. Projects are in [projects-contract.md](projects-contract.md). Note content,
save revisions and latest mutation receipts retain the P1.3 contract.

Navigation metadata is separate from content revisions. All requests use the
existing session/Host/Origin/JSON boundary and server-derived owner/workspace.
Other-account IDs and destinations return 404 without identifying the note.

NavigationItem is `{id,title,revision,updatedAt,parentId:null|UUID,favorite:boolean,projectId:null|UUID,icon:null|string}`.
`icon` (UI refresh 7, migration 0033) is an optional emoji the owner chose for the note: 1–16 code points, at
most 64 bytes, no spaces or control characters. Like `favorite` it is personal metadata: setting it never changes
the note's revision, content, latest receipt or change feed, it is not in exports or the device store, and offline
clients show no icon.
List responses (`GET /api/v1/navigation?…`) also carry `hasChildren:boolean`: whether the note has sub-notes
outside Trash (UI refresh 4, 27 November 2026), so the sidebar shows a disclosure only where there is something
to open. Detail and mutation responses omit it; clients must treat a missing field as unknown.

- `GET /api/v1/navigation?parentId=root|UUID&cursor=UUID` lists direct children
  (default root), at most 50, UUID ascending, `{items,nextCursor}`. At the top level, `project=UUID|none`
  (P7.1) lists only that project's notes or notes in no project.
- A move puts the note and its sub-notes in the new parent's project; a note moved to the top level keeps its project.
- `GET /api/v1/navigation/{UUID}/move-preview?parentId=root|UUID` (P7.2) returns
  `{projectFrom, projectTo, lost, gained}` without changing anything: the project change, and the people (or "a link")
  who would gain or lose read-only access through shares that include sub-notes. 404 for an unknown note or
  destination, 422 for a destination inside the note. The Move dialog shows it before **Move here**.
- `GET /api/v1/navigation?view=favorites&cursor=UUID` lists favorites with the same
  pagination. `view=recent` returns the latest 50 explicitly opened notes ordered
  by last-open time descending, UUID as tie-breaker, nextCursor null.
- `GET /api/v1/navigation/{UUID}` returns `{item,ancestors:NavigationItem[]}` with
  ancestors ordered root to parent, at most 31. Roots have no ancestors.
- `PATCH /api/v1/navigation/{UUID}` with `{expectedParentId:null|UUID,parentId:null|UUID}`
  moves a saved note and its subtree. Return `{item,ancestors}`. Reject self/descendant
  destinations and resulting depth over 32 (422). Compare expectedParentId under
  lock; concurrent divergent moves return 409. Replaying the already-current
  destination succeeds without another change.
- `PUT /api/v1/navigation/{UUID}/favorite` with `{favorite:boolean}` sets favorite
  idempotently and returns `{item,ancestors}`.
- `PUT /api/v1/navigation/{UUID}/icon` with `{icon:string|null}` sets or clears the icon idempotently and
  returns `{item,ancestors}`; an invalid icon is 422.
- `GET /api/v1/navigation/{UUID}/backlinks` (UI refresh 10) returns `{items:NavigationItem[]}`: the caller's
  notes outside Trash, other than this one, whose content contains a `#note=<UUID>` link to it, most recently
  edited first, at most 50. Computed on request from note content (no stored index); 404 for an unknown or
  another account's note. Notes shared with the caller are not searched.
- `POST /api/v1/navigation/{UUID}/view` with `{}` records opened time and returns
  `{ok:true}`. Merely listing a note does not change recent history.

Errors use `{error:string}`: 400 invalid query/ID, 401 unauthenticated, 403 browser
boundary, 404 unknown/forbidden note or destination, 409 stale move, 422 invalid
body/cycle/depth, 503 unavailable. Metadata request bodies are at most 4 KiB.
Membership locks serialize hierarchy mutations with content writes and membership
revocation. Parent traversal is owner/workspace scoped and bounded in depth/time.
Existing notes migrate as root notes, not favorites, with no recent-open time.

## Reviewed interaction flow

1. Sidebar modes: All notes, Favorites, Recent. All notes shows a lazily expanded
   hierarchy, with explicit Load more at each loaded level. Expand/collapse has a
   named button and aria-expanded; ordinary note titles remain opening buttons.
2. Opening a note shows its ancestor breadcrumb and records a recent visit. These
   ancillary failures do not discard note content. Breadcrumb buttons open parents.
3. A saved note offers Add/Remove favorite and Move. Unsaved new notes first save.
   Moving uses a dialog with a paginated folder-style destination browser, Root
   destination, breadcrumb/back navigation and explicit Move here/Cancel actions.
   Do not require users to enter UUIDs. Invalid moves show a useful error, retain
   the dialog and leave the hierarchy unchanged.
4. Existing unsaved-edit, in-flight save, conflict and sign-out protections remain.
   A metadata operation never replaces the edited document or changes its revision.
5. Keyboard Tab reaches every control; Enter/Space activates it. Arrow keys and
   Home/End navigate visible note entries without overriding editing shortcuts.
   Mobile uses the existing accessible notes drawer; modes and dialog fit 320px.

This slice does not add sharing, inherited permissions, project membership or
offline hierarchy changes. Favorites and recent visits belong to the current owner.

## Templates marker (D4)

`NavigationItem` also carries `templates:boolean`. `PUT /api/v1/navigation/{UUID}/templates` with `{templates,expectedRevision}` sets or clears it (see the notes contract); `?view=templates` lists the marked note. A marked note cannot be moved under another note.
