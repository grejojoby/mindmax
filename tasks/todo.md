# Implementation backlog

17 November 2026 · Foundation through P2.1 implementation evidence; qualification gates remain open

The confirmed product scope and proposed architecture are in [the plan](plan.md). Tasks below are ordered by dependency. File paths are proposed module locations, not files that already exist. Each item should fit a focused change touching roughly 3–5 implementation/test files; split further if it exceeds that boundary. Scaffolding and broad release checkpoints may require several such changes.

## Pending verification (waiting on the user)

- [ ] V1 — Meeting trial with real inputs. **Blocked until the user supplies a recording** (they will do the first trial themselves). When they do, run and record in `docs/evaluations/web-meetings.md`: (a) a live FastRouter transcription (`openai/gpt-4o-transcribe`, auto language) and minutes with the user's key supplied through an environment variable, never pasted in chat or committed; (b) the web recorder with a real microphone in a real browser, including pause/resume and an interrupted upload; (c) the macOS app's native recorder and `mindmaxNative` bridge in the real app (microphone prompt, record, process with Apple speech and with FastRouter, result delivered to the server and the minutes child note created); (d) check Hindi/Hinglish and mixed-language output against a reference transcript the user corrects (word error rate, names, numbers, negations, timestamps marked estimated); (e) the Docker stack end to end (ffmpeg decode of the real recording, provider key saved with `MINDMAX_SECRET_KEY`). Report failures plainly. Depends: a consented recording from the user. Until then no speech-quality claim is made.

## Phase 0 — Resolve the costly uncertainties

Current evidence is linked in the [evaluation status](../docs/evaluations/README.md).
The editor has repeatable browser recovery checks and a recorded sync decision;
the meeting manifest has an executable validator; search has completed a measured
500,000-chunk synthetic workload. Its observed 3.62 GiB database-container
peak exceeds the proposed 3.2 GiB application target, so resource acceptance remains
open. Provider eligibility research and default-off API checks are implemented,
alongside a multilingual scoring contract. These milestones remain unchecked until
their human, real-corpus and full-application acceptance criteria pass.

- [ ] P0.1 — Evaluate the editor and offline recovery model. Build a disposable note editor that persists changes, disconnects, and reconnects across two browser profiles. Compare explicit revision conflicts with an early Yjs option. Acceptance: neither side's edits disappear; conflict recovery is understandable; Hindi composition input works. Verify: browser fault/reconnect tests and a recorded usability walkthrough. Depends: none. Likely area: prototypes/editor, prototypes/sync, docs/decisions.
- [ ] P0.2 — Assemble the meeting evaluation manifest. Acceptance: consented samples cover English, Hindi, Hinglish, speaker counts, overlap, and long meetings; held-out speakers are separate. Verify: bilingual annotation review and manifest validation. Depends: none. Likely area: evals/meetings, docs/meeting-quality.md; audio stays outside Git.
- [ ] P0.3 — Compare speech pipelines. Acceptance: external and local candidates produce original-language segments and stable speaker labels; measured quality, cost, time, RAM, and disk are reported per slice. Verify: run P0.2 cases with pinned models and inspect critical entity/decision errors. Depends: P0.2. Likely area: prototypes/speech, evals/meetings, docs/decisions.
- [ ] P0.4 — Benchmark retrieval representations. Acceptance: 100k-document/500k-chunk corpus supports permission-scoped keyword and semantic retrieval; compare exact/HNSW and float32/half precision; include Hindi and Hinglish queries. Verify: repeatable load run and labelled-query score report on the 2-core/4 GB limit. Depends: none. Likely area: prototypes/search, evals/search, docs/decisions.
- [ ] P0.5 — Validate provider connections. Acceptance: capability/eligibility matrix covers FastRouter, OpenRouter, Claude, Codex/ChatGPT, Cursor, and the speech candidate; registration/approval gaps are explicit. Verify: official documentation and opt-in authenticated smoke tests for supported routes; no invented credentials or token scraping. Depends: none. Likely area: prototypes/providers, docs/decisions.
- [ ] Checkpoint 0 — Record the sync choice, speech candidate, search configuration, realistic resource profile, and subscription blockers. Reconcile any target that failed before downstream implementation.

## Phase 1 — Own and edit notes

The [runnable P1.1 foundation](../docs/development.md) is implemented and tested
against a disposable PostgreSQL database. Its [sequencing decision](../docs/decisions/0002-foundation-sequencing.md)
permits this independent preparation while Checkpoint 0 remains open. This does
not qualify the release or close the P1.1 dependency gate. See the
[verification record](../docs/evaluations/application-foundation.md).

