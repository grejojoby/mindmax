# Local editor experiment server

This command supports P0.1, a disposable offline-editor experiment. It is not the self-hosted application. Use synthetic test content. It binds only to 127.0.0.1, has no accounts or production authorization, and must not be exposed through a public tunnel or reverse proxy.

## Run from the repository root

```sh
npm --prefix prototypes/editor ci
npm --prefix prototypes/editor run build
/Users/grejo.j/.gvm/gos/go1.25.5/bin/go run ./prototypes/server
```

Open http://127.0.0.1:8787. The same server serves the design gallery at /design/index.html. The path above is the Go 1.25.5 installation specified for this workstation. On another machine, use its explicitly selected Go 1.25.5 binary.

Optional flags: `-port`, `-state`, `-web-dir`, and `-design-dir`. The network address always remains loopback. Run one process per state file; use a distinct state path for a separate experiment.

Default scratch state is `data/prototype/state.json`, ignored by Git. The data directory is created with owner-only permissions, and atomic state files use mode 0600. Existing directories retain their existing permissions. There is no encryption, account boundary or production backup. Keep the whole scratch state file if you need to retain this experiment.

## API

| Request | Result |
| --- | --- |
| GET /api/health | Health and explicit prototype mode |
| GET /api/notes | `{notes: []}`, newest first |
| GET /api/notes/{UUID} | Note or 404 |
| PUT /api/notes/{UUID} | Revision-checked note save |

A note has `id`, `title`, `content` (Tiptap JSON), `revision`, and RFC3339 `updatedAt`. PUT takes `title`, `content`, `expectedRevision`, and `mutationId`. Creating a note expects revision zero.

The note and successful mutation response are persisted together. Repeating the same mutation ID and request returns the original response, even after a restart or later edit. Reusing that ID for a different intent returns 409 `mutation_id_reused`. A stale revision returns 409 `revision_conflict` with the current note; `current` is null if the state file no longer contains that note. The client must preserve its work in either case.

Notes and mutation history share a bounded 32 MiB file; there is no mutation-history eviction. Requests are limited to 256 KiB, titles to 300 Unicode code points, and the experiment to 100 notes. Storage/limit failures return 507 without claiming a successful save. If a failure occurs after atomic replacement but before directory sync, the outcome is uncertain: retry the same request, which re-persists before acknowledging. Do not invent a new mutation ID on an uncertain response.

The server checks the loopback Host header and exact same-origin HTTP requests when an Origin header is present. Browser API responses are not cacheable. Input is bounded JSON with the supported StarterKit node grammar, permitted link protocols, and depth/node limits. The client also checks incoming documents with the actual editor schema before importing them. Versioned production document-schema evolution belongs to P1.3. The editor renders through Tiptap rather than inserting submitted HTML.

## Verify

```sh
GOCACHE=/private/tmp/mindmax-go-cache /Users/grejo.j/.gvm/gos/go1.25.5/bin/go test -race ./prototypes/server
GOCACHE=/private/tmp/mindmax-go-cache /Users/grejo.j/.gvm/gos/go1.25.5/bin/go vet ./prototypes/server
npm --prefix prototypes/editor test
npm --prefix prototypes/editor run build
```

API tests cover restart-safe replay, stale-device conflicts, mutation-ID reuse, competing writes, failed storage, malformed/oversized requests, corrupt-state rejection, loopback/origin checks, and private response headers. They do not establish power-loss recovery, production security, large-scale performance, or multiple server processes sharing this file.

The product plan remains Go + PostgreSQL with authenticated accounts. This file-backed experiment isolates sync semantics before building that storage and identity layer. CRDT comparison, Hindi input method testing, offline app-shell caching, multi-tab behavior and the full P0.1 evaluation remain pending.
