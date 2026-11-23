# Device notes and offline shell verification

17 November 2026 · Preparatory P2.1 implementation; release qualification remains open

The [mockup](../design/offline.html) and
[storyboard](../design/offline-storyboard.md) were produced and source-reviewed
before application UI implementation. The [binding contract](../offline-contract.md)
separates durable device saving from public shell readiness and full P2.2 synchronization.
This record reports the integrated checks performed during implementation; it does
not establish production durability, a full browser matrix or measured capacity.

## Current automatic flow

After the initial implementation and checks below, the user requested automatic
local saving for authenticated accounts, automatic entry into the last unlocked
profile after network failure, and automatic retry after fresh matching-identity
verification. The device sidebar section, duplicate list, enable/clear controls
and routine reconnect step are removed from the revised design. Topbar status
communicates local/server progress; existing conflicts and errors request attention.
Privacy guidance is in getting started rather than a mandatory panel; a settings
screen is not implemented.

The revised [mockup](../design/offline.html) and
[storyboard](../design/offline-storyboard.md) were source-reviewed before this
revision's application implementation. The automatic-flow checks below now have
completed runtime evidence. Earlier opt-in/manual-retry results remain historical
and are separate from the replacement flow and its deployment.

Versioned IndexedDB stores notes, dirty state, exact pending content requests and
conflict copies scoped by server-issued user/workspace IDs. Browser copies remain
unencrypted, removable and not backups; files and credentials are excluded.
No browser persistence guarantee is made; the current flow does not request
persistent-storage permission. Incremental two-way feed reconciliation is now
implemented; retention, permanent deletion and stale-device migrations remain open.

## Incremental two-way sync evidence

- A scoped, commit-ordered server change feed and current-state endpoint are
  connected to the browser. The app polls every 15 seconds while open; page
  continuation may be sooner. A bounded deferred marker and cursor are committed
  together so selected or dirty notes cannot stall unrelated feed changes.
- In two isolated browser origins signed into the same synthetic account, a note
  created on A appeared on B. With the note open on B, A's English/Hindi edits
  updated B automatically. Simultaneous edits produced a conflict showing both
  versions, and Save as a separate note was exercised. This is not a full browser
  or multi-account qualification.
- A real browser IndexedDB transaction check made 17 assertions covering atomic
  checkpoint/deferred writes and rollback. Full Go race tests and Go vet passed.
  PostgreSQL tests covered a populated pre-feed schema upgrade, concurrent writer
  blocking, scoped cursor ordering, repeat migration without duplicate baselines,
  and Store.Migrate from migration 0006 through 0009 with notes/files retained.
- A further final-build two-origin walkthrough covered a conflict followed by trash
  on the other device. The retained draft remained visible as Needs attention;
  opening it showed both versions with Download and Save as a separate note. Stale
  server-discard, navigation and file actions were absent. The disposable fixture
  database was removed. A redundant duplicate copy button was removed afterward.
- All 103 web tests and the production web build passed after that final UI change.
  The previous deployment evidence below does not establish that the new two-way
  build is running in Docker.

The feed currently retains all events without a bound. Migration 0009 holds a
write-conflicting notes table lock while it builds a temporary distinct feed-ID
table and index. Time and temporary storage grow with notes and feed entries; no
100,000-note or production upgrade measurements are claimed. Expired-cursor/full
resync, permanent-delete tombstones, retention, complete stale-device recovery,
crash/power-loss, disk exhaustion and broad accessibility/IME checks remain open.

## Current automated and browser evidence

- All 89 web tests, type checking, production web build, native binary build and
  combined Docker application build passed for the automatic-flow revision.
- Authenticated login automatically created the local profile without opt-in or
  a device sidebar. Online English/Hindi autosave worked.
- With the actual HTTP server stopped, a full offline reload automatically entered
  the normal Notes navigation, with no Open offline notes button. An existing Hindi
  edit and two new drafts survived reload through that same navigation.
- Reconnection automatically saved selected and unopened drafts. A deliberately
  withheld background-save acknowledgement followed an actual server commit. After
  stopping HTTP and reloading, IndexedDB retained the exact pending payload. Newer
  title edits were then made. Reconnection sent an exact replay automatically and
  completed three PUTs; all three IndexedDB records became clean and the server had
  exactly three notes. The newer title and Hindi content were verified through API
  reads. This verifies the tested automatic outbox subset, not server change cursors.
- Closing owned tabs allowed a waiting worker to activate naturally. The updated
  interface had no device panel. During a 38-second idle observation it made zero
  additional API requests; this is a bounded observation, not a traffic benchmark.
- At 320 × 480 CSS pixels, body width was 320 px and the drawer was 270 px with
  vertical scrolling. Trash was visible after scrolling, 44 px tall, transparent,
  borderless and 14 px text. Keyboard Enter opened Trash, and Close returned focus.
