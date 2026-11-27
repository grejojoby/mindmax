# Supported platforms

27 November 2026. "Tested" means exercised by this repository's tests or recorded checks, not a release
qualification.

| Component | Supported | Tested | Notes |
| --- | --- | --- | --- |
| Server, Docker | linux/amd64, linux/arm64 images ([docker.md](docker.md)) | arm64 (Apple silicon Docker); amd64 not run here | One image with the web app; bundled PostgreSQL or an existing one. |
| Server, native | Linux with systemd: Debian 12+, Ubuntu 22.04+ ([linux.md](linux.md)) | Debian 12 container without systemd (arm64) | Static Go binary; no other runtime. |
| Database | PostgreSQL 16+ with pgvector 0.8+ | PostgreSQL 17 + pgvector 0.8.1 | An admin creates the `vector` extension once. |
| Web app | Current Chrome, Edge, Firefox, Safari | Chromium-based browser; 320 px and desktop widths | Offline needs IndexedDB, Web Locks and a service worker (HTTPS or localhost). |
| Mac app | macOS 26 (Tahoe) on Apple silicon | Unit tests; app built and ad-hoc signed | Hosts the web app; native recorder and on-device speech. |
| iPhone / iPad | Not yet (L2) | — | |

Languages: the interface is English. Notes, search and meetings handle English, Hindi (Devanagari) and Hinglish, but
the quality of speech and AI output for them has not been measured (V1, P0.3).
