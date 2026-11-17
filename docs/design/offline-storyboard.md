# Device notes and offline shell storyboard

P2.1 · 17 November 2026 · Reviewed against `docs/offline-contract.md`.
Static review board: `offline.html`. Preserve the existing warm palette, local
system type, compact sidebar, flat controls and mobile drawer. No new dependencies.

1. **Opt in online.** Only a freshly authenticated user can enable this browser's
   device notes. Inline confirmation explains unencrypted opened notes, unsent
   edits, pending content saves and conflict copies; no files/credentials; browser
   eviction and no backup promise. Not now changes nothing. Display device saving
   and offline shell readiness separately. Persistent-storage permission is best
   effort and never described as guaranteed persistence.
2. **Choose entry deliberately.** A failed account/network check may offer Open
   offline notes for the last enabled, unlocked profile, with local identity hint.
   It is never a sign-in success. Known signed-out or different-account responses
   lock that entry without erasing retained work. Same server-issued user/workspace
   unlocks it after authentication. No email matching or old titles in a new scope.
3. **Find copies.** On this device is a flat list, separate from server hierarchy.
   States: Device copy, Local draft, Save pending, Conflict. Opening a clean server
   note stores a copy when enabled. Dirty/pending/conflicting copies take precedence
   over GET results. A new offline note is a real local draft, not an example.
4. **Type durably.** Show Saving on device during the short debounce/transaction;
   retain navigation/unload guard. Only committed storage shows Saved on device.
   Durable edits may switch/reopen without a false unsaved warning. Keep guards for
   uncommitted edits, PUT, file/recovery operations and storage failure.
5. **Reconnect intentionally.** Reconnect first verifies exact identity. A device
   note loaded/reopened offline requires explicit Save to server or Retry save;
   no background drain. Active online editing may retain existing autosave. An
   unknown result retains exact request and ID. Retrying never regenerates them.
   Saved to server requires its acknowledgement, preserving newer typing.
6. **Recover without losing work.** 401 pauses uploads and asks for matching account
   verification. 404 preserves the draft with download/copy, never resurrecting its
   stable ID. 409 keeps both versions in existing conflict UI. Every conflict choice
   persists resulting local state before replacing the visible version.
7. **Restrict offline actions.** Server hierarchy, moves, favorites, history/trash,
   file transfers and sign-out remain disabled with a visible shared explanation.
   Download/copy of note content stays available. Only verified reconnect re-enables
   server actions. Dirty copies survive acknowledged recovery metadata mutations;
   clean copies affected by hierarchy/trash mutations are invalidated.
8. **Fail visibly.** Blocked/disabled/corrupt/unsupported storage, quota or transaction
   failure keeps in-memory edits and download/copy. Do not send that intent's PUT,
   claim a device save, reset unrecognized data or silently prune records. Quota copy
   explains full storage or per-note limit; 200 records / 64 MiB global / 8 MiB per
   record are configured safety limits, not measured capacity.
9. **One writer.** Another editing tab shows a read-only workspace and Retry access
   after closing the writer. Do not mutate or upload device state in that tab.
   Missing Web Locks/IndexedDB fails closed for device mode; ordinary online use
   needs explicit Continue online acknowledgement that device saving is unavailable.
10. **Clear deliberately.** Device settings shows explicit Clear this account's
    device copies. If local-only work exists, warn of irreversible loss of unsent
    drafts, pending requests and conflicts; offer Cancel, export guidance and explicit
    Clear device copies. Clearing affects only current user/workspace. Report failure
    honestly. Sign-out stays blocked while local-only work remains: save it to the server,
    or export it and explicitly clear device copies. Export alone never marks clean. Online sign-out removes profile copies/entry.
11. **Narrow and accessible.** Existing sidebar drawer at 320 px, flat list entries
    wrap titles, action rows wrap, no fixed minimum content width. 44 px controls,
    visible keyboard focus, text labels for every state, polite live save status and
    alert storage errors. Confirmation focus moves to heading/Cancel and returns to
    trigger; do not replace typed editor content merely to announce a status.

## Source review

The board covers all contract review states, separates device/server acknowledgement
and shell readiness, contains an explicit opt-in and clear confirmation, and includes
a 320 CSS px frame. Checked source for external requests, accidental hierarchy or
background-sync promises, missing failure exports and misleading sign-in language.
This is source/design review only. Browser rendering, keyboard/screen reader checks,
actual 320 px application layout and storage fault checks remain implementation QA.
No P2.2 change cursor, automatic outbox draining, native client or Projects scope.
