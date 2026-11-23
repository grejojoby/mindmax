# Mindmax implementation handoff

Updated 23 November 2026 · Snapshot of repository state at `6446365`

<!-- Maintainers and coding agents: update this summary when behavior or priorities
change. Keep completed work, pending qualification, and future work distinct.
The detailed plan, backlog, contracts, and evaluation records remain authoritative. -->

This is a shared starting point for people, Claude, Codex, and other coding agents.
Read it before planning or changing the app, then follow the source documents linked
below. Verify the current Git state and code before assuming this snapshot is current.
A feature with implementation evidence is not necessarily release-qualified.

## Product direction

Mindmax is a privacy-first, self-hosted notes and meeting app for individuals and
small teams running their own server. The web app comes first. Personal nested
notes are in the first release; named projects that group nested notes and meetings
are Phase 7, the first phase after that release. Native macOS, iPhone, and iPad
clients follow Projects. The interface should be clean, responsive, keyboard-friendly,
and close to Notion in its editing experience, spacing, and typography.

Users trust their server with readable data. External AI must be explicitly enabled;
end-to-end encryption against the server is not a v1 promise. Preserve data ownership,
account boundaries, and transparent disclosure of what is sent to providers.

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
  quality is unmeasured. This does not complete P4 or P0.3. See
  [macOS design note](design/macos-meetings.md).

## What is not implemented yet

Meeting recording and multilingual transcription/summarization, AI search and
answers, provider settings, agent proposals, authenticated sharing, full workspace
imports/exports, and dedicated Projects are roadmap work. Evaluation prototypes and
research are not application features. Consumer Claude, Codex/ChatGPT, and Cursor
subscriptions must use supported provider-approved integration routes; API-key
support alone is not subscription support. Never scrape consumer tokens or claim a
provider connection works without its required eligibility and verification.

## Implementation order

1. **Complete sync and recovery (P2.2–P2.3).** Bound change-feed retention; design
   expired-cursor and long-offline resync that preserves pending drafts, recover
   stale/deleted-device state, and define permanent-deletion tombstones. Test
   two-device concurrency, reconnects, upgrades, account changes, and recovery.
   The current change feed grows without a retention bound. Migration 0009 takes a
   write-conflicting note-table lock and uses temporary storage; upgrade time and
   disk needs at 100,000 notes are unmeasured.
2. **Sharing and portability (P2.4–P2.7).** Add authorized read-only sharing;
   import Markdown folders and Notion exports with hierarchy, links, attachments,
   interruption recovery, and conversion reports; export portable and native
   archives. Follow the detailed dependency and acceptance criteria in the backlog.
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
   resource/soak tests, documentation, and the open-source license decision.
7. **Projects (P7), then native clients.** Projects group nested notes and meetings
   and later add scoped sharing/search, offline operations, and archives. macOS and
   iPhone/iPad clients follow the first post-release Projects milestone. Rich Notion
   databases, simultaneous team editing, and paid hosting remain later work.

Search evaluation, meeting corpus preparation, provider eligibility, and design can
proceed in parallel when their dependencies and data permissions allow; do not
promote synthetic results into real-world quality or production capacity claims.
The proposed target is 25 accounts, 100,000 notes, 2 CPU cores and 4 GB RAM for
ordinary app/search work; it is a target, not an achieved benchmark. Large local
speech/generative models require separately measured hardware profiles.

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
- Preserve both PostgreSQL and attachment volumes during Docker work. For upgrades,
  make a consistent paired backup with app writes stopped; never use volume deletion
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