- Expiring the foreground session immediately before an automatic PUT returned 401.
  The dirty draft remained, the profile was locked, and the interface showed
  read-only account attention with sign-in/download. With HTTP stopped, a subsequent
  full reload showed Could not connect with no offline entry or old titles.
  Restarting the server and signing in to A unlocked the retained draft and
  automatically saved its title into server navigation without opening the note.

An injected 422 on the current automatic PUT left the draft intact and blocked
normal Sign out. Only then did Discard local changes and sign out appear. Canceling
its destructive confirmation retained the title. The warning explicitly explained
permanent loss, downloading first, and unchanged server notes. Confirming returned
to login; actual IndexedDB counts were zero profiles and zero records. The path
cancels debounced writes and awaits the ordered queue before removal.

Automatic retry runs while Mindmax is open. Work from a closed tab synchronizes
when the app is reopened; this does not use the OS Background Sync API.

The final automatic build was deployed locally on port 9766 after a private paired
database/attachment backup. The prior image `mindmax:before-auto-sync` was retained.
The existing `mindmax_postgres-data` and `mindmax_attachment-data` volumes remain
attached; application and PostgreSQL health checks pass. Root, health, readiness
and worker endpoints return 200. `/sw.js` is no-store and matches the native build
byte-for-byte. Isolated fixture services and their owned scratch database were removed. This is local deployment evidence, not a full platform matrix.

## Initial implementation behavior and evidence

The paragraphs and checks below describe the initial explicit opt-in/manual-entry
implementation unless a revised-flow result is subsequently identified.

Ordered transactions precede Saved on device and device-enabled content PUTs.
Uncommitted edits and storage failures retain the unload warning and in-memory
export. Durable drafts can be reopened without discard. A single origin-wide Web
Lock allows one device writer; a second tab cannot edit or transmit device writes.
Configured global bounds are 200 note records, 64 MiB estimated serialized UTF-8
record bytes and 8 MiB per record. They are safety defaults, not benchmark results;
unsent work is never silently evicted to make room.

Offline entry is an explicit action after an unavailable session check, using only
an enabled, unlocked local identity hint. It does not authenticate a server request.
Known signed-out or different-account checks lock old entries. Matching live
identity must be verified before a device-loaded note can be explicitly saved or
retried. Content PUTs also bind expected user/workspace headers to the current
server session, closing an account-cookie change between verification and send.
Those headers are expectations, never credentials or authorization substitutes.

Reconnection does not drain an outbox. Pending mutation IDs and payloads survive
reload exactly; acknowledgements preserve newer typing. Conflicts retain both
versions. A 401 pauses transmission; a 404 preserves the draft for export/copy
without recreating its stable server ID. Server navigation/metadata actions,
recovery, file transfers and sign-out are unavailable offline. Clearing device
copies requires confirmation with a local-work warning. Sign-out blocks while
unsent/pending/conflicting device records remain; successful online sign-out
removes that profile's copies and offline-entry marker.

The post-Vite build generates `/sw.js` and a build-specific manifest for exact
public shell assets, including the lazy editor. Installation validates responses
and completes all-or-nothing. Only root GET navigation and listed same-origin
public assets are intercepted. APIs, session/health endpoints, uploads and
arbitrary runtime destinations are excluded. Device saving and shell readiness
have separate UI states. Updates follow the worker's natural lifecycle without
forced reload or `skipWaiting`.

## Initial automated evidence

- The final integrated web run passed all 77 tests, including storage/state,
  session and shell policy coverage. Type checking and the production build passed.
  An adversarial shared-reference graph reproduced excessive JSON traversal before
  the fix; a fixed visit budget now rejects it, while the 5,000-node supported
  document fixture still passes.
- Full Go tests with race detection and Go vet passed.
- The authentication smoke flow against real disposable PostgreSQL first failed
  before expected-principal header enforcement, then passed after the middleware
  guard. A mismatched, partial or duplicate account binding is rejected before
  dispatch; ordinary clients without either header retain their existing behavior.

The container build also exposed machine-specific registry URLs in the existing
web lockfile. npm regenerated it without resolved URLs; a structural comparison
confirmed every version, integrity hash and dependency edge stayed unchanged.
Project npm settings preserve that portability. The first fresh build then exposed
a missing copy of the new shell-generator script in Docker; the build context now
includes it and explicitly allows its `.mjs` source in the Docker context. A fresh
public-registry dependency installation and the final container build passed.

## Initial browser evidence

Checks used disposable evaluation data and the built application. No screenshots
are claimed as evidence here.

- Canceling opt-in left device mode disabled; confirming enabled it.
- With the actual HTTP server stopped, a full reload opened the public cached
  shell and offered explicit Open offline notes. Existing and newly created
  English/Hindi drafts survived reload and reopened from device storage.
- A second tab was blocked from reading/editing device note content while the
  writer tab was active. The interface offered retry after closing the writer.
- A natural worker upgrade left the old worker active and the new worker waiting.
  Closing the owned tabs allowed activation; the device draft remained available.
- A fault withheld a save acknowledgement after the server had actually committed.
  Newer typing and the original pending request survived reload. Retry sent the
  exact byte-identical pending body, then a subsequent save retained the newer edits.
