# Folder note history verification

10 December 2026 · F5

- Go integration tests exercised normal saves, changed file content during a
  pending restore, an outside edit accepted after a save conflict, watcher
  snapshots, and a formatting-only rewrite. The history retention test uses a
  fixed clock to cover the 24-hour, 7-day and 90-day boundaries, inactive notes,
  and the first edit to a long-idle note.
- The browser used a disposable SQLite install and opened History after two
  observed outside edits. It compared two earlier versions, then restored one
  block and later a whole version. The Markdown file kept its other paragraph.
  The landing page and History dialog fit at 320 px without horizontal overflow.
- A macOS WKWebView harness signed in, opened a separate fixture note, observed
  an outside edit, compared it against the earlier version, and restored the
  earlier version. The resulting Markdown was read directly from disk.

## Synthetic storage measurement

The probe used the production snapshot table, indexes and pruning SQL on SQLite
3.45.1 with 100,000 synthetic note IDs. Over 90 days, 70,000 notes had two edits,
25,000 had twenty edits across ten sessions, and 5,000 had 120 edits across
thirty sessions. Documents contained three to eight paragraphs and averaged
1,145 bytes of editor JSON. This was a storage experiment with modeled edit
sessions, without live editor traffic or a real workspace corpus.

1,240,000 snapshots added 2,095,902,720 bytes (1.95 GiB) before pruning. The
sweep took 17.1 seconds and retained 615,000 snapshots. The compacted history
added 1,027,678,208 bytes (980 MiB) above the empty-history baseline. Without
compaction, 595,046,400 bytes were reusable SQLite pages after the sweep.
The service reuses freed pages through normal SQLite writes. These measurements
exclude the current notes, their files and the rest of the app index.
