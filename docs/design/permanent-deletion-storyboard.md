# Permanent deletion storyboard (R1.1)

29 November 2026 · **Approved 29 November 2026** (all six decisions as recommended; icon row actions, header row, compact controls and a soft focus halo requested in review) · Web, inherited by the macOS app through its web view ·
Review board: [permanent-deletion.html](permanent-deletion.html) · Task: R1.1 in
`tasks/recovery-followups.json` (GitHub issue 122)

Today Trash keeps notes and files forever and frees no space. This adds **Delete forever**
for one trashed note and **Empty trash**, removing the note, its kept versions, its files and
its meetings from the server. Nothing is removed from backups, exports or a connected Git
repository's history, and the dialogs say so. Uses the approved UI refresh tokens, native
dialogs, compact controls (44 px on touch) and the existing pending-mutation rules from the
[recovery storyboard](recovery-storyboard.md).

## Decisions (approved)

1. **Only from Trash.** Delete forever is offered only on trashed notes (per row) and as Empty
   trash. No "delete forever" on an active note: trashing first keeps one undo step.
2. **No automatic expiry in this slice.** Trash keeps notes until you delete them. A
   workspace setting such as "Empty trash after 30 days" can follow; it would reuse the same
   server path.
3. **Files go with the note.** A file belongs to exactly one note, so the note's files (bytes,
   extracted text) are removed with it. Bytes are unlinked right after the commit; anything a
   crash leaves behind is removed by the existing orphan sweep. Storage usage drops at once.
4. **Meetings go with the note they live in.** A meeting whose block is in the deleted note loses
   its audio, transcript, minutes data and jobs. Its minutes note is a separate note (it was moved
   to root when the parent was trashed) and is **kept**; it stays readable as an ordinary note.
5. **Sync devices are told, and unsent work survives.** Other devices drop their clean copy. A
   device holding unsent edits to that note keeps them and offers **Save as a new note** or
   **Discard**. Never silently lost.
