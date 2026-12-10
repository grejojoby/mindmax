# Run Mindmax with Docker Compose

Docker Compose builds one image with the Go server and web editor. The migration
service prepares the SQLite database before the app starts. The `data` volume
holds the database, attachments and meeting data.

```sh
cp .env.example .env
chmod 600 .env
docker compose up --build -d --wait
docker compose ps --all
```

Open [Mindmax on loopback](http://127.0.0.1:9766) and follow the
[first-account setup](getting-started.md). The web app binds to loopback by
default. For remote access, put it behind a TLS reverse proxy and set
`MINDMAX_PUBLIC_URL` to the browser's HTTPS origin. Set `MINDMAX_HTTP_PORT` and
`MINDMAX_BIND_ADDRESS` to change the host port and interface.

For folder-backed notes, add a writable bind mount to the `app` service and set
`MINDMAX_NOTES_DIR` to its path inside the container. Enter that container path
during first-account setup. Back up that folder together with the app data.

Before an upgrade, stop writes and back up the data volume and any notes folder.
Then build and start the new image. `docker compose down` stops the stack and
preserves its volumes. See [operations](operations.md) for recovery and upgrades.

The PostgreSQL Compose override and external environment example are legacy
deployment materials. See the [handoff](implementation-handoff.md) for the
migration status of installations with PostgreSQL data.

## Meetings in the image

Meeting audio is decoded on the server with `ffmpeg`, so the final image stage is
Alpine 3.22 (pinned by digest) with its `ffmpeg` and CA certificates package, instead of
`scratch`. It is about 129 MB (the previous image was about 12 MB). The `ffmpeg` version is
whatever Alpine 3.22 ships when the image is built (6.1.2 at the last build, 23 November 2026), not
a pinned version. The app still runs as `65532:65532`, with a read-only root filesystem and all
capabilities dropped; `ffmpeg` writes scratch files only under `/data/meetings/work`, which is
swept at start. The `/data` volume keeps the same ownership and semantics, now also holding
`/data/meetings` (audio chunks); include it in the data volume backup.

To save a provider API key in Settings, set `MINDMAX_SECRET_KEY` in `.env`
(`openssl rand -base64 32`) and recreate the app. Keep it with your backups. Without it the
key field is disabled, audio is still saved, and no provider is contacted. Nothing is sent to
a provider until the matching permission is turned on in Settings.

The earlier PostgreSQL-based meeting smoke test used a disposable database and volume:

```sh
MINDMAX_TEST_IMAGE=mindmax:local python3 scripts/meetings_smoke.py
```

That test checks non-root and read-only, runs `ffmpeg`, uploads a synthetic one-second WAV, and
confirms the server decoded and encoded it before reaching a deliberately unreachable
provider. It does not exercise a real provider or measure transcription quality.

