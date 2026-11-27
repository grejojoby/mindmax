# Mac app: the web app offline inside WKWebView (L1)

27 November 2026 · macOS 27.2, WebKit as shipped with it · disposable server and database on this Mac ·
probe: [`evals/macos/webview-offline-probe.swift`](../../evals/macos/webview-offline-probe.swift)

**Question.** The Mac app hosts the web app in a `WKWebView`. Does the web app's offline shell (a service worker)
and device store (IndexedDB) work there, or does the app only show "Can't reach your Mindmax server" without a
network? The parity ledger had guessed that service workers would need app-bound domains, which allow only fixed hosts.

**Method.** A small AppKit program creates a `WKWebView` the way the app does (`MindmaxMac/WebWorkspaceView.swift`,
default configuration, no app-bound domains), loads the server, signs in with a test account, saves a note through the
API, reloads, opens the note, then the server process is stopped and the page is loaded again. The probe reads the
page text at each step.

**Result (passed).**

| Step | Seen |
| --- | --- |
| Service worker API, secure context (`http://127.0.0.1`) | Available; `/sw.js` registers and controls the page from the next load |
| Server stopped, page loaded again | No navigation error: the shell comes from the service worker; the top bar says **Offline** |
| Note list offline | The note opened while online is listed from the device copy |
| Opening the note offline | First click: "Finishing background save. Try opening the note again in a moment."; second click, a few seconds later: the content, with **Offline · Saved locally** |

So app-bound domains are **not** needed on macOS: the offline shell and device store work in the app's web view for
whatever server the person configures. The "Can't reach your Mindmax server" screen now appears only when the shell
has never been loaded on this Mac (first launch without a network), as in a browser.

**Not covered.** Editing offline and syncing back were not driven in the Mac web view (the same code is covered by the
web offline tests and browser passes). The first-click "finishing background save" notice also appears in browsers
right after a reload; it is the web app's existing single-writer guard, not a Mac difference. A real app bundle,
signed and notarized, and the app's persistent data store (`.default()`) were not used: the probe uses a
non-persistent store within one process. Sleep and relaunch behaviour were not tested.
