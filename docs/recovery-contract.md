# Note history and trash

17 November 2026 · P1.6 contract

Scope: bounded previous content versions, explicit version restore, reversible
single-note trash and restore. No permanent deletion, automatic trash expiry,
file removal, offline mutations or Projects. Existing files remain associated
with their stable note ID. Trashed notes and files are inaccessible through normal
note/navigation/attachment routes until the note is restored. Quota counts and GC
references continue including their files. History never rewinds the file list.

## State and retention

Add `deleted_at` to notes and an owner/workspace/note/revision-scoped snapshot
table. Keep at most 20 previous content snapshots per note, newest first. Capture
the previous accepted note in the same transaction as every new content save or
history restore; creation has no previous version. Exact retries add no snapshot.
Prune older snapshots transactionally. This is a fixed safety bound, not measured
storage capacity. Existing content becomes available as a previous version on its
next save; unavailable pre-upgrade history cannot be reconstructed.

Trash changes only the selected note: promote its direct children to root, clear
its parent/favorite/recent metadata, set deleted_at and increment its revision.
Descendants stay with those children. Restore from trash clears deleted_at and
increments revision; the restored note is at root and not favorited. Child
promotion does not edit content revisions. No silent subtree deletion. Keep trash
until explicitly restored; space is not reclaimed by trash. No erasure claim.

Serialize mutations with the existing membership row lock, then note lock. Check
ownership, membership, state and expected revision inside that transaction. Trash
and restore increment revision so stale editors cannot resurrect or overwrite.
Normal note saves reject trashed notes before replaying old save receipts.
Normal navigation excludes trash and rejects trashed move destinations. File
upload must recheck active note state at finalization, including replay; GET/HEAD
also require active note state. Already-authorized transfers may finish if trash
occurs after their authorization.

Recovery mutations use the note's bounded latest mutation receipt with a canonical
hash containing action and full input; do not collide with ordinary save payloads.
An exact latest retry replays the accepted current result before expected-state
checks. Same ID/different payload is 409. Older retries after another mutation
return 409/404 and never reapply. Unknown commit outcomes retain the original
client intent until acknowledged or explicitly discarded. No durable outbox claim.

## API

All routes require existing session, Host/Origin/fetch metadata and JSON guards.
IDs/revisions validated; other owners return 404. Browser note responses remain bounded at 8 MiB to accommodate JSON escaping of
accepted 1 MiB documents. GETs reject unknown/duplicate
queries. Recovery mutation bodies are strict JSON, <=4 KiB. Errors `{error:string}`:
400 invalid path/query, 401 no session, 404 missing/forbidden/state unavailable,
409 stale revision or receipt mismatch, 422 invalid body, 503 unavailable.

- `GET /api/v1/recovery/trash?cursor=UUID`: `{notes:TrashSummary[],nextCursor:null|UUID}`,
  at most 50 sorted UUID ascending; TrashSummary is NoteSummary plus deletedAt.
- `GET /api/v1/recovery/{noteID}/history`: `{versions:NoteSummary[],limit:20}`,
  newest revision first, <=20; active owned note required. Each summary ID is noteID.
- `GET /api/v1/recovery/{noteID}/history/{revision}`: `{note:Note}` for retained
  previous version, active owned note required; same schema as ordinary notes.
- `POST /api/v1/recovery/{noteID}/restore-version`:
  `{mutationId:UUID,expectedRevision:positiveInteger,revision:positiveInteger}`.
  Active owned note and retained snapshot required. Return `{note:Note}` of new
  revision; title/schema/content restored, IDs preserved, location/files unchanged.
- `POST /api/v1/recovery/{noteID}/trash`:
  `{mutationId:UUID,expectedRevision:positiveInteger}`. Return
  `{note:Note,deletedAt:RFC3339}`. Active note required except exact latest replay.
- `POST /api/v1/recovery/{noteID}/restore-trash`: same input; return `{note:Note}`
  for active new revision at root. Trashed note required except exact latest replay.

Note/NoteSummary retain the existing notes contract. GET trash contains no note
bodies. No cross-owner conflict content is returned. Commit failures return 503
without claiming rollback or success. History restores validate the stored content
against today's document schema before applying it; malformed/unsupported content
returns 422 and leaves current content unchanged.

## Reviewed UI contract

Use existing compact system typography, tokens and flat controls. Add History and
Move to trash to saved-note actions, and a separate Trash button in the sidebar.
Native modal dialogs with focus restoration, Escape, accessible labels, 44 px
targets and 320 px layouts. History lists timestamps/revision/title, loads one
read-only preview, and explicitly confirms restoring. Show that files do not rewind.
Trash lists titles/deletion times, paginates, and restores at root. State empty,
loading, errors and success. Explain child promotion before moving to trash.

Block recovery entry while unsaved edits, pending save/conflict, composition or
upload exist; ask users to save/resolve first rather than silently discard. While
a recovery dialog is open, editor mutations and navigation/sign-out are blocked.
Recovery mutation retries retain exact immutable input. During unknown outcomes
keep the dialog open with Retry and explicit Discard pending request; warn it may
already have applied. Reload warns on pending mutations. Acknowledged history
restore installs the returned note and refreshes navigation/files; trash clears
the editor, restore-trash opens the returned note. No optimistic success.

## Ordered implementation

