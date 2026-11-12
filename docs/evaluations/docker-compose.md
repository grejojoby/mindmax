# Docker Compose verification

12 November 2026 · Current application packaging; P6.1 release qualification remains open

The requested Docker setup builds one combined Go/web application image. The base
Compose file connects to an external PostgreSQL URL; the optional PostgreSQL file
adds a persistent database and its initial restricted application role. The same
image runs a one-time migration task before the application starts. See the
[deployment guide](../docker.md) and the two environment templates in the root.

## Checks completed

Both application images passed `scripts/compose_smoke.py` on the local OrbStack
Linux environment using Docker Compose 5.3.1:

| Application image | Execution | Bundled database | External database |
| --- | --- | --- | --- |
| `mindmax:local`, Linux ARM64 | Native ARM64 Linux VM on macOS | Passed | Passed |
| `mindmax:amd64-test`, Linux AMD64 | Local emulation | Passed | Passed |

PostgreSQL ran as ARM64 in these tests. These results do not claim a full native
AMD64 Linux-host qualification, an architecture-specific backup/restore test or
the final application resource profile.

The smoke checks verify:

- The application runs as UID/GID 65532 with a read-only root and dropped capabilities.
- The bundled application database role cannot act as a superuser, create databases
  or create roles. Its separate administrator password is not passed to the app.
- Explicit migrations finish before the app starts. A missing external URL causes
  migration exit 1 and prevents application startup.
- Database downtime makes readiness fail while liveness remains available. The
  running app reconnects when PostgreSQL starts again.
- Data in the named PostgreSQL volume survives Compose container/network recreation.
- External mode defines only `app` and `migrate`. Its separately created database
  continues running and retains the migration ledger after the application stops.
- The script removes its own UUID-named test containers, volumes and networks.
  The external fixture uses the same reviewed initialization script to create a
  separate non-superuser role; PostgreSQL correctly rejected an earlier fixture's
  attempt to demote its bootstrap superuser. That setup error was corrected before
  both complete tests passed.

The external fixture used an isolated Docker network with `sslmode=disable`; no
real external database or credential was used. Live remote TLS and custom trust
configurations were not evaluated. No AI provider was contacted.

The Go race suite and vet passed. Healthcheck tests cover fixed destination/method,
configuration independence, malformed/oversized responses, HTTP errors, redirects,
request timeout and stalled response bodies. An independent mutation of the
successful status condition failed its regression test and was restored.

## Images and local run

The Dockerfile pins Node 24.22.3 and Go 1.25.5 builder digests and copies only the
static executable and CA bundle into its non-root scratch runtime. Bundled
PostgreSQL is pinned to 17.11 with pgvector 0.8.7 available but not activated.
The direct npm download stalled on this workstation; the successful builds used
its configured package mirror with the unchanged lockfile and lifecycle scripts
disabled. Local credentials and host build artifacts are excluded by the build
context allowlist.

| Image | Local image ID | Reported image size |
| --- | --- | --- |
| ARM64 app | `sha256:f71f8874cce5937f31ea15e7977802ed0db38d0e0244760aa05584670563b474` | 10,702,535 bytes |
| AMD64 app | `sha256:f2c0ef745bcfe2bbb040f2f5230951b2c7910a6167bd2a10533968e13cc4e231` | 11,259,591 bytes |

Image size is not RAM consumption or the total deployment disk requirement.
These are locally built tags, not published/signed registry releases.

At the user's request, the bundled `mindmax` project was left running on
`http://127.0.0.1:8080`: application and PostgreSQL healthy, migration exited 0.
The web document/assets and health/readiness endpoints responded successfully.
Generated credentials are in an ignored, owner-readable-only `.env`; no credential
values are recorded here. The intended persistent volume is `mindmax_postgres-data`.
Disposable test resources were removed separately from this running deployment.

Follow-up on 12 November: at the user's request, the application default,
container listener, healthcheck, development proxy and host mapping moved to port
9766. The local binary and image were rebuilt, and the Compose stack was recreated
with its existing database volume. The web page, liveness and readiness returned
200 at `http://127.0.0.1:9766`; Docker reported the application healthy with only
the `127.0.0.1:9766 -> 9766/tcp` binding. The command race tests and vet passed.
The image IDs and port 8080 above record the initial deployment, not this follow-up.

P6.1 remains open for the actual release: account/content/AI capabilities,
versioned publication, optional workers, production TLS guidance/integration,
backup/restore, supported native-host testing and measured application capacity
still follow their existing tasks. Docker packaging does not qualify the earlier
search, speech or usability gates.
