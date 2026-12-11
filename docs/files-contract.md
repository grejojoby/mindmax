# Files contract (F1)

7 December 2026 · **Approved by the owner on 7 December 2026, including every choice in section 14.** Follows
[decision 0012](decisions/0012-local-first-markdown-files.md). Defines how a notes folder on disk maps to Mindmax
notes, for the local app and the server variant alike. The Go reader and writer and web serializer share the
fixtures in section 13. The current status of the folder integration is in the [handoff](implementation-handoff.md#resume-here-10-december-2026).

## 1. Principles

1. **The files are the source of truth.** The SQLite index can be deleted and rebuilt from the folder.
2. **Nothing is lost.** Every byte of a Markdown file is either represented in the note or kept exactly as written
   (front matter, source blocks).
3. **Unedited parts keep their bytes.** Saving a note rewrites only the top-level blocks that changed. Every other
   block keeps its original text, spacing and spelling, so Git diffs and sync stay small.
4. **Mindmax's own output is canonical.** Reading a file Mindmax wrote and writing it again gives identical bytes.
5. **Readable elsewhere.** GitHub, Obsidian and plain editors show every note sensibly. Mindmax-only data sits in
   front matter or in one clearly named fenced block (meetings).
6. **Reading never writes.** Mindmax changes a file only when the person edits that note, or when a rename updates
   a link that points at it (section 7).

## 2. Folder layout

```
Mindmax/                                  the notes folder the person picked
├── Inbox idea.md                         a note with no project and no sub-notes
├── Journal/                              a note with sub-notes is a folder…
│   ├── index.md                          …and its own text is index.md
│   └── 2026-12-07.md
├── Work/                                 a project: a folder without index.md
│   ├── Launch plan/
│   │   ├── index.md
│   │   └── Risks.md
│   ├── _attachments/                     files of the notes in Work/
│   │   ├── budget.xlsx
│   │   └── Weekly sync 2026-12-07/       a meeting's audio and transcript
│   │       ├── audio/                    original encoded chunks
│   │       └── meeting.json
│   └── Hiring/                           a sub-project
│       └── Interview loop.md
└── .mindmax/
    └── trash/
```

- `Title.md` is a note. A folder holding `index.md` is a note with sub-notes, and `index.md` is its own text.
- In the notes folder's root and inside project folders, a folder **without** `index.md` is a project (nested up to
  six levels, as in P7). Inside a note's folder every sub-folder is a sub-note, and one without `index.md` is a
  note with no text of its own.
- Notes in the root have no project.
- A note becomes a folder when it gets its first sub-note (`Title.md` moves to `Title/index.md`). It stays a folder
  after its last sub-note goes, so sync tools don't see the note move back and forth. Both forms are always read.
- `_attachments/` holds the files of the notes in the same folder. The name is reserved: a note or project titled
  `_attachments` is stored as `_attachments (note)`.
- Only `.md` files are notes. Other files outside `_attachments/` are left alone and not shown.
- Skipped entirely: names starting with `.` (`.git`, `.obsidian`, `.mindmax` except its trash), editor temporary
  files (`~$*`, `*.swp`, `*.tmp`, `.*.mindmax-tmp`) and symbolic links that point outside the notes folder.
- **Trash** moves a note's files under `.mindmax/trash/`, recording the original path so Restore puts them back.
  Delete forever removes them from there.

### What lives where

| Data | Where |
| --- | --- |
| Notes, sub-notes, projects, attachments, images, meeting audio, transcripts and minutes | The notes folder |
| Version history (F5), favorites, recents, manual sidebar order, AI settings, the search, semantic, task and decision indexes, meeting job state | The app data folder: `~/Library/Application Support/Mindmax/` on the Mac, `MINDMAX_DATA_DIR` on the server. Mac provider keys stay in the Keychain |

Deleting the app data folder loses history, favorites, recents, manual order and AI settings. Everything else is
rebuilt from the notes folder.

## 3. File and folder names

- The name is the title in Unicode NFC, plus `.md` for a file.
- `/ \ : * ? " < > |` and control characters become `-`. Leading dots, and trailing spaces and dots, are removed.
  Windows device names (`CON`, `PRN`, `AUX`, `NUL`, `COM1`–`COM9`, `LPT1`–`LPT9`, in any case) get ` (note)`
  appended. An empty title becomes `Untitled`. Names are cut to 200 bytes of UTF-8 at a character boundary, which
  leaves room for ` (12)` and `.md` within the 255-byte limit.
