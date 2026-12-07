# Templates and Tasks filters storyboard: note templates and Tasks view filters (web, inherited by macOS)

**Approved by the owner on 7 December 2026**, accepting every recommended answer to the ten open questions below. Nothing is built yet.

4 December 2026 · Covers backlog items **D4** (note templates) and **D6** (Tasks view filters) ([workflows](../dev-pm-workflows.md), [backlog](../../tasks/todo.md)). Written before any UI, as AGENTS.md requires. Reuses the existing tokens, 720 px column, ⌘K palette, slash menu and Tasks view ([design system](design-system.md), [tasks storyboard](tasks-storyboard.md), [developer notes storyboard](dev-notes-storyboard.md), [decisions and callouts storyboard](decisions-callouts-storyboard.md)). See the [static mockup](templates-task-filters.html), which uses fictional content and has no network dependencies. All sizes and colours in the mockup are proposals, not measurements.

## Requirement

- **D4** templates are ordinary notes under a top-level **Templates** note. **New from template** in ⌘K makes a note from one; `/template` inserts one into the current note. Block IDs are regenerated and only `{{date}}` and `{{title}}` are filled. A starter set (PRD, ADR, 1:1, retro, meeting prep, bug report) is **offered on first use**, never created silently (owner's answer 3, 4 December 2026). The daily journal can use a chosen template, which closes the open journal-template item ([UI refresh](ui-refresh-storyboard.md), build-status row 5: "the optional template is not built").
- **D6** the Tasks view filters by project (whole branch, or No project), owner, due range (overdue, today, this week, no date) and closed; groups by project; keeps the filters in the address; and follows the same project scope rule as search.

## Assumptions to confirm (change these first if wrong)

1. **No note schema change.** A template is a note; a copy is a note. D4 needs one migration only if open question 1's recommended marker is accepted. D6 needs no migration.
2. **No new keyboard shortcuts.** ⌘K, the slash menu and the Tasks filters cover everything, for the same Option-key reasons as the developer notes storyboard (assumption 3).
3. **Nothing leaves the server and no model is called.** Templates are filled by plain text replacement.
4. **Both items are inherited by the Mac app** through the web view (⌘K and Tasks are in the web UI: [parity](../parity.md) rows "⌘K palette", "Tasks view"). Rows to add when built; nothing native to build.
5. **Tasks reads only the member's own notes today** (`internal/tasks/tasks.go:158`: `owner_id=$1 AND workspace_id=$2`). D6 keeps that (open question 10).

---

## D4. Note templates

### What a template is

A template is a **live note that is a direct child of the Templates note**. It is edited, moved, favourited, shared, exported and restored from Trash like any note (the principle "a note before a new record type", [workflows](../dev-pm-workflows.md)). "Templates" is the top-level note; its children are the templates. A template's title is its name in the pickers. Deeper levels are ordinary sub-notes of a template, not templates.

### How the Templates note is identified (recommendation and flag)

Title alone is fragile: it breaks on rename, on a second note called "Templates", on an import that brings one in, and on other languages. The journal shows both ways of doing this and the cost of each.

- **Journal precedent.** Day notes and the Journal note have IDs derived from account, workspace and date, so two devices write the same note (`web/src/journal/journal.ts:1-5, :48-57`). The Journal note is found as the derived one, else a top-level note already titled "Journal" (`web/src/notes/Notes.tsx:1245-1255`). That is a **client-only** lookup; the server never needs to know which note is the journal.
- **Templates are different:** the **server** must know which notes are templates, so Tasks and Decisions can leave them out (see Exclusions). A client-only title lookup cannot do that.

Options:

| Option | Robust to rename | Server can use it | Cost |
| --- | --- | --- | --- |
| A. Title "Templates" at top level | No | Only by title (fragile) | None |
| B. Derived ID, as the journal | Yes | Only with a second copy of the hash in Go (not verified; the web copy is `journal.ts:49-56`) | No migration; an existing note titled "Templates" cannot be adopted |
| **C. A marker on the note (recommended)** | Yes | Yes, in SQL | One migration, stored like the icon (navigation metadata, [UI refresh](ui-refresh-storyboard.md) row 7); sent with the Templates note's first save, as a project id is sent with a new note's first save (`Notes.tsx:764-780`), so creating it offline works |

Recommended: **C**. One marker per member (a partial unique index), set when the person accepts the first-use offer, or by **Use as templates** in the ⋯ menu of any top-level note (this adopts an existing "Templates" note without renaming it). Moving the marked note under another note is refused ("Templates must stay at the top level"), as the spec says top-level. Import and Git sync restore ordinary notes only; the person marks the folder again (open question 1).

### Frames

1. **Templates in the sidebar.** The Templates note and its six children, as ordinary notes (mockup frame 5).
2. **⌘K: New from template** (mockup frame 1). Palette commands are `{id, label, keywords, run}` (`web/src/palette/palette.ts:4-13`); the existing "New note" command is at `Notes.tsx:1412`. A new command **New from template…** is found by "template", "new", "from". Running it switches the palette to a second step listing the templates (the palette's row kinds are fixed to note, create, command and all, `palette.ts:15-19`, so a `template` row kind is added). In that step the typed text is the **new note's title** (like the existing `New note "…"` row, `palette.ts:51`); Enter on a template creates the note, opens it with the caret in the title if none was typed and in the body otherwise (the `focusAfterOpen` values at `Notes.tsx:1412, :1842`). Esc returns to the first step. The note starts in **no project**, as ⌘K's New note does; a project's own "＋" is unchanged (`create(title, projectId)`, `Notes.tsx:767`), and templates are not offered there in this stage.
3. **`/template`** (mockup frame 2). The slash menu is `slashCommands` filtered by words (`web/src/notes/slash-commands.ts:1-19, :28-32`); `/template` (keywords: insert, outline, boilerplate) opens a second list of templates in the same menu, filtered by typing. Choosing one replaces the slash text with the template's content.
4. **First use** (mockup frame 3). If no Templates note exists when the person uses New from template, `/template` or the journal picker, a dialog offers the starter set (see below).
5. **A note made from a template** (mockup frame 4): placeholders filled, a title, checkboxes for headings untouched.
6. **Journal picker** in Settings ▸ General (mockup frame 6).
7. **No templates yet** (Templates note exists, empty): the picker says "No templates yet. Add notes under Templates, or add the starter set." with both actions.
8. **Phone at 320 px.** The pickers are lists with 44 px rows; the first-use dialog is a full-width sheet with the six checkboxes at 44 px; no horizontal scroll.
9. **Read-only (shared note open).** `/template` and New from template are unavailable on a note the person cannot edit (the existing edit-blocked rule disables New note: `Notes.tsx:1412`, `editBlocked`).

### Where `/template` inserts

At the caret's **top-level block**: if that block is an empty paragraph (the slash text deleted, `SlashMenu.tsx:40`), the template replaces it; otherwise the content goes **after** that block. It never splits a paragraph, a list item or a table cell. The template's own title is **not** inserted (the target note keeps its title); only its content is. The caret lands at the start of the inserted content. One ⌘Z removes the whole insertion (one transaction).

### Placeholders

Only two, matched exactly and case-sensitively, in **text nodes only** (not attributes, not link addresses):

| Placeholder | New from template | `/template` | Journal day |
| --- | --- | --- | --- |
| `{{date}}` | today, the person's local day, as "4 December 2026" (the journal title style, `journal.ts:20-24`; the local day as in `web/src/tasks/logic.ts:5-9`) | same | that day |
| `{{title}}` | the typed title, or "<template name> · 4 Dec 2026" when none was typed | the current note's title ("Untitled" if empty) | that day's title ("4 December 2026") |

Anything else in double braces (`{{owner}}`, `{{ date }}`) stays as written, so a template can show a placeholder to fill by hand. There is no escape syntax and no expression language. The date format is open question 4.

### What is copied, and block IDs

The copy is made from the template's current content, as a deep copy:

- **Every `attrs.id` is dropped and a fresh UUID assigned** to each node that carries one (paragraph, heading, lists, list item, task item, quote, code block, rule, toggle: the `blocks` list used by the editor's `UniqueID`, `web/src/notes/editor-extensions.ts:11, :61`). The server requires unique IDs inside a note (stated in the decisions storyboard as `internal/notes/document.go:152-158`, **not re-read here**). The new-note path assigns them explicitly, as the New meeting path does (`Notes.tsx:786`: `attrs: { id: id() }`), so the result never depends on the editor filling gaps.
- **Task items:** `checked` is reset to unchecked; `owner` and `due` are kept as written (a template may carry "Owner: Priya").
- **Meeting block:** copied with `meetingId: null` (an empty block), never the template's meeting. No other reference to a real record is copied.
- **Note links** keep their address. **Schema version** of the copy is derived from its own content (`schemaVersionFor`, `Notes.tsx:787`). A template whose version this client does not know is refused with "This template needs a newer version of Mindmax".
- The template note itself is never changed.

### The starter set (offered on first use)

Dialog (mockup frame 3): "You have no templates yet. Add the starter set? These are ordinary notes under a new Templates note. You can edit or delete them." Six checkboxes, all ticked; **Add** (adds the ticked ones), **Create empty Templates note**, **Not now**, and a **Don't offer again on this device** link. Nothing is created until **Add** or **Create empty**. After Add, the template picker the person came from opens, so the first use continues. The starter set can be added later from the picker's footer link (**Add starter templates**), which adds only starters whose title is not already a child (a renamed one is added again; harmless).

Starters contain **no checklist items**: an empty or sample checkbox in a fresh note would appear in the Tasks view as a task, because Tasks lists every task item and does not skip empty text (`internal/tasks/tasks.go:94-123, :178-184`). Where a list of actions is wanted the starter uses bullets, and the person turns one into a checklist when it is real.

Exact outlines (H2 = Heading 2, "•" = bullet, "1." = numbered, plain lines are paragraphs; the template's note title is the first word(s) before the colon):

**PRD**
- Paragraph: `Product requirements for {{title}}. Written {{date}}.`
- H2 Problem; paragraph `What is going wrong today, for whom, and how do we know?`
- H2 Goals; • (empty bullet)
- H2 Non-goals; • (empty bullet)
- H2 Users and use cases; • (empty bullet)
- H2 Requirements; • (empty bullet)
- H2 Success measures; • (empty bullet)
- H2 Open questions; • (empty bullet)
- H2 Rollout and risks; paragraph `Order of release, who is told, how to roll back.`

**ADR**
- Paragraph: `Status: Proposed · Date: {{date}}`
- H2 Context; paragraph `What forces are at play? What is the problem that needs a decision?`
- H2 Decision; paragraph `We will …`
- H2 Options considered; • (empty bullet)
- H2 Consequences; • Good: ; • Bad: ; • To watch:
- H2 Links; • (empty bullet)

**1:1**
- Paragraph: `1:1 with {{title}} · {{date}}`
- H2 Check-in; paragraph `How are things, in their words?`
- H2 Follow-ups from last time; • (empty bullet)
- H2 Topics; • (empty bullet)
- H2 Feedback; • (empty bullet)
- H2 Growth and career; • (empty bullet)
- H2 Follow-ups; • (empty bullet)

**Retro**
- Paragraph: `Retrospective: {{title}} · {{date}}`
- H2 What went well; • (empty bullet)
- H2 What did not; • (empty bullet)
- H2 What we learned; • (empty bullet)
- H2 Ideas to try; • (empty bullet)
- H2 Actions; paragraph `One line each: what, who, by when.`; • (empty bullet)

**Meeting prep**
- Paragraph: `Prep for {{title}} · {{date}}`
- H2 Purpose; paragraph `Why are we meeting, and what should be true afterwards?`
- H2 Attendees; • (empty bullet)
- H2 Agenda; 1. (empty numbered item)
- H2 Questions to ask; • (empty bullet)
- H2 Context and links; • (empty bullet)
- H2 Decisions needed; • (empty bullet)
- H2 After the meeting; paragraph `Add the meeting with /meeting to record minutes and action items.`

**Bug report**
- Paragraph: `Bug: {{title}}. Reported {{date}}.`
- H2 Summary; paragraph `One sentence: what happens, and where.`
- H2 Environment; • Version or build: ; • Device or browser: ; • Account or workspace:
- H2 Steps to reproduce; 1. (empty numbered item)
- H2 Expected; paragraph (empty)
- H2 Actual; paragraph (empty)
- H2 Evidence; paragraph `Logs, links, screenshots (attach files to this note).`
- H2 Impact and severity; paragraph (empty)
- H2 Cause and fix; paragraph `Suspected cause, then the fix and how it was verified.`

(Copy is a proposal for review; the wording changes freely before build.)

### Journal template

Today's note is made only once the person types (`Notes.tsx:1243-1300`: an empty day is installed unsaved with the title `journalTitle(key)`, saved and filed under Journal on first edit). With a journal template chosen, the **unsaved day opens pre-filled** from the template with `{{date}}` and `{{title}}` set to that day, and is still saved only on the first edit, so merely opening Today leaves no note. This applies to any day opened for the first time, including past days from the week strip; an existing day is never touched. If the chosen template is gone (deleted, trashed), the day opens blank and Settings says "The chosen template is missing" (never a failure). The choice is stored **per device**, like the other start-up settings (open question 7). Journal day IDs stay derived, so two devices with different templates converge on whichever saves first.

### Exclusions: Tasks, Decisions, search

- **Tasks and Decisions leave out the whole Templates subtree.** Today `GET /api/v1/tasks` selects every live note with a task item (`tasks.go:158`) with no exclusion, so a template with a checklist would list its boxes as real tasks (and ✓ them for real). Proposed: the query also excludes notes whose ancestor chain reaches the marked Templates note (a recursive check, the pattern already used in `internal/notes/write.go:187-190`). The same rule applies to D5's `/decision` blocks, and Home's due-today list should be checked to use the same source (not verified). A copy made from a template is an ordinary note, so its tasks appear as usual.
- **Search keeps them.** Templates are findable by keyword and meaning search like any note (they are useful to find); the result's path already shows "Templates /". Not excluded from Ask AI (open question 3).

### Offline, sharing, export

- **Offline.** Templates are notes, so with device notes enabled the cached ones can be used offline: New from template builds the content from the device copy and goes through the existing create and outbox path (backlog: "works offline through the existing create and outbox paths"). A template not cached shows "This template is not saved on this device". **Which notes are cached is not verified here.** The first-use starter set needs a connection (six notes at once); offline the dialog says so and offers **Create empty Templates note** only (open question 5).
- **Sharing.** A template or the Templates note can be shared like any note (read or edit). Templates offered to a person are their **own**; notes shared with them are not listed as templates. Anyone who gets an edit share sees the literal `{{date}}` text.
- **Export and import.** Markdown export writes the Templates folder and each template as an ordinary file, with `{{date}}` as text; JSON export and Git sync the same. Import restores them as ordinary notes; the marker is not carried (open question 1), so the person chooses **Use as templates** again.

### Accessibility

- Both pickers are listboxes with arrow keys, Enter to choose and Esc to go back; the option name is the template title; a polite live region says "6 templates" after typing a filter.
- The first-use dialog is a labelled modal: focus starts on **Add**, Tab stays inside, Esc is **Not now**, focus returns to the control that opened it. Each starter checkbox has the template name as its label.
- A placeholder that was filled is plain text afterwards; nothing is announced as special.

### Parity

Inherited through the web view. Add rows to [parity](../parity.md) when built; native clients that edit notes outside the web view need nothing new (no schema change).

### Open questions (D4)

See the consolidated list: 1 to 7.

---

## D6. Tasks view filters

### What exists

The view lists every open task grouped by note or by due date, with a **Show closed tasks** switch and a **Group by** select, both remembered per device (`web/src/tasks/TasksView.tsx:25-27, :106-111`; `web/src/tasks/logic.ts:3, :14-31`). The server returns up to 2000 tasks, newest changed note first (`internal/tasks/tasks.go:23, :157-190`), and each task carries `noteId, noteTitle, noteRevision, itemId, text, checked, owner, due` (`tasks.go:33-42`), with **no project**. Owner is free text (`tasks.go:116-118`; [workflows](../dev-pm-workflows.md) "Owners").

### Filters

| Filter | Values | Rule |
| --- | --- | --- |
| **Project** | All (default), No project, one project | A project means its **whole branch** (sub-projects included), the rule search uses: `n.project_id IN (SELECT public.mindmax_project_branch($n::uuid))`, "none" is `n.project_id IS NULL` (`internal/search/search.go:101-117`; the function is defined in `db/migrations/0037_nested_projects.sql:9-14`). A sub-note always has its parent's project (`internal/notes/write.go:75-83, :183-191`), so filtering the note covers its sub-notes. |
| **Owner** | Anyone (default), No owner, or a name | A name matches exactly after trimming, ignoring case. "Grejo", "grejo" and "GJ" stay three owners (no merging; D7 later links owners to people). There is no "Me" shortcut, because nothing maps the signed-in person to an owner string yet. |
| **Due** | Any (default), Overdue, Today, This week, No date | One choice. **Overdue** = open and due before today. **Today** = due today. **This week** = due from today to the coming Sunday (the journal's Monday to Sunday week, `journal.ts:34-42`). **No date** = no `due`. Closed tasks are never "overdue" (the chip is red only when open, `TasksView.tsx:149`). |
| **Closed** | the existing **Show closed tasks** switch | Unchanged behaviour; now also part of the address. |
| **Group by** | Note, Due date, **Project** | Project groups are headed by the project path ("Payments / Billing"), in the order of the person's project list, **No project** last; inside a group the server's order. Each row shows its note title as a small link, as the Due-date grouping does (`TasksView.tsx:130`). |

Filters combine with AND. The default (all empty, closed off, group by note) is exactly today's view.

### Server or client

**Server, for the four filters.** The list is capped at 2000 *before* any client filter (`tasks.go:179-183`), so filtering a truncated list in the browser would hide tasks that match. Therefore:

`GET /api/v1/tasks?project=<uuid|none>&owner=<text>&ownerless=1&due=overdue|today|week|none&closed=1&today=YYYY-MM-DD`

- `today` is the person's local day, as `date` is for adding a task (tasks contract: "so the server never guesses a time zone"); the server derives the week from it. Bad values are `400 invalid` (the validators already in the package, `validUUID` at `tasks.go:57`). No parameters returns exactly today's response.
- The project condition goes in SQL beside `owner_id/workspace_id` (`tasks.go:158`); owner, due and closed are applied in the existing walk (`tasks.go:178-184`). `truncated` then means "more than 2000 **matching** tasks".
- The response gains `projectId` (nullable) per task. Names and order come from the project list the web already holds (`projectChoices`, `Notes.tsx:773`; cached offline, [parity](../parity.md) row "Projects offline"), so there is no join and no names in this API.
- A project id that does not belong to the member returns an empty list, not an error or a "not yours" message, and gets a cross-account integration test as every package has.
- **Offline** the same pure function filters the cached notes (`web/src/tasks/device.ts:23-43`, which today builds tasks without a project). Project filtering offline depends on the cached note-to-project map; **not verified**. Where the map is missing the project control says "Projects need a connection" and the other filters still work.
- **Shared notes and project grants.** Tasks reads only the member's own notes (`tasks.go:158`), and a project-scoped search also leaves out notes shared with the person (`search.go:101`). So "the same rules as search" holds for D6 without change; shared-project tasks would be a separate item (open question 10).

### The address

The areas are **React state, not routes**: `area` is a `useState` (`Notes.tsx:142`) switched by `showArea` (`:158`), and the app reads only the hash, for secret share links (`web/src/App.tsx:18-22`) and `#note=` links ([parity](../parity.md) row "Links between imported notes"). There is no router and no history entry per area. So "filters kept in the address" needs a small new rule:

- **Form:** `/#tasks?project=<id>&owner=Priya&due=week&closed=1&group=project`. Parameters appear only when set; names are percent-encoded; `ownerless=1` is "No owner"; `project=none` is "No project". The `#tasks` prefix keeps it apart from `#note=` and share tokens (their parsers are not re-read here: **to verify** they ignore it).
- **Writing:** every filter change updates the address with `history.replaceState`, so filtering adds no history entries and Back does not step through filter changes. Choosing **Tasks** in the sidebar writes the current filters.
- **Reading:** on load, and on `hashchange`, a `#tasks` address opens the Tasks area with those filters. An address with filters wins over the per-device remembered values; with no address, the remembered Show closed and Group by apply as today, and the filters start empty.
- **Bookmark:** the address works as a bookmark or a link to another device of the same person. It carries a project **id**, so it is private to the account; a stranger opening it sees a sign-in page, not the filter.
- **Stale values:** an unknown or archived project shows "That project is no longer available" and the filter is dropped. An invalid `due` is ignored.
- **Mac app:** the web view keeps same-origin fragment links (parity row "Links between imported notes"); the Mac's own menu opens plain Tasks (open question 8).

### Frames (match the mockup)

7. **Tasks with filters, grouped by project**, light and dark: a filter row under the existing controls (Project, Owner, Due, Group by, the closed switch), a count line "9 tasks" in a polite live region, project group headings, rows with note links.
8. **Open controls:** the project picker (a tree with "All projects" and "No project" first, indented sub-projects) and the due menu with five options.
9. **Phone at 320 px:** the quick-add field stays on top; filters collapse into one **Filters (2)** button opening a sheet (project, owner, due, group, closed; a **Done** button); active filters show as removable chips with 44 px targets under the button. No horizontal scroll.
10. **Empty and edge states.** No tasks at all: unchanged "No tasks yet…" (`TasksView.tsx:114`). Nothing matches: "No tasks match these filters." with **Clear filters** (also clears the address). Nothing overdue: "Nothing is overdue." with **Clear filters**. Closed off hides everything: unchanged "No open tasks. Turn on Show closed tasks…". Truncated: "Only the first 2000 matching tasks are shown. Narrow the filters." (today's line is at `TasksView.tsx:157`). Error and loading stay as they are, and a filter change keeps the old list visible with "Updating…" rather than blanking.
11. **Addresses** (mockup frame 9): a table of example addresses and what each shows.

### Interactions and accessibility

- Each filter is a labelled native control (select or radio group); changing it takes effect at once; focus stays on the control just used; the count is announced ("3 overdue tasks, grouped by project").
- Project, Owner and Due are real `select`/text fields on a phone (the platform sheet), 44 px at 320 px. The owner field offers suggestions from the loaded tasks (and keeps the current value if the list no longer contains it), plus a **No owner** checkbox; this avoids a second request for a list of owners, and D7 replaces it with people (open question 9).
- Group headings stay real headings (`h2`, as `TasksView.tsx:123`); overdue is "Overdue · date" in words, not colour alone (`logic.ts` `dueLabel`).
- No new shortcut. ⌘K already has "Go to Tasks" (`Notes.tsx:1422`); a "Show overdue tasks" command is not proposed.

### Parity

Inherited. Add a row to [parity](../parity.md) when built; update the [tasks contract](../tasks-contract.md) (new query parameters, `projectId`, and the Templates exclusion) with the behaviour.

### Open questions (D6)

See the consolidated list: 8 to 10.

---

## Frames (match the mockup)

1. **⌘K: New from template** (second step with typed title).
2. **`/template`** in the slash menu.
3. **First-use dialog** with the six starters.
4. **A note made from a template** with placeholders filled.
5. **Sidebar** with Templates and its children, and the **template exclusion** from Tasks.
6. **Journal template** setting and a pre-filled day.
7. **Tasks filters**, light and dark, grouped by project.
8. **Open controls** (project tree, due menu).
9. **Phone at 320 px** with the Filters sheet; **address examples**.
10. **Empty and edge states** for both items.

## Shared checks (both items)

- **Light and dark:** every frame appears in both themes where it matters, with the tokens `--canvas`, `--nav`, `--text`, `--sec`, `--accent`, `--div`, `--danger`; real contrast is checked in the running app.
- **320 px:** no horizontal page scroll; chips and rows wrap.
- **Reduced motion:** no animation is proposed.
- **Mac menus:** no new ⌘ keys.
- **Implementation checks, not done:** web tests (ID regeneration, placeholder filling, filter function), a Go integration test for the template exclusion and for cross-account project filtering, the `GET /api/v1/tasks` parameters and truncation after filtering, an offline create from a cached template on the built Go server, hash handling next to share links and `#note=`, keyboard and screen-reader pass, real Hindi text in a template and an owner filter, 320 px layout in the running app, Mac web view pass.

## Not verified (read this before approving)

- That the server's unique-ID rule is exactly as the decisions storyboard cites (`document.go:152-158`); only `:150-160`'s text case was read.
- Whether the editor's `UniqueID` fills IDs on pasted or inserted JSON; the design avoids relying on it.
- Which notes the device store caches (templates offline), and whether the project map is complete offline.
- How `navigationPage` lists the children of a given note (only `parentId=root` calls were read, `Notes.tsx:1250, :1360`).
- That Home's due-today list reads the same source as the Tasks API.
- That the share-link and `#note=` parsers ignore a `#tasks?...` hash.
- A Go twin of the journal ID hash (option B) was not looked for.

## Consolidated open questions for the owner (all recommendations accepted, 7 December 2026)

1. **How the Templates note is identified.** Recommended: a marker on the note (one migration, stored like the icon, sent with its first save), set by the first-use offer or **Use as templates** in a top-level note's ⋯ menu, so rename-proof and adoptable; templates are its **direct children** only. Alternatives: a derived ID like the journal (no migration, cannot adopt an existing note), or the title "Templates" (fragile, not usable by the server).
2. **Where `/template` inserts.** Recommended: replace an empty block or go after the caret's top-level block, content only (no title), one undo step.
3. **Templates in Tasks, Decisions and search.** Recommended: leave the whole Templates subtree out of Tasks and Decisions (and check Home), keep it in keyword and meaning search and Ask AI. Alternative: also hide it from search.
4. **Placeholders.** Recommended: `{{date}}` as "4 December 2026" (the journal title style), `{{title}}` the typed title (or "<template> · 4 Dec 2026" if none; the current note's title for `/template`), exact match only, text nodes only. Alternative: ISO dates.
5. **Starter offer.** Recommended: offered once per use until **Add**, **Create empty** or **Don't offer again on this device**; online only; no checklist items in any starter (they would show as tasks); a footer link adds missing starters later.
6. **What a copy keeps.** Recommended: fresh block IDs; task items unchecked with owner and due kept; meeting block emptied; template unchanged.
7. **Journal template.** Recommended: chosen in Settings ▸ General, stored per device, applied to any new day (unsaved until the first edit); a missing template means a blank day with a notice in Settings. Alternative: stored per workspace on the server.
8. **The address for filters.** Recommended: `/#tasks?project=…&owner=…&due=…&closed=1&group=project`, written with `replaceState` (no history entries), read on load and on `hashchange`, address wins over remembered values. Alternative: a real path and router (a larger change to the whole app).
9. **Filters server-side, and their meaning.** Recommended: all four filters on the server before the 2000 cap, with the person's `today` sent; owner matches exactly ignoring case with a **No owner** choice and no "Me" yet; due is a single choice, **Overdue** is open and before today, **This week** is today to Sunday; project names and order from the web's own project list; owner field is text with suggestions until D7. Alternative: filter only in the browser (wrong when truncated).
10. **Scope.** Recommended: own notes only, as Tasks and scoped search both are today; tasks in shared notes or shared projects are not added (a separate item if wanted).
