# Web meetings verification

23 November 2026 · Meetings inside notes: block, tables, minutes note, native bridge (web side)

This records what was run. It is **not** a speech-quality, Hindi/Hinglish, privacy or capacity claim.
No live FastRouter call was made; every provider response came from a fake HTTP server written for the
tests. The UI follows a [storyboard](../design/meetings-storyboard.md) that is still **awaiting review**, so
this is implementation evidence, not design sign-off. An earlier version of this slice had a separate Meetings
area; it was removed when meetings moved into notes.

## What was built

- `/meeting` slash command and a `meetingBlock` node whose view records (web or Mac app), uploads, shows
  status and links to the minutes note. Recordings and uploads outlive the block (a registry outside React).
- Tables (`/table`) and `meetingBlock` in the editor, Go validator, device store and exporters, as note
  **schema version 2** (stated version must equal what the content requires; see the [notes contract](../notes-contract.md)).
- Server job creates or refreshes the child minutes note through `notes.CreateChild` / `ReplaceIfRevision`
  (membership lock, history snapshot, revision, sync feed): rewrite in place if unedited, otherwise a "(regenerated …)" sibling.
- `POST /api/v1/meetings/{id}/results`, idempotent, fully re-validated, no audio stored.
- Web side of the native bridge: feature detection, record/process commands, event parsing, delivery to `/results`.
- AI settings moved to a Settings screen (no meetings page).

## Results

| Check | Result |
| --- | --- |
| `go vet ./...`; `go test -race ./...` with PostgreSQL 17 (all integration suites, `-p 1`) | Pass |
| `npm --prefix web test` | 149 pass |
| `npm --prefix web run build` (includes `tsc`) | Pass (the Notes chunk is over 500 kB; Vite warns) |
| Real `ffmpeg` decode/encode; a crafted playlist is not interpreted | Pass |
| Docker image (final stage Alpine 3.22 + ffmpeg 6.1.2, 129 MB, was 12 MB), `scripts/meetings_smoke.py` against a disposable network, database and volume: non-root `65532`, read-only root, caps dropped, `ffmpeg` runs, a 1 s WAV is uploaded and processed and the job reaches the provider call (`provider_error` against a refused address, so the decode and slice encode worked), a playlist is refused with 422, key never in a response, scratch resources removed | Pass |
| Browser, built binary, real ffmpeg and PostgreSQL, fake provider: `/meeting` in a saved note → **Record** with a synthetic oscillator microphone (14 s, pause/resume, stop) → chunk upload and finalize (local chunks cleared) → prepare → transcript → minutes → child note appears nested under the host note in the sidebar | Pass |
| Browser: edited the minutes note by hand, then **Regenerate** in Hindi from the host note: the edited note kept its edit and revision; a new "… — minutes (regenerated 2026-11-23 16:56)" sibling was created and the block now links to it | Pass |
| Browser: export of the host note (JSON keeps `meetingBlock`, `schemaVersion: 2`; Markdown `Meeting: … — [minutes](</notes/id>)`; text `Meeting: …`) and of a minutes note (GFM pipe tables, tab-separated text, Devanagari intact) | Pass |
| Browser, fake native bridge object on `window.webkit` (capabilities with `onDevice.minutes: false`, events, `record.status`): "Record on this Mac" → stop → engine list showed only FastRouter → process with progress events → results delivered to `/results` → native meeting `ready`, no audio rows or files, minutes note created, `process` called with `engine fastrouter, English, auto` | Pass |
| Old client fixture: the **previous web build** (git `HEAD`) served on a second origin (port 9768, a Go proxy forwarding `/api` to the current server with Host/Origin rewritten) against the new server. Opening the note that holds a meeting block: "Invalid note", nothing opened or saved. A note it had open at version 1 was given a table by another client (version 2); the old client then edited and saved: it showed "Connection interrupted… Waiting to sync", kept its pending edit locally, and the server note kept the table (revision 3, version 2) and did not receive the old edit | Pass (fails closed, no corruption) |
| Go integration test (real PostgreSQL): a save claiming version 1 with a table, or version 2 without one, or version 3, is 422; a table with version 2 is stored and read back as 2; removing the last table returns to 1 | Pass |

Problems found and fixed during these runs: `compose.yaml` did not pass `MINDMAX_SECRET_KEY`, so a key could not be
saved in the Docker deployment (added, plus `.env.example`); the block showed "Recording not finished" for a native meeting
(now "Waiting for the Mac app") and "on this Mac" progress text even for FastRouter (reworded); uploads continuing after the
block re-created (fixed earlier with a registry outside React). The default `NPM_REGISTRY` in the Dockerfile hung from this network, so the
image was built with `--build-arg NPM_REGISTRY=<mirror>`; that is an environment limit, not a change to the Dockerfile.

Go tests cover: table and meeting-block validation (structure, attributes, 8 columns, 5,000 rows, 20 tables, schema version
must match content, 1,500-row transcript), the generated minutes note passing the same validator, in-place rewrite, sibling
on edit, history kept, sync-feed row present, child of the host note, per-account scoping, `/results` validation, idempotence,
404 for another account, 409 for web meetings, no job for delivered results, plus the earlier slice (slicing, retries, consent
re-check, key never returned). Web tests cover schema-version derivation and old-client refusal, the editor schema round trip (no stray
`align`), device-store acceptance and limits, Markdown/plain-text/JSON export, the bridge with a fake handler, the API client, the uploader.

## Not verified

- No live FastRouter request; field names and `openai/gpt-4o-transcribe` behavior are as documented, not observed.
- The native bridge was run only against a fake object I wrote in the page, never against the real Mac app.
- The old-client check used the previous build on another origin, freshly served; it was not a long-lived browser profile with that build's service worker
  and IndexedDB caches. An old client holding a *device-stored* draft (offline mode) was not exercised.
- Real microphone capture, Safari/Firefox formats, Hindi/Hinglish accuracy and timing usefulness are unmeasured.
- Accessibility (screen reader, keyboard order, 320 px) was not audited. Chrome DevTools could not attach, so the in-app browser was used at about 800 px.
- Docker: the smoke ran against a single container pair on a user-defined network, not the full `compose_smoke.py` stack (that needs the pinned pgvector 0.8.7 image, not present locally).
  The image's ffmpeg version follows Alpine and is not pinned. Image size grew about 10x.
- A 4 MiB note with thousands of table rows: only validator limits were tested, not editor performance.
- If the block's `meetingId` is not saved into the note before the page closes, the meeting exists without a link.
- An old client left with a pending edit it can never apply keeps retrying; the person must copy or download their text.
