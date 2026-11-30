# Local drafts and automatic synchronization

17 November 2026 · P2.1 persistence + incremental P2.2 two-way sync contract

This revision supersedes the initial explicit opt-in/manual-reconnect design at
user request. Notes save locally in the background, synchronize automatically when
the server becomes available, and use the ordinary note navigation. Do not add a
separate device-notes section, enable workflow or technical cache controls to the
sidebar. Projects on the device are described in [projects-contract.md](projects-contract.md#projects-on-the-device-p75). A scoped, ordered server change feed and incremental browser reconciliation are
implemented. Feed retention, expired-cursor recovery, permanent deletion and full
stale-device migrations remain open P2.2/P2.3 work.

## Interface

The top bar communicates saving, saved, offline/locally saved, syncing, conflict or
failure. Normal editing and reconnect do not require a button press. Keep explicit
recovery actions for storage failure, conflicts, unavailable notes and changed
accounts. Download always includes the latest open content. Show relevant errors
where the user can act; do not continuously display implementation details.

The normal sidebar lists server notes while online and available local copies when
offline. Pending local notes remain discoverable in the same navigation. There is
no duplicate browser-copy list. Trash is a muted, transparent, borderless text button
in the bottom sidebar group above account details. Desktop row height is 32 px;
mobile/coarse pointers retain 44 px targets. Sidebar scrolling keeps the bottom
controls reachable on a short screen. Use existing system fonts, spacing and palette.

## Privacy and identity

After a successful authenticated session check, prepare the browser profile for
that exact server-issued user/workspace identity. Browser copies contain note
content, dirty state, pending content requests and conflicts, unencrypted on this
device. Explain this in usage documentation. Do not store passwords, cookies,
session tokens, attachments or authenticated HTTP responses in IndexedDB/Cache
Storage. Browser eviction is possible; local copies are not backups.

Origin + exact user ID + workspace ID define storage scope. Cached identity is a
local viewing hint, never a credential. On network failure automatically resume
only the last enabled, unlocked local profile. Known signed-out or different-account
responses lock the previous entry without deleting its drafts. Only an exact live
identity match unlocks retained data. Do not match by email or expose another
account's notes in navigation. Keep uncommitted in-memory work available for export
when identity changes; a background check cannot silently discard it.

Every browser content PUT includes X-Mindmax-User and X-Mindmax-Workspace. Middleware
requires exactly one of each when either is present and compares them with the live
session before dispatch; mismatch/partial/duplicate binding returns 401. Existing
clients omitting both retain their API behavior. Headers are expectations, not
authentication, and never replace existing session/Host/Origin checks.

Sign-out blocks while unsent/pending/conflicting records remain and removes clean
copies only for that account/workspace before completing online logout. Device data
must never be silently cleared to repair a database or make space.
After that error, an explicit discard-and-sign-out action may remove local work
only after an irreversible-loss/export warning and confirmation. Cancel retains it;
settle/cancel local write queues before clearing the profile. Server notes stay intact.

## Durable storage

Versioned IndexedDB schema 1 stores profiles and records. Global safety bounds are
200 note records, 64 MiB estimated serialized UTF-8 bytes and 8 MiB per record,
including pending/conflicting content. These limits are not capacity benchmarks.
Reject excess writes rather than evict drafts. Validate identity, keys, exact shape,
schema, supported editor content (including tables and meeting blocks at note schema
version 2, and task owner/due at version 3; the stated version must match the content), stable unique block IDs,
node (200,000)/text/depth and JSON traversal (2,000,000 visits) budgets. Fail closed for unsupported/corrupt schemas or data; preserve
open memory/export. Queue recovery must allow a later retry after a failed write.

Each record contains {note,dirty,pending:null|Payload,conflict:null|Note} and version,
scope and local update metadata. A revision-0 note has empty updatedAt. Accepted
notes retain the existing server contract. Commit ordered transactions before
claiming a local save or issuing a locally protected content PUT. A short debounce
shows pending status and keeps the unload warning. Storage/quota/transaction failure
blocks upload of that intent and retains latest memory/export.

One origin-wide Web Lock coordinates the writer. Another tab cannot edit/transmit
local mutations; show a useful retry action. A blocked tab also queues for the lock
(never stealing it), so it becomes the writer by itself once the other tab closes
(A18, 27 November 2026). Missing Web Locks/IndexedDB cannot
silently pretend device saving works. Existing online-only fallback requires an
explicit acknowledgement that browser saving is unavailable.

## Automatic outbox

A finite background pass verifies the exact live identity before transmitting.
Persist a new pending mutation ID/payload before PUT, or replay the exact existing
pending request after network loss/reload. Atomic settlement checks the stored
pending intent and acknowledgement, advances revision and preserves newer content.
A GET is not a PUT acknowledgement. A successful response lost by the client must
not create a duplicate note when retried.

The current editor handles its selected note; the background pass excludes that ID
at every boundary. While a pass is active, synchronously block switching/creating
notes, recovery and sign-out, but allow typing in the current editor. This prevents
background acknowledgements from racing the active in-memory snapshot. Refresh
local summaries after a pass. Cancel stale work on unmount/scope change and check
scope/current-run permission immediately before send.

Wake synchronization after durable edits, available-network events and bounded
retry timers. Only one pass runs at a time; back off failed connections, avoid hot
loops, and refresh authentication before resuming after disconnection. Do not make
browser online events equivalent to verified authentication. Fresh local and
pending work across records should eventually sync without opening each note.
Retries run while the app is open; closed-tab work resumes on reopening. This
increment does not use the OS Background Sync API.

401/changed identity pauses transmission and preserves drafts. 409 stores both
versions for explicit recovery and does not block independent notes forever. 404
preserves content for download/separate-copy recovery; suppress automatic retries
for that missing stable ID rather than recreating it. Malformed acknowledgements
must never mark a pending intent accepted.

## Incremental server changes

While open and connected, the browser polls the account/workspace-scoped feed at
15-second intervals, with shorter continuation for pages. The feed uses ordered
cursors, and authenticated state lookup resolves the latest active note or a
content-free trash state. Existing notes receive baseline events on upgrade.

Apply a page and advance its cursor in one IndexedDB transaction. Scope and writer
ownership must remain valid. Selected or dirty records receive a durable, bounded
per-note marker in that same transaction, so unrelated updates do not stall and a
reload cannot erase pending reconciliation. An open clean editor updates only after
checking identity, selection, editor generation and absence of intervening edits,
composition, pending writes or conflicts. Dirty/pending content remains local and
uses revision-checked conflict recovery. Remote trash retains unsent drafts and
provides download/separate-copy recovery; do not resurrect the stable ID.
A note deleted forever (R1.1) arrives as a newer `trash` event with `purged: true`,
and its state lookup answers `{kind:"trash",noteId,revision,purged:true}`; clients
that predate the flag treat it as trashed. Clean copies are dropped. A copy with
unsent edits stays and offers Copy into a new note, Download and an explicit
Discard…; the server refuses to re-create the purged ID.

Navigation refreshes after feed changes. Offline metadata, files and recovery
remain unavailable. Full remote state, cache eviction, multiple accounts and long
history are not implied by cached copies.

## Feed retention and resynchronization

Decision record: [0004](decisions/0004-sync-feed-retention.md).

The feed is kept bounded by **lossless compaction**: events superseded by a later event
for the same note are deleted (`mindmax sync-compact`, and automatically about every six
hours while serving). A device resolves each changed note from `/api/v1/sync/state/{id}`,
so it only needs the latest event per note; compaction never expires a cursor and the head
never moves. Purge markers (R1.1) are the one exception: they are removed after 90 days and
raise the workspace's `floor_cursor`; a stored cursor below the floor gets `410 expired`.

If the server cannot continue from a cursor, it answers `410` with
`{"code":"resync-required","reason":"ahead"|"expired","resumeCursor":"<scope>.<n>"}`.
`ahead` means the server was restored from an older backup; `expired` means a purge marker
the device had not seen was removed. A fresh device (no stored cursor) never gets `expired`. The client accepts the
410 only for a stored cursor of its own scope and a well-formed resume cursor of the same
scope; any other failure keeps its original handling. It then, holding the writer lock:

1. reads every cached record;
2. fetches the current state of clean, unselected notes; a purged state drops the clean copy,
   a 404 keeps the local copy, and
   a server revision older than the cached one is accepted without replacing the cache;
3. in one transaction applies the results exactly like a feed page, **rebuilds all deferred
   markers** (dirty, pending, conflicting and selected notes get a marker at the resume
   cursor and are not overwritten), and adopts `resumeCursor`;
4. pulls again shortly after, so anything that changed during the refresh arrives normally.

Unsent drafts, exact pending requests and conflict copies are never discarded. A failed
lookup (anything but 404) applies nothing and leaves the cursor unchanged for a retry.
Saving a note whose base revision is newer than the server's uses the existing 409
recovery with both versions kept.

Not yet implemented: permanent deletion and `purge` tombstones with an expiring floor
(reason `expired`), described in the decision record. Old clients that do not know the
410 retry with backoff as before.

Migration 0009 obtains a write-conflicting lock on the notes table and builds a
temporary distinct feed-ID table and index while identifying pre-feed notes. Its
time and temporary storage grow with existing notes and feed entries; neither its
scale nor a 100,000-note upgrade has been measured. Operators should plan for a
maintenance interval and preserve a paired database/files backup before upgrading.

Existing history/trash and metadata guards remain. Local dirty/pending/conflicting
content takes precedence over GETs. Recovery updates only matching clean copies and
preserves unsent versions.

## Public offline shell

Generate build-specific worker/asset manifest after Vite, including the lazy editor.
Precache exact same-origin public index/JS/CSS only, credentials omitted. Validate
status, type, bounded streamed size and content hash; install all-or-nothing.
Intercept only same-origin GET root navigation and listed public assets. Never
intercept/cache APIs, session/health endpoints, uploads or arbitrary destinations.

Serve /sw.js no-store with worker-src self CSP. Do not skipWaiting, clients.claim,
force reload or interrupt an open editor. Activation follows the natural lifecycle.
The root page is network-first while online (28 November 2026): the worker fetches
/ with no-store and uses the cached shell only when that fails, is not HTML, is not
OK or stalls for 5 s. A launch or reload therefore always gets the newest build even
while an older worker still controls the page (the Mac app's single web view never
closed its tab, so it kept showing an old build); its new hashed assets are not in
the old manifest and come from the network.
Old mindmax-shell-* caches are intentionally retained without an automatic bound
so old tabs can load their own assets. Operator cleanup: close all Mindmax tabs,
remove only those Cache Storage entries in developer tools, reopen online. Never
clear IndexedDB or all site data for shell cleanup; that can erase local drafts.
Readiness is internal; the sidebar does not expose cache-management controls.

## Verification

Revise/review mockup and storyboard before UI implementation. Test local storage
and outbox logic with failure-first regressions, exact retry, selected-note exclusion,
identity bindings, conflict/missing handling and newer-typing acknowledgement.
Verify actual server-stopped reload, automatic reconnect/upload of selected and
unopened drafts, storage failure/no egress, two tabs, account switch, conflict after
reload, clean sign-out and narrow scrolling/footer. Run existing web type/build and
Go checks. Record actual evidence and limitations; do not claim physical crash,
eviction, resource, native IME or screen-reader qualification without those checks.
