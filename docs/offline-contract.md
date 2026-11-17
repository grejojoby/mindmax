# Device notes and offline shell

17 November 2026 · P2.1 contract

Implement opt-in browser device storage and a public application-shell cache.
This is the P2.1 vertical slice, not P2.2 background synchronization/change cursors
or P2.3 full stale-device migration. Existing revision-checked writes and explicit
conflicts remain authoritative. Projects remain Phase 7, first after v1.

## Privacy and identity

An online, authenticated user explicitly enables offline notes for this browser.
Explain that opened notes, unsent edits, pending content-save requests and conflict
copies are stored unencrypted in the browser on this device. Never store passwords,
session cookies/tokens, uploaded files or authenticated HTTP responses in Cache
Storage. Browser storage can be cleared/evicted; local persistence is not a backup.
Request persistent storage opportunistically, without claiming it was granted.

IndexedDB is origin-scoped; every note and profile is additionally keyed by
server-issued user ID and workspace ID. Only a live session for that exact scope
can upload device edits. Cached identity is a local viewing hint, never a server
credential. A failed network/session check may offer an explicit Open offline notes
action for the last enabled, unlocked profile. Never silently treat it as login.
Any successful session check showing signed-out/different identity locks the old
offline entry; retain its data but do not expose/upload it under another account.
Signing in to the same scope unlocks its retained records. No email-based matching.

After online sign-out, remove that profile's device copies and entry marker.
Before this, block sign-out if any unsent drafts/pending/conflicts remain, with
instructions to save/export or explicitly clear device copies. Clearing device
data requires an explicit warning and confirmation if any local-only work exists.
Clear failure must never claim successful device removal. Do not delete another
account's records. Cache Storage contains public code only and may remain.

## Durable device state

Use versioned IndexedDB schema. Global bounds across profiles: 200 note records,
64 MiB estimated serialized UTF-8 record bytes, 8 MiB per record. Reject writes
over limits; never evict unsent work or silently prune records. Treat these as
safety defaults, not measured capacity. A disabled/blocked/corrupt database,
quota/transaction failure, unsupported schema or missing writer coordination
produces a useful error and keeps the in-memory note/export available. Do not
reset or silently overwrite unrecognized stored data.

Record: `{note,dirty,pending:null|Payload,conflict:null|Note}` plus version/schema
metadata and local update time. New notes may have revision 0 and empty updatedAt;
accepted notes use the existing Note contract. Store structured JSON and validate
record identity/shape/bounds on read. Each operation is scoped; no unscoped note API.
Pending IDs and payload contents survive reload exactly and are never regenerated
because of a timeout. An acknowledgement clears only that original intent and
preserves edits made while it was in flight. Conflicting server content and the
local draft remain stored until explicit recovery. No successful GET is a PUT ack.

Local writes are ordered. A committed IndexedDB transaction is required before
claiming Saved on device or issuing an enabled-device server PUT. A short edit
debounce is allowed only while showing Saving on device and retaining the unload
warning; uncommitted edits must not be described as saved. Persist dirty state,
pending intent, ack and conflicts with the same ordering so old completions cannot
erase newer typing. Device failure blocks PUT for that intent; keep download/copy.

Acquire a single writer Web Lock per origin while editing an enabled device
profile. A second tab must not write or transmit device mutations; show that the
workspace is open elsewhere and offer retry after closing it. If Web Locks or
IndexedDB is unavailable, fail closed for device mode; ordinary online usage may
continue only with an explicit message that device saving is unavailable.

## Editor flow

Add an On this device section with local draft/pending/conflict labels and an
explicit enable/clear control. It is a flat list of available copies; do not imply
server hierarchy is available offline. Opening a clean server note records a copy
when enabled. Dirty/pending/conflict local state takes precedence over GET content
until explicitly resolved, including on reload. New offline notes use existing
UUID/block IDs and revision 0. Saved local work can be switched/reopened without
discard; still block navigation while local write, content PUT, file upload or
recovery operation is unresolved. beforeunload warns for uncommitted local state,
pending file/recovery requests or storage failure, not falsely for durable edits.

When loaded from device or after offline use, require an explicit Save/Retry save
to send that note after a freshly verified matching session. P2.1 does not drain a
background outbox. Existing active online editing may retain its autosave behavior.
On 401 pause transmission and keep local state; on 404 preserve the draft and
offer export/copy instead of resurrecting the stable ID. On 409 retain both versions
using the existing conflict UI. Preserve drafts across reload and rejected writes.
Conflict choices must persist their resulting local state before replacing it.

Offline viewing/editing never enables server metadata moves/favorites/history/trash,
file transfers or sign-out. Reconnect verifies identity before enabling those
actions. Hierarchy/favorite-only operations keep flat content copies. A locally
acknowledged trash removes only its matching clean copy; version/trash restoration
updates only that note and preserves any unsent local version. Dirty copies are
never silently erased. Full remote
change-cursor reconciliation and deletion propagation remain P2.2/P2.3.

## Public app-shell cache

Generate a build-specific worker/asset manifest after Vite completes. Precache only
the exact build index and bundled public JS/CSS/assets, including the lazy editor.
Validate same-origin URLs, complete responses, content types and size bounds.
No APIs, health/session endpoints, uploads, authenticated responses or arbitrary
runtime destinations are cached or intercepted. Worker fetch handling is restricted
to same-origin GET navigation at `/` and listed public assets. Shell must load after
a full offline reload once worker control/precache are confirmed. UI distinguishes
device saving enabled from offline shell ready.

Service-worker installation must be all-or-nothing for a version; partial precache
must not claim readiness. Do not skipWaiting or force reload existing clients.
Keep old build caches/assets while old clients may use them; update activates on
natural worker lifecycle. Retain a bounded previous version or state an explicit
operator cleanup policy rather than deleting assets an open tab still needs.
Use a fixed root `/sw.js` with no-store, an explicit worker-src self CSP boundary,
and a build identifier. Offline server responses are never fabricated.

## Verification and order

1. Produce/review mockup/storyboard: opt-in, offline entry, local states, quota,
   pending retry, second-tab lock, offline constraints and 320 px.
2. Storage/state helpers with failing tests first; real IndexedDB transaction,
   quota, ownership and Web Lock browser checks.
3. Shell generation/serving and worker policy tests; real offline full reload.
4. Integrate identity gating and editor durable state, exact retry, conflict
   persistence, account boundaries, clearing and recovery metadata behavior.
5. Type/build/Go checks plus real browser faults: offline new/existing edits,
   reload, matching-session reconnect, lost ack and newer typing, storage failure,
   two tabs, known sign-out, different identity, narrow layout and worker upgrade.
   Record limits and open P2.2/P2.3/human gates; update existing GitHub issue P2.1.

### Shell cache operations

Build caches are retained so older open tabs can still load their own lazy assets.
This retention is intentionally unbounded until an operator cleans it up: first close
all Mindmax tabs, then remove only Cache Storage entries named `mindmax-shell-*`
using browser developer tools, and reopen Mindmax online. Do not clear IndexedDB or
all site storage as part of this operation; that could remove offline notes. The
worker never caches authenticated responses and does not force updates or reloads.

## Account-bound requests

Updated browser content PUTs include `X-Mindmax-User` and `X-Mindmax-Workspace`.
The session middleware compares both values, including unique header cardinality,
with the current authenticated principal before dispatch. This closes the gap
between a verified connection and a different account's cookie at send time,
including new UUID drafts. These expectations are not credentials and never replace
session/Host/Origin checks. Existing API clients without either header retain their
current behavior; partial, duplicate or mismatched bindings return 401.
