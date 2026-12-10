# Outside folder changes (F4)

Verification ran 9–10 December 2026 on disposable folder-backed workspaces.

- **Scripted filesystem changes.** The Go watcher test held back an incomplete
  write, then indexed the finished edit. It detected a new project, moves with
  and without a front-matter ID, removal, and return of a file. It kept a sync
  copy independent when the original moved or vanished and opened Git merge
  markers as read-only source. It ignored `.git` and editor temporary files. A
  separate test rejected a scan whose files changed before the index transaction.
- **Real Git pull in the browser.** A clone of a disposable local bare repository
  fast-forwarded after another clone pushed a Markdown edit. The open editor
  displayed the new text without a page reload or a save from the browser.
- **iCloud Drive and macOS WKWebView.** A synthetic note in a disposable iCloud
  Drive directory reported itself as ubiquitous and uploaded. An atomic local
  write refreshed the clean open note. A second write while typing opened the
  conflict view with both the unsent draft and the latest disk text. The outside
  bytes remained intact. The fixture was removed after verification. This test
  exercised the shared editor in WKWebView and local delivery in a real iCloud
  Drive directory. Cross-device cloud delivery was outside the test.
- **Client race checks.** The web tests cover a response arriving after a save
  or note switch, typing during an activity request, and deletion of clean and
  dirty open notes.
