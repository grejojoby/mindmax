# Editor prototype

Disposable, local-only P0.1 spike. Use synthetic content only: there is no production authentication, account isolation, encryption, sharing, or deployment hardening. This is not the application.

From the repository root, start the local prototype server as described in its README. In this directory:

```sh
npm ci
npm run dev
```

Open the loopback URL printed by Vite. Its `/api` proxy targets `127.0.0.1:8787`. For a built version served by the prototype server, run `npm run build`; run checks with `npm test`. Package lifecycle scripts are disabled in `.npmrc`.

Create and edit notes locally; Sync sends the selected note. Load server notes retrieves notes not yet present on this device. Changes and pending requests persist in IndexedDB before a save/sync claim. A lost response retries the same mutation ID. Conflicts preserve both versions and offer explicit choices. After keeping this device version, press Sync again. A saved copy is a separate unsynced note; the original conflict remains.

Offline editing works while the page is loaded, subject to browser storage availability. There is no offline app shell or guarantee that a fresh page load works without network access. Browser storage may be cleared. This spike is not a backup or security boundary. It does not synchronize automatically, merge text, delete, share, or resolve account isolation. One tab per browser profile and origin can open the editor at a time; another must reload after the writer closes. Browsers without Web Locks cannot open the editor. Native OS Hindi IME testing remains pending. See the [sync comparison](../sync-comparison/README.md) and [architecture decision](../../docs/decisions/0001-offline-sync.md).


## Browser recovery evaluation

From this directory, run `npm ci --ignore-scripts`, `npm run build`, then `npm run test:browser`. The test uses Playwright Core and the installed Google Chrome at `/Applications/Google Chrome.app/Contents/MacOS/Google Chrome`; set `CHROME_PATH` to another Chrome/Chromium executable if needed. It builds the scratch Go server using the workstation Go path (or `GO_BINARY`), refuses an occupied port 8791, and creates then removes a unique state directory under `/private/tmp`. It uses two isolated browser contexts at the same origin and does not touch the preview on 8787. The built assets must be current. See `docs/evaluations/editor-recovery.md` for results and limits.
