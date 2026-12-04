# Developer and PM workflows

3 December 2026 · **Status: proposed by Claude; the owner answered its questions on 4 December 2026 (see below). Nothing is built.**
Backlog: D1–D14 in [the backlog](../tasks/todo.md#developer-and-pm-workflows-d). Plan: [§15](../tasks/plan.md#15-developer-and-pm-workflows).

## Who this is for

One person who both writes code and runs product. In a week they write specs and ADRs, decide things in meetings,
chase follow-ups, paste merge-request and ticket links, sketch flows and keep several projects moving. Mindmax already
holds their notes and meetings; this set closes the gaps that push that work back into other tools.

The owner chose the focus on 3 December 2026: **tasks and follow-ups, specs and decisions, and developer-centric
notes**. Outside integrations are allowed **only opt-in** (off by default, per workspace, with consent before any data
leaves the server).

## What already works (not repeated here)

- Tasks view gathering every to-do with owner and due date (P2.9, [tasks contract](tasks-contract.md)).
- Nested projects with scoped search, sharing, offline changes and archives (P7).
- ⌘K palette, daily journal, `[[` note links and backlinks.
- Keyword, file-text and meaning search; Ask AI with citations; agents that only propose changes (P3, P5).
- Markdown and Notion import, Markdown/JSON export, one-way Git sync (P2.5–P2.8).
- Meeting minutes with action items (owner, deadline, review reason) and typed conclusions (decision, conditional,
  rejected, proposal, open, with `replaces`) ([meeting contract](meeting-ai-contract.md)).

## What gets in the way today

| Area | Today | Evidence |
| --- | --- | --- |
| Code | Code blocks are plain monospace; the stored `language` is used only by the Markdown export | `web/src/notes/export.ts:108`, `internal/notes/document.go:182` |
| Tasks in notes | `owner`/`due` exist on task items but can only be set in the Tasks view | `web/src/notes/editor-extensions.ts:30-40` |
| Meeting follow-ups | Ticking an action item changes the minutes note's revision, so regenerating afterwards creates a second "(regenerated …)" note whose items are all open again: duplicate open tasks | `internal/meetings/results.go:265-276` (to confirm with a test, D3) |
| Templates | None; the journal template is planned but not built | `docs/design/ui-refresh-storyboard.md:36` |
| Decisions | Meeting conclusions are typed but nothing gathers them; decisions written by hand have no structure | `docs/meeting-ai-contract.md` |
| Tasks at scale | Group by note or date only; no project, owner or due-range filters | `web/src/tasks/TasksView.tsx` |
| Owners | Free text, so "Grejo", "grejo" and "GJ" are three owners | `internal/tasks/tasks.go:33-42` |
| Diagrams | No Mermaid or other diagrams | `web/package.json` |
| Projects | A project is a folder: no status, owner, target date or description | `internal/projects/projects.go:35-45` |
| Task status | Open or done only; no board | [decision 0011](decisions/0011-lightweight-databases.md) questions 2–3 |
| Emphasis | No callouts for notes, warnings or risks in specs | `web/src/notes/slash-commands.ts` |
| Dev links | MR, issue and commit URLs show as full addresses | — |
| Screenshots | Attachments cannot appear inside a note | `web/src/notes/Attachments.tsx` |
| Trackers | Action items never reach GitLab or ClickUp | L5 connectors not started |

## Principles for this set

- **A note before a new record type.** Templates are notes, the decision log is derived like Tasks, diagrams are code
  blocks. Each item reuses revisions, history, offline, sharing, search and export instead of adding a second store.
- **Nothing leaves the server unless the person turns it on.** Only D14 sends data out, under L5, with the same
  consent model as AI settings (P3.1). D12 recognises links by pattern and makes no network calls.
- **Storyboard first.** Every UI item gets a storyboard under `docs/design/` and owner review before code.
- **Parity.** The Mac app hosts the web app, so each item reaches it; anything that does not is recorded in
  [parity](parity.md) the same day.
- **Offline and export keep working.** Libraries are bundled, never loaded from a CDN, and every new node has a
  Markdown export (and import, where Markdown has an equivalent).
- **One schema bump at a time.** D5, D7, D11 and D13 change the note document. Changes that land together share the next
  note schema version (5; version 4 is already the toggle block); later ones take the next number. Server validator, editor, device store and shared fixtures change
  together, as in schema version 3.

## The items, ranked

Ranked by value to a developer/PM, then size, then reuse of existing code. S ≈ one focused change, M ≈ two or three,
L ≈ a small project.

| ID | Item | Size | Note schema change | Depends |
| --- | --- | --- | --- | --- |
| D1 | Syntax highlighting and a language picker in code blocks | S | No | — |
| D2 | Set a task's owner and due date in the editor | S | No | P2.9 |
| D3 | Keep action-item state across minutes regeneration | S–M | No | P4.6, P4.8, P2.9 |
| D4 | Note templates (PRD, ADR, 1:1, retro, meeting prep, bug report, journal) | M | No | journal |
| D5 | Decision log across meetings and notes | M | Yes (decision block) | P4.7, D11 |
| D6 | Tasks view filters: project, owner, due range | S–M | No | P2.9, P7.1 |
| D7 | Task owners linked to the people directory | M | Yes (owner id) | D2, D6 |
| D8 | Mermaid diagrams | M | No (code block, language `mermaid`) | D1 |
| D9 | Project fields: status, owner, target date, description (**set aside**) | M | No (migration) | — |
| D10 | Task status beyond open/done, and a board (**set aside**) | M–L | — | — |
| D11 | Callouts (note, tip, warning, risk) | S | Yes (callout node) | — |
| D12 | Short labels for MR, issue and commit links | S | No | — |
| D13 | Images inside notes | M | Yes (image node) | P1.5 |
| D14 | Opt-in push of action items to GitLab or ClickUp | L | No | L5, D2, D7 |

### D1 — Code highlighting

Replace StarterKit's code block with the lowlight-based one, a curated language set (bash, Go, TypeScript/JavaScript,
JSON, YAML, SQL, Python, Swift, diff, Markdown, plain text) and a language picker on the block. Highlighting is
decoration only; the stored `language` attribute already exists and is validated, so documents do not change. Record
the bundle-size change.