1. Review mockup/storyboard and contract; write failing ownership/state tests.
2. Snapshot/tombstone schema plus save, lifecycle and history APIs; verify real PG.
3. Active-state filtering across navigation and files; verify stale/racing requests.
4. UI/API validation, exact retries, integration with editor pending guards.
5. Full Go/web checks, isolated migration/recovery/API smoke, browser and Docker
   persistence checks; document evidence and update existing GitHub issue #15.

Projects stay Phase 7, first after v1; parent notes remain directory-style groups.

## Permanent deletion (R1.1)

29 November 2026 · Built from the approved [storyboard](design/permanent-deletion-storyboard.md).
Replaces "no permanent deletion" above for trashed notes only; active notes still
go to trash first, and nothing expires automatically.

- `GET /api/v1/recovery/{noteID}/purge-preview` → `{note:TrashSummary, preview}`;
  `preview` is `{versions,files,fileBytes,meetings,audioBytes,shares}` (counts only).
  Trashed owned note required, else 404.
- `POST /api/v1/recovery/{noteID}/purge` `{mutationId,expectedRevision}` →
  `{noteId,freedBytes}`. Same receipt rules as other recovery mutations: stale
  revision 409, active/missing/other owner 404. An exact retry after the note is gone
  replays the result from the purge registry; any other request for it is 404.
  A meeting in the note with a running job → 409 `{code:"meeting-busy"}`, nothing removed.
- `GET /api/v1/recovery/trash/purge-preview` → `{notes, preview, asOf}`. `asOf` is the
  newest `deletedAt` counted (null when trash is empty).
- `POST /api/v1/recovery/trash/empty` `{mutationId,asOf}` purges up to 50 notes trashed
  at or before `asOf`, oldest first → `{deleted,freedBytes,remaining}`. The client
  repeats with the same `asOf` and a new mutation ID while `remaining`. Batch receipts
  replay exactly for a day; a reused ID with another body is 409.

One transaction under the membership lock removes, for the selected notes: meetings
whose block is in them (audio chunks, transcript, minutes data, jobs), attachment
metadata and extracted text, shares, kept versions, semantic chunks and queue rows; it
detaches meetings whose minutes note is purged, clears import and agent-run references,
moves any remaining child to root (defensive; trash already promotes children), writes
a registry row (`mindmax_purged_notes`: IDs, final revision, receipt, never content) and
deletes the note rows. A delete trigger appends a feed event `kind:"trash"`,
`purged:true`, revision = trash revision + 1. File and audio bytes are unlinked after
commit; an unknown commit outcome keeps them for `files-gc` (now also run daily by
`serve`) and the hourly meeting orphan sweep. A note ID in the registry is never
re-created by a late create retry.

Not erased: backups, exports already downloaded, Git sync history (the next export
removes the file in a new commit). The minutes note of a purged meeting stays.

## Sub-notes go to the trash with their note (30 November 2026)

Replaces "promote its direct children to root" above. Trash moves the note **and every live note under it** to the
trash with one `deleted_at`; the note leaves its place (as before) and its sub-notes keep their place under it.
Every affected revision advances (sync feed `trash` events). Restore brings back, in place, exactly the sub-notes
trashed with it (same `deleted_at`); a sub-note trashed on its own earlier stays in the trash. `GET .../trash` lists
only the top of each trashed branch and adds `subNotes`. Delete forever on a note removes its trashed branch, and its
preview counts all of it (`notes`). Deleting a project moves each top-level note to the trash with its branch.

## Markdown folder history (F5)

See the [storyboard](design/folder-history-storyboard.md). Folder history lives in
the app's SQLite database under its data directory. The notes folder contains no
history files. Notes without a folder mapping keep the previous 20-version
behavior.

The current document is already stored as the live revision. When a folder note's
accepted title or document changes, preserve the prior revision inside the same
transaction. This applies to editor saves, restores, and accepted outside changes,
including outside changes discovered during a save. Compare documents ignoring
generated block IDs and JSON object key order. Unchanged content, repeated saves,
and metadata-only changes do not create snapshots. A return to an earlier state
after a distinct edit is still meaningful history. Stable note IDs keep history
across file renames and moves. The watcher records the stable file states it
observes. Intermediate writes between observations may be missed.

Keep all snapshots younger than 24 hours, the most recent snapshot of each UTC
hour from 24 hours to 7 days, and the most recent of each UTC day from 7 to 90
days. Retention starts when the previous state is captured, so the first edit
to a long-idle note can still be undone. Read queries hide expired snapshots. A background sweep prunes in bounded
transactions. Measured storage depends on edit rates and document sizes.

History list accepts an optional exclusive `before` revision and returns
`nextCursor` when there are more entries beyond the page. A historical summary
can include `source: "outside"` when the previous accepted state came from the
folder watcher. The existing preview API returns the full retained state.
The editor's last saved note is the current comparison choice.

Restore accepts the same request plus an optional `block` with the zero-based
`from` index in the saved version, the `at` index in the current note, and a
boolean `replace`. A replacement changes that one current block. An insertion
keeps the other blocks in place. The UI identifies a changed counterpart or an
insertion point from the comparison and only offers block restore against the
current note. The server bounds both indexes, validates the resulting document
and checks the current revision. A block restore keeps the current title. A
whole-note restore can rename the Markdown file when it restores the title.
Both go through the same folder write and disk conflict checks as an editor
save. Attachments and note placement keep their current state.
