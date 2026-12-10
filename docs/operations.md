# Operations: backup, restore and upgrades (P6.3)

This guide documents the 26 November 2026 PostgreSQL deployment. For the current
SQLite Compose deployment, use [Docker Compose](docker.md). Run the
commands from the directory that holds the deployment's `compose.yaml` and `.env`.

Automatic deploys from `origin/main`: [local-deploy.md](local-deploy.md).

## The tool

```sh
go build -o mindmaxctl ./cmd/mindmaxctl      # or: GO=/path/to/go $GO build …
./mindmaxctl backup                           # writes backups/backup-<UTC time>/
./mindmaxctl verify backups/backup-20261126T180000Z
./mindmaxctl restore -yes backups/backup-20261126T180000Z
```

`-env-file FILE` and `-project NAME` select another deployment; `-out DIR` changes where backups go;
`backup -keep-stopped` leaves the app stopped (for an upgrade).

## What a backup is

A **paired, consistent** copy taken with the app stopped, so notes and files match:

| File | Contents |
| --- | --- |
| `mindmax.dump` | the whole `mindmax` database, `pg_dump` custom format, as the PostgreSQL admin (includes the pgvector extension) |
| `data.tgz` | the data volume: attachments, meeting audio, import and Git-sync working data |
| `manifest.json` | format, time, Compose project, app image, schema version, and the size and SHA-256 of both files |

`backup` restarts the app afterwards (unless `-keep-stopped`) and verifies the new backup. `verify` checks both
checksums and that each archive can be read.

## Encryption and where to keep backups

Backups contain every note, transcript and file **in plain form**. Provider API keys inside them are sealed with
`MINDMAX_SECRET_KEY`, which is **not** in the backup: keep a copy of the `.env` (or at least that secret) separately
and securely. Without it the saved keys cannot be read after a restore (notes and files are unaffected; re-enter the
keys). Encrypt backups at rest when they leave the machine, for example `age -r <recipient> -o backup.tar.age` over a
tar of the backup directory, and keep at least one copy off the host.

## Restore

`restore -yes DIR` verifies the backup, then **takes a safety backup of the current state** (`before-restore-*`,
skip with `-no-safety-backup`), stops the app, replaces the database and the data volume, runs the migrations (an
older backup is upgraded to this version) and starts the app. A damaged backup is refused before anything changes.
If a step fails after the database was dropped, restore the safety backup the same way.

Restoring to a **fresh host**: install the deployment as in [docker.md](docker.md) with the same `.env`
(including `MINDMAX_SECRET_KEY`), start it once so the database exists, copy the backup directory over, then run
`restore -yes`.

## Upgrading

1. `./mindmaxctl backup -keep-stopped` — the app stays stopped.
2. Build or pull the new image (`docker compose build app`; off the office network use
   `MINDMAX_NPM_REGISTRY=https://registry.npmjs.org docker compose build app`).
3. Preflight: `docker compose run --rm migrate migrate -check` prints the database version and the pending
   migrations (exit 3 when some are pending, 1 when the ledger does not match this version).
4. If a pending migration needs pgvector and the extension is missing, run once as the admin:
   `docker compose exec postgres psql -U postgres -d mindmax -c "CREATE EXTENSION IF NOT EXISTS vector WITH SCHEMA public"`.
5. `docker compose run --rm migrate` (one transaction; no time limit; stopping it changes nothing), then
   `docker compose up -d --wait`.

**Rollback:** migrations only move forward. To go back, run the previous image and restore the backup from step 1
(`MINDMAX_IMAGE=<previous tag> ./mindmaxctl restore -yes …`). An interrupted upgrade needs no rollback: the
migration transaction leaves the database as it was; run step 5 again.

## External databases

`mindmaxctl` handles only the bundled database. With an external PostgreSQL, take the same pair yourself with the
app stopped: `pg_dump -Fc` of the Mindmax database (as a role that can dump the pgvector extension) and an archive of
the data volume, and restore them in the same order (database, files, `migrate`, start).

## Tested

`cmd/mindmaxctl/smoke_test.go` (opt-in, `MINDMAX_OPS_SMOKE=1`): a throwaway bundled deployment is seeded, backed
up, changed, refused a damaged backup without changes, restored (database rows and files exactly as backed up, file
ownership, pgvector, table ownership by the app role), with one safety backup and the app running afterwards.
`internal/database` tests `Status` (`migrate -check`): empty, current, one pending, drifted ledger. Not tested: a
restore across machines or architectures, very large volumes.
