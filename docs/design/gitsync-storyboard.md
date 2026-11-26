# Git sync — storyboard (web, inherited by macOS)

26 November 2026 · **Status: built, awaiting review.** Text only, in the Settings layout. Behavior: [contract](../gitsync-contract.md).

**Settings → Git sync**, below Export. Intro: "Copy every note, as Markdown with its files, to a Git repository you own.
Mindmax writes only to one folder on one branch, commits only when something changed and never force-pushes. Edits
made in the repository are not brought back."

1. **Not connected:** a form: repository address (HTTPS), user name (optional), access token (password field, "Stored
   encrypted; never shown again, never written to the repository"), branch (`mindmax`), folder (`mindmax`), Sync
   (only when asked, 15 minutes, hourly, 6 hours, daily), and a required checkbox: "I understand that every note and file
   is copied to this repository and leaves this server. Use a private repository." **Connect** stays disabled until it is ticked.
   Without `MINDMAX_SECRET_KEY` an alert says a token cannot be saved and the token field is disabled.
2. **Connected:** the address, branch, folder and schedule; last success; the last run's one-line result ("Pushed
   1a2b3c4: 2 added, 1 removed (40 notes, 3 files).") or its error in an alert; problems as a list. Buttons: **Sync now**,
   **Test connection**, **Pause/Resume**, **Edit**, **Disconnect** (confirm: "Mindmax forgets the address and token.
   What was already pushed stays in the repository.").
3. **Diverged:** the alert reads "The branch changed outside Mindmax, so nothing was pushed. Point Mindmax at a new
   branch, or restore the branch." Editing the branch starts a fresh history there.

Offline: all buttons are disabled with "Git sync needs a connection."
