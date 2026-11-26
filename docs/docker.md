# Run Mindmax with Docker Compose

The application image contains the built web interface and Go server in one
container. Choose bundled PostgreSQL or an existing PostgreSQL server. A short-lived
`migrate` service uses the same application image; the app starts only after it
completes successfully. The current application needs no Redis, vector database
service, separate web server or AI worker.

This packages the current application with accounts, persistent rich notes, private attachments
and meetings (recording or uploading audio inside a note, transcript and minutes through a provider
you configure). This is not the final production release or a capacity qualification.

## Bundled PostgreSQL

Docker Engine and Docker Compose with `up --wait` support are required. Run from
the repository root:

```sh
cp .env.example .env
chmod 600 .env
```

Set `MINDMAX_POSTGRES_PASSWORD` and `MINDMAX_POSTGRES_ADMIN_PASSWORD` in `.env` to
two different values generated with `openssl rand -hex 32`. **The bundled app
password must contain only hexadecimal characters**, because Compose embeds it in
the connection URL. Keep this requirement when rotating it. `.env` is ignored by
Git and excluded from the image build context.

```sh
docker compose up --build -d --wait
docker compose ps --all
```

Open [Mindmax locally](http://127.0.0.1:9766). The example uses
`COMPOSE_FILE=compose.yaml:compose.postgres.yaml`. The default HTTP bind is
loopback; change `MINDMAX_HTTP_PORT` to use another port. An explicitly configured
`MINDMAX_BIND_ADDRESS` can expose the app to another interface when needed.
For access beyond the local machine, put a TLS reverse proxy in front of the app;
the container serves HTTP and does not provision public certificates. Set
`MINDMAX_PUBLIC_URL` to the exact HTTPS browser origin and preserve the `Host`
header at the proxy. If changing the local port, update `MINDMAX_PUBLIC_URL` too.

Choose **Create your account** on the landing page and enter your name, email,
password and workspace name. The first completed setup creates the installation
owner and closes setup. See [getting started](getting-started.md).

The database is accessible to the application on the Compose network, with no
host database port published. Its `postgres-data` named volume preserves data
across container recreation. Initial setup creates a dedicated `mindmax` database
and a role without superuser, database-creation, role-creation or replication
privileges. The separate `postgres` administrator credential is not given to the
app or migration service.

Initialization runs only when the database volume is empty. Editing passwords in
`.env` does **not** rotate existing database credentials. Rotate the corresponding
PostgreSQL role password deliberately, update the matching configuration, then
recreate the app/migration services. Preserve the existing volume during upgrades
and configuration changes.

## Existing PostgreSQL

```sh
cp .env.external.example .env.external
chmod 600 .env.external
```

Set `MINDMAX_DATABASE_URL` to the existing server's connection URL, using a
dedicated database and a role that can create/alter the application tables in its
`public` schema. The migration command changes that configured database; use an
empty dedicated database for the first install. Example shape:

```text
MINDMAX_DATABASE_URL='postgresql://USER:ENCODED_PASSWORD@HOST:5432/DATABASE?sslmode=verify-full'
```

Percent-encode reserved characters in the username/password. Single quotes in the
environment file preserve literal dollar signs during Compose parsing. TLS defaults
to `verify-full`, using system certificate authorities bundled into the application
image. The initial app also accepts `require` (encryption without server identity
verification) and `disable` for a trusted local connection. Custom CA/client
certificate URL parameters are not supported yet; see the [database contract](development.md).

```sh
docker compose --env-file .env.external up --build -d --wait
docker compose --env-file .env.external ps --all
```

This mode uses only `compose.yaml`: it starts the app and its migration task,
without provisioning, stopping or deleting your external database. The template
uses a separate `mindmax-external` project name. Stop the bundled app first or
choose a different HTTP port if both modes will run at once.

`localhost` in a database URL refers to the app container itself. For a database
on the Docker host, use `host.docker.internal` (mapped through `host-gateway` for
Linux too). PostgreSQL must listen on an interface reachable from containers, and
its access rules must permit the dedicated app role. For a remote server, use its
reachable DNS name. The Compose stack does not change external PostgreSQL settings.

## Lifecycle and configuration

| Setting | Default / purpose |
| --- | --- |
| `COMPOSE_FILE` | Bundled template loads both files; external template loads only the base |
| `COMPOSE_PROJECT_NAME` | Separates deployment containers, network and named volume |
| `MINDMAX_IMAGE` | `mindmax:local`, built from this checkout |
| `MINDMAX_HTTP_PORT` | Host port 9766; container port remains 9766 |
| `MINDMAX_BIND_ADDRESS` | Host address `127.0.0.1` |
| `MINDMAX_PUBLIC_URL` | Exact browser origin; empty permits localhost/127.0.0.1 on port 9766; HTTPS required for remote origins |
| `MINDMAX_DATABASE_URL` | Required for external mode; bundled override supplies its own URL |
| `MINDMAX_POSTGRES_PASSWORD` | Bundled app role password; hexadecimal only |
| `MINDMAX_POSTGRES_ADMIN_PASSWORD` | Bundled PostgreSQL administrator password |
| `MINDMAX_NPM_REGISTRY` | Optional public npm mirror URL for the build; no credentials in this argument |

For external mode, add `--env-file .env.external` to all commands below.

```sh
docker compose logs --tail=50 app migrate
docker compose stop
docker compose up -d --wait
docker compose down
```

`down` preserves the database and attachment volumes. `down --volumes` deletes those volumes
and their data; it is for intentionally discarding a deployment, not routine stops
or upgrades. Switching database modes does not transfer data between them.

Build before running the migration task on its own:

```sh
docker compose build app
docker compose run --rm migrate
docker compose up -d --wait
```

**Backups, restore and upgrades:** see [operations.md](operations.md) (`mindmaxctl backup`, `restore`, and the
`migrate -check` preflight).

**pgvector (once, before migration 0022).** The app role cannot create extensions, so
`migrate` stops with an explanation and changes nothing until an admin runs, for the
bundled database:

```sh
docker compose exec postgres psql -U postgres -d mindmax -c "CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public"
```

An external database needs pgvector 0.7 or later installed and the same statement run in
the Mindmax database by a role allowed to create it. `migrate` has no overall time limit
(a large upgrade takes as long as the data needs; stopping it changes nothing) but gives up
after 30 s waiting for a lock: stop the app before migrating.

The migration task does not pull an arbitrary remote application image. It uses
the locally built shared image. A failed migration prevents app startup; correct
the connection/schema problem and run the same `up --build -d --wait` command
again. PostgreSQL startup is checked over TCP so the temporary initialization
server cannot make the application start too early.

The app stores attachment bytes in the app-only `attachment-data` named volume at
`/data`; the migration service does not mount it. The image supplies an empty
UID/GID 65532-owned directory for Docker's initial volume copy-up. Both bundled
and external database modes use this volume. Preserve it across container
recreation and upgrades. A local filesystem deployment supports one app replica.

Back up **both** PostgreSQL and the attachment volume together while writes are
stopped. Stop the app before taking either backup and keep it stopped until both
are complete. Restore both from the same backup point before starting the app;
a SQL dump alone cannot restore attachment bytes. Test restores in an isolated
deployment. Run `docker compose run --rm --no-deps app files-gc` for explicit
orphan cleanup; it keeps referenced files and only considers eligible files older
than 24 hours. The app must be stopped during backup, not necessarily for GC.

The app runs as UID/GID 65532 with a read-only root filesystem, dropped Linux
capabilities and no new privileges. It includes CA certificates and the binary,
without a shell, Node runtime or development dependencies. The executable's
`healthcheck` command checks readiness on container port 9766, bypasses proxies,
rejects redirects and has a two-second deadline. `/healthz` remains a separate
process-liveness endpoint. Docker health status does not automatically restart a
running process merely because its database is temporarily unavailable.

## Build and verify

The Dockerfile supports `linux/amd64` and `linux/arm64` cross-compilation. It uses
digest-pinned Node 24.22.3 and the repository-required Go 1.25.5 builder. The
bundled database image pins PostgreSQL 17.11 with pgvector 0.8.7. Meaning search
(migration 0022) needs the extension: new bundled databases create it at initialisation;
an existing database or an external one needs it created once by the database admin, as below. Image pins need normal security
maintenance; the Go version follows the current repository requirement.

```sh
docker compose -f compose.yaml build app
python3 scripts/compose_smoke.py
```

The smoke check uses uniquely named disposable projects and synthetic credentials.
It verifies both database modes, rejected missing configuration, restricted app
permissions, health/reconnection and persisted database data. Its separately
created external database remains running when the external-mode application is
stopped, then the test removes its own fixture. It never uses your `.env` database
URL. Set `DOCKER_BINARY` if Docker is not `/usr/local/bin/docker`, and
`MINDMAX_TEST_IMAGE` to test another locally built image. The script requires Python
3 and Docker Compose; it builds no image itself.

For a public build mirror, set `MINDMAX_NPM_REGISTRY` before building. Registry URLs
with embedded credentials, query strings or fragments are rejected. Dependency
installation uses the committed lockfile with lifecycle scripts disabled. The
build context permits only the required source and manifest files, excluding local
configuration, private evaluation data and host build output.

Sources: [Compose startup ordering](https://docs.docker.com/compose/how-tos/startup-order/),
[PostgreSQL image initialization](https://hub.docker.com/_/postgres),
[PostgreSQL version support](https://www.postgresql.org/support/versioning/),
[pgvector Docker images](https://github.com/pgvector/pgvector#docker),
[Node images](https://hub.docker.com/_/node), [Go images](https://hub.docker.com/_/golang).

## Meetings in the image

Meeting audio is decoded on the server with `ffmpeg`, so the final image stage is
Alpine 3.22 (pinned by digest) with its `ffmpeg` and CA certificates package, instead of
`scratch`. It is about 129 MB (the previous image was about 12 MB). The `ffmpeg` version is
whatever Alpine 3.22 ships when the image is built (6.1.2 at the last build, 23 November 2026), not
a pinned version. The app still runs as `65532:65532`, with a read-only root filesystem and all
capabilities dropped; `ffmpeg` writes scratch files only under `/data/meetings/work`, which is
swept at start. The `/data` volume keeps the same ownership and semantics, now also holding
`/data/meetings` (audio chunks); back it up with PostgreSQL as before.

To save a provider API key in Settings, set `MINDMAX_SECRET_KEY` in `.env`
(`openssl rand -base64 32`) and recreate the app. Keep it with your backups. Without it the
key field is disabled, audio is still saved, and no provider is contacted. Nothing is sent to
a provider until the matching permission is turned on in Settings.

Verify a built image with a disposable database and volume (it never touches a running stack):

```sh
MINDMAX_TEST_IMAGE=mindmax:local python3 scripts/meetings_smoke.py
```

It checks non-root and read-only, runs `ffmpeg`, uploads a synthetic one-second WAV, and
confirms the server decoded and encoded it before reaching a deliberately unreachable
provider. It does not exercise a real provider or measure transcription quality.

