# Lightweight databases — storyboard (web, inherited by macOS)

27 November 2026 · **Status: proposal, awaiting review; not built.** Model: [decision 0011](../decisions/0011-lightweight-databases.md).

1. **Creating one.** Slash menu → **Database** (or a note's ⋯ → **Turn into database**). The note gets a table under
   its title with one **Name** column (the row note's title) and an empty row. A note that already has sub-notes
   becomes a database whose rows are those sub-notes.
2. **Table view.** Columns are properties; the header has **+** to add one (name, type). Clicking a cell edits it in
   place: text and URL inline, number with validation, checkbox toggles, date with the browser date picker, select and
   multi-select from a small menu that can add an option, person from the server's directory. **New row** at the
   bottom; Enter in the last row adds one. A row's title opens the row as a normal note, with its properties shown
   above the body.
3. **Column menu.** Rename, change type (when values convert cleanly; otherwise asks), hide, sort ascending or
   descending, filter, delete (confirmed: "Values stay in history").
4. **Views.** Tabs above the table: **Table** and **List** by default; **+ View** adds another with its own sort,
   filters and hidden columns.
5. **Phone (320 px).** The table scrolls sideways inside its frame with the Name column fixed; the List view is the
   default on narrow screens.
6. **Offline.** Cells edit offline like note text ("Offline · Saved locally"); a crossing edit of the same cell shows
   both values with **Keep mine** / **Use theirs**.
7. **Shared.** Read-only shares show the table read-only; edit shares can change cells and add rows, not columns.
8. **Search.** A row matches on its title, body and property values; the result says "in <database>".

Accessibility: the table is a real `table` with header cells and a caption; cell editors are reachable with Tab and
Enter, and Escape cancels. Hindi text in cells uses the same composition handling as titles.