- [ ] P1.1 — Establish the runnable application skeleton and contract checks. Acceptance: Go serves built web assets; health/readiness differ; migration and build scripts work on a clean checkout. Verify: documented build commands and a real PostgreSQL smoke test. Depends: Checkpoint 0. Likely area: cmd/mindmax, web, db/migrations, CI configuration; split scaffolding into small changes.
- [ ] P1.2 — Create and authenticate a local account. Acceptance: one-time installation bootstrap, hashed passwords, secure sessions, logout/revocation, and explicit tenant/account scope. Verify: auth integration tests, cookie/CSRF checks, repeated-bootstrap rejection. Depends: P1.1. Likely area: internal/identity, web/auth, identity migration/tests.

  Implemented at the user's request on 12 November: landing-page onboarding,
  local owner/workspace creation, persistent sessions and logout. On 13 November,
  setup was simplified to browser-only account creation at the user's request.
  [Verification](../docs/evaluations/account-onboarding.md) records disposable
  PostgreSQL, API and browser checks. Upstream qualification remains open.

- [ ] P1.3 — Create and save one rich note end to end. Acceptance: stable note/block IDs, validated document schema, expected revision, and idempotent save. Verify: API/editor flow and duplicate/stale-save tests. Depends: P1.2. Likely area: internal/notes, web/editor, note migration/tests.

  Implemented at the user's request on 16 November: authenticated rich notes,
  stable block IDs, server saves, bounded retry receipts and conflict recovery.
  [Verification](../docs/evaluations/persistent-notes.md) records database and
  browser checks. Release qualification and upstream Phase 0 gates remain open.

  The 16 November [editor refinement](../docs/evaluations/editor-refinement.md)
  adds compact spacing, borderless writing, slash commands and a single
  JSON/Markdown/Text download control. The bounded
  [Notion UI study](../docs/design/notion-reference-study.md) records observed
  behavior and limitations. [Later editor tasks](editor-followups.json) cover
  selection formatting, block reordering and touch insertion separately;
  P1.5 is implemented below and Projects remain the first post-release phase.

- [ ] P1.4 — Navigate and organize notes. Acceptance: nested pages, favorites, recent notes, keyboard navigation, moves that reject cycles. Verify: hierarchy integration tests and narrow-screen/keyboard walkthrough. Depends: P1.3. Likely area: internal/notes/tree, web/navigation, tree tests.

  Implemented on 16 November: nested personal notes, lazy paginated hierarchy,
  favorites, recent visits, breadcrumbs and destination-picker moves. The
  [navigation record](../docs/evaluations/notes-navigation.md) covers migration,
  account boundaries, concurrency, cycles, depth and browser verification.
  Upstream release qualification remains open.

- [ ] P1.5 — Attach and retrieve a private file. Acceptance: authenticated upload/download, quotas, MIME validation, no executable inline content, and no cross-account blob access. Verify: upload size/type failures and forged attachment-ID tests. Depends: P1.3. Likely area: internal/files, web/attachments, file tests.

  Implemented on 16 November: private filesystem bytes, PostgreSQL metadata,
  bounded validation/quotas, authenticated downloads, exact upload retries and
  explicit orphan cleanup. The [verification record](../docs/evaluations/private-attachments.md)
  covers cross-account checks, real PostgreSQL, slow HTTP uploads, browser retry
  recovery and persistence through app recreation in both Compose modes.
  Resource defaults are safety limits, not measured capacity. Removal/history
  coordination remains P1.6; upstream release qualification remains open.

- [ ] P1.6 — Restore a note revision and recover deleted notes. Acceptance: bounded revision history, trash, restore, and predictable hierarchy behavior. Verify: restoration tests across attachment references and permissions. Depends: P1.3, P1.5. Likely area: internal/notes/revisions, web/history, revision tests.

  Implemented on 17 November: 20 previous content versions, preview and explicit
  revision restore, reversible single-note trash, child promotion and root
  restoration. Attachments remain stored and private while trashed; quota/GC
  references remain intact. The [verification record](../docs/evaluations/note-recovery.md)
  covers real PostgreSQL, v6 migration, HTTP restart and browser fault recovery.
  Permanent deletion/file removal remain a [specific follow-up](recovery-followups.json).
  Native IME, accessibility and upstream release qualification remain open.

- [ ] Checkpoint 1 — Core editor works without AI. Ownership, persistence, responsive layout, keyboard access, and Hindi input are verified.

## Phase 2 — Work offline, share, and migrate

