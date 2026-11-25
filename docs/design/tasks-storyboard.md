# Tasks view — storyboard (web, inherited by macOS)

25 November 2026 · **Status: built (web), awaiting review** (open questions answered 25 November 2026; see Decisions). Written before any UI, as AGENTS.md requires. Text only; reuses the
existing sidebar, tokens and 720 px column ([design system](design-system.md)).

## Requirement

One **Tasks** section that brings together every to-do: from meetings (their action items), from project notes, and
ones the person adds themselves.

## Assumptions to confirm (change these first if wrong)

1. **A task lives in a note.** The to-do checkbox that already exists in the editor stays the single source of truth.
   The Tasks view is an index built from those items, not a second copy. This keeps offline, history, trash and
   restore behaviour the same as for notes and avoids tasks that disagree with their note.
2. **Your own tasks** are added from the Tasks view with a quick-add field. They are stored as checkbox items in one
   ordinary note called **Tasks** (created on first use, in the top level). It can be renamed, moved and edited like
   any note.
3. **Meeting action items** are shown with owner, deadline and the evidence link, once P4.6 produces them as
   structured items. Until then only checkboxes in a meeting's notes appear; the generated minutes table
   (`Task | Owner | Deadline | Source`) is not parsed.
4. **Projects** are not built yet (P7). Until then "from projects" means to-dos in any note; the view gains a
   Project filter when projects exist.
5. Checking or unchecking an item in the view edits the source note with the normal revision-checked save; if the
   note changed meanwhile, the existing conflict handling applies and nothing is overwritten.

## Entry point

**Tasks** in the sidebar, above Settings (a section like Settings, not a note).

## Screen

- Heading **Tasks**, a quick-add field (“Add a task”, Enter adds, with a destination menu) and a **Show closed tasks** switch (off by default).
- Group by **Source** (default: the note or meeting that holds it; folder note path as a small label), or by
  **Due date**. Sort within a group by the order in the note.
- Each row: checkbox, task text, and a small line with source title, meeting date if any, owner and deadline when
  known. The source title opens the note at that item.
- Items without an owner or date show an “Add owner” / “Add date” control, never an “unassigned” guess.
- Closed items are hidden; with the switch on they appear struck through. Owner and deadline are editable inline on each row.

## States

- **Empty:** “No tasks yet. Add one above, or tick the checkbox button in any note.”
- **Loading / offline:** shows the tasks held on this device and says “Showing this device's copy” while offline;
  toggling works offline and syncs like note edits.
- **Source trashed:** the task disappears from Open and returns with its note when restored.
- **Conflict:** the row shows “This note changed. Review it” linking to the note; the toggle is not applied.
- **Error:** inline message with Retry; never a blank screen.

## Accessibility

Rows are a list with real checkboxes and labels that include the task text; the live region announces “Marked done”
and “Marked open”; focus stays on the toggled row; all controls reachable by keyboard at 320 px.

## Decisions (25 November 2026)

1. **Owner and deadline are editable in the view.** Both are stored on the task item inside its note, so editing them
   in the view or in the note is the same edit. This needs a note schema change: `taskItem` gains optional `owner`
   (text, up to 100 characters) and `due` (a calendar date). It is a new note schema version with server validator,
   editor, device store and exporter changes (Markdown export keeps them as text after the task). Meeting action
   items arrive with these filled in when the meeting stated them; an extracted value is shown with its evidence link
   and stays editable.
2. **Closed tasks are hidden immediately.** Ticking a task removes it from the list at once (the announcement says
   "Marked done" and focus moves to the next row). A **Show closed tasks** switch above the list shows them,
   struck through; the choice is remembered on this device. The Open/Done/All filter is replaced by this switch.
3. **Both note options for your own tasks.** The quick-add field has a destination menu: **Tasks** (the single
   shared note, default) or **Today** (a per-day note, e.g. “Tasks · 25 Nov 2026”, created on first use) and, once
   projects exist, **a project's tasks note**. The last choice is remembered. Tasks from every destination appear in
   the same view.

4. **Per-day notes are children of the Tasks note** (agreed 25 November 2026), so the sidebar stays tidy.

## Still open

Nothing. The storyboard awaits your final review before any build.

## Build notes (25 November 2026)

Built as written, checked in a browser: quick-add to Tasks and Today, closing hides at once with a live
announcement, owner and due date editable on each row. Differences from this storyboard: the view needs a
connection only to see all tasks (adding, toggling and editing work on the notes cached on this device; see [tasks-contract.md](../tasks-contract.md)), and the conflict row links
to nothing special: the list refreshes and an alert reads "This note changed". Meeting action items now arrive as task items from the minutes note (25 November 2026); project grouping waits for P7.
