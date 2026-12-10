# Markdown shortcuts and paste verification

10 December 2026 · F6

- The web tests exercise each shortcut on a ProseMirror document, including
  undo, cursor placement in a table, active composition and unsupported
  syntax. The clipboard reader and Go file reader share Hindi, callout,
  decision and table fixtures.
- Chromium exercised typing, clipboard events, literal paste and ⌘Z in the
  shared editor with a disposable account. Undo recovered the original
  `-`, `+` and `*` list markers. An inline paste with a heading split
  the existing paragraph and one undo restored the two sides as one line. The DevTools input protocol sent
  Hindi marked text, updated it to `नमस्ते`, and committed it. Enter reached the
  editor with `isComposing=true` during a separate marked task-marker probe.
  The editor kept the marker literal when composition ended.
- A macOS WKWebView harness used AppKit keyboard events and WebKit's native
  paste actions with a temporary pasteboard value. It checked code and table
  conversion, caret placement, one-step undo, Markdown paste and literal
  paste. Cocoa's text input client delivered trusted composition events for
  `नम` and `नमस्ते`. A marked task marker stayed literal both during Enter
  and when committed.
- Both clients saved pasted Hindi headings, checked tasks and relative links
  as Markdown in their disposable notes folder.

The automated harness could not select the macOS Hindi Transliteration input
source. These tests exercise the browser and WebKit composition paths using
Hindi marked text. They do not cover the system candidate picker or typing
on a physical Hindi keyboard.