- An injected IndexedDB `put` failure resulted in zero content PUTs. The latest
  in-memory content was available in a JSON download; repairing storage and retrying
  recovered device saving. This is transaction-failure injection, not physical
  disk-full or abrupt-process-crash evidence.
- Switching the live account cookie from A to B immediately before a device PUT
  returned 401 and created zero notes for B. The B interface showed no A note
  titles. A known signed-out response locked A and prevented offline entry.
- An actual revision conflict returned 409. Reload restored both the local Hindi
  draft and concurrent server version. Save as a separate note, while unverified,
  committed its new revision-0 draft before marking the original clean. Matching
  reconnect and explicit Save succeeded. With all three records clean, sign-out
  returned to login and actual IndexedDB counts were zero profiles / zero records.
- The final build reported Offline shell ready and opened after a full reload with
  the HTTP server stopped. Canceling Clear device copies retained an unsent draft
  and showed export/unsent warnings. Explicitly confirming removed only the fixture
  profile and records (both zero) and exited offline entry.
- At a 320 CSS-pixel viewport the body and header measured 320 px, the drawer
  measured 270 px, and checked device controls measured 56/56/44 px tall. This
  verifies the inspected layout and targets, not a complete accessibility audit.

## Initial local deployment

The final native binary and combined Linux ARM64 Docker application were built.
The local application was upgraded on port 9766 after a private paired database
and attachment backup with the app stopped. The previous image was retained as
`mindmax:before-device-notes`. Existing `mindmax_postgres-data` and
`mindmax_attachment-data` volumes remain attached; application and PostgreSQL
health checks pass. Root, health, readiness and worker endpoints return 200; the
served worker matches the final native build byte-for-byte and is served no-store.
No application database migration was added. Disposable browser fixture services
and their owned database were removed; synthetic accounts were not added to the
local deployment. This verifies the local ARM64 upgrade, not every server platform.

## Operations and remaining gates

Old `mindmax-shell-*` caches are intentionally retained so open tabs can request
their own lazy assets. Retention is currently unbounded. For explicit cleanup,
close all Mindmax tabs, remove only those Cache Storage entries using browser
developer tools, then reopen online. Do not clear IndexedDB or all site storage:
that can erase offline notes. Public shell caches may remain after sign-out.

Real crash/power-loss recovery, physical disk exhaustion, browser eviction,
screen-reader behavior, native Hindi IME composition, a broader browser matrix,
long-duration use and full application resource measurements remain unqualified.
Injected failures and typed Hindi text do not replace those checks. Capacity,
latency and memory targets remain unmeasured.

P2.1 remains unchecked/open. Upstream and human qualification gates remain open;
the current evidence does not close the human/resource gates. P2.2 now has
incremental server cursors and two-device evidence; retention, cursor expiry and
broader multi-device ordering remain open.
P2.3 retains full stale-device/schema migration and deletion propagation. Projects
remain Phase 7 after the first release; native clients follow later.

## Feed compaction and resynchronization (23 November 2026)

Design: [decision 0004](../decisions/0004-sync-feed-retention.md) and the offline contract.
No new UI: a resync is silent, and unsent edits use the existing conflict screen.

**Go (real PostgreSQL 17 + pgvector, disposable, `-race`)**: `TestCompactionIsLosslessAndSafe`
shows compaction removes only superseded events (6 events to 3), is idempotent, keeps the
head cursor valid and a cursor one past it at 410, keeps a mid-feed device's view of changed
notes, keeps a trash event, and leaves each note's final state as its only event while three
writers and a compaction loop run together. `TestFeedIntegration` now asserts the 410 body
for a future cursor (it previously asserted 400). The syncfeed package passes under `-race`.

**Web (150 unit tests, typecheck, build)**: the 410 is typed only for the device's own
scope and a well-formed resume cursor; resync refreshes clean notes, defers dirty and
pending ones without a lookup, keeps the local copy on 404, accepts a server older than the
cache, and applies nothing and leaves the cursor unchanged if a lookup fails.

**Real browser (built-in browser, real IndexedDB, real server on a disposable database)**:
an account and note were created and synced (cursor `.2`, record clean at revision 2). The
server was stopped, an edit typed (stored as dirty with a pending request against revision
2), then the database was rewound to simulate an older backup (note at revision 1, feed head
at 1) and the server restarted. The device adopted cursor `.1`, kept the edit, and showed
"Two versions need your attention. Your edits are still here." with both versions; a poll
with the stored cursor returned 200 about 20 seconds later. This found one defect during
testing (a restored server older than a clean cached note made the resync reject the state
and fail forever); it is fixed and covered by a test.

**Not verified**: two simultaneous origins; an account change during resync; real
compaction cost or the 0009 upgrade at 100,000 notes; a long-offline device with hundreds of
cached notes; `expired` and permanent-deletion tombstones (design only); an old-client
fixture; Safari or the macOS web view; physical crash or eviction.
