# Native Linux service (P6.2)

The package below targets the earlier PostgreSQL deployment. For the current
SQLite server on Linux, use the [local build](development.md) or [Docker Compose](docker.md).

27 November 2026. Run Mindmax as a systemd service on Debian, Ubuntu or another systemd Linux, without Docker. The
server is one binary; background work (meeting jobs, indexing, imports, retention) runs inside `mindmax serve`, so
there are no separate workers to install. PostgreSQL 16+ with the pgvector extension is required (see
[docker.md](docker.md) for the database roles; an admin runs `CREATE EXTENSION vector` once).

Optional tools, found on `PATH`: `ffmpeg` (meeting audio), `git` (Git sync), `pdftotext` and `tesseract` (searching
inside PDFs and images). On Debian/Ubuntu: `sudo apt install ffmpeg git poppler-utils tesseract-ocr tesseract-ocr-hin`,
then set `MINDMAX_OCR_LANGUAGES=eng+hin` in `/etc/mindmax/mindmax.env` for Hindi OCR. The service's `PATH` is the
systemd default (`/usr/bin`, `/bin` and the `sbin` directories).

## Install

Build or download the two binaries for the machine (`GOOS=linux GOARCH=amd64|arm64 CGO_ENABLED=0 go build
./cmd/mindmax ./cmd/mindmaxctl`), copy them over, then:

```sh
sudo ./mindmaxctl linux install -binary ./mindmax \
  -database-url 'postgres://mindmax:PASSWORD@127.0.0.1:5432/mindmax?sslmode=disable' \
  -public-url https://notes.example.com
```

What it does, in order, each step safe to repeat:

1. Reads any existing settings and keeps them; the flags change only what they name. A secret key is generated on
   the first install only.
2. **Database preflight** (`mindmax migrate -check`). If the database cannot be reached or its ledger does not match
   this version, it stops: nothing on the system has changed.
3. Creates the system account `mindmax` (no login shell, home `/var/lib/mindmax`).
4. Writes `/etc/mindmax/mindmax.env` (root:mindmax, 0640) and creates `/var/lib/mindmax` (mindmax, 0750), through a
   temporary file and a rename.
5. Stops a running service, installs `/usr/local/bin/mindmax`, runs the migrations, writes
   `/etc/systemd/system/mindmax.service`, then `daemon-reload` and `enable --now`.

The unit runs as `mindmax` with `NoNewPrivileges`, a read-only system (`ProtectSystem=strict`), private `/tmp` and
devices, and only `/var/lib/mindmax` writable. It listens on `127.0.0.1:9766` by default (`-listen` to change);
put a TLS reverse proxy (Caddy, nginx) in front and set `-public-url` to its HTTPS address. Non-loopback origins need
HTTPS.

**Keep a copy of `MINDMAX_SECRET_KEY`** from `/etc/mindmax/mindmax.env`: saved provider keys cannot be read without
it.

## Upgrade

Run the same `install` with the new binary. The new binary's preflight runs first; the service is stopped, the
binary replaced, migrations applied and the service started. If migrations fail the service stays stopped: fix the
cause (for example create the pgvector extension) and run `install` again. Take a backup first (below).

## Status, uninstall

```sh
sudo ./mindmaxctl linux status                 # files, service state, database version
sudo ./mindmaxctl linux uninstall              # removes the service and the binary; keeps settings and data
sudo ./mindmaxctl linux uninstall -purge -yes  # also deletes /etc/mindmax and /var/lib/mindmax
```

Uninstall never touches the database and leaves the `mindmax` account.

## Backups

`mindmaxctl backup` is for the Docker deployment. On a native install, stop the service and take the pair yourself:
`pg_dump -Fc` of the database and an archive of `/var/lib/mindmax`, as described for external databases in
[operations.md](operations.md).

## Containers without systemd

`-no-systemd` installs the files and runs the migrations but enables nothing. Start the server as the account with
`sudo -u mindmax sh -c 'set -a; . /etc/mindmax/mindmax.env; exec /usr/local/bin/mindmax serve'`.

## Tested

`cmd/mindmaxctl/linux_test.go`: repeated installs keep the key and earlier settings, the preflight runs before the
service is stopped, a failed preflight writes nothing, bad input is refused, file modes, the unit's hardening, and
uninstall with and without purge. `TestLinuxSmoke` (opt-in, `MINDMAX_LINUX_SMOKE=1`): a Debian 12 container
against a real PostgreSQL. It covers a failed preflight leaving no files or account, then an install and a repeated
install, account and file modes, other accounts unable to read the settings, the server starting as `mindmax` and
answering its health check, and both uninstall modes leaving the database untouched. **Not tested:** systemd itself
(the container has none), Ubuntu, amd64, and a VM.
