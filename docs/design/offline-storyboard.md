# Automatic offline notes storyboard

17 November 2026 · Revised P2.1 direction at the user's request.
This supersedes the initial opt-in/manual-reconnect mockup. The parent-owned
`docs/offline-contract.md` records the user override. Static board: `offline.html`.

1. Authenticate online → initialize scoped browser persistence automatically.
   Open/create a note and write. Remove the On this device section, duplicate
   device list, enable/clear controls and routine reconnect step entirely.
2. Keep the compact existing notes surface and normal navigation. Available local
   copies are reachable through that surface offline, without pretending cached
   copies reconstruct current server hierarchy. Trash stays a quiet bottom link
   directly above workspace/account details, unavailable offline.
3. During each ordered local transaction show Saving on device. After commit show
   Saved on device, or Offline · Saved on device. Retain navigation/unload guards
   only for uncommitted edits, unresolved transfers/recovery and storage failures.
4. On an unavailable network/session check, automatically resume the last enabled,
   unlocked local profile. Cached identity is a viewing hint, never authentication.
   A successful signed-out/different-identity check locks old retained data; never
   expose it under another account. A first visit with no local profile shows the
   normal connection error, without fabricated notes.
5. When connectivity returns, freshly verify the exact user/workspace and drain
   durable pending/dirty notes automatically in order. Show Syncing, then Saved to
   server only after each acknowledgement. Retry the original immutable pending
   request before newer typing; do not regenerate IDs after reload/timeouts. Check
   expected principal at PUT time as well as reconnect time. No Save click is
   needed for normal recovery. Retry runs while the app is open and resumes next
   open after closing; no OS Background Sync is implied.
6. Keep notes from a different account locked; pause on 401 and preserve drafts.
   Preserve unavailable/deleted-note drafts for download/copy without resurrecting
   their IDs. A 409 pauses that note and opens existing both-version recovery.
   Persist each conflict choice before changing visible/durable originals.
7. Storage/quota failure preserves the in-memory draft and Download, visibly pauses
   its PUT, and offers retry. Do not silently reset data, evict drafts or claim a
   save. Keep 200 records / 64 MiB global / 8 MiB per-record as safety defaults,
   never capacity evidence. Another writer tab gets the existing blocking notice
   and Retry access; unsupported coordination/storage fails closed with explanation.
8. Files, history/trash, moves/favorites and sign-out remain server-only offline.
   Sign-out blocks while unsent work remains; successful online sign-out removes
   this profile's browser copies. Routine device management is absent. If a future
   path destroys local-only work, retain explicit warning/confirmation.
9. Explain automatic unencrypted browser copies, exclusions of files/credentials,
   browser eviction and no-backup limits in getting started. Do not require
   an opt-in decision or permanent technical sidebar copy.
10. At 320 px, preserve the existing drawer, wrap status/actions/titles, and keep
    controls at least 44 px tall. Status is a polite live region; storage errors
    are alerts. Conflict/recovery and exceptional account checks request attention;
    normal offline editing and reconnect require no extra workflow.

## Source review

Reviewed board source for removed device controls/duplicate navigation, automatic
entry and fresh-identity automatic retry, truthful device/server/shell status,
existing conflict and error attention, bottom Trash placement and a 320 px frame.
No external assets/dependencies or screenshots. This is design/source review;
runtime results are recorded separately in `docs/evaluations/device-notes.md`.
Automatic reload/retry and inspected 320 px controls now have browser evidence;
full accessibility, native IME and resource qualification remain open. Earlier
explicit opt-in/manual-retry evidence alone does not prove automatic flows. Full server change cursors, deletion propagation and
stale-device migrations remain P2.2/P2.3; this revision adds an automatic outbox
subset only. Projects/native-client scope is unchanged.
