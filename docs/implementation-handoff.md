# Mindmax implementation handoff

Updated 26 November 2026 · Phase 2 features built (see "Phase 2 status"); verify Git state before relying on this

<!-- Maintainers and coding agents: update this summary when behavior or priorities
change. Keep completed work, pending qualification, and future work distinct.
The detailed plan, backlog, contracts, and evaluation records remain authoritative. -->

This is a shared starting point for people, Claude, Codex, and other coding agents.
Read it before planning or changing the app, then follow the source documents linked
below. Verify the current Git state and code before assuming this snapshot is current.
A feature with implementation evidence is not necessarily release-qualified.

## Product direction

**Direction change, 7 December 2026:** see [decision 0012](decisions/0012-local-first-markdown-files.md). Mindmax
becomes a single-person, offline-first app. Notes are `.md` files in a chosen folder, SQLite replaces PostgreSQL,
and it runs as a local app or an installable single-person server. Sharing, people, Mindmax device sync and
collaboration are set aside, with their code kept. The paragraphs below describe the product as built before this
change. The immediate next steps are backlog items F1–F11
([plan section 16](../tasks/plan.md#16-local-first-files-immediate-next-steps)).

**State on 9 December 2026:** F1's file format is built (Go reader/writer `internal/notefile`, web writer, shared
fixtures). **The server now runs on SQLite** (F2 ported every package; [porting rules](sqlite-port.md)): one file
`$MINDMAX_DATA_DIR/mindmax.db`, migrations in `db/sqlite/`, keyword search on FTS5, meaning search scored in Go. The
PostgreSQL migrations in `db/migrations/` are kept only for F11, and `evals/scale` builds with `-tags postgres`. The
owner chose to start with no notes, so the old PostgreSQL data was not migrated; a final `pg_dump` is kept in
`~/Library/Application Support/Mindmax Deploy/final-postgres/`. Notes are still rows in SQLite until F3 moves them
into files. Every push to `main` is built, tested and installed on the owner's Mac (the app in `/Applications` and
the Docker server) by the [local deploy pipeline](local-deploy.md). Paragraphs below that mention PostgreSQL,
Docker Postgres volumes or integration-test database URLs describe the earlier build.

Mindmax is a privacy-first, self-hosted notes and meeting app for individuals and
small teams running their own server. The web app comes first. Personal nested
notes are in the first release; named projects that group nested notes and meetings
are Phase 7, the first phase after that release. Native macOS, iPhone, and iPad
clients follow Projects. The interface should be clean, responsive, keyboard-friendly,
and close to Notion in its editing experience, spacing, and typography.

Users trust their server with readable data. External AI must be explicitly enabled;
end-to-end encryption against the server is not a v1 promise. Preserve data ownership,
account boundaries, and transparent disclosure of what is sent to providers.

## Resume here (11 December 2026)

For a coding agent picking up mid-stream. Check Git status before starting.

- **Done:** F1 file format (contract approved; Go `internal/notefile` and web `web/src/files/note-writer.ts`
  produce identical bytes from `internal/notefile/testdata`). F2 SQLite port of every package
  ([porting rules](sqlite-port.md)).
- **F1 still open:** the full browser file-open path with folder context, the F11 corpus check, fixtures for the
  read-only path (over 4 MiB, over 200,000 nodes, not UTF-8) and merged cells spanning rows. The F6 browser
  clipboard reader parses Markdown content and shares document fixtures with the Go file reader.
- **F2 still open:** the 100,000-note scale run and Hindi query fixtures on SQLite, re-measuring meaning-search p95
  against [decision 0006](decisions/0006-pgvector-halfvec.md); merging the three copies of the project-tree SQL
  (search, projects, sharing) into one helper; porting the Python smoke scripts off PostgreSQL.
