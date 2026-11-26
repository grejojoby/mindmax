# Git sync contract (P2.8)

26 November 2026 · Built: one-way export of a workspace's notes to a Git repository the person connects, with
settings, a scheduler and "Sync now". Code: `internal/gitsync`, migration `0016_git_sync.sql`, web `src/gitsync/`.

## Behavior

- **One-way, one folder, one branch.** Mindmax writes the [Markdown export](export-contract.md) (P2.7 layout, so it
  re-imports through P2.5) into a folder (default `mindmax/`) on a branch (default `mindmax`). Files outside that folder
  are left alone. Edits made in the repository are not brought back (two-way is out of scope).
- **Commits only on change**, with a message counting added, changed, renamed and removed files. Renames show as Git renames.
- **Never force-pushes.** Each run fetches the branch and builds on its tip. If the branch's history no longer contains
  Mindmax's last commit (it was rewritten or replaced), the run stops with "diverged" and pushes nothing. A push
  rejected because the branch moved during the run is reported; the next run builds on it. A missing branch is created again (reported).
- **Trash:** a trashed note's file is removed from the folder; Git history keeps earlier copies.
- **Files:** every attachment of a live note is included; they are at most 25 MiB each (the attachment limit), so there is no Git LFS. A file that is missing or fails its checksum is left out and listed in the run report.
- **Schedule:** every 15 minutes to 7 days, or only on "Sync now". A background loop checks once a minute. Paused connections never run.
- **Status:** last run, last success, last error (redacted), last commit and the last run report are stored and shown.
- **Disconnect** deletes the address, the token and the working clone; the repository is untouched.

## Credentials and egress

- HTTPS repositories with an access token (user name optional, default `x-access-token`). The address may not carry
  credentials, a query or a fragment. SSH deploy keys are **not built**.
- The token is sealed with the installation key (`MINDMAX_SECRET_KEY`, AES-GCM bound to the account and workspace);
  without the key a token cannot be saved. It is never returned by the API.
- The token reaches `git` only through environment variables (`GIT_CONFIG_*` → `http.extraHeader`), never through
  arguments, the working clone's config, the repository or logs. Git output is redacted (token, its Basic form,
  Authorization headers, URL user info) before it is stored or returned.
- Connecting requires an explicit acknowledgement that note content leaves the server, and the UI advises a private
  repository. Connections are per account and workspace and off until set up.

## API (session, JSON)

`GET /api/v1/gitsync` → `{connected, canStoreToken, config?}` · `PUT` (repoUrl, branch, directory, username, token?,
intervalMinutes, paused, acknowledged) · `DELETE` · `POST /api/v1/gitsync/test` (ls-remote) · `POST /api/v1/gitsync/run` → `{report}`.
Errors: 422 invalid settings, 409 `no_key`/`busy`/`diverged`, 404 `not_connected`, 502 `git_failed` (redacted git message).

## Tested

`TestGitSyncIntegration` against a local bare repository: first push, unchanged run (no commit), status, a README
added outside the folder is kept, rename and trash, a rewritten branch is refused and not overwritten, a new branch,
disconnect; the token is sealed in the database and absent from the repository and the clone's config. Unit tests:
redaction, URL/branch/folder validation; web `gitsync.test.mjs`.

## Not built

SSH deploy keys; HTML output; two-way sync; an opt-in test against a real hosted private repository (needs a token in
`MINDMAX_GITSYNC_LIVE_URL`/`_TOKEN`); a scripted interrupted-push resume test (an interrupted run simply runs again from
the remote tip). The Docker image now installs `git` (not yet rebuilt and deployed).
