# Note recovery verification

17 November 2026 · Preparatory P1.6 implementation

The [mockup](../design/recovery.html) and [storyboard](../design/recovery-storyboard.md)
preceded UI implementation and were reviewed in the browser at 320 px. The
[contract](../recovery-contract.md) specifies bounded snapshots, lifecycle receipts,
hierarchy changes, attachment authorization and recovery interaction states.
Sol implemented storage/API and UI streams; Terra independently reviewed them
and supplied the isolated HTTP smoke flow.

## Behavior and bounds

Each accepted content update stores its previous version in the same transaction,
then retains the newest 20 snapshots. Exact retries add none. Restoring a retained
version validates it against today's document rules and creates a new revision.
Location and the file list do not rewind. Existing installations start retaining
their current content on the next save; no earlier history is invented.

Trash affects one note, promotes its direct children to root, preserves their
descendants, and clears the trashed note's location/favorite/recent metadata.
Restore returns it at root without a favorite. Both lifecycle operations advance
revision; stale save attempts cannot resurrect a trashed note. Files stay stored,
count against quotas, remain referenced for GC, and are inaccessible through
normal routes while the note is trashed. Already-authorized reads can finish.
There is no permanent deletion, file removal or trash expiry in this slice.

The 20-version bound is a safety default, not a benchmark. JSON mutations retain
their existing 1 MiB note and 4 KiB recovery request bounds. Browser note responses
allow up to 8 MiB because safe JSON HTML escaping can expand otherwise accepted
note text and links. Neither request/document limits nor the file budget increased.

## Automated checks

- Full Go tests with race detection and Go vet passed. Dedicated real-PostgreSQL
  recovery tests cover snapshot retention, corrupt snapshots, ownership, stale
  requests, action-scoped exact replay, divergent retries, lifecycle races and
  unchanged file references. Revision gaps after trash/restore are valid.
- An upgrade test applies the actual six shipped SQL files and checksums, inserts
  existing multilingual notes, hierarchy/favorites, receipts and file metadata,
  then runs migration 7. Existing data stays identical; no deleted state or
  fictitious history appears. Readiness passes and owned tables are removed.
- Navigation and attachment integration regressions first failed with exposed
  trashed notes, then passed with active-state predicates. Tests cover all list
  modes, metadata actions, move destinations, file GET/HEAD/list, exact upload
  replay and upload finalization after trash. GC retains the trashed original.
- Existing notes and authentication smoke suites passed. The recovery HTTP smoke
  verifies v1/v2 preview, new-revision restore and retry, an actual file, nested
  child promotion, every trash boundary, summary-only trash listing, root restore
  and exact downloaded bytes after process restart. Scratch resources are owned
  and removed by the harness.
- All 52 web tests, type checking and production builds passed. Added tests cover
  history identity/order/bounds, trash pagination, immutable request replay,
  mismatched acknowledgements, accepted JSON escaping expansion and rejection
  beyond the response allowance. A Go regression reproduces valid near-limit
  compact JSON expanding beyond 1 MiB in PostgreSQL formatting. Stored validation
  keeps schema/title/node/depth/text checks without rejecting this formatting.

## Browser checks

A disposable account contains only fictional notes and a Hindi/English text file.
The browser previews and restores a version, moves its note to trash, restores
at root, and downloads identical original bytes with its Unicode filename.
After a real successful trash POST, an injected fetch wrapper withholds its
acknowledgement. The dialog retains the immutable request, Escape cannot dismiss
it, and the editor stays read-only. Retry sends the same URL and body and clears
the editor only after acknowledgement. This is a browser fault simulation,
not a wire-level database commit fault test.

Opening/closing History leaves content clean, sends no content PUT and restores
focus to History. The editor read-only toggle explicitly suppresses update events;
the browser initially reproduced an unwanted autosave before this fix. At 320 px,
body/viewport widths are 320/320; the modal has no internal horizontal overflow
and controls are at least 44 px tall. Larger content previews scroll within it.

A delayed Move preflight and a delayed sign-out were each exercised in the browser;
History entry stayed blocked and no recovery dialog opened. Releasing each
request completed its original action.

Independent review addressed active-state checks in file-list queries, recovery
entry during navigation/sign-out, JSON formatting expansion and bounded responses.
Manual screen-reader, native Hindi IME and physical mobile-device qualification
remain open; this record does not imply a complete accessibility audit.

## Operational limits

The local deployment uses the existing PostgreSQL and attachment volumes. A private
paired database/file backup was taken with the app stopped, and the previous
application image was retained before the local upgrade. Upgrades
require the normal explicit migration command. Back up both database and files
from the same stopped-app point; restoring an old version in the UI is not a
substitute for backups. Permanent erasure/reference-safe file removal is tracked
separately before any erasure claim. No multi-replica, load, memory budget or full
paired-backup restore qualification is claimed.

Phase 0/human qualification gates stay open. P2.1 device persistence/offline shell
is next. Projects remain Phase 7, immediately after the first release.
