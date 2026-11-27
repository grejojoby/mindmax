# Markdown import contract (P2.5)

23 November 2026 · Increments 1 to 3 of P2.5: the converter, archive reader, planner, manifest, job
runner and HTTP API are built and tested. The web UI is built too; the remaining gaps are listed at the end.

## Scope

A Notion export (Markdown & CSV) is also accepted; see Notion below. A Mindmax complete archive is also accepted and restored instead of converted; see the [export contract](export-contract.md#restore-increment-3).

Import a folder tree of Markdown files, supplied as a `.zip` of the folder. A browser folder
picker is later work: it would need a client-side zip step. Notion exports are P2.6.

## Converter (built): `internal/portability/markdown`

- Parser: goldmark 1.7.13 (MIT) with GFM tables, strikethrough, task lists and bare-URL autolinks.
  No raw HTML is rendered or kept as markup, and nothing is fetched.
- Every converted document is checked with the server's own validator (`notes.ValidateDocument`),
  so it is accepted by exactly the rules saved notes follow. Tables make it schema version 2.
- Title: front matter `title:` (simple scalar), else a leading H1 (removed from the body), else the
  file name. Other front matter is kept in a final "Imported front matter" code block and reported.
- Structure: headings (levels deeper than 3 become 3), paragraphs, block quotes, bullet/ordered/task
  lists (a list with only some tasks keeps visible `[ ]` / `[x]` text), code blocks with language,
  rules, tables (wider than 8 columns or over 5000 rows fall back to plain text rows). Soft line
  breaks become spaces (CommonMark); hard breaks are kept. Raw HTML blocks become code blocks.
- Links: `http(s)`, `mailto`, `tel` stay links. A relative link to an imported note, and an
  Obsidian `[[Page]]` / `[[Page|label]]` / `[[Page#Heading]]`, become a link whose href is
  `#note=<note id>`. **The web editor opens the target note on a plain click** (macOS inherits it, unchecked); it keeps the
  target so links survive and can be wired later. Same-note heading links, unresolved links and
  unsafe schemes stay as text and are reported.
- Images and linked files cannot be inline (the editor has no image node). They are recorded as
  assets to attach to the note and shown as `[Image: label]` or `[Attachment: label]`. Remote images
  are never fetched; they stay as links. `![[Note]]` embeds become links. Missing targets show
  `[Missing ...]` and are reported.
- Output: title, document, schema version, asset keys, linked note IDs, and a warning list
  (`kind` + detail) that feeds the conversion report.

## Archive reader (built): `internal/portability/archive`

`Open` validates the whole central directory and reads no content. The whole archive is rejected for:
a size or file-count over the limit, declared expansion over the total limit, a suspicious compression
ratio (over 100:1 for entries above 1 MiB), nesting over 16 levels, paths over 512 bytes, absolute or
drive paths, `..` or empty segments, backslashes, control characters, invalid UTF-8, encrypted
entries, symbolic links and device files, and any two entries or folders that differ only by case or
Unicode form. Defaults: 200 MiB upload, 20,000 entries, 1 GiB expanded. Skipped, not rejected: files
over the 25 MiB attachment limit and OS or tool metadata (`__MACOSX`, `.DS_Store`, `._*`, `.git`,
`.obsidian`, `.trash`, `node_modules`). Reads are bounded by the declared size, which Go's zip
reader also verifies against the real stream.

## Tree planner and resolver (built): `markdown.NewPlan`

- One shared top-level folder is removed (zips of a folder usually have one).
- Every folder with Markdown beneath it becomes a note, parents before children. Its content is
  `index.md`, `README.md` or `<folder>.md` inside the folder, else a sibling `<folder>.md` beside it,
  else empty. Folders with only non-Markdown files get no note.
- Relative links resolve from the file's folder (also without `.md`, case-insensitively when
  unambiguous); a link to a folder reaches its note; paths climbing out of the root never resolve.
