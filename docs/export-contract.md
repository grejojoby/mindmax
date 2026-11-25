# Export contract (P2.7)

25 November 2026 · Built: the Markdown/files archive (increment 1) and the complete native archive (increment 2),
their endpoints and Settings buttons. Not built: importing the native archive, see the end.

## Endpoint

`GET /api/v1/exports/markdown` (session cookie; a plain download link works) streams `application/zip` named
`mindmax-export-YYYY-MM-DD.zip`. It only ever reads the signed-in account's own notes, files and meetings.
Notes in the trash, and the attachments of trashed notes, are left out.

## Layout (`internal/portability/export`)

The layout is the one the [Markdown importer](import-contract.md) reads, so an export imports back:

- `<Title>.md` per note, starting with `# Title`. A note with children also has a folder `<Title>/` beside its file holding the children. A live note whose parent is trashed becomes top level.
- Names lose `/ \ : * ? " < > |` and control characters, are NFC-normalised, trimmed and cut to 120 characters; an empty title is `Untitled`. Clashes inside a folder (ignoring case) become `Name (2)`, `Name (3)`.
- Attachments: `<Title>/_attachments/<file name>`, listed under a final `## Attachments` section as links. A child note can never be named `_attachments` in that folder.
- Content follows the web exporter: headings, lists, task items (`- [x] text (owner: Sam, due: 2026-12-01)`), quotes, code with language, GFM tables, bold/italic/strike/code/links, `Meeting: <title>` with a link to its minutes note.
- A link to another exported note (`#note=<id>`) becomes a relative path; a link to a note not in the export keeps its text without a link.
- `mindmax-export.json`: format, version, time, every note (id, path, title, revision, updatedAt, sha256 of the file) and every attachment (id, note, path, name, media type, size, sha256) and `problems`.

## Integrity

An attachment is written only if its bytes match the stored checksum and size. A missing or altered file is left out and named under `problems`; the rest of the archive is still written (the HTTP status cannot change after the first byte, so the manifest is the signal).

## Tested

`internal/portability/export` unit tests (serializer, paths, names) and `TestExportRoundTripIntegration`: exports an account with a nested note, a link, a task with owner/due, an attachment, duplicate titles, a trashed note and a second account's note; checks the layout, the manifest checksums, no cross-account or trashed data, then imports the archive into the other account and checks hierarchy, content, link resolution and the attachment checksum.

## Native archive (increment 2)

`GET /api/v1/exports/native` streams `mindmax-archive-YYYY-MM-DD.zip`, the account's data as stored:

- `notes/<id>.json`: id, parentId, title, schemaVersion, revision, updatedAt, the exact stored document, and `versions` (every revision kept by note history, oldest first, with title, schema version, time and document).
- `meetings/<id>.json`: title, source, timezone, the note holding it, its minutes note, times, duration, and the stored transcript and minutes JSON. **Meeting audio is not included.**
- `files/<attachment id>`: the attachment bytes, written only if they match the stored checksum.
- `mindmax-native.json`: format `mindmax-native` version 1, and every entry (kind, id, path, sha256; files also note, name, media type, size) plus `problems`.

Trashed notes, their history and their files are left out. Tested in `TestExportRoundTripIntegration`: an edited note carries its earlier revision, the meeting's transcript and minutes are present, every checksum matches, a trashed note is absent and another account's archive holds only its own note.

## Not built

- Importing the native archive (restore into Mindmax with IDs and history); a per-note or per-folder export.
- A reader for `mindmax-export.json` on import (a Markdown import ignores it); tables wider than 8 columns and merged cells flatten as in the web exporter.
- Large accounts are built in one request and attachments are buffered one at a time (25 MiB max); there is no background job or progress.
- Not exercised in the Mac app (the download uses the web view).