- **Done: F3**, notes as `.md` files in a chosen folder ([files contract](files-contract.md), migrations 0002–0003).
  First-account setup indexes the chosen folder. The existing editor, hierarchy, attachment, meeting and
  recovery routes write through `internal/vault`. Files are checked before replacement, and outside edits keep
  the editor draft under `.mindmax/conflicts/`. An operation journal coordinates file changes with SQLite.
  The folder can rebuild live and trashed notes, projects, attachments and meeting records. Existing installs
  keep their SQLite workspace pending F11. On a Mac-hosted loopback workspace the native bridge opens the
  folder picker. The remote Mac web view and browsers enter a path on the server. The Mac app still expects a
  running server until F9. Setup and disk saves were exercised in a disposable browser and WKWebView, with the
  folder picker response supplied by the WKWebView test harness. The system picker itself was build-checked.
- **Done: F4**, the server watches the notes folder and periodically rescans it. Files that settle are indexed
  without a write back to disk. The shared web editor and macOS web view refresh clean notes and keep unsent
  drafts beside the disk version. Outside removal preserves any open draft and stays separate from app Trash.
  Migration 0004 adds outside revisions and missing-file tracking. See [verification](evaluations/outside-folder-changes.md).
- **Done: F5**, folder-backed note history keeps distinct saves and observed outside states in app data
  SQLite (migration 0005). History follows the note ID and compares two versions. Whole-note and block
  restores write through the same Markdown journal and reject stale editors. Web and WKWebView verified.
  See the [contract](recovery-contract.md) and [verification](evaluations/folder-note-history.md).
- **Done: F6**, code fences, callouts, task markers and pipe-row tables format in the shared web/macOS editor.
  Markdown paste uses the browser reader and explicit plain paste keeps the syntax literal. Each conversion
  can be undone in one step. Verified in Chromium and WKWebView, including Hindi marked-text composition.
  See the [storyboard](design/markdown-shortcuts-storyboard.md) and [verification](evaluations/markdown-shortcuts.md).
- **Built: F7**, standalone Markdown editing in place. The Mac app opens local files in a bundled editor
  without a server. Chromium opens one browser-selected file in a separate editor. Both use the same Go
  converter via WebAssembly, preserve the original bytes of untouched Markdown and keep the draft when
  an external save conflicts. See the [storyboard](design/open-markdown-storyboard.md) and
  [verification](evaluations/open-markdown.md) for the remaining macOS qualification.
- **Next:** F8 whole-folder ZIP export.
- **Public development:** AGPL-3.0-only is the current [license decision](decisions/0013-open-source-publication.md).
  Use [CONTRIBUTING.md](../CONTRIBUTING.md) for public contributions.
- **Deploys:** every push to `main` is tested and installed on the owner's Mac (the app in `/Applications` and the
  Docker server) by the [local deploy pipeline](local-deploy.md). Push only commits whose Go and web tests pass;
  a failing commit is reported and not retried. The old PostgreSQL volumes (`mindmax_postgres-data`,
  `mindmax_attachment-data`) are unused; do not delete them without the owner's word.

## What exists now

- **Accounts and notes:** browser-based first-owner setup, sign-in/out, rich-text
  notes, slash commands, automatic revision-checked saves, conflict recovery, and
  JSON/Markdown/text note downloads. Nested notes, moves, favorites, and recent
  notes use the regular sidebar. See [getting started](getting-started.md) and
  the [notes contract](notes-contract.md).
- **Files and recovery:** private attachments, bounded upload/download, note history
  retaining up to 20 previous content versions, and reversible single-note trash.
  Trash retains files and promotes direct children to root; it is not permanent
  deletion or a backup. See [attachments](attachments-contract.md) and
  [recovery](recovery-contract.md).
- **Offline and two-device sync:** automatic browser-local drafts and an outbox,
  account/workspace scoping, exact retry after lost acknowledgements, a public-only
  offline shell, and a scoped server change feed. While the app is open, it polls
  roughly every 15 seconds; clean open notes can refresh, and conflicting edits
  remain recoverable. Browser copies are unencrypted and can be evicted; they are
  not backups. Full simultaneous collaborative editing is not implemented.
  See the [sync contract](offline-contract.md) and [verification](evaluations/device-notes.md).
- **Deployment:** a combined Go/React Docker image supports bundled or external
  PostgreSQL, with persistent database and attachment storage. Default local host
  and container port is **9766**. A native Go binary can be built; a complete
  Linux/systemd installer and tested production backup/restore remain planned.
  See [Docker](docker.md) and [development](development.md).

