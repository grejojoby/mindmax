# Git sync uses the git binary

26 November 2026 · P2.8

Git sync shells out to `git` (installed in the Alpine image next to ffmpeg) instead of embedding a pure-Go Git library.

- **Why:** every hosting provider is tested against `git` itself (protocol versions, redirects, auth quirks); it needs no
  new Go dependency; and the operations are few (fetch, checkout, add, commit, push).
- **Cost:** a ~10 MB larger image and a runtime dependency; the native Linux package (P6.2) must declare `git`.
- **Safety:** credentials go through `GIT_CONFIG_COUNT`/`GIT_CONFIG_KEY_n`/`GIT_CONFIG_VALUE_n` environment variables
  (an `http.extraHeader`), never argv or files; system and global config are disabled (`GIT_CONFIG_NOSYSTEM`,
  `GIT_CONFIG_GLOBAL=/dev/null`), prompts are off, hooks are skipped (`--no-verify`), and output is redacted.
- **Revisit** if the image must shrink further or a provider needs something `git` cannot do non-interactively.