### D2 — Owner and due date in the editor

Small chips on a task item to set or clear owner and due date, sharing the Tasks view's validation and overdue
styling. Saved through the normal note save, so it works offline with no new API.

### D3 — Action items survive regeneration

Confirm the duplicate first with an integration test. Rule (confirmed by the owner on 4 December 2026): a minutes note whose only changes since it was
generated are task-item state (checked, owner, due) still counts as unedited, so regeneration replaces it in place and
carries that state to matching items (same normalised text, or the same cited transcript lines). Text edits keep
today's rule: never overwritten, a sibling is created.

### D4 — Templates

Templates are ordinary notes under a top-level **Templates** note. **New from template** in ⌘K creates a note from
one; `/template` inserts one into the current note. Block IDs are regenerated and only `{{date}}` and `{{title}}` are
filled. A starter set (PRD, ADR, 1:1, retro, meeting prep, bug report) is offered on first use (confirmed by the owner), not
created silently.
The journal can use a chosen template, closing the open journal-template item.

### D5 — Decision log

A **Decisions** view derived like Tasks: conclusions from meeting minutes plus `/decision` blocks written in any
note (both sources confirmed by the owner). Each row shows kind, text, condition, source note, date and what replaced it. Filters by kind, project and date.
Nothing is copied; the view reads from where decisions live.

### D6 — Tasks filters

Filter by project (whole branch, or No project), owner, due range (overdue, today, this week, no date) and closed;
group by project; filters kept in the address so a view can be bookmarked. Reuses the project branch scope from
`internal/search/search.go:102-117`.

### D7 — Owners as people

The owner picker suggests people from `/api/v1/people/directory` and stores their id with the display name; free text
stays for people outside the workspace (names from meetings). Meeting owners are matched to people only on an exact,
unambiguous name.

### D8 — Mermaid diagrams

A `mermaid` code block shows a rendered diagram beside or below its source. Mermaid is bundled and lazy-loaded, runs
with strict security and renders sanitised SVG; a syntax error shows the message and keeps the source. Markdown export
and Git sync produce a normal ```` ```mermaid ```` fence.

### D9 — Project fields

**Set aside 4 December 2026 by the owner: Mindmax is not meant to be a full project tracker.** Kept for the record:

Optional status (proposed, active, paused, done), owner (a person), target date and one-line description, with
revision-checked edits, shown on the project page and Home cards, included in project archives and queued offline like
other project changes.

### D10 — Task status and board

**Set aside 4 December 2026 by the owner: Mindmax is not meant to be a full project tracker.** Kept for the record:

Statuses open, in progress, blocked and done, and a board grouped by status where dragging changes status through a
revision-checked save. **Blocked on the owner's answers to decision 0011** (board first? Tasks reading database
properties?), so it is not designed twice.

### D11 — Callouts

A callout block (note, tip, warning, risk) holding paragraphs and lists, built like the toggle node. Markdown export as
`> [!NOTE]` style admonitions, and the Markdown import reads them back.

### D12 — Development links

Links to GitHub, GitLab (including self-hosted, recognised by path such as `/-/merge_requests/`) and ClickUp show as
short chips (`repo!123`, `#45`, `abc1234`) with the full address on hover. Pattern matching only, stored as normal
links. Fetching titles or status is part of D14/L5.

### D13 — Images in notes

Paste or drop an image: it becomes an attachment (existing quotas and type checks) and an image node referring to it.
Anyone who can read the note can see the image, under the attachment access rules; offline it waits in the upload
queue. Export writes the file and a Markdown image link.

### D14 — Push action items to a tracker

Off by default. A workspace connects GitLab or ClickUp with a token sealed like provider keys; the person chooses
**Send to…** on an action item, sees exactly what will be sent, and the task keeps a link back. No automatic sending
and no status sync in the first stage. Part of L5.

## Suggested order

1. **No schema change, small:** D3, D1, D2, D12.
2. **Specs and decisions:** D11 and D5 together (one schema bump), D4, D6.
3. **Larger:** D7, D8, D13.
4. **Waiting:** D14 on L5 and the owner's go-ahead.
5. **Set aside:** D9 and D10.

## Owner's answers (4 December 2026)

1. **Project and task status (D9, D10):** not needed. Mindmax is not meant to be a full project tracker, so both are
   set aside.
2. **Decision log scope (D5):** both meeting conclusions and `/decision` blocks written by hand.
3. **Starter templates (D4):** offered on first use.
4. **Regeneration rule (D3):** changes to task state alone (checked, owner, due) leave a minutes note "unedited".

## Considered, not in this set

- **API tokens, a notes CLI and an MCP server** so coding agents and scripts can read and write notes. The API accepts
  only a browser session (`internal/identity/middleware.go`). This was the largest gap found, but outside the chosen
  focus.
- Comments, reminders and a graph view: deferred in the plan or not requested.
- A web clipper: L2 share extensions cover the phone side.

## Housekeeping found while surveying

- [Parity](parity.md) row "Semantic index (P3.3)" still says "Retrieval and results (P3.4) not built on either side",
  while the next rows record hybrid search and Ask AI as built.