The most recent recorded verification for the integrated two-way slice includes
103 web tests, a web production build, Go race tests and vet, disposable PostgreSQL
migration/concurrency checks, browser storage rollback tests, and isolated two-origin
browser checks for live updates, simultaneous conflicts, and a conflict followed by
remote trash. These are dated historical results, not a claim that current tests have
just been rerun, every platform is qualified, or the app is production-ready.

- **macOS meeting capture (early L1 exploration, 23 Nov 2026):** `apps/macos` records
  microphone audio into 60 s durable chunks, recovers interrupted recordings, and runs
  on-device Apple Speech transcription and `SystemLanguageModel` minutes (summary, actions,
  conclusions) whose claims must cite real transcript segments. Local only, no sync or
  account sign-in. Core unit tests pass and the bundled app launches; real-microphone
  capture, transcription and minutes were **not** exercised end to end, and Hindi/Hinglish
  quality is unmeasured. A FastRouter provider (see [contract](meeting-ai-contract.md)) is
  also built and unit-tested against a fake server; no live FastRouter call has been made.
  The macOS app also hosts the web app in a web view for sign-in, notes,
  attachments, recovery and server meetings; offline shell and Hindi input there are unverified.
  Meetings are a `/meeting` block inside notes whose minutes become a child note of tables (see the contract); the Mac app exposes a native recording/processing bridge to that block. A native sidebar/editor shell is not built. See [parity ledger](parity.md). This does not complete P4 or P0.3. See
  [macOS design note](design/macos-meetings.md).

- **Meetings inside notes, web (23 Nov 2026):** there is no Meetings area. `/meeting` in a note inserts a
  `meetingBlock` (record, upload, status, link to minutes); the minutes become a child note made of tables.
  `internal/meetings` (migrations 0010-0011) holds encrypted workspace AI settings (`MINDMAX_SECRET_KEY`, two
  consents, both off), chunked upload, a durable job queue, slicing/transcription/minutes per the
  [contract](meeting-ai-contract.md), and `POST /api/v1/meetings/{id}/results` for results produced by the Mac app.
  Notes gained tables and `meetingBlock` as **schema version 2** (4 MiB, 200,000 nodes; see the
  [notes contract](notes-contract.md)). Needs `ffmpeg` on the server (the Docker image now includes it; see [Docker](docker.md)).
  Verified against a fake provider only: no live FastRouter call, no speech-quality claim, native bridge only against a fake.
  The [storyboard](design/meetings-storyboard.md) is **awaiting review**. Not built: speaker labels, audio playback,
  deleting a meeting, table row/column menus, map-reduce for long transcripts. See [verification](evaluations/web-meetings.md)
  and the [parity ledger](parity.md).

- **Phase 2 status (26 November 2026).** Built and tested against real PostgreSQL, each still **unchecked** in the
  backlog until its qualification gate passes:
  - **Import** (P2.5 Markdown, P2.6 Notion Markdown & CSV with databases as tables, a zip inside a zip, source-ID map,
    duplicate findings) and **restore** of a Mindmax complete archive, all through Settings → Import
    ([import contract](import-contract.md)).
  - **Export** (P2.7): a Markdown zip that re-imports, and a complete JSON archive with note history, meetings and files,
    both checksummed ([export contract](export-contract.md)).
  - **Git sync** (P2.8): one-way HTTPS-token export to a branch and folder, commit on change, never forced, divergence
    refused ([contract](gitsync-contract.md), [decision 0005](decisions/0005-git-sync-uses-git-binary.md)). The image installs `git`.
  - **People and read-only sharing** (P2.4): the administrator adds people with one-time passwords; notes are shared
    with a person or a secret link, optionally with sub-notes, and revoked at once ([contract](sharing-contract.md)).
  - **Tasks** (P2.9): a derived Tasks view, owner/due on task items (schema version 3), meeting action items as tasks,
    offline toggle/edit/add ([contract](tasks-contract.md)).
  - **Decisions view** (D5 stage 2, 4 December 2026): a read-only derived log of `decision` blocks and meeting conclusions
    (`GET /api/v1/decisions`, [contract](decisions-contract.md)); unchecked until real use.
  Storyboards for Tasks, export, Git sync and sharing are **awaiting review**. Open Phase 2 gates: real-browser
  multi-profile and offline sessions (P2.1–P2.3, Checkpoint 2), 100,000-note measurements, an old-client compatibility
  fixture, a real Notion export, a hosted Git repository, and the Mac app passes. Permanent deletion and purge
  tombstones are the separate recovery follow-up R1.1 (needs reviewed mockups first).

