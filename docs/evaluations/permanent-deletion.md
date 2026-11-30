# Permanent deletion verification (R1.1)

29 November 2026 · Built, not qualified

Design: [storyboard](../design/permanent-deletion-storyboard.md) and
[mockup](../design/permanent-deletion.html), approved 29 November 2026. Contract:
[recovery contract](../recovery-contract.md#permanent-deletion-r11), sync changes in the
[offline contract](../offline-contract.md) and [decision 0004](../decisions/0004-sync-feed-retention.md).
Migration 0034.

## What was run

All against a disposable `pgvector/pgvector:0.8.1-pg17-bookworm` container (labelled,
removed afterwards), one fresh database per suite.

- `TestPurgeIntegration` (`internal/recovery/purge_integration_test.go`), real PostgreSQL and
  private storage directories. Passed:
  - preview counts (versions, files and bytes, meetings and audio bytes, live shares), and 404
    for an active note or another account;
  - stale revision 409, other account 404, running meeting job 409 `meeting-busy` with nothing
    removed;
  - purge removes the note, versions, attachment rows, the meeting in the note, shares and
    queue rows; the attachment file and audio chunk are gone from disk; a meeting that used
    the note as its minutes note stays, detached; the separate minutes note stays;
  - exact retry replays `freedBytes`; another mutation ID is 404; a create retry with the
    purged ID is 404;
  - state lookup answers `trash` / `purged:true` / revision + 1 and 404 for another account;
    the feed carries the same marker;
  - Empty trash removes only notes trashed at or before `asOf` (one trashed later stays),
    replays exactly, 409 on a reused ID with another body, 422 on a bad `asOf`;
  - markers older than 90 days are removed, the floor rises, an older cursor gets `410 expired`,
    a fresh device does not, and the registry still answers after the marker expires.
- Existing integration suites, each on its own database: recovery, syncfeed, notes, attachments,
  meetings. All passed. `go vet ./...` and `go test -race ./...` passed.
- Web: `npm test` (282 tests, including purge preview validation, immutable intents with exact
  retry, Empty trash batches and confirmation copy) and `npm run typecheck` passed.
- Browser pass on the built Go server (not Vite) with a throwaway account, dark theme:
  - Trash shows the header row and icon actions;
  - Delete forever on a note with a file listed "1 file (11.7 KiB)", removed it, announced
    "Deleted 1 note forever. 11.7 KiB freed.", and the file left the data directory;
  - Empty trash listed and removed the remaining two notes, leaving the active note;
  - at 320 px the date folds under the title, the icons stay 44 px and the confirmation stacks
    correctly. The red button was fixed to a constant deep red after the dark theme's light
    `--danger` made white text unreadable.

## Not verified

- Unknown-outcome Retry / Discard and the 409 `meeting-busy` message in a real browser (unit and
  integration tests only).
- A second device with unsent edits receiving a purge, and the new Discard… button, in a real
  two-profile browser run.
- An old client (before the `purged` flag) against the new server; reasoned from its validation
  code, not run.
- Inside the macOS app. Mac-recorded meeting audio is not removed (parity gap).
- Scale: preview and purge cost with many versions or files, and marker expiry at 100,000 notes.
- Backups are not erased; this is documented, not a mechanism.
