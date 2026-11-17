# Two-way sync storyboard

18 November 2026 · Design review before implementation. Board: `two-way-sync.html`.

1. A clean note changes on another device. Its latest content appears automatically when it is safe to refresh. The existing compact status briefly says “Updating…” and then “Saved”. The current selection and scroll position stay stable where feasible.
2. A remote change arrives while this device has unsent edits. Keep the local draft and the remote revision. Show “Needs attention” and the existing two-version recovery view when the note is opened; never silently replace either version.
3. A note is removed elsewhere. Remove a clean cached copy from normal navigation. If local work exists, keep it available in normal navigation with a brief “Needs attention” label and offer Download or Save as a separate note. Do not recreate the deleted server ID.
4. During offline use, keep the ordinary notes list and “Offline · Saved locally” status. On return, verify the same account and synchronize automatically while the app is open. No device panel or mandatory reconnect button.
5. An expired session or changed account pauses synchronization and retains local work. Explain the problem only when action is needed; offer sign-in and download without exposing one account’s cached content to another.
6. An old or invalid cursor requires a controlled refresh. Preserve all unsent work before updating clean cached copies; do not present a partial refresh as complete. Show a compact progress status and a useful error if recovery fails.
7. At 320 px, the existing drawer remains scrollable, text wraps, controls remain at least 44 px high, and the conflict and deleted-note recovery actions remain keyboard accessible.

## Source review

The board uses existing navigation, status and recovery patterns; it adds no permanent sync sidebar. Changes to dirty notes and remote deletion are explicitly non-destructive. Runtime, native Hindi input, screen-reader and storage-pressure checks remain implementation work.

## Implementation status

The change feed and client reconciliation helpers are preparatory and are not
connected to the editor. A cached note's older upsert can return 404 after a later
trash event, so reconciliation must handle that race without skipping the event
before it is enabled. Selected-note pages currently defer until selection changes.
The server feed currently retains events indefinitely and does not backfill notes;
retention, stale cursor recovery, real browser transaction tests and full two-device
verification remain open.
