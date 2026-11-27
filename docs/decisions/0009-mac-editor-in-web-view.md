# 0009 — The Mac app keeps the web editor in a web view

27 November 2026 · **Status: decided for L1, to be revisited with measurements before L2.** Supersedes the informal
choice of 23 November 2026 recorded only in [parity](../parity.md).

## Decision

The macOS app hosts the whole web app, including the TipTap editor, in a `WKWebView` confined to the configured
server, with native code only where the browser cannot reach (recording, system audio, on-device speech and minutes,
Keychain, Sarvam). A native editor is **not** built in L1.

## Why

The plan asks to decide from editing fidelity, accessibility, memory and Hindi keyboard behaviour.

- **Fidelity.** The web view runs the same editor and document schema as the browser, so every block, mark,
  meeting block, table, task and attachment behaves the same and round-trips through the same save path. A native
  editor would need a second implementation of the document schema (versions 1–3), validation and conflict recovery,
  and every new block twice.
- **Offline.** The web app's offline shell and device store work inside the app's web view
  ([evaluation](../evaluations/macos-webview-offline.md)), so notes stay readable and editable without a network on
  the same terms as a browser.
- **Parity rule.** One editor keeps web and Mac identical by construction, which is what the
  [parity ledger](../parity.md) asks for.

## What is not known yet

- **Hindi input.** Typing Hindi (Devanagari InScript and phonetic input sources) in the editor inside the web view
  has not been tried by a person. Safari/WebKit composition events drive TipTap here, as in Safari.
- **Accessibility.** VoiceOver in the web view has not been checked; the web app's in-page checks
  (`scripts/a11y-check.js`) passed in Chrome only.
- **Memory.** The web view's WebContent process size with a long note open has not been measured against a native
  text view.

These three are the gate for revisiting this decision. If any fails in a way the web editor cannot fix, the fallback
is a native editor for the affected part only (for example plain-text notes), not a second full editor.
