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
