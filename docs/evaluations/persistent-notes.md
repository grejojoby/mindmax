# First persistent notes verification

16 November 2026 · Preparatory P1.3 implementation; release gates remain open

The existing note mockup/storyboard and the reduced
[first-slice mockup](../design/notes-first-slice.html) were reviewed before editor
implementation. The [contract](../notes-contract.md) defines the supported JSON
schema, stable block IDs, account boundary, request limits and retry semantics.
Parallel Sol and Terra work covered the Go API, React editor, and independent
integration/security checks; review findings were resolved before merge.

## Automated evidence

- Go race tests and vet passed. Opt-in notes database integration tests also ran
  with `-race` in an empty, disposable PostgreSQL database. They verify two
  accounts cannot read or overwrite each other's notes, simultaneous revisions,
  duplicate/stale writes, pagination, revoked sessions and request limits.
- `scripts/notes_smoke.py` passed against the actual combined binary: authenticated
  create/read/list, exact retry, changed mutation payload rejection, stale-save
  conflict with current content, unsafe/unsupported content rejection, Unicode
  and stable block IDs. Saved content survived process and database restarts.
- Existing foundation and account smoke checks passed with the new migration.
  Each script removed only its uniquely labelled disposable database/volume.
- Client tests cover immutable save snapshots, edits while a request is in flight,
  exact retries after unknown outcomes, subsequent revision advancement,
  acknowledgement mismatches, and corrected saves after definite rejection.
  All 20 client tests pass, including plain-text export boundaries and existing
  account/password checks. Type checking and the
  production build passed.
- Editor dependencies are pinned to Tiptap 3.32.2; a clean locked install used
  `npm ci --ignore-scripts`. The dependency audit reported zero known findings.

## Browser evidence

A separate temporary account/database was used; no test notes were added to the
user's local installation. New note, title/body editing, Hindi/English/Hinglish
content, autosave and acknowledgement were exercised. A paragraph split retained
the original block UUID and assigned a distinct UUID to the new paragraph.
Checkbox state saved and reopened in a second tab.

Two tabs opened the same revision. One saved; the competing save entered conflict
review with both complete versions. Saving the competing draft separately created
a second UUID/revision 1 while retaining the original note's revision 6. The first
build's light/dark styling and stale note-opening cases prompted scoped fixes.

The final build also rejected a 200,001-character body with HTTP 422, then accepted
the corrected content on the next save without reload. This verifies that a
definitely rejected intent does not trap subsequent edits in a retry loop.
At 320 CSS pixels, the dark-mode editor measured body/viewport width 320/320 with
the toolbar wrapping and no horizontal page overflow. Native keyboard behavior
and a full assistive-technology audit are not established by this check.

The local ARM64 Docker image was rebuilt and deployed on port 9766. The app and
PostgreSQL are healthy, the existing `mindmax_postgres-data` volume is retained,
and a private pre-upgrade SQL backup plus the previous image were saved locally.
The page, liveness and readiness endpoints returned 200. These are deployment
checks, not backup-restore or complete capacity qualification.

## Practical limits

The editor retains unsaved work in the open tab and warns before exit or explicit
discard. Device persistence, application-shell offline support, durable outboxes,
historical revisions, sharing and nested navigation are later tasks. The server
keeps only the latest mutation receipt per note: an older retry after another
accepted save is rejected safely rather than replayed as success.

No speech quality, semantic-search quality, full resource budget or native Hindi
keyboard qualification is implied. Real native IME and human conflict-usability
walkthroughs remain needed. Phase 0 and upstream qualification gates stay open.
