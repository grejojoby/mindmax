# Implementation status

Updated 17 November 2026 · Notes, files, recovery and automatic device notes; no production release qualification

The design package preceded implementation. Evaluation tools and the preparatory
application foundation were built in isolated branches with independent review.
The [foundation sequencing decision](../decisions/0002-foundation-sequencing.md)
keeps Phase 0 gates open while allowing the Go/web/database bootstrap to proceed.

The [runnable application](../development.md) now serves a responsive welcome shell
with a real readiness check. Explicit PostgreSQL migrations, clean-checkout builds,
transaction/concurrency checks and database interruption recovery are verified.
See the [P1.1 record](application-foundation.md). The landing page now provides
[account setup, sign-in and sign-out](account-onboarding.md). The first
[persistent notes workflow](persistent-notes.md) adds authenticated rich editing,
server saves and conflict recovery. [Nested navigation](notes-navigation.md) adds
favorites, recent notes, breadcrumbs and safe hierarchy moves.
[Private attachments](private-attachments.md) add bounded uploads, authenticated
downloads and persistent file storage. The earlier editor remains a separate
disposable experiment.

[History and trash](note-recovery.md) retain 20 previous versions and recover
individual trashed notes without deleting their files. [Permanent deletion](permanent-deletion.md)
(R1.1, 29 November 2026) adds Delete forever and Empty trash for trashed notes; backups
are not erased.

[Device notes and the offline shell](device-notes.md) have evidence for scoped
IndexedDB drafts, exact pending saves, one writer, public shell caching and fault
recovery. The revised automatic local saving, unlocked-profile entry after network failure
and fresh-identity automatic retry have browser evidence, including selected and
unopened drafts and exact lost-ack replay. The interface has no device sidebar
controls. Incremental two-device reconciliation is implemented; its latest recorded
checks include 103 web tests and type/build checks. Crash/disk-full, native IME,
screen-reader and resource qualification remain open; copies are not backups.

The requested [Docker Compose setup](../docker.md) now packages that foundation
in one combined application image, with bundled or external PostgreSQL.
[Both database modes passed](docker-compose.md) for native ARM64 and an emulated
AMD64 application image. The local bundled deployment is running; production
release qualification, backups and full application capacity remain open.

| Task | Implemented evidence | Remaining qualification |
| --- | --- | --- |
| [P0.1 editor/recovery](https://github.com/grejojoby/mindmax/issues/4) | Real scratch-server browser checks; two independent browser stores; offline/reconnect, exact retry, conflicts, restart, 320 px and synthetic Hindi composition. [Record](editor-recovery.md). [Yjs experiment](../../prototypes/sync-comparison/README.md) and [revision-sync decision](../decisions/0001-offline-sync.md). | Native OS Hindi keyboard and human recovery walkthrough. Broader offline shell, storage pressure, upgrades, identity and backup checks belong to the production phases. |
| [P0.2 meeting corpus](https://github.com/grejojoby/mindmax/issues/5) | Versioned schema/template, offline permissions/hash/split/evidence validation, synthetic fixtures and 20 tests. [Record](meeting-corpus.md). | Actual consented recordings, approximately four hours per language, required group/condition/length coverage and bilingual adjudication. Synthetic fixtures contribute zero real hours. |
| [P0.4 search representations](https://github.com/grejojoby/mindmax/issues/7) | Completed 100,000 synthetic documents / 500,000 chunks; 900 vector and 18 keyword cases, 5,711 returned vector IDs independently checked with no unauthorized/stale result. [Full record](search-full-scale.md); [earlier subset](search-storage.md). | Resolve observed 3.62 GiB peak versus proposed 3.2 GiB application target; real multilingual embeddings, human labels, concurrent load, indexing contention, growth/vacuum and complete application resource measurements. |
| [P0.5 provider connections](https://github.com/grejojoby/mindmax/issues/8) | [Current eligibility matrix](provider-eligibility.md) for routers, direct API, Claude/Codex/Cursor subscriptions and Sarvam. [Synthetic probe](../../prototypes/providers/README.md) with no-network defaults, independent permission checks, fixed destinations/routes, response limits and redacted results. Eleven Go tests pass. | Explicitly configured, opt-in authenticated tests; account/model/route and retention verification; required product/deployment approvals; actual SDK isolation and application settings. No consumer tokens or real credentials were accessed. |

The [multilingual scorer](search-quality.md) adds 12 original synthetic queries and
16 tests for complete coverage, permissions, current-source references, byte-bound
inputs and per-language metrics. Its committed label replay is deliberately not a
retrieval/model run; release qualification is always false. Human annotation and
measured multilingual embedding/ranking behavior remain required.

The search run measures random vector geometry and synthetic keyword fixtures,
not semantic relevance. Half precision reduced full-scale table-plus-index space by
43.16% and preserved the tested exact top-10 sets, but approximate retrieval showed
poor recall on this distribution. The 3.62 GiB container peak exceeds the proposed
3.2 GiB application target with application/model workers absent; full-app fit is
unqualified. Float32 build timings cross a recorded interruption and are not
uninterrupted throughput or controlled tuning-comparison evidence.
Keep exact filtered retrieval as a baseline while evaluating realistic embeddings
and query scope. No release search configuration is approved from this subset.

The editor now allows one writer tab per browser store; a second tab reloads
after the first closes so it reads fresh saved state. The regression suite also
checks browsers without the coordination API fail closed. The sync decision
selects explicit conflict recovery for the personal-note v1.
Automatic co-editing remains future work. Meeting transcription/summarization and
provider subscription connections are not implemented by these evaluation tools.
P0.3 and the remaining P0.5 gates, and the overall Phase 0 checkpoint, remain open.

## First evaluation checks (11 November)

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

## Follow-up checks (12 November)

Provider research/probe, the multilingual scorer and the full-scale benchmark were
reviewed in parallel and merged into `main`. Eleven provider/CLI tests pass with
the Go race detector, alongside Go vet and the existing server checks. Sixteen
multilingual scoring tests and eleven benchmark tests pass. Both the 432-case
subset and 900-case full report pass the strengthened independent verifier, which
now rejects underfilled exact results as well as incorrect permission counts.
The targeted real-PostgreSQL permission regression passed in the search worktree.
No live AI call or credential lookup was performed; real authentication and
provider-specific approval gates remain open. All owned benchmark containers and
anonymous volumes were removed. The interrupted/incomplete attempt is preserved
separately and never presented as a completed benchmark.

P1.2 accounts through P1.6 history/trash have
implementation evidence; upstream qualification dependencies remain open. P2.2 now
includes scoped server change cursors and incremental two-device reconciliation.
P2.1 has [device-storage/offline-shell evidence](device-notes.md) but remains open
with its upstream and human qualification gates. Feed retention, expired-cursor
recovery, permanent-delete tombstones, and broader stale-device reconciliation
remain open in P2.2/P2.3.
Search optimization and real multilingual evaluation can
continue independently; their failed/unmeasured gates still apply. The native
keyboard/usability check and private corpus collection require human evidence.
Projects remain Phase 7, first after the initial release and before Apple native
clients; their tasks are already linked in the
[published backlog](../github-issues/README.md).

The [16 November editor refinement](editor-refinement.md) adds compact layout,
borderless editing, slash commands and JSON/Markdown/Text downloads. Its UI study
and browser checks do not close the human IME, accessibility or release gates.

The [web meetings slice](web-meetings.md) (23 November 2026) adds provider settings, browser
recording/upload, a durable transcription/minutes job and the meeting UI, verified against a
fake provider only.