- Wikilinks use the Obsidian rule: a unique name, then the same folder, then a single shortest path;
  anything still ambiguous stays unresolved and is reported. Bare file names for images and files
  match a unique file anywhere in the vault.

## Import job (built): `internal/portability/importer`, migration `0012_imports.sql`

- `Run` is synchronous (the API runs it on its single worker). Pass 1 creates every note empty (so each has an ID), one transaction per
  note, recorded in `mindmax_import_items`. Pass 2 converts each file with links resolved to those
  IDs, attaches referenced files through `attachments.Ingest` (same name, size, content, quota and
  idempotency rules as an upload; the attachment ID is derived from import, note and file), then
  replaces the note's content and marks the item converted in one transaction.
- A note is replaced only while it is still at revision 1; a note edited meanwhile keeps its edits
  and the report says `edited-during-import`. Quota or content refusals for a file are findings,
  not failures: the note still imports.
- Resume: calling `Run` again with the same import ID and the same archive continues without
  duplicating notes or attachments. A different archive is refused (`ErrMismatch`), and a finished or
  rolled-back import is refused. Keeping the upload on the server so resume needs no re-upload belongs
  to the API increment. One runner per import ID is assumed until the API adds a queue.
- `Rollback` trashes exactly the live notes the import created (children first, reversible, idempotent).
  Notes a person created elsewhere are untouched; children they added under an imported note move to
  the top level, as with any trash. Attachments follow their notes into the normal collection.
- The report has complete per-kind counts and up to 500 per-file entries.

## HTTP API (built): `internal/portability/importer/http.go`

All routes need a session and are scoped to the account; another account gets 404. Errors are
`{"error": message, "code": code}`.

| Route | Purpose |
| --- | --- |
| `PUT /api/v1/imports/{id}` | Upload the zip (`application/octet-stream`, `X-Filename`). `{id}` is a client-chosen UUID. 202 with status; 422 `archive_rejected` (reason included) or `no_markdown`; 413 `too_large`; 429 `busy` when 8 imports are queued. A retry of the same ID returns 200 with the existing status and stores nothing. |
| `GET /api/v1/imports/{id}` | Status: `state` (`running`, `done`, `failed`, `rolled-back`), `queued`, `total`/`created`/`converted` progress and, when done, the `report`. |
| `GET /api/v1/imports` | The account's 20 most recent imports, without reports. |
| `POST /api/v1/imports/{id}/resume` | Restart a `failed` import from its kept upload. 409 if finished, busy, or the upload is gone. |
| `POST /api/v1/imports/{id}/rollback` | Trash the import's notes (see above). 409 while it is running. Idempotent. |

The upload is validated with the archive limits before anything is stored, kept under
`MINDMAX_DATA_DIR/imports/<id>.zip` (0700) and deleted when the import is done or rolled back. One
background worker runs imports one at a time. A server stop leaves an import `running`, and the next
start continues it; an import that errors becomes `failed` and waits for resume or rollback. Failed
imports keep their zip until resumed or rolled back; there is no expiry yet.

### Into a project (P7.6)

`PUT /api/v1/imports/{id}?project=<id>` puts the import's top-level notes (and so all of them, and the report note)
into one of the person's active projects (404 `project_not_found` otherwise); `?newProject=<name>` creates a project
for them, in the same transaction that records the import and under an id derived from it, so a retried upload makes
one project. A complete archive of one project uses that project's name; a name already in use gets " (2)", " (3)".
Status carries `projectId`. **Undo import** also deletes a project the import created once it holds no live notes;
a project that existed before is kept. Settings → Import has **Put the notes in**: No project, a new project, or
any active project. Migration `0029_import_projects.sql`.

Fixed while building this (27 November 2026): an upload was recorded as a Markdown import, so a complete archive or
a Notion export uploaded through the API was refused as "a different archive"; and the upload closed the zip before
reading a complete archive's manifest. A fresh import now takes the kind its archive turns out to be, and
`TestImportAPIIntegration` uploads a complete archive end to end.