- [ ] P2.1 — Persist notes and pending changes on device. Acceptance: cached app shell opens offline; downloaded notes and new notes survive reload; quota failures are visible. Verify: browser offline/restart tests and storage-failure injection. Depends: P1.3, P0.1. Likely area: web/offline, web/service-worker, browser tests.

  Initial 17 November evidence covers scoped IndexedDB notes/pending requests,
  one writer, public-only offline shell, exact retries, failure injection, account
  isolation and natural worker updates. The user then requested automatic local
  saving, automatic unlocked-profile entry on network failure and automatic retry
  after fresh matching-identity verification, removing device sidebar controls.
  The revised [mockup/storyboard](../docs/design/offline-storyboard.md) precedes
  implementation. [Runtime evidence](../docs/evaluations/device-notes.md) now covers
  automatic offline reload, selected/unopened draft drain, exact background lost-ack
  replay, newer Hindi/title retention and 320 px navigation. All 89 web tests and
  type/build checks passed. This adds an automatic outbox subset only.
  P2.1 stays unchecked; crash/disk-full, human IME/accessibility, resources and
  upstream qualification remain open.

- [ ] P2.2 — Synchronize pending changes safely. Acceptance: idempotent outbox, durable acknowledgements, server change cursors, and revision conflicts preserve both versions. Verify: reordered retries, two-device edits, network drops, and server restart. Depends: P2.1. Likely area: internal/sync, web/sync, sync tests.
  Incremental two-way implementation: scoped ordered change feed, current-state
  lookup and atomic browser checkpoint/deferred markers are connected to the
  editor. A two-origin browser test saw an A-created note on B, English/Hindi
  updates to B, simultaneous-edit conflict and Save as a separate note. Real
  IndexedDB rollback assertions and populated PostgreSQL baseline/concurrent-writer
  checks passed; Go race/vet passed. A further two-origin conflict-then-trash
  walkthrough retained both versions and offered safe copy/download recovery.
  All 103 web tests and the production build passed after the final UI cleanup. The feed
  is unbounded and expired-cursor/hard-delete recovery remains P2.3; baseline
  migration locks note writes and uses temporary storage, with no 100k measurement.
  P2.2 stays unchecked pending qualification and remaining reconciliation gates.
  On 23 November the feed gained lossless compaction and a `410 resync-required`
  recovery that keeps unsent work ([decision 0004](../docs/decisions/0004-sync-feed-retention.md),
  [evidence](../docs/evaluations/device-notes.md)). Tombstones for permanent deletion,
  an old-client fixture, two-origin/account-change tests and scale measurements remain;
  P2.2 and P2.3 stay unchecked.

- [ ] P2.3 — Resolve stale and deleted-device state. Acceptance: recover unsent changes after session expiry, account switch, old tombstones, and app/schema upgrade. Verify: multi-profile browser tests and an old-client compatibility fixture. Depends: P2.2, P1.6. Likely area: web/sync/recovery, internal/sync, recovery tests.
- [ ] P2.4 — Share a note read-only. Acceptance: explicit recipient grants, clear child/file scope, revocation, read-only API enforcement. Verify: access tests for notes, attachments, revisions, and exports before/after revocation. Depends: P1.5, P1.6. Likely area: internal/sharing, web/sharing, grant migration/tests. Built 26 November 2026 (user decisions: accounts and secret links; sub-notes per share): people managed by the administrator with one-time passwords and a forced change, read-only shares with preview and revocation, Shared with me, the link page (migration 0017, [contract](../docs/sharing-contract.md)); access tests cover notes, files, history paths, trash, revocation and account removal. Exports are owner-only by construction. Unchecked until a browser pass of the full flow and review of the storyboard.
- [ ] P2.5 — Import Markdown folders. Acceptance: resumable import preserves hierarchy, documented link forms, attachments, and unsupported metadata. Verify: representative vault fixtures plus archive/path/size-limit tests. Depends: P1.4, P1.5. Likely area: internal/portability/markdown, web/import, import fixtures/tests.

  Increment 1 (23 November 2026): the Markdown-to-note converter is built and tested. Increment 2 (23 November 2026): the archive reader (`internal/portability/archive`), tree planner and link resolver (`internal/portability/markdown/plan.go`), the durable import manifest (migration 0012) and a synchronous job runner with resume and rollback (`internal/portability/importer`), plus `attachments.Ingest`, are built and tested, including a PostgreSQL integration test. Increment 3: the HTTP API (upload with limits and retry, status, list, resume, rollback), upload retention and a single worker that resumes interrupted imports at start. Increment 4: the conversion-report note (tables, rolled back with the import), expiry of failed uploads, and the UI storyboard ([import-storyboard.md](../docs/design/import-storyboard.md), awaiting review). Increment 5 (24 November 2026): the web UI in Settings → Import, approved storyboard, checked in a browser. Increment 6 (25 November 2026): empty-workspace Import button; informational findings no longer count as needing review. Fixture vault test added (`markdown/testdata/vault`). Increment 7 (25 November 2026): `scripts/import_smoke.py` end-to-end check against the real server (upload, hierarchy, report, links, retry, rollback); Mac navigation policy extracted and unit-tested. Not built: Notes-menu entry point; not exercised: `#note=` click in a browser, the zip picker and drop in the running Mac app. See [import-contract.md](../docs/import-contract.md). P2.5 stays unchecked.

