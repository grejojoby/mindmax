# Run the application

17 November 2026 · Application foundation, accounts, notes and automatic device storage

Mindmax builds one Go binary with the React interface embedded. The landing page
supports first-account setup, sign-in and sign-out. Authenticated notes support
rich text, revision-checked server saves, nested navigation, favorites, recent
visits, private attachments and history/trash recovery. The revised offline direction adds automatic scoped device saving and a public
offline shell; reconnect verifies the matching live account before automatic
retry of durable pending edits. The earlier
[editor experiment](../prototypes/server/README.md) remains separate. Full server change cursors, broader
synchronization and AI are later work. See the [notes API contract](notes-contract.md)
and [device/offline contract](offline-contract.md).

For a containerized run, follow the [Docker Compose guide](docker.md). It builds
the same combined application and offers bundled or external PostgreSQL.

## Build

Requirements: Go 1.25.5, Node 24 or later, and npm. The workstation Go path is
fixed by AGENTS.md. On another machine, set `GO_BINARY` to an explicit compatible
Go binary. The tested environment uses Node 24.16.0 and npm 11.13.0.

From the repository root:

```sh
scripts/build.sh
```

The script installs the pinned web lockfile with dependency lifecycle scripts
disabled, type-checks/builds React, generates the exact public shell worker/manifest
after Vite completes, and builds `dist/mindmax`. The web bundle and
binary are ignored by Git. The web lockfile pins package versions and integrity
hashes but omits machine-specific registry URLs; `npm ci` resolves those exact
packages through the configured registry. Project npm settings keep future lockfile
writes portable and disable install scripts. A tracked empty `web/dist/.gitkeep` lets Go packages
compile on a clean checkout; an executable compiled before the web build refuses
to serve rather than presenting a blank page. Rebuild the binary after web edits.

