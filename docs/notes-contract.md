# First persistent notes slice

16 November 2026 · P1.3 implementation contract

17 November update: P2.1 extension and account-bound request expectations linked below.

The existing note-editor mockup and storyboard are the visual reference. This
slice adds an authenticated note list, new note, title, rich body, server saving
and reopen. Use only working navigation/actions. Nested notes, sharing, imports,
attachments, durable offline storage and AI are outside this original slice.
Subsequent navigation/files/recovery contracts extend it; the
[P2.1 device/offline contract](offline-contract.md) now specifies automatic durable copies
and identity-verified automatic pending-save retry. Full remote change cursors
and deletion propagation remain later work.

The editor supports paragraphs, headings 1–3, bold, italic, strike, inline code,
bullet/number lists, checkboxes, block quotes, code blocks, horizontal rules,
hard breaks and safe links. Version 1 content is Tiptap JSON. Every block node
(all non-text nodes except doc and hardBreak) has a unique UUID in attrs.id.
Formatting and edits preserve IDs; new/split/pasted blocks receive fresh IDs.
Only supported node-specific attributes and marks are accepted by the server.

## API

All routes require a current session and resolve owner/workspace from that session.
Mutations enforce the existing Host, Origin, fetch-metadata and JSON checks.
No client-supplied owner/workspace is accepted as authority. Unknown/other-owner
IDs return 404. Updated browser content PUTs include expected identity headers
`X-Mindmax-User` and `X-Mindmax-Workspace`; middleware compares both to the live
session before dispatch. Partial, duplicate or mismatched bindings return 401.
Clients omitting both keep existing behavior. These headers do not authenticate
a request or replace session/Host/Origin checks.

- `GET /api/v1/notes?cursor=UUID`: `{notes: NoteSummary[], nextCursor: string|null}`.
  Up to 50 items, ordered by UUID ascending for stable keyset pagination.
- `GET /api/v1/notes/{UUID}`: `{note: Note, lastEditedBy?: string}` (`lastEditedBy` names a person with an edit share who saved the latest revision; see the sharing contract, L3).
- `PUT /api/v1/notes/{UUID}`: `{mutationId: UUID, expectedRevision: integer,
  title: string, schemaVersion: 1, content: Document}` → `{note: Note}`.
  New notes use a client-generated UUID and expectedRevision 0; updates use the
  acknowledged revision. A successful save is 200 (including create/replay).

NoteSummary: `{id, title, revision, updatedAt}`. Note adds `{schemaVersion:1|2|3,content}`.
Dates are RFC3339 UTC, revision starts at 1. Title may be empty (UI: Untitled),
at most 300 Unicode code points; request at most 4 MiB (raised from 1 MiB on
23 November 2026 so a long meeting transcript table fits), depth at most 32, 200,000
nodes (raised from 5,000 for the same reason) and at most 200,000 Unicode text code points. Reject unknown schema/nodes,
attributes, marks, duplicate/invalid block IDs and unsafe link protocols.

Errors: `{error:string}` with 400 invalid cursor/ID, 401 session expired,
403 origin/host, 404 unknown or forbidden note, 409 revision conflict,
413 oversized request, 422 invalid content, 503 unavailable. A stale save returns
`{error:string,note:Note}` only for an owned note. Reusing the latest mutation ID
with a different payload returns 409 without changing content. Exact latest
retries replay the same accepted note/revision. Older retries after another save
are rejected as stale, never applied again. This is a bounded latest-write receipt,
not a durable offline outbox protocol.

P1.6 extends this with the [history and trash contract](recovery-contract.md).
Trashed notes are excluded and normal saves reject them before receipt replay.
Accepted content updates retain up to 20 previous versions transactionally.
The browser bounds note JSON responses at 8 MiB: accepted 1 MiB request content
can expand when the server escapes HTML characters. Request/document limits are
unchanged. This allowance is a safety bound, not a measured capacity target.

Save and ownership checks run in one database transaction. A membership row lock
serializes writes for an owner/workspace, including competing note creation;
revision changes and latest receipt commit with the content. Other-account
collisions cannot claim, overwrite, or reveal an existing note.

## Interaction storyboard for this slice

1. Sign in → Notes empty state, New note and account/sign-out controls.
2. New note → blank local editor immediately. Title/body changes show Unsaved
   changes. Save explicitly or after a short typing pause → Saving… → Saved to
   server only after acknowledgement. Newer edits during a save stay dirty.