- [ ] P2.6 — Import a Notion export. Acceptance: source-ID map, internal-link repair, attachments, and a visible conversion report; unsupported database behavior is preserved without false parity claims. Verify: fixture imports, interruption/retry, duplicate import, and rollback scope. Depends: P2.5. Likely area: internal/portability/notion, web/import/report, fixtures/tests. Built 26 November 2026 on the Markdown pipeline: detection by page-ID names, nested-zip unwrap, ID-free titles, databases as table notes with the CSV attached, link repair, `sourceMap` in the report, duplicate-import findings, kind `notion` (migration 0015); integration-tested with a fixture export ([import-contract.md](../docs/import-contract.md#notion-exports-p26-built-26-november-2026)). Unchecked until tried with a real Notion export and a browser pass.
- [ ] P2.7 — Export portable and native archives. Acceptance: Markdown/files export and complete native format with revisions/meeting metadata capability; no cross-owner data. Verify: round trips, link resolution, and attachment checksums. Depends: P2.5, P2.6. Likely area: internal/portability/export, web/export, round-trip tests. Increment 1 (25 November 2026): Markdown/files archive with a checksum manifest, `GET /api/v1/exports/markdown`, a Settings button, and an export→import round-trip integration test ([export-contract.md](../docs/export-contract.md)). Increment 2 (25 November 2026): complete native archive (`GET /api/v1/exports/native`: notes with revision history, meeting metadata/transcript/minutes, files, checksum manifest) and a second Settings button; tested for history, meetings, checksums, trash and cross-account. Increment 3 (26 November 2026): restore a complete archive through Import (migration 0014, new IDs, history replay, meetings, files, checksums), tested into another account and the same account. Unchecked until a browser pass and round trips on real data.
- [ ] P2.8 — Sync notes to a user-connected Git repository (requested 23 November 2026). The user connects a repository they created; Mindmax exports every note as Markdown (or HTML, selectable) with its attachments and pushes it, then repeats on a schedule. Acceptance: settings to connect, test, pause and disconnect a repository (HTTPS token or SSH deploy key, stored encrypted with the installation key, never shown again, never written into the repository or logs); one-way export by default into a dedicated branch and directory; nested notes become folders with stable, collision-safe file names and a manifest/link map (reuse the P2.7 export, so the output re-imports through P2.5); attachments included under size limits (state the large-file policy, e.g. skip with a report or use Git LFS, rather than failing silently); commits only when content changed, with clear messages; trashed notes handled explicitly (keep history, mark or remove the file by a stated rule); a configurable interval with a "sync now" action; clear status, last success, last error and a per-run report; never force-push, and a diverged remote is reported rather than overwritten; a visible disclosure that note content leaves the server and a warning to use a private repository, with the same permission model as other egress (off until enabled, per-workspace). Open decision: one-way only (default) versus also importing edits from the repository; two-way is out of scope unless the user asks. Design choice to record: a pure-Go Git library versus the `git` binary in the image. Parity: configured in the web settings and inherited by the macOS app (which hosts the web app); flag anything that differs in `docs/parity.md`. Verify: integration tests against a local bare repository (first push, incremental push, rename/move, trash, attachment limit, interrupted push then resume, diverged remote), credential redaction in logs and errors, a round trip through P2.5, and an opt-in test against a real private repository using a token supplied through an environment variable. Depends: P2.7 (export), P2.5 (round trip), P3.1-style encrypted credential storage. Likely area: internal/portability/gitsync, web/settings, sync tests and docs. Built 26 November 2026 in `internal/gitsync` (migration 0016, [contract](../docs/gitsync-contract.md), [decision 0005: git binary](../docs/decisions/0005-git-sync-uses-git-binary.md)): one-way HTTPS-token export into a branch and folder, commit-on-change, no force, divergence refusal, trash removes files, schedule and Sync now, sealed token with environment-only delivery and redaction, Settings UI; integration-tested against a local bare repository. Not built: SSH deploy keys, HTML output, the opt-in hosted-repository test. Unchecked until the hosted test and a browser pass.
- [ ] P2.9 — Tasks view: one place for every to-do (requested 25 November 2026). A Tasks section lists, together, the checkbox items from every note (so to-dos from meetings and project notes appear where they live), the action items extracted from meetings (P4.6), and tasks the user adds directly. Checking an item in the view changes the source note through the normal revision-checked save; unchecking works the same way. Acceptance: items keep a link to their source note/meeting and evidence; closed tasks hidden immediately with a Show closed tasks switch; owner and due date editable in the view and stored on the task item (new note schema version); quick-add into the shared Tasks note or a per-day note; works offline and on both platforms; no task is ever lost or duplicated by a sync conflict. Verify: derived-index tests (add/edit/check/move/delete/trash/restore a source note), cross-account isolation, offline toggle then sync, and a browser pass. Depends: P1.4, P2.1; meeting action items need P4.6; project grouping needs P7. Likely area: internal/tasks, web/tasks, docs/design/tasks-storyboard.md. Storyboard first ([tasks-storyboard.md](../docs/design/tasks-storyboard.md), awaiting review). Increment 2 (25 November 2026): `internal/tasks` (list, quick-add to the shared or per-day note, revision-checked toggle/owner/due) and the web Tasks view, checked in a browser; contract in [tasks-contract.md](../docs/tasks-contract.md). Increment 3 (25 November 2026): meeting minutes write action items as task items (owner, due), so they appear in the Tasks view. Increment 4 (25 November 2026): offline add (queued, idempotent by client id), toggle and owner/due on notes cached on the device, synced through the queue and the note outbox (unit-tested; an offline browser pass is still owed). Not built: project grouping (P7). P2.9 stays unchecked. **Increment 1 (25 November 2026): schema groundwork built; UI not built.** `taskItem` accepts optional `owner` and `due` (note schema version 3, migration 0013): server validator, editor attributes, device store, Markdown/plain-text export and notes contract, with shared Go/web fixtures; no Tasks view, quick-add or owner/date controls yet, so this item stays unchecked.
- [ ] Checkpoint 2 — Use the app offline for a full session, then reconcile two devices and import/export real representative data without loss.

## Phase 3 — Find information efficiently

- [ ] P3.1 — Implement provider capability and privacy settings. Acceptance: separate text/audio/embedding permissions, encrypted credentials, budgets, and no broader automatic fallback. Verify: fake-provider egress tests and credential redaction. Depends: P1.2, P0.5. Likely area: internal/providers, web/settings/ai, provider tests. Built 26 November 2026 on the meetings AI settings (migration 0019, [contract](../docs/ai-settings-contract.md)): separate audio/text/embedding permissions and models, sealed key, monthly budgets reserved atomically before every request with no fallback, usage shown; fake-provider egress and PostgreSQL tests. The Mac app's direct FastRouter path reserves through the page before sending (`process.prepare`, `/meetings/{id}/reserve`; 26 November 2026), though its per-slice retries are not reserved again. P0.5 provider eligibility remains open. Unchecked.
- [ ] P3.2 — Search current authorized text. Acceptance: immediate keyword/title results, correct language configuration, snippets, and exclusion of trash/outdated data. Verify: language fixtures and ownership/revocation tests. Depends: P2.4. Likely area: internal/search/lexical, web/search, search migration/tests. Built 26 November 2026 (migration 0018, `internal/search`, web search with offline fallback; [contract](../docs/search-contract.md)): generated search column with `simple`+`english` configurations, prefix matching while typing, snippets, own plus live-shared notes, trash/history/revoked excluded; integration-tested with English/Hindi/Hinglish fixtures and a browser pass. At 100k notes / 25 accounts in 2 CPU / 4 GiB ([scale run](../docs/evaluations/search-app-scale.md)): keyword p95 89 ms, bursts of five p95 192 ms; the upgrade failed under the runner's 30 s deadline, which was removed (lock waits are bounded instead). Unchecked until relevance is evaluated on real multilingual notes.
- [ ] P3.3 — Index changed semantic chunks. Acceptance: transactional outbox, deterministic chunks, versioned embeddings, idempotent jobs, stale-result rejection. Verify: modify/retry/delete races and checks that unchanged chunks are not re-embedded. Depends: P3.1, P3.2, P0.4. Likely area: internal/search/indexing, internal/jobs, indexing tests. Built 26 November 2026 (migration 0020, `internal/semantic`, [contract](../docs/semantic-index-contract.md)): trigger outbox, leased SKIP LOCKED claims, deterministic sentence chunks with hashes, reuse of unchanged chunks per model, budget-reserved batched embeddings, revision-checked writes that drop stale results, backoff, trash removal; integration-tested with a fake embedder including an edit during embedding and concurrent workers. Vectors are real[]; pgvector deferred to P3.4. Indexing at scale with a stand-in embedder: 58 notes/s with one worker, 0.83 GB of halfvec vectors and text for 157k chunks at 1,536 dimensions ([scale run](../docs/evaluations/search-app-scale.md)). Unchecked until measured with a real model.
- [ ] P3.4 — Return hybrid results and source citations. Acceptance: measured merge/ranking configuration, bounded retrieval, exact source mapping, graceful fallback when embeddings are unavailable. Verify: labelled multilingual queries and 4 GB benchmark. Depends: P3.3. Likely area: internal/search/retrieval, web/search/results, retrieval tests. Built 26 November 2026 ([contract](../docs/hybrid-search-contract.md)): on-request meaning search with exact bounded cosine over current own chunks, RRF k=60 merge, chunk citations, keyword fallback with reasons, query-vector cache; labelled multilingual fixture with a concept stand-in model (mechanics only) and an opt-in live evaluation. Browser-checked with a fake model ([pass](../docs/evaluations/phase3-browser-pass.md)): meaning search has no similarity floor, so it always fills the list. [Scale run](../docs/evaluations/search-app-scale.md) at 100k notes, 1,536 dimensions, 2 CPU / 4 GiB: meaning retrieval p95 3.18 s with real[]; moved to pgvector halfvec with exact search (migration 0022, [decision 0006](../docs/decisions/0006-pgvector-halfvec.md)): p95 371 ms, vectors 0.83 GB instead of 1.48 GB. Unchecked: no real-model evaluation, k and a similarity floor not tuned.
- [ ] P3.5 — Answer a question from selected sources. Acceptance: explicit Ask AI, bounded context, evidence links, honest insufficient-evidence response, and per-user usage tracking. Verify: evidence/permission regression cases and cancellation/timeout tests. Depends: P3.1, P3.4. Likely area: internal/search/answers, web/search/answer, answer tests. Built 26 November 2026 (`internal/answers`, migration 0021, [contract](../docs/ask-contract.md)): explicit Ask AI panel over ticked search results, server-side access checks including shares, bounded passages, separate consent and text budget, citation validation with an honest insufficient-evidence result, cancellation and timeout; integration-tested with a fake model; [browser pass](../docs/evaluations/phase3-browser-pass.md) with a local fake model on 26 November 2026 (fixed the source tick boxes, stale Enter, cancel and budget wording). Unchecked until tried with a real model.
- [ ] Checkpoint 3 — Search works without generation, cross-language quality is reported, and storage/RAM/latency targets are measured on the agreed corpus.

## Phase 4 — Capture multilingual discussions

- [ ] P4.1 — Record microphone audio recoverably. Acceptance: permissions, level feedback, start/pause/stop, codec negotiation, chunk persistence, and clear interruptions. Verify: real-browser recording plus disconnect/reload/background interruption cases. Depends: P2.1, P1.5. Likely area: web/meetings/recorder, internal/meetings/uploads, recorder tests.
- [ ] P4.2 — Upload existing recordings and create durable jobs. Acceptance: format/duration limits, resumable upload, checksums, progress, cancellation, and temporary-disk quotas. Verify: malformed/large uploads and worker-crash retries. Depends: P4.1, P3.1. Likely area: internal/meetings/ingest, web/meetings/jobs, job tests.
- [ ] P4.3 — Produce a timestamped multi-speaker transcript. Acceptance: original mixed-language text, stable speaker IDs across windows, uncertainty/overlap markers, pinned provider config. Verify: bilingual evaluation and source-timestamp alignment. Depends: P4.2, P0.3. Likely area: internal/meetings/transcription, optional speech worker adapter, transcript tests.
- [ ] P4.4 — Correct transcript text and speaker labels. Acceptance: rename/merge/split speakers, segment attribution changes, revisioned edits, and stale-output indicators. Verify: correction persistence, audio-seek alignment, and reindex invalidation. Depends: P4.3, P3.3. Likely area: internal/meetings/transcripts, web/meetings/transcript, correction tests.
- [ ] P4.5 — Generate evidence-backed summaries. Acceptance: English default, output language selector, topic coverage, uncertainty, and segment references. Verify: held-out language and long-meeting cases; schema/evidence failures are surfaced. Depends: P4.3, P3.1. Likely area: internal/meetings/summary, web/meetings/summary, evaluation fixtures.
- [ ] P4.6 — Extract action items. Acceptance: task/owner/deadline/evidence fields, explicit uncertainty, no unsupported assignments. Verify: bilingual commitment/negation/date regression cases and human precision/recall review. Depends: P4.5. Likely area: internal/meetings/actions, web/meetings/actions, action evaluation fixtures.
- [ ] P4.7 — Extract conclusions and unresolved points. Acceptance: distinguish proposals from decisions; preserve conditions and later reversals. Verify: synthetic regression conversation plus held-out group discussion review. Depends: P4.5. Likely area: internal/meetings/conclusions, web/meetings/conclusions, conclusion fixtures.
- [ ] P4.8 — Apply meeting retention and regeneration. Built 26 November 2026 (migration 0023, `internal/meetings/lifecycle.go`, [contract](../docs/meeting-ai-contract.md#audio-retention-and-deleting-a-meeting-p48-26-november-2026), storyboard §9 awaiting review): 30-day default retention after the transcript, keep / delete audio now, delete meeting with optional minutes trash, failure and in-progress protection, orphan sweep; integration-tested with time-controlled expiry. Not built: Mac-local audio retention (parity gap); regeneration of the transcript with another provider waits for P4.3. Unchecked. Original: Acceptance: successful-job audio expiry, failure protection, derived-output regeneration, full deletion/index cleanup, and portable export. Verify: time-controlled lifecycle tests and complete meeting round trip. Depends: P4.4–P4.7, P2.7. Likely area: internal/meetings/lifecycle, web/meetings/settings, lifecycle tests.
- [ ] Checkpoint 4 — Publish per-language ASR/speaker/output quality and resource results. Any failed critical owner, deadline, negation, or conclusion case blocks the corresponding capability's release claim.

## Phase 5 — Act with approval

- [ ] P5.1 — Expose scoped read and proposal tools. Acceptance: only authorized notes are accessible; creation/edit/move tools produce typed proposals without writing. Verify: prompt-injection tests and unsupported-tool rejection. Depends: P3.5. Likely area: internal/agents/tools, internal/agents/proposals, agent tests.
- [ ] P5.2 — Review and apply a proposal. Acceptance: before/after preview, per-change decisions, expected revisions, permission recheck, atomic/idempotent application, and undo. Verify: concurrent offline edit, revocation, double approval, and partial-failure tests. Depends: P5.1, P2.2. Likely area: internal/agents/apply, web/agents/review, application tests.
- [ ] P5.3 — Connect supported API routers. Acceptance: FastRouter/OpenRouter/direct adapters negotiate tools/streaming/capabilities and obey privacy/spend policy. Verify: provider contract tests and opt-in live tests under explicit limits. Depends: P3.1, P5.1, P0.5. Likely area: internal/providers/adapters, web/settings/providers, contract tests.
- [ ] P5.4 — Add eligible Codex/ChatGPT access. Acceptance: supported registration/auth route, isolated per-user state, expiry/revocation, eligibility messaging; no shared-account relay. Verify: documented flow and approved deployment smoke test. Depends: P0.5, P5.2. Likely area: optional provider adapter, web/settings/connections, auth tests. External gate: provider eligibility.
- [ ] P5.5 — Add eligible Claude subscription access. Acceptance: product integration has provider approval where required, per-user isolation, and separate API-key fallback clearly labelled. Verify: approval record, supported login, revocation, and tool isolation. Depends: P0.5, P5.2. Likely area: optional provider adapter, web/settings/connections, auth tests. External gate: provider approval; do not mark done from an API-key implementation alone.
- [ ] P5.6 — Add Cursor SDK access. Acceptance: per-user plan credentials, hosted-inference disclosure, tool restrictions, isolated runtime, and bounded usage. Verify: supported deployment contract, cancellation, credentials isolation, and cost reporting. Depends: P0.5, P5.2. Likely area: optional SDK worker, web/settings/connections, runtime tests.
- [ ] P5.7 — Bound and observe agent runs. Acceptance: step/token/time/spend limits, cancellation, progress, audited approvals, and secret/content-redacted diagnostics. Verify: runaway-tool, timeout, worker-crash, and delayed-write prevention tests. Depends: P5.2, P5.3. Likely area: internal/agents/runs, web/agents/progress, lifecycle tests.
- [ ] Checkpoint 5 — Every advertised connection is tested or clearly listed as unavailable. No agent mutates notes before valid approval or escapes its permitted tools.

## Phase 6 — Make self-hosting reliable

At the user's request, [Compose packaging](../docs/docker.md) is available early
for the current foundation: one combined application image, bundled PostgreSQL
with a persistent volume, or an existing database. This does not complete the
release dependencies, backup/restore, worker or production capacity criteria below.

- [ ] P6.1 — Package the baseline Docker deployment. Acceptance: versioned amd64/arm64 images, non-root app, persistent volumes, optional workers, health checks, TLS guidance. Verify: fresh installs, restarts, and volume restoration on both architectures. Depends: Checkpoints 1–5 for released capabilities. Likely area: packaging/docker, deployment docs, smoke tests.
- [ ] P6.2 — Package the native Linux service. Acceptance: real binary/systemd installation, database preflight, dedicated account, secure paths, optional workers, data-preserving uninstall. Verify: clean Debian/Ubuntu VMs and interrupted/repeated installation. Depends: P6.1. Likely area: packaging/linux, installation docs, VM tests.
- [ ] P6.3 — Implement and test backup/restore and upgrades. Acceptance: consistent DB/files backup, encryption guidance, migration preflight, supported rollback/restore route. Verify: restore to a fresh host and recover an interrupted upgrade with checksum validation. Depends: P6.1, P6.2, P2.7. Likely area: internal/operations, packaging, restore tests.
- [ ] P6.4 — Meet resource and accessibility gates. Acceptance: the agreed corpus/load fits the published profile; UI works at 320 px, keyboard/zoom/screen reader, and Hindi input; limits remain visible. Verify: eight-hour soak, load report, browser matrix, automated accessibility checks and manual review. Depends: Checkpoints 2–5. Likely area: benchmark harness, web refinements, release evidence; split fixes by cause.
- [ ] P6.5 — Prepare open-source publication. Acceptance: license decision recorded, dependency/model notices, supported-platform matrix, threat model, admin recovery, upgrade guide, security reporting path. Verify: fresh-user setup walkthrough and dependency/license inventory. Depends: P6.2–P6.4. Likely area: docs, licensing, release scripts.
- [ ] Checkpoint 6 — Release only with measured quality/capacity, tested recovery, and explicit remaining provider limitations. Do not publish private evaluation recordings or credentials.

## Phase 7 — Organize projects (first phase after release)

This phase follows Checkpoint 6 and precedes native clients. Personal nested notes and standalone meetings remain supported; projects are not part of the first release. The issue manifest is authoritative for the detailed acceptance and verification criteria.

- [ ] P7.1 — Create and navigate personal projects. Acceptance: project lifecycle uses stable IDs and revisions; navigation includes nested content and a no-project location; deletion previews and preserves or recoverably deletes contents. Verify: lifecycle, stale requests, owner isolation, and existing-content walkthrough. Depends: CP6.
- [ ] P7.2 — Nest and move notes within project boundaries. Acceptance: preserve IDs, links, attachments, favorites and history; validate parentage and descendants; preview inherited read-only access changes. Verify: moves, cycles, retries, history and access across boundaries. Depends: P7.1, P1.4, P2.4.
- [ ] P7.3 — Capture and review meetings inside projects. Acceptance: project association persists through capture, upload, retries and regeneration; preserve the four evidence-linked multilingual outputs and explicit move/deletion policy. Verify: interrupted jobs, multilingual fixtures and unauthorized access. Depends: P7.1, P4.8.
- [ ] P7.4 — Scope project sharing, search and AI context. Acceptance: named read-only project grants and visible inheritance; scoped authorized search and citations; proposals recheck access and revisions. Verify: cross-scope leakage, revocation and moves during retrieval and approval. Depends: P7.2, P7.3, P3.5, P5.2.
- [ ] P7.5 — Synchronize project structure and membership offline. Acceptance: migrate existing content to no-project without losing IDs or history; durable idempotent offline operations; recover unsent work from structural and permission conflicts. Verify: two-profile disconnect/retry and old-client migration scenarios. Depends: P7.2, P7.3, P2.3.
- [ ] P7.6 — Import and export complete project archives. Acceptance: authorized project archives include hierarchy, attachments, meetings and metadata; imports provide source maps, collision handling, resumability and scoped rollback. Verify: multilingual round trip, access, malicious archives and interruption recovery. Depends: P7.4, P7.5, P2.7.
- [ ] P7.7 — Refine responsive project journeys. Acceptance: desktop and 320 px flows cover project navigation, notes, meetings, search, sharing and no-project content, including accessibility and failure states. Verify: browser walkthrough, automated accessibility and manual keyboard, screen-reader and Hindi-input checks. Depends: P7.4, P7.5.
- [ ] CP7 — Accept the first post-release Projects milestone. Acceptance: complete the project journey through sharing, offline recovery and export without unauthorized disclosure or acknowledged data loss; publish migration, accessibility, multilingual and resource evidence. Verify: end-to-end, authorization, fault and archive suites on a migrated installation. Depends: P7.1–P7.7.

## Later releases

- [ ] L1 — macOS native shell, local storage, platform recording, and editor-fidelity prototype.
- [ ] L2 — iPhone/iPad clients with offline sync, share extensions, Hindi input, and platform recording tests.
- [ ] L3 — Team editing and richer permissions, with the chosen collaboration protocol and migration plan.
- [ ] L4 — Lightweight databases, followed separately by advanced relations/formulas/views.
- [ ] L5 — Document-content/OCR search and external connectors, each with permission-aware ingestion and storage budgets.
- [ ] L6 — Paid hosting: tenant operations, billing, support, abuse prevention, and approved commercial AI integrations.

These later items follow Phase 7 and are roadmap placeholders, not approved implementation tasks for the first release.
