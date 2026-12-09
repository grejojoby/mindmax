# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

Read [AGENTS.md](AGENTS.md) for the repository's working rules, then read the
[implementation handoff](docs/implementation-handoff.md), the relevant section of
the [full plan](tasks/plan.md), and the [backlog](tasks/todo.md) before planning or
implementing. The handoff covers completed work, current limitations, the next
steps, privacy/deployment constraints, and links to the authoritative contracts.

Keep this file concise. Update the handoff and relevant plans/evidence when project
behavior or priorities change, rather than maintaining competing roadmaps here.

## Rules that are easy to miss

- Use the Go binary at `/Users/grejo.j/.gvm/gos/go1.25.5/bin/go` directly (`GO_BINARY` overrides it in `scripts/build.sh` on other machines).
- UI work needs a reviewed mockup/storyboard under `docs/design/` first. Mockups precede implementation.
- Stage every new project file. Never stage `.env`, `backups/`, recordings, private evaluation data, or `dist/` output.
- Quality and resource numbers in the plan are proposed targets, not measurements. Do not turn synthetic results into quality claims.
- Backlog items stay unchecked until their qualification gates pass, even when implemented. Record evidence in `docs/evaluations/`.
- Phase order matters: Projects (P7) precede native Apple clients (L1/L2). Meetings are P4 and depend on P2.1, P1.5, P3.1 and P0.3.

- **Parity:** every feature goes into both the web app and the native app. Flag anything one side cannot support while implementing, and record it in `docs/parity.md` (see AGENTS.md).

## Commands

```sh
scripts/build.sh                      # npm ci + web build + offline shell + dist/mindmax
GO=/Users/grejo.j/.gvm/gos/go1.25.5/bin/go
$GO test -race ./...                  # all Go tests
$GO test -race ./internal/notes -run TestName   # one Go test
$GO vet ./...
npm --prefix web test                 # node --test tests/*.test.mjs
node --test web/tests/notes-save.test.mjs       # one web test file
npm --prefix web run typecheck
npm --prefix web run dev              # Vite on 127.0.0.1:5173, proxies API to :9766
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest scripts.test_smoke -v
python3 scripts/smoke.py              # also auth_/notes_/navigation_/attachments_/recovery_smoke.py
dist/mindmax migrate && dist/mindmax serve      # SQLite at $MINDMAX_DATA_DIR/mindmax.db (default ./data)
go run ./scripts/deploy status                  # local deploy pipeline: every push to main installs the Mac app + Docker server
dist/mindmax migrate -check                     # preflight: exit 3 when migrations are pending
go build -o mindmaxctl ./cmd/mindmaxctl        # backup / verify / restore -yes for the Compose deployment (docs/operations.md)
MINDMAX_OPS_SMOKE=1 $GO test ./cmd/mindmaxctl   # opt-in backup/restore smoke (Docker)
MINDMAX_LINUX_SMOKE=1 $GO test ./cmd/mindmaxctl -run LinuxSmoke   # native Linux install in a Debian container (docs/linux.md)

# macOS app (apps/macos, SwiftPM, Xcode 27 toolchain)
swift test --package-path apps/macos            # core tests
apps/macos/build-app.sh                         # Mindmax.app, ad-hoc signed (mic permission needs the bundle)
```

- The smoke scripts need Docker and the pinned `pgvector/pgvector:0.8.1-pg17-bookworm` image already pulled (`--pull=never`); they create and remove a labelled disposable database.
- Integration tests open their own temporary SQLite database (`database.OpenTest`); no Docker or database URL is needed. The Python smoke scripts above still target the old PostgreSQL deployment until they are ported.
- Default address is `127.0.0.1:9766`. For another origin set `MINDMAX_PUBLIC_URL`; non-loopback origins require HTTPS. Service-worker/offline checks must use the built Go server, not Vite.
- `cmd/mindmax` subcommands: `serve`, `migrate`, `files-gc`, `healthcheck`. Migrations never run on serve.

## Architecture

One Go binary (`cmd/mindmax`) embeds the React build (`web/embed.go`, `web/dist`) and serves a JSON API under `/api/v1`. `internal/app` is the HTTP shell (asset serving, `/healthz` vs `/readyz`, security headers, JSON 404/405 for API paths). Feature packages each own a contract and expose an `http.Handler`: `identity` (sessions, owner bootstrap), `notes` (documents, revision-checked saves, history, trash), `navigation` (nested tree, favorites, recents), `attachments` (private files on disk under `MINDMAX_DATA_DIR`, metadata in PostgreSQL), `recovery`, and `syncfeed` (scoped, ordered change feed for two-device sync). `internal/database` owns the pgx pool (max 4) and the migration runner.

Cross-cutting invariants spanning many files:

- **Scope:** every row is scoped by authenticated user and workspace. Cross-account access is tested in each package's `integration_test.go`.
- **Idempotent saves:** notes use expected-revision checks plus bounded retry receipts, so a lost acknowledgement can be replayed exactly. Preserve pending intents; never silently overwrite unsent work.
- **Migrations:** `db/sqlite/*.sql` are append-only, checksum-ledgered, and fail closed on drift or an unknown newer version. Never edit an applied file; add the next number. `db/migrations/` (PostgreSQL) is frozen and kept only for F11. Porting rules: `docs/sqlite-port.md`.
- **Offline (web):** `web/src/offline/` holds the IndexedDB device store, single-writer outbox, pull/sync against the change feed, and the public-only service-worker shell generated by `web/scripts/build-offline.mjs`. The worker never caches authenticated responses.
- Contracts live in `docs/*-contract.md` (notes, attachments, navigation, recovery, offline); update them together with behavior changes.

`prototypes/` and `evals/` are disposable experiments and evaluation tooling (editor, search benchmark, sync comparison, provider probe, meeting-corpus validator), not application code. Audio and private corpora stay outside Git.

`apps/macos` is an early local-only exploration of L1: `MindmaxCore` (chunked recorder, manifest store with crash recovery, evidence-validated transcript/minutes pipeline) plus the SwiftUI `MindmaxMac` app with on-device Apple Speech and `SystemLanguageModel` adapters and a FastRouter provider (`openai/gpt-4o-transcribe` with auto language detection, estimated timing; key in Keychain; per-send consent). Shared behavior: `docs/meeting-ai-contract.md`. The app is the server's web app hosted in a `WKWebView` (confined to the configured origin; this is how the editor and all web features reach macOS), plus a `mindmaxNative` JS bridge (`NativeBridge.swift`) that lets the web `/meeting` block use the Mac's recorder, on-device Apple Speech/minutes or direct FastRouter. Meetings live inside notes; there is no Meetings section on either platform. The bridge never talks to the server itself (no meetings API yet), never uses Private Cloud Compute, and its Hindi/Hinglish quality is unmeasured. Design: `docs/design/macos-meetings.md`.

Server-side meetings, AI search, provider settings and agents are not implemented. Their specs are in `docs/meeting-quality.md` and `tasks/plan.md`; the plan shortlists Sarvam Saaras as an opt-in speech candidate and requires English/Hindi/Hinglish evaluation before quality claims.
