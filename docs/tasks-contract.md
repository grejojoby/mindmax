# Tasks contract

A task is a `taskItem` inside a note ([notes contract](notes-contract.md)). The Tasks view is an index
derived from those items; there is no second copy and no tasks table. Design:
[tasks-storyboard.md](design/tasks-storyboard.md).

## API (`/api/v1/tasks`, session required, scoped to the member's workspace)

- `GET /api/v1/tasks` → `{tasks, truncated}`. Every task item in every live (not trashed) note, most recently
  changed note first, items in document order. Capped at 2000 (`truncated`). Each task:
  `noteId, noteTitle, noteRevision, itemId, text, checked, owner, due` (`owner`/`due` are `null` when unset;
  `text` is the item's text on one line, at most 500 characters), plus `projectId` (the note's project, `null`
  for none). Optional filters, combined with AND and applied **before** the 2000 cap (so `truncated` means more
  than 2000 matching tasks); no parameters is the unfiltered list:
  `project=<uuid|none>` (the project's whole branch, as search; `none` is no project; another account's
  project matches nothing), `owner=<text>` (exact after trimming, ignoring case), `ownerless=1` (no owner; not
  with `owner`), `due=overdue|today|week|none` (overdue = open and before `today`; week = `today` through the
  coming Sunday; needs `today`), `today=YYYY-MM-DD` (the person's local day, so the server never guesses a
  time zone), `closed=0` (hide closed tasks; absent or `1` shows them). Bad values are 400 `invalid`.
  Scope is unchanged: the member's own notes only.
- `POST /api/v1/tasks` `{text, destination?, date?}` → 201 `{task}`. `text` is 1–500 characters after
  collapsing whitespace. `destination` is `shared` (default: the top-level note titled **Tasks**, created
  on first use) or `today` (a child of the Tasks note titled `Tasks · 25 Nov 2026`; `date` is the person's
  local `YYYY-MM-DD`, so the server never guesses a time zone). The item is appended to the note's last task
  list. 409 `conflict` if the note kept changing during three attempts.
- `PATCH /api/v1/tasks/{noteId}/{itemId}` `{revision, checked?, owner?, due?}` → 200 `{task}`. `revision` must be
  the note's current revision (409 `conflict` otherwise; nothing is changed). `owner`/`due` absent = unchanged,
  `null` = cleared, a string = set (validated like the schema: owner 1–100 trimmed characters, due a real
  date; 422 otherwise). The write is a normal revision-checked note write: it snapshots history, bumps the
  revision, enters the change feed, and raises the note to schema version 3 when owner/due are used.

Errors are `{code, error}`; codes: `unauthorized, invalid, not_found, conflict, method, unavailable`.

## Web

`web/src/tasks/`: **Tasks** in the sidebar. Closed tasks are hidden immediately; the **Show closed tasks** switch,
the destination and the grouping (note, due date or project) are remembered per device. Filters (project, owner
with suggestions from the loaded tasks and a No owner choice, due, closed, group) are kept in the address,
`/#tasks?project=…&owner=…&due=…&closed=1&group=project`, written with `history.replaceState`, read on load and
on `hashchange`; the address wins over remembered values. Project names and order come from the web's project
list. On a phone the filters sit behind a Filters button. Changes run one at a time so
each carries the latest revision. A conflict refreshes the list and shows "This note changed".

In the note editor, a task item also shows owner and due chips at its right end (`web/src/notes/task-chips.ts`, D2). They set the same `owner` and `due` attributes with the same validators (`ownerOk`, `dueOk`, `dueLabel`) through the normal note save; nothing stored changes.

## Offline

With device notes enabled, the view offline lists the tasks in the notes cached on this device (`web/src/tasks/device.ts`)
and says "Showing this device's copy". Ticking, owner and due date edit the cached note and mark it as an unsent edit;
the existing note outbox then saves it with the revision check, so conflicts behave exactly as for note edits. Adding a task offline queues it on the
device (listed under "Waiting to sync"); when the connection returns the queue is sent oldest first. Each queued task carries a
client-chosen `id` (optional `id` on POST /api/v1/tasks, used as the task item id), so a send whose reply was lost returns the
task already made (200) instead of a second one. A refused task (400/422) is dropped; a network failure keeps the rest and retries
when the connection state changes. The note open in the editor and any note in conflict are left out (the editor owns the former).
Owner, due and closed filters apply to the device copy; the project filter does not (the device copy carries no project per task), and says "Projects need a connection". Only cached notes appear, so offline the list may be shorter than online. Back online the list reloads from the server
when the view is opened; an edit not yet synced shows after the outbox has saved it. Not exercised in a real offline browser yet.

Adds run one at a time per account (a transaction advisory lock), so two devices adding the very first task together make one Tasks note, not two.

## Not built yet

- **Meeting action items:** minutes write them as task items with owner and due date (see the [meeting contract](meeting-ai-contract.md)), so they appear here. Quality of the extracted owner/deadline is P4.6's gate. Regenerating minutes replaces a note whose only changes are task-item state (checked, owner, due) in place and carries that state onto the matching items (same normalised text, or the same cited transcript lines); the person's owner and due win, and an item gone from the new minutes loses its state. A note with any other edit is never rewritten (a sibling is created). Meetings written before migration 0038 have no fingerprint and keep the plain revision rule.
- **Project grouping and destination:** needs Projects (P7).

## Templates (D4)

The Templates note and every note below it (see the notes contract) are left out of `GET /api/v1/tasks`, so a template's checklist never shows as real tasks. Device copies skip the template ids last seen online. A copy made from a template is an ordinary note.
