# Editor experiment verification

11 November 2026 · P0.1 remains in progress

## Implemented slice

A React/Tiptap editor stores notes and pending save requests in IndexedDB. A loopback-only Go scratch server persists revision-checked saves and replay records together. Conflicts retain both versions and offer explicit recovery choices. This is an experiment using synthetic content; it is not the production self-hosted server.

## Automated checks

- 11 Go tests pass with the race detector. They cover durable retry after restart, competing edits, mutation-ID reuse, failed writes, input and size limits, invalid disk state, private responses, host/origin restrictions and the supported document grammar.
- 11 frontend tests pass. They cover pending-request recovery, preserving both conflict versions, saving a copy, newer local edits during retries, clean-server refresh versus dirty local state, failed persistence, malformed responses, schema-invalid documents, exact response revisions and valid links.
- Go vet and the server build pass.
- The production-mode editor asset build passes. After the tab safeguard, its approximately 646 kB JavaScript bundle produces a Vite size warning; this disposable spike has not been optimized for the release performance budget.
- npm's official-registry audit reported zero known vulnerabilities after dependency updates. This is not a security certification.

## Browser walkthrough

This initial manual record is retained for provenance. The later
[repeatable browser evaluation](evaluations/editor-recovery.md) adds two
same-origin isolated browser contexts, a verified 320 px viewport, exact lost
response retries, all conflict choices, server restart, synthetic composition,
and a single-writer safeguard for same-profile tabs. It supersedes the initial
two-profile and viewport gaps below. The [Yjs comparison and sync decision](decisions/0001-offline-sync.md)
are also complete as experiments.

Used the built-in browser because the Aside connection was unavailable. Synthetic notes were kept outside the repository.

1. Created a note containing Devanagari and Roman Hinglish, saved locally, synced, and reloaded.
2. Used separate localhost and 127.0.0.1 origins as isolated browser stores against one local server. Downloaded the note in the second store and saved a different edit.
3. Edited the first store's older copy and synced. The conflict view displayed both complete text versions.
4. Reloaded while conflicted; both versions remained available.
5. Saved the local version as a new note while retaining the original conflict.
6. Disabled the first tab's network, edited the recovered note, and observed Saved on device. Restored the network and observed Saved to server after explicit Sync.
7. Inspected the narrow editor layout at its actual 430 CSS-pixel viewport. Sync remained visible and document width did not overflow. A requested 320-pixel override did not apply to this tab, so that application viewport is not claimed as tested. The separate design gallery was checked at 320 pixels.
8. Restored normal network and viewport settings. Closed the second test tab.

The walkthrough found that changing Tiptap editability emitted a content-update event, incorrectly marking a synced note dirty. Disabled that event for lock/unlock changes and verified the save state remains Saved to server. Review also found malformed document trees/mark sets could be acknowledged and fail to render; added server grammar checks and actual client editor-schema validation with regressions.

## Still required for P0.1 and release

- A human usability walkthrough and real-device coverage beyond automated isolated browser contexts.
- Native OS Hindi keyboard/IME verification; the automated composition check does not prove native keyboard behavior.
- Offline app-shell caching: this prototype supports editing an already loaded page, not opening a fresh page without the server.
- Production identity/authorization, PostgreSQL persistence, safe upgrades and backup recovery. The prototype now prevents concurrent participating tabs from editing the same browser store.
- Full keyboard/screen-reader/zoom testing and measured resource targets. The 320-pixel automated overflow check is complete for the tested editor state.

No AI provider, speech accuracy, meeting pipeline, project feature, Docker package, native Linux installer or Apple client is complete because this experiment exists.
