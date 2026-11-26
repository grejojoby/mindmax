# Import Markdown folders — storyboard (web, inherited by the macOS app)

24 November 2026 · **Status: approved 24 November 2026** (open questions answered by their defaults: "Open imported
notes" opens the first top-level imported note, and failed zips are kept 14 days). Written before the UI, as AGENTS.md requires. Text storyboard only (no mockup image), reusing the
existing Settings layout, tokens, 14 px controls and 720 px column ([design system](design-system.md)). It
refines frame 10 of the [storyboard](storyboard.md) for Markdown; Notion (P2.6) will reuse it. Server
behavior is fixed by the [import contract](../import-contract.md); the API already exists.

Not in this slice: a folder picker (the person zips the folder first), Notion exports, choosing a
destination note, editing the plan before importing, importing into an existing note tree, scheduled imports.

## Entry points

- **Settings → Import** (a section next to Meetings and Storage).
- The empty-workspace screen's **Import notes** button and the Notes menu's **Import** open the same screen.
- There is no Import item in the sidebar and no separate area for finished imports: the report is a note.

## 1. Choose a file

Heading **Import notes**. Segmented choice **Markdown folder** (active) · **Notion export** (disabled, "Coming later").
Copy: "Zip the folder that holds your Markdown files, then choose the zip. Folders become nested notes. Links
between files, images and other files are kept where Mindmax can. Your original files are not changed."

Limits line, always visible: "Up to 200 MiB and 20,000 files. Files over 25 MiB are skipped."
Button **Choose zip file** (system file picker; accepts `.zip`). Drag-and-drop onto the card is an accelerator,
not the only path. Below, **Earlier imports** (up to 20) when any exist.

Offline: the button is disabled with "Importing needs a connection to the server."

## 2. Uploading and checking

The zip is sent as soon as it is chosen; there is no separate Import button, because the server checks the zip
before it keeps anything and nothing is created until it passes. Card shows **file name · size**, a determinate bar
for the upload ("Uploading 41 of 120 MiB"), and **Cancel** (stops the upload; nothing is stored).

Refusals keep the person on this screen with the reason from the server, never a bare "failed":
- **This zip cannot be imported:** the server's sentence, for example "a path escapes or repeats separators
  (…/x.md)", "two entries differ only by case or Unicode form", "the archive has too many files".
- **No Markdown files:** "The zip contains no Markdown files. Zip the folder itself, not a folder of zips."
- **Too large:** "The zip is larger than the upload limit."
- **Busy:** "Other imports are still running. Try again in a few minutes."
- Connection lost mid-upload: "Upload interrupted." with **Try again** (same import ID, so it never duplicates).

## 3. Importing

After the upload: "Importing *vault.zip*" and live text status, not only a bar: "Creating notes 12 of 40", then
"Filling in notes 12 of 40". The person may leave the screen; the import continues on the server and the status
reappears here and under Earlier imports. Closing the browser is safe. The accessible name of the progress is
updated at most every few seconds, not on every change. A queued import says "Waiting for another import to finish."

## 4. Done

"Imported 40 notes · 3 items need review" with the counts (folders, attached files). Buttons: **Open report**
(the conversion-report note) and **Open imported notes** (the first top-level imported note). **Undo import**
sits in a secondary menu, not beside the primary buttons.

The **report** is an ordinary note named "Import report — *file*": what needs review (finding and count), where
(file, finding, detail; first 200), and what was skipped. Plain-language meanings, never raw codes. It does not
repeat note content. It is created once per import and is moved to Trash with the import.

## 5. Failure and recovery

- **Import stopped:** "Import stopped. Your zip is kept on this server for 14 days." Buttons **Resume** (continues,
  never duplicates notes) and **Undo import**. Notes already created stay visible until undone.
- **Upload no longer on the server** (after 14 days): "The uploaded zip was removed. Undo this import, or import
  the zip again as a new import."
- **Server restarted mid-import:** nothing for the person to do; it continues and the status shows "Resuming".

## 6. Undo import

Confirmation dialog, focus on **Cancel**: "Move 41 notes from this import to Trash? Notes you created yourself
are not touched. Notes you added under imported notes move to the top level. You can restore them from Trash."
Result: "41 notes moved to Trash." The import then shows **Undone**; the same zip can be imported again as a new import.
Undo is refused while the import is running: "This import is still running. Undo it when it stops."

## Accessibility and copy rules

- Every state has text plus an icon, not color alone; focus moves to the status heading when a step changes.
- Errors name the cause and the next action; no "Something went wrong".
- Dates use the workspace locale; file sizes use KiB/MiB consistently with attachments.

## Parity (web and macOS)

The macOS app hosts this web screen, so it inherits it. The zip is chosen with the system file picker the web view
already provides (the same path as attachments). Nothing is expected to differ; if the picker misbehaves in the
web view, record it in [parity](../parity.md) the same day.

## Open questions (answered by the reviewer's approval; defaults chosen)

1. Should **Open imported notes** go to a single wrapper note ("Imported from *file*") instead of the first
   top-level note? A wrapper would make undo and navigation clearer but adds one note not in the person's source.
2. Is a 14-day retention for a failed import's zip acceptable, or should it be shorter?

## Implementation notes (24 November 2026)

Built as a section of the Settings page below AI settings (`web/src/imports/`). Entry points: Settings, and the empty-workspace **Import notes** button (opens Settings and moves focus to the
Import heading). The Notes-menu item is not built (the app has no Notes menu yet). "Needs review" excludes
informational findings (images/files/embeds attached instead of inline, remote images, unused front matter); the
report note lists those separately under **Changed on import**.

## Addendum (26 November 2026, built, awaiting review)

There is no segmented Markdown/Notion choice: the server recognises a Notion Markdown & CSV export (and a Mindmax
complete archive) from its contents, so the one **Choose zip file** button covers all three. The hint under the heading
reads: "A zipped Markdown folder, a Notion export (Markdown & CSV), or a Mindmax complete archive to restore (notes with
their history, meetings and files)." The report note explains Notion-specific findings (databases as tables, duplicates).
