# Offline sync comparison

Disposable P0.1 experiment. It exercises Yjs 13.6.33 against the recovery cases
that matter to the revision-checked editor. It does not replace the editor or
connect to a server. All text is fabricated.

```sh
cd prototypes/sync-comparison
npm ci --ignore-scripts
npm test
npm run evaluate
```

Node 24.16.0 and npm 11.13.0 were used. Dependency scripts are disabled and the
lockfile pins package integrity. The structured report is printed to stdout;
`node evaluate.mjs` omits npm's heading for JSON redirection.

The scenarios cover independent edits with reordered/duplicate updates and
reload, concurrent deadline replacements, block deletion against an offline
edit, and conflicting titles. Tests distinguish replica convergence from
preserving the writer's intent. A merged deadline can contain both replacements;
a deleted map entry can hide a concurrent edit. These outcomes depend on this
data model, not a claim that every Yjs application must present them this way.

The payload experiment appends 500 characters to a roughly 44 KB bilingual
document. It counts incremental Yjs updates and full JSON request bodies after
every edit. The latter is a hypothetical request-per-edit upper bound: the
current editor synchronizes explicitly, and batching changes the comparison.
Initial synchronization, responses, network framing, storage history, and recovery
snapshots are excluded. The combined loop timing is not a comparative speed test.
Random client IDs can slightly change byte counts and conflict ordering.

This uses `Y.Text` and nested `Y.Map`; it does **not** test a ProseMirror binding,
production rich-text schema, authenticated synchronization, deletion retention,
native Hindi keyboards, mobile memory, or a Go/Yjs processing boundary.

See the [recorded run](../../docs/evaluations/sync-comparison.json) and
[v1 sync decision](../../docs/decisions/0001-offline-sync.md).

Primary reference: [Yjs document updates](https://docs.yjs.dev/api/document-updates).
Its update protocol supports reordering and duplication; state vectors can request
missing updates. Merging update buffers alone does not garbage-collect deleted
content, so a production storage budget must include compaction and recovery.
