# First persistent notes slice

16 November 2026 · P1.3 implementation contract

The existing note-editor mockup and storyboard are the visual reference. This
slice adds an authenticated note list, new note, title, rich body, server saving
and reopen. Use only working navigation/actions. Nested notes, sharing, imports,
attachments, durable offline storage and AI remain later slices.

The editor supports paragraphs, headings 1–3, bold, italic, strike, inline code,
bullet/number lists, checkboxes, block quotes, code blocks, horizontal rules,
hard breaks and safe links. Version 1 content is Tiptap JSON. Every block node
(all non-text nodes except doc and hardBreak) has a unique UUID in attrs.id.
Formatting and edits preserve IDs; new/split/pasted blocks receive fresh IDs.
Only supported node-specific attributes and marks are accepted by the server.

## API

All routes require a current session and resolve owner/workspace from that session.
Mutations enforce the existing Host, Origin, fetch-metadata and JSON checks.
No client-supplied owner/workspace is accepted. Unknown/other-owner IDs return 404.

- `GET /api/v1/notes?cursor=UUID`: `{notes: NoteSummary[], nextCursor: string|null}`.
  Up to 50 items, ordered by UUID ascending for stable keyset pagination.
- `GET /api/v1/notes/{UUID}`: `{note: Note}`.
- `PUT /api/v1/notes/{UUID}`: `{mutationId: UUID, expectedRevision: integer,
  title: string, schemaVersion: 1, content: Document}` → `{note: Note}`.
  New notes use a client-generated UUID and expectedRevision 0; updates use the
  acknowledged revision. A successful save is 200 (including create/replay).

NoteSummary: `{id, title, revision, updatedAt}`. Note adds `{schemaVersion:1,content}`.
Dates are RFC3339 UTC, revision starts at 1. Title may be empty (UI: Untitled),
at most 300 Unicode code points; request at most 1 MiB, depth at most 32, 5,000
nodes and at most 200,000 Unicode text code points. Reject unknown schema/nodes,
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

This slice protects edits in the open browser tab. Recovery across closing the tab
or crashes requires the planned durable device-storage and sync phases.

The editor uses Tiptap 3.32.2 with its official React bindings, StarterKit,
task-list extensions and public UniqueID extension. UniqueID keeps block IDs
through split, merge, paste and undo operations. References checked during this
implementation: [React integration](https://tiptap.dev/docs/editor/getting-started/install/react),
[custom attributes](https://tiptap.dev/docs/editor/extensions/custom-extensions/extend-existing),
and [UniqueID](https://tiptap.dev/docs/editor/extensions/functionality/uniqueid).