- Siblings collide when their names match **ignoring case and Unicode normalisation**, as on macOS and Windows by
  default. The later one gets ` (2)`, ` (3)` and so on.
- When the name is not exactly the title (any change above), the exact title is written to front matter as `title`.
- **Reading:** the title is front matter `title` when present, otherwise the file or folder name without `.md`. A
  file renamed outside Mindmax is therefore retitled.
- **Renaming in Mindmax** renames the file or folder, using a temporary name for case-only changes, then updates
  links (section 7).
- Project folders and attachment names follow the same rules. Attachments get ` (2)` on a collision inside
  `_attachments/`.

## 4. Front matter

YAML between `---` lines at the very start of the file.

| Key | Meaning |
| --- | --- |
| `mindmax-id` | The note's UUID. Stable through renames and moves; history and links follow it |
| `title` | The exact title when the file name cannot hold it (section 3). Also read from files other tools wrote |
| `mindmax-icon` | The note icon (an emoji) |
| `mindmax-attachments` | The note's attachments as paths relative to the note's file, in panel order |
| `mindmax-templates` | `true` on the Templates note (D4) |

- A file without `mindmax-id` gets an ID in the index. The ID is written into the file at its next save, never just
  because the file was read.
- Two files with the same `mindmax-id` (a copy from a sync tool, a Finder duplicate, a Git conflict): the first one
  seen keeps the ID. The other is flagged as a possible conflict copy (F4) and gets a new ID if the person keeps it.
- Every other key (`tags`, `aliases`, `date`, …) is kept byte for byte, in place. A save replaces only the lines of
  Mindmax keys whose value changed, and appends new Mindmax keys at the end of the block.
- Front matter that is not valid YAML is kept exactly. The note is read normally with its ID from the index, and
  saves never touch that front matter.

## 5. Blocks

Canonical spacing: one blank line between blocks, LF line endings, one final newline.

| Node | Markdown |
| --- | --- |
| paragraph | Inline text (section 6). Empty paragraphs are not written, so blank lines added for spacing do not survive; an empty note has an empty body |
| heading | `#` to `######` (levels 4–6 need schema version 6, section 11) |
| bulletList | `- item`; nested lists indented two spaces |
| orderedList | `1. item`, numbered from `start`; continuation lines indented to the text |
| taskList, taskItem | `- [ ] text` or `- [x] text`; owner and due date as fields at the end of the first line: `[owner:: Asha] [due:: 2026-12-10]` |
| blockquote | `> ` on every line |
| callout | `> [!NOTE]`, `[!TIP]`, `[!WARNING]` or `[!CAUTION]` (risk) on its own line, then the content as `> ` lines |
| decision | `> [!DECISION]`, `[!CONDITIONAL]`, `[!REJECTED]`, `[!PROPOSAL]` or `[!QUESTION]` (open), followed by the date if set; the text on the next line; then `> [condition:: …] [replaces:: …]` when set |
| toggle | `<details>`, `<summary>` with the title, a blank line, the body, a blank line, `</details>` |
| codeBlock | Backtick fence longer than any backtick run inside, with the language (`mermaid` included) |
| horizontalRule | `---` |
| table | GFM pipe table; the first row is the header; `\|` for a pipe (also inside code), `<br>` between a cell's paragraphs and `<br/>` for a line break inside one; a merged cell is followed by empty cells so columns stay aligned |
| meetingBlock | A fenced `mindmax-meeting` block (section 8) |
| image (D13) | `![alt](_attachments/photo.png)` |
| markdownSource (new) | The original Markdown, unchanged (section 9) |

Examples:

````markdown
---
mindmax-id: 3f0c1d1e-8a54-4c1b-9d2e-6b7a0c9e4f21
mindmax-icon: "🚀"
tags: [launch]
---

## Next steps

- [ ] Send the deck to finance [owner:: Asha] [due:: 2026-12-10]
- [x] Book the review room

> [!WARNING]
> The vendor contract renews on 1 January.

