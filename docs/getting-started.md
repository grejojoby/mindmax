# Create your Mindmax account

Open [Mindmax](http://127.0.0.1:9766) and choose **Create your account**.

Enter your name, email, a password of
15–128 characters, and a name for your workspace, then choose **Create account**.
You will be signed in automatically. Keep your password in your password manager.
If it is lost, see [recovering access](admin-recovery.md). Email identifies your local account; this
step does not send email or create an account with an external service.

The first person to complete setup becomes the installation owner. Setup closes
as soon as that account is created; subsequent visitors see **Sign in**. Account
creation happens entirely in the browser, for both Docker and native deployments.

On later visits, use **Sign in** with the same email and password. **Sign out**
revokes that browser's session. Accounts and workspace details survive container
restarts because they are saved in PostgreSQL.

For a native build, set `MINDMAX_DATABASE_URL` as described in
[development](development.md), run `dist/mindmax migrate`, then
`dist/mindmax serve`.

## What you can use now

After signing in, choose **New note**. Add a title and start writing. Use the
slash menu for headings, lists, checkboxes, links and text formatting: type `/`
at the start of a line or after a space, then type a command name. Use the arrow
keys and Enter, or select a command with the pointer. Escape dismisses the menu.
Ordinary slashes in URLs and code keep their normal behavior. Bold and italic
keyboard shortcuts also work.
The app saves after a short pause; **Save** also sends the current changes.
Browser saving starts automatically for your authenticated account. Wait for
**Saved on device** before relying on a reload, or **Saved to server** to confirm
the server received your changes. Saved notes appear in the normal sidebar.

Hover over **Download** to choose **JSON**, **Markdown**, or **Text**. Click or
tap also opens the menu; keyboard users can open it with Enter or an arrow key,
choose a format with the arrows and Enter, and close it with Escape. Downloads
include your current edits even if the server has not saved them yet.

Use **All notes** to browse the hierarchy. The arrow beside a note expands its
children; selecting its title opens it. Parent names in the breadcrumb open the
corresponding note. **Favorites** shows notes you marked, and **Recent** shows the
last 50 notes you opened.

To organize a saved note, choose **Move**, browse to a destination, then choose
**Move here**. Choose **Root** to move it back to the top level. Its children move
with it. A note cannot be moved inside itself or its descendants. Mark a frequently
used note with **Add favorite**. Organizing a note preserves its content.

If saving fails, keep the page open, retry, or download a copy. Storage failures
require keeping the tab open and downloading a copy; the app pauses server saving
for an edit that could not be safely stored in this browser.
If another tab or device saved first, review both versions and keep your work as
a separate note rather than overwriting the other edit.

After a note is saved, use **Attach file** to add a PDF, PNG, JPEG, GIF, WebP,
or UTF-8 TXT, Markdown or CSV file. Each file may be up to 25 MiB; limits are
100 files per note and 1,000 files or 1 GiB per account/workspace. Download an
attachment from its file list. Files require your session and always download;
inline previews are planned separately.

Keep the note open during uploads. If an upload fails, use **Retry upload** to
reuse the selected file safely. Resolve or explicitly discard a pending upload
before switching notes or signing out. Reloading the page loses the selected
file; check the attachment list before selecting it again. Files remain attached
when note text changes. Attachment removal is later work.

## Writing offline

Mindmax automatically keeps opened notes, unsent edits, pending content saves and
conflict copies **unencrypted in this browser**. Use a trusted browser profile.
Files and sign-in credentials are excluded. Browser storage can be cleared or
evicted; local copies are not backups and are not part of a server database backup.
Export important work using Download.

Once the public app shell is prepared online, a reload can open the app without
the server. An unavailable account check automatically opens the last unlocked
local profile. This opens browser copies; it does not sign you in to the server.
Use the existing notes list and New note. Server folders, favorites, moves,
history, trash, files and sign-out require a verified connection.

When the server returns, Mindmax checks the same account and workspace and
synchronizes pending edits automatically while Mindmax is open. If you close the
app, synchronization resumes when you next open it. A lost response keeps its exact original
request, including after reload, and newer typing is preserved. A conflict asks
you to review both versions. An unavailable/deleted note remains recoverable by
download or copying into a new note; it is not recreated under its old server ID.

One tab at a time can edit local notes. Close the other editing tab and choose
Retry access if asked. Safety bounds are 200 records and 64 MiB across account
copies in this browser, and 8 MiB per record including pending/conflicting content.
The app does not silently evict drafts to make room. These are safety limits,
not measured browser capacity.

Sign-out is blocked offline or while unsent work remains. Save or download your
work first. After an unsent-work error, **Discard local changes and sign out**
is an exceptional recovery choice: its confirmation permanently removes unsent
drafts, pending saves and conflict copies from this browser. Cancel keeps them.
Successful online sign-out removes that profile's local copies. A known signed-out or different
account locks old retained copies; sign in to the same account to recover them.
This application gate does not encrypt stored bytes. Full remote change/deletion
tracking and stale-device migration remain later work.

## Markdown shortcuts and paste

Type a Markdown marker on its own line in the note body.

- Type `` ```go `` and press **Enter** or **Space** to open a Go code block.
- Type `> [!note]`, `> [!tip]`, `> [!warning]` or `> [!risk]`, then press
  **Enter** or **Space** to start a callout.
- Type `[ ]` or `[x]` and press **Enter** or **Space** to start a task. This also
  works in a list item.
- Type `| Area | Owner |` and press **Enter** to make a table. The cursor moves to
  the first cell under the header.

Press **⌘Z** on macOS or **Ctrl+Z** on other platforms to get the marker back.
Paste Markdown from a text editor to keep its headings, lists, tables, code and
links. Use **⇧⌘V** or **Ctrl+Shift+V** to paste the literal text.

## Edit a local Markdown file

On macOS, choose **File → Open** or use **Open With → Mindmax** on a
`.md` file in Finder. The file opens in its own editor window. In Chromium,
choose **Open Markdown file…** on the sign-in page or in Settings.

Select **Save** or press **⌘S** on macOS or **Ctrl+S** in Chromium to write
the edits to the file you opened. Mindmax preserves front matter and the
Markdown source of untouched blocks. Files it cannot safely rewrite open
read-only.

A change on disk refreshes an editor with no unsaved changes. When you
have a draft, **Save draft copy…** keeps it in a separate file, and
**Open disk version…** lets you review the current file after confirming
that you want to discard the draft in the window.

## History and trash

Choose **History** from the saved note's menu. Pick an earlier version and compare
it with the current note or another saved version. Use **Preview earlier version**
to see its formatting. **Restore earlier version…** restores the title and text.
When comparing with the current note, use **Restore block…** to recover one block.
Confirm the change to create a new current revision.

Folder-backed notes keep editor and observed outside edits in the app database.
The app keeps all captured changes for 24 hours, then hourly versions for up to
7 days and daily versions for up to 90 days. Other notes keep up to 20 previous
versions. Restore keeps your files and note location. Restoring an earlier title
can rename a folder-backed note on disk.

**Move to Trash** moves the note and its sub-notes. Use **Trash** in the sidebar
to restore the branch or permanently delete it. Save edits and resolve pending
uploads before opening recovery.

If a recovery request is not acknowledged, keep the dialog open and use
**Retry same request**. Discarding a pending request does not undo a server change;
the app refreshes the current state. Reloading loses the in-memory request.

Parent notes can serve as directories for nested notes. Projects that group
notes and meetings are planned for Phase 7, immediately after the first release.
For server backups, preserve the app data and the notes folder. See the [Docker backup guidance](docker.md).

Imports, meetings, AI search, team invitations, and password recovery remain
planned work.

## Another port or domain

Set `MINDMAX_PUBLIC_URL` to the exact address you open in the browser, for example
`https://notes.example.com`. Use an origin only, without a path. Recreate the app
after changing configuration. Outside localhost, HTTPS is required: terminate TLS
at your reverse proxy and preserve the original `Host` header. Mindmax does not
trust forwarded headers to decide whether cookies are secure.

For a different local port, update both `MINDMAX_HTTP_PORT` and
`MINDMAX_PUBLIC_URL` (for example `http://127.0.0.1:9876`). With no public URL set,
the app accepts `http://127.0.0.1:9766` and `http://localhost:9766`.

If setup fails, confirm the server is connected, check the form, and retry.
If an account already exists, sign in instead. Server credentials and
your account password are separate; do not enter a PostgreSQL password in the form.
