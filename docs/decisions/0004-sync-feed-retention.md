# 0004: Bounded change feed and resynchronization

23 November 2026 · Decision for P2.2/P2.3. Implemented in part; see the limits below.

## Problem

The change feed (`mindmax_sync_changes`) grew with every note write and was never
pruned. A device whose cursor the server could not continue from, for example after
the server was restored from an older backup (cursor **ahead** of the server's head),
received `400` forever and never synchronized again.

## Decision

1. **Bound the feed by lossless compaction, not by expiring cursors.** A device only
   needs the *latest* event per note after any cursor it holds, because it resolves each
   changed note's current state from `/api/v1/sync/state/{id}`. Deleting an event that a
   later event for the same note supersedes therefore loses nothing for any device. The
   feed is bounded by the number of notes per scope. No cursor ever expires through
   compaction, and the head cursor never moves. `mindmax sync-compact` runs it on demand;
   `serve` runs it a minute after start and every six hours. It is one `DELETE ... USING`
   with no table lock; concurrent writers keep appending newer events.
2. **A cursor the server cannot continue from gets `410 Gone`**, body
   `{"error", "code":"resync-required", "reason":"ahead"|"expired", "resumeCursor"}`.
   `resumeCursor` is the server's head, read before the client refreshes. Only `ahead`
   is produced today. `expired` is reserved for tombstone expiry (below) and needs a floor
   column that is not added until something uses it.
3. **Resync is a local, additive reconciliation**, never a wipe (see the offline contract):
   look up the current state of every cached note, apply it exactly as a feed page would,
   rebuild markers, and adopt `resumeCursor`, all in one IndexedDB transaction. Unsent
   work (dirty, pending, conflicting or selected notes) is never overwritten and keeps the
   revision-checked upload and conflict flow. A cached note the server no longer has (404)
   keeps its local copy. A cached note *newer* than the server's is kept too.
4. **Permanent-deletion tombstones (implemented 29 November 2026, migration 0034, R1.1).**
   As built: the marker is a `trash` event with `purged: true` (so current clients, which
   reject unknown kinds, keep working), markers expire after 90 days with
   `floor_cursor` (`ExpirePurgeMarkers`, run with compaction and by `mindmax sync-compact`),
   and a registry row keeps answering state lookups after the marker expires. Original design: Permanent deletion is not implemented
   (see `tasks/recovery-followups.json`). When it is, a purge writes a `purge` event
   (note ID, no content) that compaction keeps as the note's latest event. Tombstones may
   expire only together with a per-scope `floor_cursor`; a device behind the floor receives
   `410` with reason `expired` and runs the same resync, additionally dropping cached notes
   the state lookup reports as purged. That migration and the age column it needs are future work.

## Consequences and limits

- No migration is required, so the 0009-style write lock is not repeated.
- A server restored from an older backup now recovers instead of looping. Clean cached
  notes that are newer than the restored server stay on the device and surface through the
  normal 409 conflict recovery when edited. This is data the server lost, so it is kept.
- Old clients treat the new `410` as a generic failure and retry with backoff, as they did
  for the old `400`; they are not worse off but are not repaired until they update.
- Compaction cost at 100,000 notes, and the migration 0009 upgrade cost, are **unmeasured**.