3. Reload/open an acknowledged note → retrieve the same content from PostgreSQL.
4. Request failure → retain edits, show Retry save and Download copy; never claim
   device persistence. Block note switching, new-note creation and sign-out while
   dirty unless the user explicitly chooses to discard. beforeunload warns on exit.
5. Conflict → retain current edits and the returned server version, show both
   complete versions and allow Download copy / Save as a separate note / load
   server only after explicit discard confirmation. No automatic overwrite.
6. Narrow screen → accessible note-list toggle, wrapping toolbar, readable writing
   surface; keyboard focus and English/Hindi content work throughout.

This original slice protects edits in the open browser tab. The revised P2.1
direction automatically keeps committed device drafts, pending requests and
conflicts across reload.
Saved on device is distinct from Saved to server. Storage failure preserves the
open draft/export and blocks the corresponding PUT. Automatic pending-save retry
requires a freshly verified matching identity and retains exact request bodies
before newer edits. This is an automatic outbox
subset while the app is open; closing defers retry until the next open. It does
not use OS Background Sync or full server-cursor synchronization. See the [P2.1 verification record](evaluations/device-notes.md) for observed behavior
and unqualified crash, disk-full, accessibility and resource gates.

The editor uses Tiptap 3.32.2 with its official React bindings, StarterKit,
task-list extensions and public UniqueID extension. UniqueID keeps block IDs
through split, merge, paste and undo operations. References checked during this
implementation: [React integration](https://tiptap.dev/docs/editor/getting-started/install/react),
[custom attributes](https://tiptap.dev/docs/editor/extensions/custom-extensions/extend-existing),
and [UniqueID](https://tiptap.dev/docs/editor/extensions/functionality/uniqueid).

## Tables, meeting blocks and schema version 2 (23 November 2026)

Content may include `table` → `tableRow`+ → (`tableHeader` | `tableCell`)+, each cell
holding one or more `paragraph`s (text, hardBreak and the existing marks; no nested
tables, lists or headings in cells). Tables and rows have no attributes. Cells carry
only `colspan` and `rowspan` (integers 1–8) and `colwidth` (null or 1–8 integers,
1–10,000 each); the editor's stock `align` cell attribute is removed. A table may be in
any block container. Cell paragraphs have unique IDs like every paragraph. Limits: 8
columns (sum of colspans in a row), 5,000 rows per table, 20 tables per note.
`meetingBlock` (attrs `{meetingId: uuid|null}`, no content, no `id`) holds a meeting.

**Schema version.** `schemaVersion` is 2 exactly when the content contains a table node
or `meetingBlock`, otherwise 1. A save states the version its content requires; the
server rejects a mismatch (422) and stores the value (migration 0011 allows 1 and 2).
Stored history snapshots follow the same rule. This is the guard against old cached
web shells: a client that only understands version 1 rejects version 2 notes when it
reads them (`schemaVersion !== 1`) and so cannot load them into an editor that would
drop the unknown nodes and save the damage back. The device store applies the same
check and the same node, table and size limits. A note that loses its last table goes
back to version 1. Clients that cannot render a node must preserve it unchanged.

## Task owner and due date, schema version 3 (25 November 2026)

A `taskItem` may carry two optional attributes besides `id` and `checked` (groundwork for the
Tasks view, backlog P2.9; there are no editor controls for them yet):

- `owner`: text, already trimmed, 1–100 characters (Unicode code points), no control
  characters. An empty, blank, untrimmed or longer value is rejected, not normalised.
- `due`: a calendar date written `YYYY-MM-DD` that exists (no `2026-02-30`, no time part).

`null` or absence means "not set". No other attribute is accepted on a task item, and these
two are accepted on no other node.

**Schema version.** The version is the highest any node requires: 3 exactly when some task
item has a non-null `owner` or `due`, else 2 when the content has a table or meeting block,
else 1. A task list that sets neither stays at its old version and remains readable by older
clients. Migration 0013 widens the stored check to 1, 2 and 3; the stated-version rule, history
snapshots and the device store are the same as for version 2, so an older client refuses a
version 3 note rather than rewriting it without the attributes. Queued drafts are never
stranded: a pending save states the version its own content requires and the device store
accepts versions 1–3. The editor reports unset attributes as `null`, and the web app removes
those before saving so notes that do not use them are stored exactly as before.

**Exports.** Markdown writes them as text after the task's first line, e.g.
`- [ ] Send the report (owner: Asha K, due: 2026-12-01)` (only the parts that are set; the owner
is escaped like other text). Plain text writes the same ` (owner: …, due: …)` suffix. JSON
export keeps the attributes. Shared fixtures `internal/notes/testdata/task-*.json` are
validated by both the Go validator and the web validators.

## Toggle blocks (schema version 4, 30 November 2026)

`{"type":"toggle","attrs":{"id":UUID},"content":[paragraph, block*]}`: the first paragraph is the always-visible
title and the blocks after it fold away. Any block may be inside, including tables and other toggles; it may sit
wherever a block may (document, quote, list item, task item, toggle). A document containing one is version 4
(migration 0035 allows it). Whether a toggle is open is per view and never saved. Exports write the title line and
then the contents. Insert with `/toggle`. Meeting minutes put the raw transcript in one.

## Links between notes (30 November 2026)

A note link is an ordinary link mark whose `href` is `#note=<uuid>`; a full address of the same server
(`https://host/#note=<uuid>`, as Copy link writes for chat or email) is treated the same. Clicking one opens the
note. They are drawn as small tags. They are made with `[[` or `@`, the `/` menu's Link to note, or by pasting a
copied link: Copy link puts both the address (plain text) and a titled `#note=` link (HTML) on the clipboard.

## Callout blocks (schema version 5, 4 December 2026)

`{"type":"callout","attrs":{"id":UUID,"kind":"note|tip|warning|risk"},"content":[paragraph, (paragraph|bulletList|orderedList|taskList)*]}`:
a tinted block for emphasis. The first child is a paragraph; headings, code, tables, toggles, quotes and other
callouts are refused inside. It may sit only at the top level of a note or inside a toggle. A document containing
one is version 5 (migration 0039 allows it). Markdown export writes a GitHub-style admonition (`> [!NOTE]`,
`[!TIP]`, `[!WARNING]`, `risk` as `[!CAUTION]`); the Markdown import reads those markers back (`[!IMPORTANT]`
becomes a warning; an unknown marker, or a quote holding other blocks, stays a quote and the import warns).
Plain text writes `Kind: text`. Insert with `/callout`, `/note`, `/tip`, `/warning` or `/risk`.

## Decision blocks (schema version 5, 4 December 2026)

`{"type":"decision","attrs":{"id":UUID,"kind":"decision|conditional|rejected|proposal|open","condition":text|null,"replaces":text|null,"date":"YYYY-MM-DD"|null},"content":[inline]}`:
one line of inline text (like a paragraph). `condition` is 1-500 characters, `replaces` at most 500, neither with
control characters; `date` is a real calendar date as for a task's `due`. Null or absent means not set; no other
attribute is accepted. A decision may not sit inside a callout. A document containing one is version 5.
Exports write a bold lead line (`**Conditional decision (2026-12-03):** text`) then `On condition:` and `Replaces:`
lines; there is no Markdown import for decisions. Insert with `/decision` (date defaults to today). Shared fixtures
`internal/notes/testdata/callout-*.json` and `decision-*.json` are validated by both the Go validator and the web
validators. The Decisions view is not part of this stage.

## Templates note marker (D4, migration 0040)

A member's Templates note is marked by `mindmax_notes.is_templates` (personal metadata like the icon: setting it never changes the revision, content or receipt). At most one note per owner and workspace is marked (partial unique index) and a marked note is always top level (check constraint; moving it under another note is 422 "Templates must stay at the top level"). Its direct children are the note templates.

- First save: `PUT /api/v1/notes/{id}` may carry `templates:true` on a new note (revision 0); ignored when another note is already marked or the note exists. Omitted, the request hashes as before.
- Later: `PUT /api/v1/navigation/{id}/templates` with `{templates:bool, expectedRevision}`; a stale revision is 409, a non-top-level note 422. Marking releases any other marked note. `GET /api/v1/navigation?view=templates` returns the marked note; items carry `templates`.
- Moving to Trash clears the marker. Not carried by export/import or Git sync (the person marks the folder again), and not in the sync feed (the feed trigger watches content, parent, favorite and deletion only); the marker is read online.
- Placeholders and copying are client-side only: `{{date}}`, `{{title}}`, fresh block ids, unchecked tasks, emptied meeting blocks (docs/design/templates-task-filters-storyboard.md).
