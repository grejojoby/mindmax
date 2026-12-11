# Standalone Markdown editing (F7)

11 December 2026. Tested with disposable files and a separate macOS app bundle.

## Source preservation

- The standalone round-trip test exercised 46 Markdown fixtures. Each unedited
  save returned the original bytes. Appending a paragraph kept the original
  source blocks, including hand-written, GitHub-style and Obsidian-style
  Markdown.
- Editing one paragraph in a CRLF file with a UTF-8 BOM preserved the front
  matter, blank lines, raw HTML and the original spelling of emphasis.
  Converter tests also rejected invalid UTF-8, mixed line endings, oversize
  input and unresolved Git conflict markers outside code fences.

## macOS

- LaunchServices delivered a selected `.md` file to the packaged fixture app.
  The file opened in its own window without changing the source. Choosing a
  second Markdown file through **File → Open** opened a separate window.
- A bundled WKWebView harness exercised the production editor and file bridge.
  Saving changed only the target paragraph. An outside save refreshed a clean
  editor. A second outside save while editing kept the draft in the window
  and the outside version on disk.
- Native tests covered a save with unchanged bytes, preservation of permissions,
  updated modification time, a competing write at the atomic replacement,
  removal and a symlink replacement.
- A physical Dock drop and a sandboxed app using Apple-issued security-scoped
  bookmarks are still to be qualified. The ad-hoc developer bundle runs
  without the App Sandbox entitlement.

## Chromium

- The standalone route used a real File System Access handle from the browser's
  origin-private file system. The smoke test supplied this handle at the picker
  boundary. It verified exact bytes after saving, clean refresh and retention of
  both the unsaved draft and the outside version during a conflict. Explicitly
  opening the disk version after confirming discard loaded the outside revision.
- A web test injected an outside write between staging and publication and
  verified that Mindmax aborted the staged write. The API has no atomic
  comparison against other disk writers between the last read and commit.
  Safari and Firefox lack the local file write picker.

The Go race suite, 48 Swift tests and 368 web tests passed.
