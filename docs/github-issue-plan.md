# GitHub issue publication plan

11 November 2026 · Published and verified: 117 canonical task issues in [grejojoby/mindmax](https://github.com/grejojoby/mindmax/issues).

The complete issue manifest is `tasks/github-issues.json`, now marked published with verified GitHub issue links. The [published index](github-issues/README.md) and [publication receipt](github-issues/publication.json) map every stable task ID to its canonical issue. It contains 117 records: 3 design tasks, all 43 P0–P6 implementation tasks, 8 phase acceptance checkpoints (including post-release Projects), and 63 actionable future-release implementation tasks. Nothing in this manifest marks application implementation complete.

## Scope and sequence

Produce the UI mockups and storyboard, then review responsive layouts and failure states before application coding. `D0.1` → `D0.2` → `D0.3` captures that sequence. This reflects the user's requested order and does not add a new mandatory permission or approval workflow. The disposable editor prototype (`P0.1`) and application skeleton (`P1.1`) depend on that design review. Dataset assembly and other non-UI research can proceed independently where their dependency graph allows it.

`P0` through `P6` retain the first-release tasks from `tasks/todo.md`. `CP0` through `CP7` are phase evidence/acceptance reviews, not duplicate implementation tasks. Each checkpoint depends on its phase's implementation tasks. Do not close a checkpoint merely because its issues were opened or code was merged: link verification evidence and reconcile failed targets first.

Publish all future-release issues as well as v1 issues. Projects are the first post-release scope, before native Apple clients; `L1.1` depends on the Projects milestone `CP7`, and iPhone/iPad architecture work follows the macOS release. The `future` scope records planning work without pulling it into the first release:

- `P7.1`–`P7.7` plus `CP7`: project lifecycle/navigation, nested notes/moves/cycle prevention, project meetings and multilingual outputs, scoped sharing/search/AI, offline migration/sync, project archives, responsive journeys, and milestone verification. Read-only project grants have explicit inherited content/file scope; team membership and co-editing remain in L3.
- `L1.1`–`L1.8`: macOS editor decision, native shell/credentials, durable offline sync, microphone/system-audio capture, local search, optional on-device speech evaluation, and packaging.
- `L2.1`–`L2.9`: iPhone/iPad editor fidelity, native navigation, durable offline changes, share extensions, platform recording, local search, optional mobile speech evaluation, Hindi UI localization, and mobile release.
- `L3.1`–`L3.7`: collaboration protocol/migration, teams, richer permissions, simultaneous editing, comments, teamspaces, and collaborative audit/recovery.
- `L4.1`–`L4.7`: typed lightweight collections, row editing/import, saved table/board views, relations, bounded formulas, incremental rollups, and calendar/chart views.
- `L5.1`–`L5.10`: PDF/Word extraction, OCR, document citations, connector permission contract, candidate Google Drive and live Notion connectors, sync budgets/revocation, browser-assisted audio capture evaluation, live captions evaluation, and a bounded mail/calendar product discovery task.
- `L6.1`–`L6.15`: hosted provider eligibility, tenant operations, quotas, object storage, worker separation, replicas/pooling, billing, managed backups, abuse controls, support/incidents, SSO, SCIM, scheduled reviewable agent proposals, vector-service evaluation, and hosted release acceptance.

Google Drive and live Notion are concrete connector candidates, not previously confirmed provider choices. `L5.4` requires selecting the first sources and checking their official API/approval contracts before those adapters start. The deferred mail/calendar idea is intentionally a scope-definition task: the plan does not authorize a whole replacement mail/calendar product or external writes. Optional local speech, live captions, system/browser audio capture, and specialized vector infrastructure require measured capability decisions rather than assumed support.

## Manifest contract

Each issue has `id`, `title`, `body`, `phase`, `scope`, and `dependencies`. CP5 also has `conditional_dependencies`: subscription routes are release requirements only when advertised as supported. Unavailable routes remain open and visibly unavailable; they do not prevent the other first-release capabilities from shipping. Bodies contain real Markdown newlines, unchecked acceptance and verification items, dependency IDs, proposed code areas, and source-document paths. The JSON file escapes newlines in its stored representation; decoding JSON produces actual newlines for the GitHub body.

IDs remain stable when a title/body is refined. Every body starts with the unique marker `<!-- mindmax-task:ID -->`. Never reuse an ID for a different task. Split a large issue into explicit child IDs or new stable IDs with documented dependencies instead of silently changing its identity. The current 117 records are the publishing units; implementation can be sliced into smaller changes without duplicating tracker issues.

The connected repository is [grejojoby/mindmax](https://github.com/grejojoby/mindmax); its default branch was verified as `main`. Published bodies link source paths (`tasks/plan.md`, `tasks/todo.md`, `docs/meeting-quality.md`) to that branch and task dependencies to canonical issues. The manifest retains the original source-body templates, with published-body hashes and issue links in the receipt. Reverify repository/default-branch identity before any future publication.

## Publishing and reconciliation procedure

1. Verify the intended GitHub account, repository owner/name, remote, repository visibility, and default branch. Use the repository selected for this project.
2. Ensure this manifest and its source documents are in the repository before replacing source paths with repository links. Read existing open and closed issue bodies, including all pages, and index their exact stable markers. Reconcile every receipt entry with its direct issue API response before treating a missing list entry as absent; recently created issues can be missing from a list response.
3. For each manifest record, skip creation if its marker already exists or its durable receipt/direct issue read confirms creation. If a retry discovers more than one issue with the marker, stop that record and reconcile the duplicate explicitly; do not bulk-close unrelated work. Do not treat matching titles alone as reliable identity.
4. Create missing issues with the exact title and decoded body. Use structured tool arguments or a temporary body file so Markdown newlines and literal characters survive intact. Publish design, v1, checkpoint, and future scope; do not stop after creating six future epics or omit the Projects phase.
5. Record every successfully published ID, issue number, and URL in a publication receipt. Save that receipt under `docs/github-issues/` or alongside this guide. Preserve partial results so an interrupted publication can resume by marker without duplicate issues.
6. Once all IDs have issue numbers, link dependencies to their corresponding issues. Dependency text is the portable minimum; use the repository's supported issue dependency mechanism if available. Publish in topological order when possible, but treat the dependency graph as authoritative rather than JSON array order.
7. Re-read published issue bodies and verify all 117 unique markers, title/body content, newline rendering, source links, and dependency links. Confirm no implementation issue was marked complete by publication. Record any externally gated/unavailable connection explicitly.

Labels are optional presentation metadata. If used, map the manifest's `phase` and `scope` fields consistently after checking existing repository labels; do not assume labels exist or fail publication solely because a cosmetic label is missing.

## Non-negotiable release details

Provider subscription connections remain distinct from API-key adapters. Codex/ChatGPT deployment eligibility, Claude product-integration approval, and Cursor per-user plan/runtime support must be verified through supported routes. No shared-account subscription relay, token scraping, or API-key-only substitution satisfies those issues. Recheck current official provider documentation when implementing and releasing a route.

Multilingual meeting issues preserve original English/Hindi/Hinglish speech and speaker identity across language switches. Derived outputs default to English with Hindi/Hinglish selection. The 2–8-speaker, up-to-two-hour envelope and per-language quality/critical-owner/deadline/negation/decision/citation gates come from `docs/meeting-quality.md`. Keep consented/private evaluation audio and credentials outside Git and issue bodies.

## Local validation

Before publication, verify that the file parses as JSON; all IDs and markers are unique; every dependency resolves; the dependency graph is acyclic; all P0–P6 task IDs and eight checkpoints from `tasks/todo.md` exist; Projects P7 and each L1–L6 area contains actionable acceptance/verification tasks; and body strings contain actual decoded newlines. The verified publication receipt is the evidence that GitHub issue creation succeeded. Final verification used the complete paginated marker inventory plus direct reads of all 117 canonical issues, and exact title/body/source/dependency comparison. All 117 remain open. One accidental duplicate (#40) was closed as not planned and had only its stable marker removed; canonical P5.1 is #41. This correction is recorded separately in the receipt and does not imply implementation completion.
