# Phase 0 implementation status

11 November 2026 · Disposable experiments; no production release qualification

The design package preceded implementation. This iteration implements the next
editor evaluation and independent meeting/search groundwork in isolated branches,
with review before merging into `main`.

| Task | Implemented evidence | Remaining qualification |
| --- | --- | --- |
| [P0.1 editor/recovery](https://github.com/grejojoby/mindmax/issues/4) | Real scratch-server browser checks; two independent browser stores; offline/reconnect, exact retry, conflicts, restart, 320 px and synthetic Hindi composition. [Record](editor-recovery.md). [Yjs experiment](../../prototypes/sync-comparison/README.md) and [revision-sync decision](../decisions/0001-offline-sync.md). | Native OS Hindi keyboard and human recovery walkthrough. Broader offline shell, storage pressure, upgrades, identity and backup checks belong to the production phases. |
| [P0.2 meeting corpus](https://github.com/grejojoby/mindmax/issues/5) | Versioned schema/template, offline permissions/hash/split/evidence validation, synthetic fixtures and 20 tests. [Record](meeting-corpus.md). | Actual consented recordings, approximately four hours per language, required group/condition/length coverage and bilingual adjudication. Synthetic fixtures contribute zero real hours. |
| [P0.4 search representations](https://github.com/grejojoby/mindmax/issues/7) | Measured PostgreSQL/pgvector experiment at 20,000 documents / 100,000 chunks; independent permission oracle, exact/HNSW, float32/halfvec, index/storage/memory measurements. [Record](search-storage.md). | Full 100,000-document / 500,000-chunk workload, real multilingual embeddings, labelled Hindi/Hinglish queries, concurrent load, indexing contention, growth/vacuum and the complete application resource envelope. |
| [P0.5 provider connections](https://github.com/grejojoby/mindmax/issues/8) | [Current eligibility matrix](provider-eligibility.md) for routers, direct API, Claude/Codex/Cursor subscriptions and Sarvam. [Synthetic probe](../../prototypes/providers/README.md) with no-network defaults, independent permission checks, fixed destinations/routes, response limits and redacted results. Eleven Go tests pass. | Explicitly configured, opt-in authenticated tests; account/model/route and retention verification; required product/deployment approvals; actual SDK isolation and application settings. No consumer tokens or real credentials were accessed. |

The [multilingual scorer](search-quality.md) adds 12 original synthetic queries and
16 tests for complete coverage, permissions, current-source references, byte-bound
inputs and per-language metrics. Its committed label replay is deliberately not a
retrieval/model run; release qualification is always false. Human annotation and
measured multilingual embedding/ranking behavior remain required.

The search run measures random vector geometry and synthetic keyword fixtures,
not semantic relevance. Half precision reduced measured table-plus-index space by
about 43%, but approximate retrieval showed poor recall on this distribution.
Keep exact filtered retrieval as a baseline while evaluating realistic embeddings
and query scope. No release search configuration is approved from this subset.

The editor now allows one writer tab per browser store; a second tab reloads
after the first closes so it reads fresh saved state. The regression suite also
checks browsers without the coordination API fail closed. The sync decision
selects explicit conflict recovery for the personal-note v1.
Automatic co-editing remains future work. Meeting transcription/summarization and
provider subscription connections are not implemented by these evaluation tools.
P0.3 and the remaining P0.5 gates, and the overall Phase 0 checkpoint, remain open.

## Integration verification

All four implementation streams were reviewed and merged into `main`. Checks on
the integrated tree passed: 11 Go tests with the race detector and Go vet; 11
frontend unit tests; three real-browser recovery tests; five sync-comparison tests;
20 meeting-manifest tests; and eight search harness tests. The independent search
report verifier checked all 432 vector cases and 18 keyword cases. The targeted
PostgreSQL NULL-permission regression also passed in the search worktree before
merge; the large measured run was not repeated after the validator-only fix.

The editor builds successfully. Its approximately 646 kB JavaScript bundle still
produces a size warning; it is not yet within a validated production performance
budget. Fresh pinned dependency installs with lifecycle scripts disabled passed,
and npm reported zero known vulnerabilities for both editor and sync experiments.
These checks do not establish production security, model accuracy or release
readiness. No acceptance criteria were reduced to close Phase 0 issues.

The next automated work can extend the search evaluation and provider capability
checks. The native keyboard/usability check and private corpus collection require
human evidence. Projects remain Phase 7, first after the initial release and before
Apple native clients; their tasks are already linked in the
[published backlog](../github-issues/README.md).