- **Phase 3 status (26 November 2026).** Built and tested, all **unchecked** pending real-model evaluation and scale
  measurements: keyword search (P3.2), AI permissions and monthly budgets (P3.1), the semantic index (P3.3), on-request
  meaning search merged with keyword results (P3.4) and Ask AI with citations (P3.5). See the
  [search](search-contract.md), [AI settings](ai-settings-contract.md), [semantic index](semantic-index-contract.md),
  [hybrid search](hybrid-search-contract.md) and [Ask AI](ask-contract.md) contracts.
  The [scale run](evaluations/search-app-scale.md) (100k notes, 2 CPU / 4 GiB) puts keyword search p95 at 81–89 ms.
  Meaning retrieval p95 dropped from 3.2 s to 371 ms after moving vectors to pgvector `halfvec`
  ([decision 0006](decisions/0006-pgvector-halfvec.md), migration 0022). **Deploying 0022 needs a database admin to run
  `CREATE EXTENSION vector` once** (`docs/docker.md`). The run also found that the migration runner's deadline blocked
  large upgrades; that is fixed. The Mac's direct FastRouter path now reserves against budgets.
  A [browser pass](evaluations/phase3-browser-pass.md) with a fake model covered the AI settings, meaning search
  and Ask AI.

- **Phase 4 status (26 November 2026).** Built and tested, all **unchecked** until a real recording is tried with
  live providers (task V1) and evaluated:
  - meeting audio retention and deletion (P4.8);
  - always-visible **New meeting** / **Add meeting** buttons (M1);
  - `openai/gpt-transcribe` as the default model (OpenAI retires `gpt-4o-transcribe` and its diarize model on
    26 Feb 2027);
  - Sarvam batch transcription with speaker labels (P4.3);
  - transcript and speaker correction with stale-minutes marking (P4.4);
  - windowed minutes for long meetings (P4.5).

  See the [meeting AI contract](meeting-ai-contract.md) sections for each. Gaps for the Mac app's own processing
  (speakers, long meetings, local audio retention) are in [parity](parity.md). Migrations 0023–0025 were deployed
  on 26 November 2026.
- **Since the Phase 4 deploy (26 November 2026, not deployed; migrations 0026–0027 pending).**
  - Minutes v2: review reasons on action items, the meeting date for relative deadlines, and conditional or rejected
    conclusions (P4.6, P4.7).
  - Agents: bounded server-side runs that only propose; review, apply and undo; the Agent area (P5.1–P5.3, P5.7;
    [agents contract](agents-contract.md), [decision 0007](decisions/0007-agent-proposals.md)).
  - `mindmaxctl` backup, verify and restore, plus the `migrate -check` preflight (P6.3,
    [operations](operations.md)); the 320 px pass (P6.4).
  - Personal projects (P7.1, [projects contract](projects-contract.md)): sidebar selector, Settings → Projects,
    and new notes and meetings starting in the selected project.

  All of these stay unchecked until their qualification gates pass.