6. **Purge markers are kept for 90 days**, then expire with a per-workspace floor. A device that
   has been offline longer resyncs (decision 0004's `410 expired` path), which already preserves
   unsent work. This closes the open P2.3 tombstone item.

## Journey

1. **Trash** (sidebar → Trash). The list gets a header row (Note · Moved to trash · Actions).
   Each row ends in two icon buttons with accessible names and tooltips: restore (↺, **Restore
   note**) and bin (**Delete forever…**, turns red on hover). The header gains **Empty trash…**
   when the list is not empty. Controls are compact (32 px) with a mouse and 44 px on touch. Entry is blocked while the current
   note has unsaved edits, a pending save or conflict, an upload or composition (existing guard).
2. **Delete forever… (one note).** The dialog first loads a preview from the server
   (loading line, then the facts), then shows what will be removed:
   - the note and its N kept versions;
   - N files (total size), freeing that much storage;
   - N meetings: audio, transcripts and minutes data (minutes notes stay);
   - N people or links it is shared with, who lose access.

   Fixed copy: "This can't be undone. Copies in backups, exports and Git history are not
   removed." Buttons: **Cancel** (default focus) and a red **Delete forever**. If the preview
   fails: error with Retry; the destructive button stays disabled.
3. **Acknowledged.** The row leaves the list; a polite status announces "Deleted forever.
   12.4 MB freed." Focus moves to the next row, or to the Trash heading when empty.
4. **Empty trash…** shows totals for everything currently in Trash (notes, files and size,
   meetings, shares) and states that notes moved to trash after the dialog opened are not
   included. Typing is not required; the red button reads **Delete N notes forever**.
   Acknowledgement reports how many were deleted and space freed. The list empties.
5. **Stale or changed.** If the note was restored or changed on another device after the
   preview, the server refuses (409) and the dialog says "This note changed. Close and reopen
   Trash to see it now." Nothing is removed.
6. **Unknown outcome.** Same rule as other recovery actions: keep the dialog open with **Retry
   same request** and **Discard pending request…**; block closing, navigation and sign-out;
   warn on reload. Retry with the same mutation ID returns the original result even though the
   note no longer exists. Discard refreshes Trash without claiming success.
7. **Another device, clean copy.** The note disappears from that device's local store and Trash
   on its next sync. If it was open, the editor shows "This note was deleted forever on another
   device." with Close.
8. **Another device, unsent edits.** The note stays open with a banner: "This note was deleted
   forever elsewhere. Your unsent changes are only on this device." Actions: **Save as a new
   note** (creates a new note at root with the local title and content; files are not carried
   over and the banner says so) and **Discard…** (confirm). Until chosen, it stays recoverable
   across reloads.
9. **320 px.** The "Moved to trash" column folds under the title; the two icon buttons stay at
   the row's end with 44 px targets. Dialog facts become
   a single list; buttons stack with Cancel first.

## Draft API and data changes (for the contract after review)

To be added to the [recovery contract](../recovery-contract.md) and the
[offline contract](../offline-contract.md); listed here so they are reviewed together.

- `GET /api/v1/recovery/{noteID}/purge-preview`, trashed owned note:
  `{note:TrashSummary, versions, files, fileBytes, meetings, audioBytes, shares}`.
- `POST /api/v1/recovery/{noteID}/purge` `{mutationId, expectedRevision}` → `{noteId, freedBytes}`.
  Trashed note at that revision required, except an exact replay.
- `GET /api/v1/recovery/trash/purge-preview` → totals plus `asOf` (server time).
  `POST /api/v1/recovery/trash/empty` `{mutationId, asOf}` purges notes trashed at or before
  `asOf` that are still trashed → `{deleted, freedBytes}`. Bounded per request; the client
  repeats with the same `asOf` and a new mutation ID until `deleted` is 0.
- One transaction under the existing membership then note locks: delete shares, versions,
  attachment metadata (cascading extracted text), meetings in the note (and their chunks and
  jobs), semantic chunks and queue rows; clear references that point to it (a meeting's
  `minutes_note_id`, import item and report IDs, agent context); write the purge marker; delete
  the note row. File and audio bytes are unlinked after commit; unknown commit outcomes keep
  bytes for the sweep, as attachments already do.
- Mutation receipts can't live on a deleted note row, so a small receipt table keyed by
  workspace and mutation ID keeps the result for the replay window (24 hours).
- **Sync compatibility:** current web clients reject unknown event kinds, so a purge is recorded
  as a `trash` event with `purged: true`, and `/sync/state/{id}` answers
  `{kind:"trash", noteId, revision, purged:true}`. Old clients treat it as trashed (hidden),
  which is safe; updated clients drop the copy or apply step 8. Compaction keeps the marker as
  the note's latest event until the 90-day floor.
- Git sync: the next export removes the note's file in a new commit; earlier commits keep it.
- Agent proposals that target the note fail their existing revision recheck on apply.

## Parity

The Mac app hosts this web UI, so steps 1–9 come with it. Gap to record in `docs/parity.md`:
meeting audio recorded by the Mac app stays on that Mac; the bridge does not hear about a purge
done elsewhere, so that local audio is only removed by the Mac's own retention or meeting
delete. Closing it needs the Mac app to read the purge marker.

## Not in this slice

Automatic trash expiry, deleting a single file from a note, deleting an active note without
trashing it, erasing backups or Git history, and per-version deletion.

## Build status (29 November 2026)

Built in the web app (inherited by the Mac app's web view); contract in
[recovery-contract.md](../recovery-contract.md#permanent-deletion-r11), evidence in
[evaluations/permanent-deletion.md](../evaluations/permanent-deletion.md).
Differences from the frames above:

- Steps 7 and 8 reuse the existing "no longer available on the server" flow (same copy for
  a purge and for any other server-side loss) and add **Discard…** beside **Copy into a new
  note** and Download. The dedicated "deleted forever on another device" wording is not built.
- Purge receipts live in the permanent registry row, so a single-note retry replays at any
  time, not only for 24 hours. Empty trash batch receipts replay for a day.
- The text buttons in the dialog (Empty trash…, Close, Cancel) keep today's size until the
  app-wide button refresh; the row icons are already compact (32 px, 44 px on touch).
