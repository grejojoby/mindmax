# History and trash storyboard

P1.6 — reviewed against recovery-contract.md. Existing palette, system type,
flat controls and native dialogs; no new dependencies or permanent deletion.

1. Saved note → History / Move to trash. Sidebar → Trash. Guard entry if dirty,
   saving, save retry/conflict, composing or uploading: ask to save/resolve first.
2. Open native modal; remember trigger; suspend editor mutations, navigation and
   sign-out until closed. Escape closes only without a pending mutation. Restore
   focus to the trigger. Layout stacks at 320 px; all controls have 44 px targets.
3. History loads at most 20 summaries, newest revision first. Select a version to
   fetch one read-only preview. State explicitly that files do not rewind.
4. Restore this version → explicit confirmation → mutation with current revision
   and immutable mutation ID. Acknowledgement installs returned note and refreshes
   navigation and files; announce success. Existing content is retained in history.
5. Move to trash → explicit confirmation explaining child promotion to root and
   temporary note/file unavailability. Acknowledgement clears editor and refreshes
   navigation. Trash retains files and does not reclaim storage.
6. Trash shows bounded summary pages and deletion times; Load more uses UUID cursor.
   Restore note → mutation. Acknowledgement opens returned note at root, unfavorited,
   and refreshes navigation and files. No recursive deletion or expiry.
7. Loading, empty and read errors are visible with retry and close. Read-only preview
   errors never enable restore. Stale/rejected mutations explain refresh is needed.
8. Unknown mutation outcome keeps exact original intent in memory. Retry sends its
   exact body and action; GETs never imply success. Keep modal open, block closure,
   editor, navigation/sign-out, and warn on reload. Explicit Discard pending request
   warns it may already have applied. Discard releases intent and refreshes state
   without announcing mutation success. No durable/offline outbox claim.

Review board: recovery.html (desktop, 320 px, trash, confirmations, unknown outcome).
