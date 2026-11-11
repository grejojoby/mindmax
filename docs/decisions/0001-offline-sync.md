# ADR 0001: revision-checked synchronization for v1

11 November 2026 · Accepted for the first implementation; release qualification pending

## Decision

Use durable device storage, revision-checked server writes, and explicit conflict
recovery for the initial personal-notes release. Preserve the competing text
before resolving a conflict. Keep automatic co-editing in the later collaboration
phase. The current loopback scratch server is an experiment, not the production
implementation of this decision.

The choice fits personal editing with read-only sharing. It makes conflicting
cross-device changes visible and testable with the Go application. It does impose
manual recovery when the same note changes on two devices. Review that cost in a
human walkthrough before declaring the editor release-ready; if conflict frequency
or usability fails, revisit this decision before imports and agent writes harden
the persisted format.

## Evidence and alternatives

The [editor experiment](../../prototypes/server/README.md) implements device
persistence, expected revisions, exact mutation retries, and conflict choices.
Its browser evaluation is a separate application-level check. The
[Yjs comparison](../../prototypes/sync-comparison/README.md) and
[recorded JSON](../evaluations/sync-comparison.json) test a narrower data model.

| Scenario | Yjs experiment result | Required product behavior |
| --- | --- | --- |
| Independent block edits; duplicate and reordered delivery | Both peers converge; encoded state reload retains both edits and Hindi text | Keep both edits through reconnect and restart |
| Both peers replace Friday with different deadlines | Both peers converge to text containing both replacements | Let a person resolve the deadline; convergence does not establish meaning |
| One peer deletes a block while another edits it offline | Replicas agree that the block is absent | Preserve the hidden edit in a recoverable revision or copy |
| Both peers rename a note | One title is visible | Retain the overwritten title in history or conflict recovery |

The 500-edit payload run recorded 11,500 incremental Yjs bytes versus 22,546,140
bytes for full JSON request bodies after every edit, starting from a 44,419-byte
encoded document. These are payload counts for synthetic data, **not** production
bandwidth or storage savings. The current editor sends on explicit sync, not every
keystroke; batching can greatly reduce snapshot traffic. The run excludes initial
sync, acknowledgements, network framing, retained revisions, and compaction.

Yjs offers a clear advantage for incremental delivery and independent co-editing.
It does not eliminate application rules for deletes, conflicting meaning,
authorization, schema validation, history, or recovery. The nested-map fixture is
not a Tiptap/Yjs integration test. A different schema or application UI can handle
these cases differently. This experiment does not prove that one engine is always
safer or faster than the other.

The [official update protocol](https://docs.yjs.dev/api/document-updates) supports
duplicate and out-of-order update delivery and state-vector-based differences.
Buffer merging does not itself collect deleted content. Production Yjs evaluation
must measure retained history, materialization, and compaction rather than only
the live document size.

## Production obligations

- Acknowledgements follow durable storage. Device state and its pending mutation
  survive reload; retry the exact payload and ID after a lost response.
- Reject stale base revisions atomically. Keep local and remote content available
  until a person resolves the conflict, including when another write races recovery.
- Namespace local storage by installation/account. Keep revisions and tombstones
  with an explicit retention horizon, plus recovery for long-offline devices.
- Version structured content and stable block IDs. Migrating to a CRDT later is
  a deliberate data/protocol migration, not a feature flag.
- Cache the application shell and verify storage quota failures, eviction,
  service-worker upgrades, deletes/moves/attachments, authentication, and sync
  cursors in their planned implementation phases. The prototype does not cover them.
- Validate real Hindi input methods and an understandable conflict walkthrough
  with a person. Automated browser composition is useful evidence, not proof of
  native macOS/iOS/Android keyboard behavior or usability.

## Revisit triggers

Revisit for simultaneous shared editing, frequent personal cross-device conflicts,
large-note transfer costs that batching cannot meet, or unacceptable recovery UX.
Before adopting Yjs, evaluate the actual rich-text binding, schema upgrades,
recovery history, permission revocation, rejected edits, compaction, and the Go
server/runtime boundary with bounded CPU, memory, and storage.
