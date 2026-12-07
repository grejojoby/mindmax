# Decisions contract

A decision is a `decision` block inside a note ([notes contract](notes-contract.md)) or a structured conclusion on a
meeting's minutes ([meeting contract](meeting-ai-contract.md)). The Decisions view is an index derived from both; there
is no second copy and no decisions table. Design: [decisions-callouts-storyboard.md](design/decisions-callouts-storyboard.md).

## API (`GET /api/v1/decisions?kind=&project=&from=&to=`, session required, read only)

Scoped to the member's own live (not trashed) notes in their workspace, as Tasks. Shared notes are not included.
Returns `{decisions, truncated}`: newest date first, then document order, capped at 2000 (`truncated`).

- `kind`: one or more of `decision, conditional, rejected, proposal, open`, repeated or comma separated. Empty means all.
- `project`: empty (all), `none` (notes in no project) or a project id, meaning its whole branch (same rule as search,
  `mindmax_project_branch`). A note carries the project of its top-level ancestor, so a child note resolves its project from its own column.
  A meeting's project is that of its host note, else its minutes note.
- `from`, `to`: inclusive `YYYY-MM-DD` days. 400 `invalid` for an unknown kind, a bad date or a bad project id.

Row: `id, kind, text, condition, replaces, date, source{type, noteId, noteTitle, meetingId?, meetingTitle?}, replacedBy{id,text,date}|null, alsoInMinutes`.

- `id` is `note:<noteId>:<blockId>` or `meeting:<meetingId>:<index>`.
- **Sources.** Every `decision` node (SQL prefilter on the type name, then a walk). Meeting rows come from the stored
  structured `conclusions` (`mindmax_meetings.minutes`), not the minutes note's table, so edits to that table do not appear.
  A meeting whose host note is in the trash is left out and returns with it. A meeting row opens the minutes note, else the host note.
- **Date.** A block's `date` attribute; when it is null, the note's created date (the earliest stored revision, UTC, because the notes
  table has no `created_at`). A meeting row uses the meeting's date in its own time zone (UTC if the zone is unknown).
- **Duplicates.** A hand-written block in the meeting's minutes note or host note whose text equals a conclusion's after trimming,
  collapsing whitespace and ignoring case is the same decision written twice: one row, the hand-written one, `alsoInMinutes: true`.
  Nothing else is merged.
- **Chains.** A row is replaced (`replacedBy`) when a later row's `replaces`, normalised the same way, equals its text exactly. The newest
  such row wins; the newest of a cycle is current. No fuzzy matching. Chains are drawn over all rows before the filters apply.

Errors are `{code, error}`; codes: `unauthorized, invalid, not_found, method, unavailable`.

## Web

`web/src/decisions/`: **Decisions** in the sidebar under Tasks and the palette command "Go to Decisions" (not on the phone bottom bar).
Kind chips (Decision, Conditional, Rejected on by default), project, date range and "Show replaced decisions" are remembered per device.
Grouped by month. In a decision block, "Replaces" offers earlier decisions from this API (a native datalist) so the exact text is copied;
offline or on any error it is a plain text field.

## Offline

With device notes enabled the view lists the hand-written decisions in notes cached on this device and says "Showing this device's copy".
Decisions from meetings need a connection. The project filter needs a connection (the device does not know a cached note's project). A block without a
date takes the cached copy's last change day, which can differ from the server's created date. The note open in the editor and notes in conflict are left out.
Not exercised in a real offline browser yet.

## Templates (D4)

Decision blocks, and meetings whose note is in the Templates subtree, are left out of the Decisions view, as for Tasks. Device copies skip the template ids last seen online.
