# Mindmax

Privacy-first, self-hosted notes and multilingual meetings. Working name: Mindmax. Product scope confirmed on 11 November 2026. Projects with nested notes and meetings are the first phase after the initial release.

**Before working on this repository:** read the [implementation handoff](docs/implementation-handoff.md), then the relevant [plan](tasks/plan.md), [backlog](tasks/todo.md), and [working rules](AGENTS.md). This applies to Claude, Codex, other coding agents, and human contributors. Claude also has a concise [project entry point](CLAUDE.md).

- [UI mockups and visual storyboard](docs/design/index.html): five screen concepts, the main journey, privacy/recovery states, and the future project flow. Open locally in a browser.
- [Design documents](docs/design/README.md): detailed behavior, responsive/accessibility specifications, and design tokens.

- [Implementation plan](tasks/plan.md): product scope, Notion research, architecture, privacy, search, meetings, provider integrations, deployment, and delivery phases.
- [Implementation backlog](tasks/todo.md): ordered work with acceptance criteria and verification.
- [Meeting quality specification](docs/meeting-quality.md): multilingual transcription, speaker attribution, summaries, actions, conclusions, and evaluation.
- [Issue manifest](tasks/github-issues.json): 117 specific tasks spanning design, the first release, Projects, and later native/hosted work.
- [GitHub repository](https://github.com/grejojoby/mindmax) and [issues](https://github.com/grejojoby/mindmax/issues).
- [Docker Compose setup](docs/docker.md): one combined web/server image, with bundled persistent PostgreSQL or an existing database.
- [Getting started](docs/getting-started.md): create the installation owner and workspace, then sign in.

The earlier [local editor experiment](prototypes/server/README.md) is a disposable P0.1 prototype for synthetic notes. The current application is the separate Go/React app described below; it is not yet a production-qualified release.

Parallel evaluation work now includes:

- [Editor recovery checks](docs/evaluations/editor-recovery.md) and the [v1 sync decision](docs/decisions/0001-offline-sync.md), supported by a runnable Yjs comparison.
- [Full-scale search measurements](docs/evaluations/search-full-scale.md): 100,000 synthetic documents / 500,000 chunks, float32/half precision, exact/HNSW retrieval and permission checks in a 2-core/4 GB database container. Half precision saved 43.16% table-plus-index storage; the 3.62 GiB observed peak exceeds the proposed 3.2 GiB application target. Real multilingual relevance and full-app resource fit remain unqualified.
- [Meeting corpus validator](evals/meetings/README.md): permissions, private file hashes, heldout splits and annotation evidence. Real consented audio and bilingual review are still required; no speech accuracy is claimed.
- [Provider connection probe](prototypes/providers/README.md) and [eligibility research](docs/evaluations/provider-eligibility.md): default-off synthetic API checks for OpenRouter, FastRouter and Anthropic, with separate subscription-integration gates. Live credentials and provider approvals remain unverified.
- [Multilingual search scorer](docs/evaluations/search-quality.md): current-source and permission checks, complete query coverage, and separate English/Hindi/Hinglish metrics. Fabricated label replay tests scoring mechanics; it does not establish model quality.

The [application foundation](docs/development.md) now builds a Go binary with an
embedded responsive React shell, explicit PostgreSQL migrations, and separate
liveness/readiness checks. Its clean-checkout build and disposable database tests
pass. The landing page now provides first-account setup, sign-in and sign-out.
The first persistent-notes workflow adds rich text and revision-checked server
saves, nested navigation, favorites, recent notes, attachments, recovery,
offline drafts, and incremental two-device sync; see [getting started](docs/getting-started.md). Meetings and
in-app AI remain later application phases.
See the [current implementation status](docs/evaluations/README.md) for
completed work and remaining gates.

See the [prototype verification record](docs/editor-prototype-verification.md) for tests, browser evidence and remaining checks. The [published issue index](docs/github-issues/README.md) links every task, including Projects as the first phase after release.

Technical choices and performance thresholds are proposed; confirmed requirements came from the interview. The repository is private while the open-source license is decided ([decision 0008](docs/decisions/0008-open-source-license.md)).

Running it: [Docker](docs/docker.md), [native Linux](docs/linux.md), [operations and upgrades](docs/operations.md), [recovering access](docs/admin-recovery.md), [supported platforms](docs/platforms.md). Security: [policy](SECURITY.md), [threat model](docs/threat-model.md). Dependencies: [licence inventory](docs/licenses.md), [AI models and providers](docs/model-notices.md).
