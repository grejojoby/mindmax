# Editor prototype

Disposable, local-only P0.1 spike. Use synthetic content only: there is no production authentication, account isolation, encryption, sharing, or deployment hardening. This is not the application.

From the repository root, start the local prototype server as described in its README. In this directory:

```sh
npm ci
npm run dev
```

Open the loopback URL printed by Vite. Its `/api` proxy targets `127.0.0.1:8787`. For a built version served by the prototype server, run `npm run build`; run checks with `npm test`. Package lifecycle scripts are disabled in `.npmrc`.

Create and edit notes locally; Sync sends the selected note. Load server notes retrieves notes not yet present on this device. Changes and pending requests persist in IndexedDB before a save/sync claim. A lost response retries the same mutation ID. Conflicts preserve both versions and offer explicit choices. After keeping this device version, press Sync again. A saved copy is a separate unsynced note; the original conflict remains.

Offline editing works while the page is loaded, subject to browser storage availability. There is no offline app shell or guarantee that a fresh page load works without network access. Browser storage may be cleared. This spike is not a backup or security boundary. It does not synchronize automatically, merge text, delete, share, handle multi-tab concurrent editing, or resolve account isolation. Hindi IME testing, two-profile browser fault testing, and the comparison with a Yjs approach remain pending.