> [!DECISION] 2026-12-04
> Ship the beta on Friday.
> [condition:: QA signs off] [replaces:: Ship the beta on Monday]

<details>
<summary>Background</summary>

The beta was moved twice in November.

</details>

See [Risks](Risks.md) and [the journal](../../Journal/index.md).
````

Notes on reading:

- Task fields are recognised only at the end of a task's first line, in either order. A `due` that is not a real
  `YYYY-MM-DD` date stays text. `]` inside an owner name is written as `\]`.
- `[!IMPORTANT]` reads as a warning callout. Unknown markers such as `[!INFO]` stay an ordinary quote, with the
  marker kept as text.
- A toggle is recognised only in the exact shape above (`<details open>` is accepted too). Any other HTML block is
  kept as source (section 9).
- In a table, merged cells and column widths cannot be stored. Mindmax does not create them in folder mode, and an
  older note that has them loses them when it moves into a folder; F11's report lists these notes.

## 6. Inline text

- Bold `**…**`, italic `*…*`, strikethrough `~~…~~`, code in backticks, underline `<u>…</u>`, a line break as `\` at
  the end of the line, links as `[text](destination)`.
- **Minimal escaping:** a character is escaped only when leaving it would change how the line parses (a `*` that
  would open emphasis, `#` or `1.` at the start of a line, a `[` that would start a link). Today's exporter escapes
  all punctuation; F1 replaces that.

## 7. Links between notes

- Inside the document an internal link stays `#note=<id>`, so it survives renames. In the file it is a relative
  path with spaces written as `%20`: `[Risks](Risks.md)`, `[the journal](../../Journal/index.md)`.
- Reading resolves relative paths and the wikilinks `[[Title]]` and `[[Title|label]]` (as the P2.5 importer does).
  A wikilink remembers its form (`#note=<id>&form=wiki`) and is written back as a wikilink. A relative link to a
  missing file stays a link with its relative destination; a wikilink to a missing note stays text.
- Links Mindmax creates are relative Markdown links, which work on GitHub and in Obsidian.
- **Renaming or moving a note rewrites the links that point to it.** Each rewrite is an ordinary save with the same
  outside-change check (section 10). A note that changed outside Mindmax, or is open with unsaved edits, is skipped
  and listed for the person.

## 8. Meetings and attachments

````markdown
```mindmax-meeting
id: 2b0d7c44-61f3-4c0e-a4f2-0b7e1d9c3a55
files: _attachments/Weekly sync 2026-12-07
```
````

- The meeting folder holds `meeting.json` and, when the server has audio, `audio/`. The audio directory keeps
  the original encoded chunks. The versioned JSON records their order and checksums, title, date, transcript
  segments with times and speakers, corrections, and the minutes note's ID. Audio is deleted when retention
  expires (P4.8). The transcript stays. Mac-only recordings follow the existing local retention rule until
  uploaded to the workspace.
- Minutes stay a child note made of tables.
- Job state (queued, running) lives in app data. An interrupted job restarts from the audio.
- Attachments live in `_attachments/` and are listed in their note's `mindmax-attachments`. A file there that no
  note lists is left alone. **`files-gc` never deletes anything in the notes folder.** Only Delete forever and
  meeting audio retention remove files there.

## 9. What Mindmax cannot represent

- **Kept as a `markdownSource` block:** raw HTML blocks (other than the toggle shape), footnote definitions, `$$`
  math blocks, `![[…]]` embeds, block-level `%%…%%` comments, paragraphs with inline HTML other than `<u>`, and
  anything the note schema rejects, such as a table wider than 8 columns. The block shows as editable Markdown
  source and is saved exactly as typed.
- **Read as ordinary text and written back unchanged:** syntax other tools use that CommonMark treats as text, such
  as `==highlight==`, `#tags`, inline `$x$` math, `[^1]` references and Dataview fields outside tasks.
