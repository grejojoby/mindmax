# Keyword search contract (P3.2)

26 November 2026 · Built: lexical search over the notes a person may read, with snippets, in the web app (and so the
Mac app's web view). Code: migration `0018_note_search.sql`, `internal/search`, web `src/search/`. Semantic and hybrid
search (P3.3–P3.4) and AI answers (P3.5) are not built.

## What is searched

- **Scope:** the person's own live notes, plus notes live-shared with them by an active owner (the shared note, and
  its live sub-notes when the share includes them). Trashed notes, history versions, other accounts' notes and revoked
  shares never match; revoking a share removes its notes from the next search.
- **Text:** the note title plus every text node of its document (`mindmax_note_text`, capped at 250,000 characters).
  Meeting minutes are notes, so they are searched. **Files attached to a person's own notes are searched too** (L5
  stage 1, below).
- **Always current:** `notes.search_vector` is a generated column, so an edit is searchable at once and old text stops
  matching. Adding it **rewrites the notes table once** on upgrade (time grows with note count; unmeasured at 100k).

## Matching and language

- Two PostgreSQL text-search configurations are combined: `simple` keeps each word as written (Devanagari Hindi with its
  vowel signs, Romanised Hinglish, names, codes) and `english` adds stems (meetings → meet). Titles weigh more (A) than text (B).
- A query is split into up to 8 words of letters, combining marks and digits (punctuation and operators are dropped, so
  query syntax is never interpreted). A note matches when **every word starts a word** in it (`simple`, prefix: results
  while typing), **or** the whole query matches the English stemmed index. Ranked by `ts_rank_cd`, then most recently updated.
- There is no transliteration: Hindi typed in Roman script does not find Devanagari text, and the reverse. No fuzzy
  matching for typos. Hindi stemming is not applied (only exact words and prefixes). Relevance has not been evaluated on
  real multilingual notes (P3 checkpoint).

## Text inside files (L5 stage 1)

27 November 2026 · migration `0032_file_text.sql`, `internal/filetext`, `search.ownFiles`.

- **Extraction happens on this server**, never through an AI provider: `.txt`/`.md`/`.csv` files directly; PDFs with
  `pdftotext` (poppler) and PNG/JPEG/GIF images with `tesseract` OCR when those tools are installed (the Docker image
  includes both, with English and Hindi OCR: `MINDMAX_OCR_LANGUAGES=eng+hin`; elsewhere `eng` by default). Tools run
  with the file on stdin, no shell, a 2-minute limit and at most 4 MB of output; text is cleaned and capped at
  1,000,000 characters per file.
- A background worker handles each attachment once and records its outcome (`indexed`, `empty`, `unsupported`,
  `no_tool`, `failed`, `over_budget`). A file recorded `no_tool` is retried after its tool is installed.
- **Budget:** at most `MINDMAX_FILE_TEXT_BUDGET` extracted characters per workspace (default 50,000,000); files beyond
  it are not indexed. Deleting a file deletes its text; files of trashed notes are not searched.
- **Results:** a note whose files match is listed once, ranked a little below the same words in note text, with
  `file` (the file name) and a snippet from the file. A note that also matches in its own text is listed as a note
  match. Project scope applies. Files of notes shared with the person, offline search and meaning search do not
  include file text yet. OCR and PDF quality (including Hindi) is unmeasured.
- Web: the result line reads "· in the file <name>".

## API and UI

`GET /api/v1/search?q=…&limit=…` (session; limit ≤ 50, default 20) → `{results: [{noteId, title, snippet, updatedAt,
shareId?, ownerName?, file?}], words}`. A snippet is plain text in which matched words sit between `\u0002` and `\u0003`; the
client renders them as `<mark>` text, never as HTML.
`project=<UUID>|none` (P7.4) limits keyword and meaning results to that project's notes, or to notes outside every
project, and leaves out notes shared with the person; an invalid value is 400. With a project selected in the sidebar
the web app searches inside it and shows "In “Name”" with **Search everywhere**; Ask AI answers from the ticked
results, so it is scoped the same way. Offline search is not scoped (the device does not store projects).
Web: a search field at the top of the sidebar (⌘K / Ctrl+K), results as you type (200 ms debounce) in a Search area,
Enter opens the first result, Escape clears. A shared result opens read-only in Shared with me.
**Offline**, the same field searches the notes saved on this device (same word-prefix rule, no stemming) and says so.

## Tested

`internal/search`: English words, prefixes and stems; Hindi words and prefixes; Hinglish; title ranking; snippet
markers; operators as text; cross-account isolation; edits searchable at once and old text gone; trash excluded;
shared notes with and without sub-notes and removal on revocation. Web `search.test.mjs` (snippet segments, words,
offline search). Browser pass on a throwaway server: Hindi prefix, Hinglish, Enter, ⌘K, Escape.