The database driver is pinned to [pgx v5.11.0](https://github.com/jackc/pgx/releases/tag/v5.11.0).
Web dependency versions are pinned in `web/package.json` and its lockfile. No
remote fonts, analytics or AI requests are made by the welcome screen.

## Connect a development database

Create a dedicated empty PostgreSQL database and role with permission to create
tables in its `public` schema. Supply the URL through the environment, keeping
the real value outside Git and command history. The format is
`postgresql://USER:PASSWORD@HOST:PORT/DATABASE`; percent-encode reserved characters
in the username/password. `MINDMAX_DATABASE_URL` is required.

TLS defaults to `verify-full` with system trust. The only accepted URL query
parameter is `sslmode=verify-full`, `require`, or `disable`. `require` encrypts but
does not authenticate the server certificate. Use `disable` only for a trusted
local development database. Custom CA/client certificates, sockets and connection
service files are not supported by this initial configuration contract. Nonempty
`PG*` variables are rejected so ambient libpq settings cannot redirect the
connection. The app does not load `.env` or password files.

Once the environment is configured:

```sh
dist/mindmax migrate
dist/mindmax serve
```

Open `http://127.0.0.1:9766`. The default is loopback; `MINDMAX_LISTEN_ADDR` or
`serve -listen IP:PORT` can explicitly change it. The listener accepts literal
IPv4/IPv6 addresses and ports 1–65535. Follow [getting started](getting-started.md)
to create the installation owner and workspace. Set `MINDMAX_PUBLIC_URL` to the
exact browser origin when using another port or domain; non-loopback origins
require HTTPS. Production deployment, TLS termination and installers remain
separate release work.

Attachment bytes are stored under `MINDMAX_DATA_DIR` (default `./data`), separate
from PostgreSQL and public assets. The directory must be writable by the app;
serving fails if storage cannot be initialized. Use one app replica with local
storage. Migration needs only the database. Run `dist/mindmax files-gc` for
explicit cleanup of eligible temporary and orphan files older than 24 hours;
referenced files are retained. Stop writes and back up both PostgreSQL and the
data directory together; restore both from the same point. A database dump
alone does not contain attachment bytes.

Migrations never run automatically when serving. An advisory lock serializes
explicit migration commands; SQL changes and checksum records commit together.
A repeated command is idempotent. Missing versions, changed checksums and a
newer unknown version fail closed. There is no destructive down/repair command.
Do not edit an applied SQL file; add a subsequent migration.

The pool allows at most four connections, with no minimum. Readiness reads the
expected migration ledger, not every physical schema invariant. The HTTP check
has a one-second deadline. Migration commands have a 30-second database deadline
and a two-minute outer command deadline. SIGINT/SIGTERM allow ten seconds for HTTP
shutdown before forcing close.

## HTTP contract

| Request | Response |
| --- | --- |
| `GET /healthz` | 200 `{"status":"ok"}` while the HTTP process can respond; independent of PostgreSQL |
| `GET /readyz` | 200 `{"status":"ready"}` only with a current migration ledger; otherwise 503 `{"status":"unavailable"}` |
| `GET /` | Built welcome shell |
| `GET /api/v1/session` | Setup status and the authenticated account/workspace, or null identities |
| `POST /api/v1/setup` | One-time owner creation from name, email, password and workspaceName; signs in on success |
| `POST /api/v1/login` | Local email/password sign-in |
| `POST /api/v1/logout` | Revoke the current session and clear its cookie |
| `GET /assets/...` | Exact bundled browser asset; no directory listing or source maps |
| `GET /sw.js` | Build-specific public shell worker, served with `Cache-Control: no-store` |
| Unknown `/api/...` or missing asset | 404 JSON error, never a successful HTML fallback |
| Non-GET/HEAD method outside the auth API | 405 JSON error with `Allow: GET, HEAD` |

HEAD follows the same status/headers without a response body. HTML, operational
JSON and errors use `Cache-Control: no-store`. Responses have a restrictive
same-origin content security policy, `nosniff` and `no-referrer`; no cross-origin
API access is enabled. Database details and URLs are not returned or printed by
the command. A ready server is not a claim that notes or AI features are ready.

## Device notes and shell updates

Use the built Go server on a secure origin (HTTPS or loopback) for service-worker
checks; Vite development serving is not evidence for the shipped offline shell.
The revised flow initializes device notes automatically for authenticated users
and resumes the last unlocked profile after network failure. Automatic reconnect
verifies the matching identity before retrying durable edits while the app is
open; closed-tab work resumes on the next open, without OS Background Sync. No device sidebar,
opt-in or routine reconnect control is required. Automatic offline reload,
multi-note retry and lost-ack replay have browser evidence. Browser storage is
unencrypted and removable;
export important work. Local saving and public shell readiness remain separate.

Device storage uses safety bounds of 200 note records, 64 MiB global estimated
serialized record bytes and 8 MiB per record. It does not evict unsent drafts.
These values do not establish browser capacity. See [P2.1 evidence](evaluations/device-notes.md)
for storage-failure, identity, retry and worker-upgrade checks and remaining gates.

Worker updates activate naturally after old clients close. Old public build caches
are intentionally retained without an automatic count bound so old open tabs keep
their lazy assets. To clean them explicitly: close all Mindmax tabs, remove only
Cache Storage entries named `mindmax-shell-*` in browser developer tools, and
reopen online. Do not clear IndexedDB or all site storage; offline notes live there.
The worker never caches authenticated responses, uploads or API destinations.

## Check the implementation

```sh
/Users/grejo.j/.gvm/gos/go1.25.5/bin/go test -race ./...
/Users/grejo.j/.gvm/gos/go1.25.5/bin/go vet ./...
npm --prefix web test
PYTHONDONTWRITEBYTECODE=1 python3 -m unittest scripts.test_smoke -v
python3 scripts/smoke.py
python3 scripts/auth_smoke.py
python3 scripts/notes_smoke.py
python3 scripts/navigation_smoke.py
python3 scripts/attachments_smoke.py
python3 scripts/recovery_smoke.py
```

For the smoke test, Python 3 and a running Docker engine are required. Set
`DOCKER_BINARY` if Docker is not `/usr/local/bin/docker`; `GO_BINARY` overrides
the Go path on other machines. The test reuses this cached evaluation image:

```text
pgvector/pgvector:0.8.1-pg17-bookworm@sha256:3e8b3adfd27b5707128f60956f62a793c3c9326ea8cfaf0eab7adccb5d700b21
```

Pull that exact image before the first run if needed. The test uses `--pull=never`,
starts a uniquely labelled database with a loopback-only port and random temporary
password, and checks the real binary. It exercises transactional failure,
concurrent/repeated migration, ledger drift/gaps/newer versions, unmigrated
readiness, built assets, database interruption/reconnection and graceful shutdown.
It removes only its labelled container and attached anonymous volume, including
when startup fails. It neither reads nor mutates an existing database and makes
no AI call. Its database limits are test bounds, not application capacity evidence.

The attachment integration test uses `MINDMAX_ATTACHMENTS_TEST_DATABASE_URL`;
use a separate disposable database with an empty public schema.

The lower-level integration test accepts `MINDMAX_TEST_DATABASE_URL`; use it only
for an isolated disposable database with no other users. It refuses a nonempty
public schema, creates its known application tables, and cleans them up. Prefer the smoke script
which provisions that disposable database automatically.

For web development after the first build, `npm --prefix web run dev` starts Vite
on loopback and proxies readiness and the API to the Go server on port 9766.
Set `MINDMAX_PUBLIC_URL=http://127.0.0.1:5173` for the Go process and open that exact
Vite origin; keep Vite's port fixed or update the configured origin if it changes.
For browser verification of shipped assets, use the built Go server instead.

See [the sequencing decision](decisions/0002-foundation-sequencing.md) for why this
slice can proceed while Phase 0 remains unqualified, and [current evidence](evaluations/README.md)
for the remaining language, recovery, privacy-provider and resource gates.

## Meetings

Meeting audio chunks are stored under `MINDMAX_DATA_DIR/meetings` and must be backed up
with the database and attachments. To save a provider API key in AI settings, set
`MINDMAX_SECRET_KEY` to 32 random bytes encoded as base64 (`openssl rand -base64 32`)
and keep it with your backups: without it a saved key cannot be decrypted and must be
entered again. Transcription needs `ffmpeg` on the server's `PATH` (not present in the
`FROM scratch` Docker image). Without it audio is still saved and AI settings says so.
Integration tests use `MINDMAX_MEETINGS_TEST_DATABASE_URL` (empty, disposable database).