- **Spelling that changes only when its block is edited:** `*` or `+` bullets become `-`, `__bold__` becomes
  `**bold**`, underlined (setext) headings become `#` headings, reference-style links become inline links,
  `[!IMPORTANT]` becomes `[!WARNING]`, Obsidian's folding `[!NOTE]-` becomes `[!NOTE]`, `<details open>` becomes
  `<details>`, and a two-space line break becomes `\`.
- **Read-only:** a file over 4 MiB or 200,000 nodes, or not in UTF-8, opens as source and is never rewritten.

## 10. Encoding and saves

- UTF-8. A byte-order mark and CRLF line endings are kept if the file had them.
- A save writes `.<name>.mindmax-tmp` in the same folder and fsyncs it. It then checks that the file's hash still
  matches the one last read, renames the temporary file over the note, and fsyncs the folder. A hash mismatch is a
  conflict that keeps both versions (F3).

### Folder setup and conflict recovery (F3)

- First-account setup includes `notesFolder`, an absolute path on the server.
  `GET /api/v1/session` suggests `defaultNotesFolder` while setup is required.
  Setup creates the chosen directory if needed and indexes it before it creates
  an active session. Existing accounts keep their current storage until migration.
  Server operators can pin the folder with `MINDMAX_NOTES_DIR`. If unset, the
  macOS server suggests `~/Documents/Mindmax` and other hosts suggest a `notes`
  directory under `MINDMAX_DATA_DIR`. Include the chosen folder in backups.
- In a folder workspace, a save is acknowledged after the Markdown and its
  SQLite index state are durable. An interrupted change is recovered using the
  transaction record under `.mindmax/` before further writes. Setup, browsing
  and recovery never normalize Markdown merely because it was read.
- The folder path is on the machine running the Mindmax server. A server install can
  supply a path on that host. The local Mac app can offer the system folder picker
  when it runs the server locally. Its suggested folder is `~/Documents/Mindmax`.
  Opening the folder indexes the Markdown already there and leaves it untouched.
- Keep the rejected save as a Markdown draft under `.mindmax/conflicts/`. Keep the
  outside version at its note path. The conflict view offers the outside version
  and a way to keep the editor draft as a separate note. No action in this view
  replaces the outside version with the draft.
- Never follow a symlink as a Note or Project entry. A file that cannot safely be
  rewritten, including invalid UTF-8, is read-only. Conflict drafts and interrupted
  temporary files are excluded from normal note discovery.

### Outside changes (F4)

- macOS uses kqueue notifications and Linux uses inotify. A periodic scan catches
  missed notifications and folders outside the macOS descriptor budget.
  A change must settle across two observations before it is indexed. The scan checks
  the file identity and size and never writes Markdown. A file that changes during
  the scan is tried again after it settles.
- The server indexes additions, edits, moves and removals. A valid `mindmax-id`
  follows the file. For files without an ID, the index uses the path, file identity
  or an unambiguous content match. An outside deletion removes the note from the
  tree. If the file returns, its identity is recoverable. Outside deletion creates
  no copy in Mindmax Trash.
- Sync conflict copies are separate notes and carry a review notice. Mindmax keeps
  the original note's identity when its original path is still present. Detection
  uses shared IDs, recognizable conflict names and identical numbered copies. Git
  merge markers outside code fences open as read-only source until resolved on disk.
- A clean open editor refreshes when the on-disk revision changes. An unsaved or
  pending editor draft stays open beside the file version, including through a
  browser reload when device saving is available. The user may keep their draft as
  a separate note, download it or explicitly open the file version. An outside
  deletion keeps any unsent draft available to copy or download.

## 11. Note schema version 6

- Heading levels 4–6.
- `markdownSource`: a block holding text only, no marks, saved verbatim.
- `image` (D13): lands with F1, or until then a paragraph containing an image is kept as a source block.
- The `&form=wiki` suffix on internal links is a link destination, not a schema change.

The server validator, editor, device store and shared Go/web fixtures change together.

## 12. What changes elsewhere

- Per-note `.md` download, the P2.7 Markdown zip and Git sync (P2.8) all write this format. F8's zip is the folder
  itself, so the separate Markdown export converter goes away, and Git sync commits the notes folder.
- The Markdown import (P2.5) uses this reader. Importing a folder means copying it in. The Notion import writes this
  format.
- Today's exporter forms change: task `(owner: X, due: …)` becomes fields, `**Decision:**` becomes `[!DECISION]`,
  `Meeting: Title — minutes` becomes the fenced block, and the two-space line break becomes `\`.

## 13. Verification (the F1 gate)

- Shared fixtures (a `.md` and a `.json` per case): every node and mark, every spelling in section 9, front matter
  cases and file names.
- Go and web both show `parse(md) == json` and `write(json) == md`, byte for byte.
- Saving any corpus file without edits gives identical bytes. Editing one block changes only that block's bytes.
- The corpus covers hand-written files, a sample Obsidian vault, GitHub READMEs, Hindi and Hinglish text,
  Devanagari file names, and Windows-reserved and colliding names.
- Existing notes exported from PostgreSQL (F11) read back to the same document, apart from the documented losses
  (merged cells, column widths, empty paragraphs).

## 14. Choices confirmed by the owner (7 December 2026)

The owner accepted all six as proposed. The alternatives are kept here for the record.

1. Task owner and due date as Dataview fields `[owner:: Asha] [due:: 2026-12-10]`, which Obsidian's Dataview plugin
   reads. The alternative is the Obsidian Tasks style `📅 2026-12-10` for the date.
2. Toggles as `<details>`, which GitHub renders. The alternative is Obsidian's foldable callouts.
3. Decisions as `[!DECISION]`-style callouts.
4. Attachments in one `_attachments/` folder per folder of notes, listed in each note's front matter.
5. Links written as relative Markdown links rather than wikilinks.
6. Favorites, recents and manual sidebar order kept in the app data folder, so they don't sync and the sidebar
   falls back to alphabetical order on another machine. The alternative is storing order in front matter so it
   travels, at the cost of rewriting several files on every reorder.

## 15. Markdown shortcuts and clipboard (F6)

See the [storyboard](design/markdown-shortcuts-storyboard.md). The shared
editor on web and macOS uses the existing block styles and keyboard controls.

- At the end of a paragraph containing only a fence, Space or Enter opens a
  plain or D1-language code block. Apply the same triggers to a callout marker
  in a quote and to `[ ]`, `[x]` or `[X]` at the start of a paragraph or list
  item. The callout kinds are note, tip, warning (including important), and risk
  (including caution).
- Enter on a complete pipe row of two to eight columns creates a header and
  an empty data row. The cursor moves to the first data cell. A backslash
  before a pipe keeps it inside the cell.
- Each conversion is a separate undo step. Undo returns to the typed marker
  and its original list or quote context. If the marker starts a standalone
  quote or list, undo restores the literal Markdown.
- A composition in progress, including Enter used by the input method to
  accept candidate text, cannot trigger a shortcut. Ending composition does
  not retroactively transform the text.
- Ordinary plain-text Markdown paste uses the browser reader and inserts one
  undo step. Clipboard HTML uses the editor's normal rich-paste path. Code and
  Markdown source blocks receive literal text. Explicit plain paste bypasses
  Markdown even when the clipboard payload has no HTML.
- Clipboard text supplies document blocks only. Front matter and unsupported
  source can be preserved as Markdown source. Paste does not assign the
  existing note a new ID, attach files, or import meeting records. Relative
  links stay relative and unresolved wiki syntax stays literal.

## 16. Standalone Markdown documents (F7)

See the [storyboard](design/open-markdown-storyboard.md). Finder, Open With,
Dock drops and File → Open open individual Markdown windows on the Mac.
Chromium uses a browser-selected writable file handle. Safari and Firefox
lack this in-place picker. The standalone editor runs on the client and uses
the same F1 parser and span rewriter as the vault.

- The opened file stays at its existing location. Editing its body leaves its
  front matter, ID and unchanged block bytes intact. Opening a document or
  saving unchanged content does not write. Folder settings, accounts,
  attachments and meeting records are outside this document window.
- Keep UTF-8 BOM and consistent line endings. Mixed line endings, invalid UTF-8,
  oversized or unsupported documents, and unresolved Git merges open read-only
  when the editor cannot preserve the source. Refuse a proposed save if its
  generated blocks cannot be read back with their meaning intact.
- Compare with the original bytes before publishing. On macOS, use a synced
  sibling file and verify the displaced original as part of atomic replacement.
  Chromium checks the handle again just before committing its staged write.
  The browser API offers no atomic comparison with competing disk writers.
- Refresh clean editors when the selected file changes. Keep a dirty draft
  in the editor on conflict, removal or write failure. Allow saving a draft copy
  and explicitly opening the disk version. Prompt before closing a dirty
  window. File contents never go through a Mindmax server.