- **27 November 2026 (deployed 27 November: migrations 26–32, everything below).**
  - Projects: meetings in projects (P7.3), project-scoped search and Ask AI plus read-only project grants (P7.4),
    projects offline with queued changes (P7.5), project archives and imports into a project (P7.6), 320 px pass and
    an in-page accessibility check (P7.7). See the [projects contract](projects-contract.md).
  - Two import bugs fixed: complete archives and Notion exports could not be uploaded through the API.
  - Operations: native Linux service via `mindmaxctl linux` ([linux.md](linux.md), P6.2); `mindmax reset-password`
    for a locked-out administrator; not open source, kept private ([decision 0008](decisions/0008-open-source-license.md),
    P6.5 set aside); a soak tool (`scripts/soak`) for P6.4.
  - Mac app parity: windowed minutes for long meetings, local audio following retention and delete, and a Sarvam
    engine with speaker labels ([parity](parity.md)).
  - AI providers: the Claude API (Anthropic Console key) for minutes, Ask AI and agents (P5.5, migration 0030);
    AI settings shows why ChatGPT, Claude and Cursor plan sign-ins are not offered (P5.4–P5.6,
    [provider eligibility](evaluations/provider-eligibility.md#mindmax-status-27-november-2026)).
  - Mac app (L1): system audio for calls; the web app works offline inside the app
    ([evaluation](evaluations/macos-webview-offline.md)); the editor stays the web editor in a web view
    ([decision 0009](decisions/0009-mac-editor-in-web-view.md)). L1 stays open on Hindi input, VoiceOver and memory.
  - Team editing, stage 1 (L3): a person share can allow editing, with revision-checked saves and the owner's
    "Last edited by" ([sharing contract](sharing-contract.md#edit-shares-l3-stage-1),
    [decision 0010](decisions/0010-team-editing-protocol.md), migration 0031). Simultaneous editing is stage 2.
  - Search inside files, stage 1 (L5): text of attached files is extracted on the server (pdftotext and tesseract in
    the Docker image) and found by keyword search ([search contract](search-contract.md#text-inside-files-l5-stage-1),
    migration 0032). Lightweight databases (L4) are a proposal awaiting review
    ([decision 0011](decisions/0011-lightweight-databases.md)).
  - UI refresh: an [AFFiNE and Notion pattern study](design/affine-reference-study.md), an audit of the running
    app and a ranked [storyboard](design/ui-refresh-storyboard.md) with a [mockup](design/ui-refresh.html)
    (⌘K palette, quiet note header, Home, sidebar, daily journal, shortcuts, icons, appearance) were
    **approved on 27 November 2026** and all fourteen proposals are built (web, plus the Mac window and menus);
    the storyboard's build status table lists each with what was not verified. Server changes: migration 0033
    (note icons), navigation `hasChildren`, `icon` and `/backlinks`, and `GET /api/v1/meetings`. Also fixed:
    links failed to save (TipTap's link `title`), and a tab blocked by the device-writer lock now takes over
    when the other tab closes (A18).
  - Progress is tracked in `tasks/progress-status.json` (`go run ./scripts/progress`), shown on the progress
    dashboard artifact.

- **29 November 2026 (not deployed; migration 0034 pending).** Permanent deletion (R1.1): Delete forever and
  Empty trash in Trash remove notes with their versions, files, meetings and shares; bytes are unlinked after
  commit and `serve` now runs `files-gc` daily. Devices learn through a `trash` event with `purged: true`; purge
  markers expire after 90 days with a floor cursor (`410 expired`), closing the P2.3 tombstone item. See the
  [contract](recovery-contract.md#permanent-deletion-r11) and [evidence](evaluations/permanent-deletion.md).

- **30 November 2026 (not deployed).** Fixes from review: meetings failed with "Unknown time zone" on the Docker
  image (Alpine has no zone database), so the binary now embeds Go's `time/tzdata`; sidebar ⋯ → Move to Trash
  confirms for that row's note without opening it (opening first raced the device save and silently did nothing);
  the Move to trash confirmation is compact with one row of buttons; a Projects section with "New project" shows
  even before any project exists.

- **30 November 2026, later (review).** Drag a top-level note in the sidebar onto a project section (or Other
  notes) to move it there, with the same who-can-read confirmation and an Undo toast; the Move dialog is compact
  (path line, borderless rows) and never offers the note itself as a destination; recording is a one-line bar
  (red dot, small timer, Pause, Stop) on both the browser recorder and the Mac app's; selected text has an
  explicit highlight. Cmd+A selected the whole note in Chromium, a plain WKWebView and a harness with the Mac
  app's SwiftUI structure (with and without a meeting block); the owner's failing case is not yet reproduced.

- **30 November 2026, Mac processing.** A Mac recording can be processed by this server's provider (the key in
  AI settings): the Mac exports one .m4a, the page uploads it and the server transcribes and writes minutes. An
  Apple transcript-only engine covers Macs where Apple Intelligence is not ready. The meeting block is compact
  (header with status chip and ⋯ menu, one-row controls). Not yet run end to end in the real Mac app.

- **30 November 2026, projects.** Projects can be reordered (migration 0036) and nested up to 6 levels (migration
  0037): sharing, project search and archiving cover a project's branch; deleting a parent asks what happens to
  its sub-projects. Home shows project cards; each project has a page with sub-projects, open tasks, recent
  meetings and notes; Favorites is always shown and accepts dropped notes. See the projects contract.

## What is not implemented yet

Meeting speaker labels and quality qualification, real-model evaluation of search and answers and of agents, and Projects beyond P7.1 (sharing, scoped search, offline structure, archives) are roadmap work. Evaluation prototypes and
research are not application features. Consumer Claude, Codex/ChatGPT, and Cursor
subscriptions must use supported provider-approved integration routes; API-key
support alone is not subscription support. Never scrape consumer tokens or claim a
provider connection works without its required eligibility and verification.

## Implementation order

0. **Local-first files (F1–F11), immediate next (7 December 2026).** First settle the Markdown file format and the
   sub-note layout (F1). Then move to SQLite (F2), keep notes as files (F3) and pick up outside changes (F4). After
   that: version history (F5), zip export of the folder (F8), the local app and server variant (F9), hiding
   multi-person features (F10) and moving existing installs (F11). Markdown as you type (F6) and opening any `.md`
   file on the Mac (F7) can start after F1. The items below predate this change, and their multi-person and sync
   parts are set aside.
1. **Complete sync and recovery (P2.2–P2.3).** Implemented 23 November 2026: lossless
   change-feed compaction (`mindmax sync-compact`, plus a background run), a `410
   resync-required` response, and a client resync that preserves unsent work; see
   [decision 0004](decisions/0004-sync-feed-retention.md) and the
   [verification](evaluations/device-notes.md). Still open: permanent-deletion tombstones
   with an expiring floor, an old-client fixture, two-origin and account-change tests,
   and measurements at scale. Migration 0009 still takes a write-conflicting lock and uses
   temporary storage; its upgrade time and disk needs at 100,000 notes are unmeasured.
2. **Sharing and portability (P2.4–P2.7).** Add authorized read-only sharing;
   import Markdown folders and Notion exports with hierarchy, links, attachments,
   interruption recovery, and conversion reports; export portable and native
   archives. Follow the detailed dependency and acceptance criteria in the backlog.
   P2.5 status (23 November 2026): the Markdown converter, archive reader, tree planner,
   import manifest (migration 0012), a resumable, roll-back-able job runner and the HTTP API
   (`/api/v1/imports`) are built and tested ([contract](import-contract.md)); a conversion-report note is written for each import; the web UI is built in Settings → Import ([storyboard](design/import-storyboard.md), approved). Not built: `#note=` link
   navigation, other entry points, fixtures and a scripted end-to-end check; the Mac file picker is unverified.
   P2.8 (requested 23 November 2026) adds periodic one-way export of notes as Markdown or
   HTML plus files to a Git repository the user connects; it builds on the export in P2.7.
3. **AI settings and efficient search (P3).** Separate provider capabilities,
   permissions, credentials, and budgets. Implement authorized keyword search
   first, then incremental semantic indexing, bounded hybrid retrieval, and cited
   answers. Avoid re-embedding unchanged content. Benchmark the complete app and
   real multilingual relevance before selecting production defaults. The synthetic
   search experiment observed a 3.62 GiB database-container peak, above the
   proposed 3.2 GiB application target; it does not establish real relevance or
   full-app capacity. See [search evaluation](evaluations/search-full-scale.md).
4. **Native meeting workflow (P4).** Capture microphone audio or upload recordings,
   then produce an original-language, timestamped multi-speaker transcript and
   separate summary, action items, and conclusions. Optimize first for English,
   Hindi, and Hinglish/code-switching. Output defaults to English with a language
   selector; support speaker correction and evidence references. Evaluate with
   consented real group discussions and bilingual review before quality claims.
   See [meeting quality](meeting-quality.md).
5. **Agents and providers (P5).** Implement scoped tools and reviewable proposals;
   recheck permissions/revisions before any approved write. Support FastRouter,
   OpenRouter, and eligible direct/SDK routes under explicit privacy, spend, and
   capability controls. Subscription routes have separate provider eligibility
   gates. See [provider eligibility](evaluations/provider-eligibility.md).
6. **Release readiness (P6).** Complete native Linux installation, reproducible
   images, paired database/file backup and restore, upgrades, accessibility,
   resource/soak tests and documentation. Public development uses AGPL-3.0-only ([decision 0013](decisions/0013-open-source-publication.md)).
7. **Projects (P7), then native clients.** Projects group nested notes and meetings
   and later add scoped sharing/search, offline operations, and archives. macOS and
   iPhone/iPad clients follow the first post-release Projects milestone. Rich Notion
   databases, simultaneous team editing, and paid hosting remain later work.
8. **Developer and PM workflows (D1–D14), proposed 3 December 2026.** Code highlighting,
   task owner/due in the editor, action items that survive minutes regeneration, templates,
   a decision log, task filters, Mermaid, callouts, development-link labels, images in notes
   and an opt-in tracker push ([product doc](dev-pm-workflows.md)). The owner answered its
   questions on 4 December 2026 and set aside project and task status (D9, D10); D14 waits on L5.

Search evaluation, meeting corpus preparation, provider eligibility, and design can
proceed in parallel when their dependencies and data permissions allow; do not
promote synthetic results into real-world quality or production capacity claims.
The proposed target is 25 accounts, 100,000 notes, 2 CPU cores and 4 GB RAM for
ordinary app/search work; it is a target, not an achieved benchmark. Large local
speech/generative models require separately measured hardware profiles.

## Pending verification

Meeting recording, transcription and minutes have not run against a real recording, a live
provider or the real macOS app. The user will trial recording and supply audio; the checklist
is task **V1** in [the backlog](../tasks/todo.md). Do not claim speech quality before it runs.

## Working agreements for any coding agent

- Read [AGENTS.md](../AGENTS.md), this handoff, [the complete plan](../tasks/plan.md),
  and the relevant item in [the backlog](../tasks/todo.md) before implementing.
  Check the [published issue index](github-issues/README.md) for the corresponding
  GitHub task; update existing issues when requested instead of creating duplicates.
- Review existing mockups and create/review new mockups and storyboards before UI
  implementation. Use the product's established design system and keep UI details
  meaningful to the user.
- Implement small, verifiable increments. Preserve exact pending save intents,
  scope data by the authenticated user/workspace, and never silently overwrite
  unsent work. Check the applicable contracts and add meaningful regression tests.
- Do not stage credentials, private recordings, private evaluation data, `.env`,
  backups, or generated build output. Stage new project source/document files as
  required by AGENTS.md. Do not publish private evaluation data.
- Preserve the `mindmax_data` volume (SQLite database and attachments) during Docker work. For upgrades,
  back it up with the app stopped (the deploy pipeline does this); never use volume deletion
  as routine cleanup. Check existing configuration without printing credentials.
- On this workstation use `/Users/grejo.j/.gvm/gos/go1.25.5/bin/go` directly; do not
  discover another Go installation. For a portable build use the documented
  `GO_BINARY` override and follow [development](development.md).
- The project was cleaned of local dependency/build caches after the latest tested
  build. `npm ci` or `scripts/build.sh` recreates them as needed; do not confuse
  missing generated assets with deleted source. Keep a clean Git working tree and
  preserve unrelated user changes.

## Source map

- [Full product and architecture plan](../tasks/plan.md) — scope, dependencies,
  privacy, resource goals and phase sequence.
- [Ordered backlog](../tasks/todo.md) — acceptance criteria, dependencies and open gates.
- [Implementation/evaluation status](evaluations/README.md) and individual records —
  evidence and its limits; older sections describe historical states.
- [UI designs and storyboards](design/README.md) and [two-way sync storyboard](design/two-way-sync-storyboard.md).
- [Deployment and account setup](docker.md), [getting started](getting-started.md),
  and [development/build instructions](development.md).
- [GitHub issue index](github-issues/README.md) and [issue manifest](../tasks/github-issues.json).

When a summary and the code or a more recent contract differ, inspect the code,
Git history, and verification evidence, then update the relevant documents together.
