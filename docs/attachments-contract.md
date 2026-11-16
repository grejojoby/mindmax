# Private attachments — P1.5

16 November 2026 · Implementation contract

Attach files to saved personal notes. Store metadata in PostgreSQL and original
bytes in a private local directory, never under public web assets. No external
storage/AI service, inline preview, sharing, revision attachment references or
file deletion is introduced. Removal/retention must be coordinated with P1.6
history/trash; do not silently delete files when the note body changes.

## Limits and boundaries

Defaults for this slice: 25 MiB per file, 1 GiB committed attachment bytes and
1,000 files per owner/workspace, 100 per note. At most two uploads per process;
busy requests fail promptly with 429. These are safety limits, not measured
capacity claims. Stream bytes with bounded buffers rather than loading whole
files in memory. Reject empty files. Accept PDF, PNG, JPEG, GIF, WebP and UTF-8
TXT/MD/CSV only; verify extension and detected content, including complete UTF-8
and control-character checks for text. HTML, SVG, archives and executables are
not supported. No file contents or names enter telemetry or AI context.

All requests use the existing session, Host, Origin and fetch-metadata boundary.
Only the new upload route accepts application/octet-stream; existing mutations
stay JSON-only. Authentication queries retain an 8-second bound; attachment
transfer context/read/write deadlines are two minutes on these routes only.
Unknown or other-owner note/file IDs return 404. Membership and note ownership
are checked before accepting bytes and again in the final metadata transaction.

## API

Attachment metadata: `{id,noteId,name,mediaType,size,createdAt}`; UUID IDs and
RFC3339 UTC dates. Names are at most 180 Unicode code points, with no control,
slash/backslash, dot-only or empty names. Storage keys are generated server-side
and are never derived from or exposed as user filenames.

- `GET /api/v1/attachments?noteId=UUID` → 200
  `{attachments: Attachment[], limits:{maxFileBytes,maxNoteFiles,maxAccountFiles,
  maxAccountBytes}, usage:{bytes,files}}`. Sorted by UUID; at most 100 results.
- `PUT /api/v1/attachments/{UUID}?noteId=UUID` with raw File bytes,
  `Content-Type: application/octet-stream` and `X-Filename: encodeURIComponent(name)`
  → 200 `{attachment: Attachment}` for creation and exact retry. The browser
  generates one UUID per upload intent and retains it on network/unknown failure.
  Same ID + same note/name/bytes replays the existing metadata; different payload
  or note returns 409. Client-selected IDs cannot claim another owner's file.
- `GET|HEAD /api/v1/attachments/{UUID}` → authenticated bytes. Always
  `Content-Disposition: attachment`, `application/octet-stream`, `nosniff`,
  `Cache-Control: no-store` and restrictive sandbox CSP. No public storage URL.

Errors use `{error:string}`: 400 malformed ID/query/header, 401 expired session,
403 browser boundary, 404 absent/forbidden, 409 ID conflict, 413 size/quota,
415 transfer type, 422 unsupported/mismatched content, 429 upload capacity,
503 database/storage failure. Never expose a filesystem path or raw DB error.
Signature/header/container checks establish the supported file type; they are
not malware scanning or a guarantee that every viewer can decode the file.

## Commit, retry and recovery

Write a newly generated temporary file under an `os.OpenRoot` directory, with
private permissions, bounded byte count and SHA-256. Validate and fsync/close
before publishing it to a new immutable storage key. In one transaction, lock
membership, recheck access, replay/conflict and authoritative quota/count limits,
then atomically rename and insert metadata. A failed transaction before commit
removes its new file. An unknown commit outcome preserves the file: losing a
referenced original is worse than an orphan. A retry rechecks the same ID/hash.

Provide explicit `mindmax files-gc` maintenance: only regular, generated-name
temporary/orphan files older than 24 hours are eligible, and referenced files
are preserved regardless of age. Use one global advisory transaction lock:
finalization holds its shared form across rename/commit; GC holds exclusive form
while rechecking references/deleting. This also protects unknown commits and
parallel processes. Never follow links or remove arbitrary directory entries.
Abort safely on DB/read errors; report only counts. Crash leftovers can consume
space beyond committed quota until maintenance; do not promise a physical disk
cap. Automatic scheduled GC and richer retention remain later work.

`MINDMAX_DATA_DIR` defaults to `./data`; attachment files live under its private
attachments directory. Serve fails clearly if storage cannot be initialized.
Docker mounts an app-only persistent data volume owned by UID 65532; migration
needs only PostgreSQL. A local filesystem deployment supports one app replica;
multi-node object storage is a later adapter. Backups need BOTH database and
data directory while writes are stopped. This slice must verify container
recreation preserves bytes and external PostgreSQL Compose still mounts data.

## Verification and UI gate

Produce/review attachments mockup and storyboard before implementing the UI.
Use a compact Attach file control and file list under the writing area, with
type/size guidance, uploading/error/retry states and authenticated Download.
Unsaved notes explain that the note must save first. Keep upload state bound to
its original note; switching notes must not display another note's files/errors.
Never claim success until metadata acknowledgement; a network failure retains
the File and UUID for Retry. Session expiry preserves the note and current draft.

Tests cover type/size/UTF-8/name failures, path/symlink boundaries, quota races,
two-account ID forgery, retry/conflict and unknown outcome handling, transfer
guards/timeouts, GC/reference safety, persistence and 320px keyboard usage.