## Conversion report and retention (built)

- When an import finishes, the job writes a top-level note "Import report — *file*" in the same transaction that
  marks it done: counts per finding with plain-language meanings, the first 200 per-file entries, and what was
  skipped, all as tables (schema version 2). It never repeats note content, is created once per import
  (`report_note_id`), and is moved to Trash with the import's notes on rollback. The status `report` JSON carries
  its ID as `reportNoteId`.
- Zips of failed imports expire after 14 days and abandoned partial uploads after 1 day; a sweep runs at start and
  every 6 hours and never removes a zip whose import is running or queued. Resume then answers 409
  `upload_missing`.

## Web UI (built): `web/src/imports/`

Settings → Import, following the [approved storyboard](design/import-storyboard.md): choose a zip (it uploads at once
with a progress bar, Cancel, and a retry that reuses the import ID), live status text, a done summary with Open
report / Open imported notes (the report's `firstNoteId`), Resume for a stopped import, Undo import behind a
confirmation, and an Earlier imports list. Checked in a browser against a throwaway server: upload, report note
with tables, link and attachment results, undo, a non-zip refusal and a wrong-type file. Unit tests cover the API
client (including the upload transport) and status text. The macOS app inherits it; see [parity](parity.md).

## Still to build

1. A Notes-menu entry point (there is no Notes menu yet). Done: the empty-workspace button, and `needsReview`
   (non-informational findings only) in the report; the report note has a separate "Changed on import" table.
2. Done: a representative Obsidian-style vault in `internal/portability/markdown/testdata/vault` with a test (`vault_test.go`), and
   `scripts/import_smoke.py`: it zips that vault (with `.obsidian`, which must be skipped), uploads it to a real server on a
   disposable database and checks status, counts, hierarchy, the report note, `needsReview`, that every `#note=` link target
   exists, an idempotent retry of the upload, and rollback into Trash. Not covered there: a second account (the API has no
   second-account bootstrap; cross-account refusal stays in the Go integration tests) and a browser click on a link.
3. `#note=` link navigation is wired in the web editor (a click opens the note) but not yet checked in a browser. In the Mac app the
   navigation policy allows same-origin URLs including fragments (unit-tested), the file picker is `runOpenPanelWith`, and a
   dropped file reaches the page's drop handler; none of these has been exercised in the running app.

## Notion exports (P2.6, built 26 November 2026)

`internal/portability/notion` adapts a Notion **Markdown & CSV** export to the same pipeline (an HTML export is not supported).
An archive is treated as Notion when most Markdown files end in a 32-hex page ID (`Title 0123…ef.md`); the import's kind is `notion` (migration 0015).

- **Nested zip:** a zip whose only entry is another zip (Notion's large-export wrapper; `__MACOSX` ignored) is replaced by the inner zip on upload and validated as usual.
- **Names:** page IDs are removed from titles. A page file and its folder of sub-pages pair as in any Markdown import.
- **Databases:** each `<db>.csv` (or `<db>_all.csv` when the plain one is missing) becomes a note holding a table of its rows (first 8 columns and 5,000 rows; `database-truncated` when cut); its row pages nest under it, and the full CSV is attached. Views, filters, formulas, relations and property types are not kept (`database-as-table`, informational). A link to the CSV opens the database note.
- **Links and files:** Notion's URL-encoded relative links resolve to `#note=` links; images and files are attached as in a Markdown import.
- **Source-ID map:** the report's `sourceMap` maps each Notion page ID to the note made from it.
- **Duplicates:** a page whose Notion ID an earlier, not rolled-back Notion import already brought in is reported as `already-imported` (needs review); the import still makes the copy, and rolling it back removes only that copy.
- **Tested:** `TestNotionImportIntegration` (hierarchy, titles, database table and CSV, links, image, source map, duplicate import, rollback scope), the nested-zip upload in `TestImportAPIIntegration`, and unit tests in `notion_test.go`. Not tried with a real Notion export yet.
