# Local continuous deployment

A launchd agent on this Mac polls `origin/main` every 5 minutes. When a new commit appears it builds
it in a separate clean clone, runs the gate, then updates `/Applications/Mindmax.app` and the Docker
Compose stack (project `mindmax`). Your working tree is never touched. Code: `scripts/deploy`.

## Install, uninstall, status

```sh
GO=/Users/grejo.j/.gvm/gos/go1.25.5/bin/go
$GO run ./scripts/deploy install     # builds the binary, writes and loads the agent
$GO run ./scripts/deploy status      # last deployed SHA, last result, log path
$GO run ./scripts/deploy uninstall   # unloads and removes the agent (state, clone, backups kept)
```

Files live in `~/Library/Application Support/Mindmax Deploy/` (`state.json`, `src/`, `backups/`) and the log in `~/Library/Logs/Mindmax Deploy/deploy.log` (rotated to `deploy.log.1`
at 5 MB). `run -dry` prints the steps without executing them.

## What a deploy does

Gate: `go build`, `go vet`, `go test`, `npm ci`, `npm test`, `npm run typecheck`. A failure is
recorded in `state.json` and the log, a notification is sent, nothing is installed, and the same SHA
is not retried. Then: build and install the Mac app; stop the server and copy the whole data volume (the SQLite database
`mindmax.db` and attachments) to `backups/backup-<time>/data.tar.gz` (newest 5 kept; skipped when the volume does
not exist yet); `docker compose up --build -d --wait`; and wait up to 120 s for `/readyz`.

## Force a redeploy

Delete `state.json`, or run `~/Library/Application\ Support/Mindmax\ Deploy/mindmax-deploy run -force`.

## Roll back

Migrations only move forward and there is no automatic database rollback. The log names the previous
SHA and the backup path. To roll back: check out the previous SHA in the clone, stop the server
(`docker compose stop app`), restore the volume from the backup, then `docker compose up --build -d`:

```sh
docker run --rm --user 0:0 --entrypoint sh -v mindmax_data:/data -v <backup dir>:/backup mindmax:local \
  -c 'rm -rf /data/* /data/.[!.]* 2>/dev/null; tar -C /data -xzf /backup/data.tar.gz'
```

The Mac app needs the same SHA rebuilt with `apps/macos/build-app.sh`.
