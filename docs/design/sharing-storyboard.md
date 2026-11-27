# People and read-only sharing — storyboard (web, inherited by macOS)

26 November 2026 · **Status: built, awaiting review.** Text only, reusing the Settings and note layouts. Behavior: [contract](../sharing-contract.md).

1. **Settings → People** (administrator only). Name, email, **Add person** → a box with the one-time password,
   "Give it to them privately… It is shown only now." The list shows each account with **Reset password** and
   **Remove access** (both confirmed).
2. **First sign-in** with a one-time password → "Choose your password" (one-time password, new password with a
   live character count, **Save password**, **Sign out**). Nothing else is reachable until it is saved.
3. **Share** (note toolbar, next to History) opens a dialog: "Include sub-notes (also ones added later)", a preview
   ("Visible: 3 notes and 2 files. No history, trash or other notes." with the titles), **With a person on this
   server** (a person picker, **Share**), **With a secret link** (**Create link**, then the link with **Copy**, "shown
   only once"), and **Shared now** with **Stop sharing** / **Turn off** per share. Escape or **Done** closes it.
4. **Shared with me** (sidebar, above Settings): each shared note with its owner; opening one shows it read-only
   with "Shared by … · read-only", its sub-notes and files, and **All shared notes** to go back.
5. **Link page** (`/#share=…`): the Mindmax bar marked "Shared note · read-only", the note, sub-notes and files;
   a revoked or broken link shows "Link unavailable".

## Edit access (L3 stage 1, 27 November 2026, **awaiting review**)

Behavior: [contract](../sharing-contract.md#edit-shares-l3-stage-1), [decision 0010](../decisions/0010-team-editing-protocol.md).

6. **Share dialog.** Under **With a person on this server**, next to the person picker: a select **Can read** (default)
   · **Can edit**. The intro line becomes "People you share with can read and download. Choose Can edit to let a
   person change the text too; links and projects are always read-only." **Shared now** lists each person with
   "· can edit" when they may edit, and a **Make read-only** / **Allow editing** button beside **Stop sharing**.
7. **Shared with me** → an editable note shows "Shared by … · you can edit" and the editor with its Markdown
   shortcuts (no toolbar or slash menu yet; no Share, History, Move, Trash or attachment upload). The bar shows "Saving…", "Saved" or the error.
   Saves need a connection: offline, the editor becomes read-only with "Editing a shared note needs a connection."
8. **Someone else saved first** (the owner or another editor): "This note changed while you were editing." with
   **Use the latest version** (reloads it) and **Download my version** (a `.json` copy of your text), as for own
   notes. Nothing is overwritten.
9. **Owner's view.** History lists the shared editor's saves like any other revision (no names per revision yet); the
   note shows "Last edited by <name>" under the title when the latest save was someone else's.
10. **Stopping.** Making a share read-only or stopping it takes effect on the recipient's next save, which then shows
   "You can no longer edit this note." and keeps their text on screen for download.
