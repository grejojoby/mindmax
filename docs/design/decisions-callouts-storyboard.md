# Decisions and callouts storyboard: callouts and the decision log (web, inherited by macOS)

**Approved by the owner on 4 December 2026:** every recommended answer to the ten open questions below was accepted. Nothing is built yet.

4 December 2026 · Covers backlog items **D11** (callouts) and **D5** (decision log) ([workflows](../dev-pm-workflows.md), [backlog](../../tasks/todo.md)). Written before any UI, as AGENTS.md requires. Reuses the existing tokens, 720 px column and Tasks view layout ([design system](design-system.md), [tasks storyboard](tasks-storyboard.md), [developer notes storyboard](dev-notes-storyboard.md)). See the [static mockup](decisions-callouts.html), which uses fictional content and has no network dependencies. All sizes and colours in the mockup are proposals, not measurements.

## Requirement

Two items that ship together under one note schema bump, because both add a node to the note document:

- **D11** a callout block (note, tip, warning, risk) that holds paragraphs and lists.
- **D5** a **Decisions** view derived like Tasks, from two sources the owner confirmed on 4 December 2026: the typed conclusions of meeting minutes, and `/decision` blocks written by hand in any note ([workflows](../dev-pm-workflows.md), "Owner's answers", item 2).

## Assumptions to confirm (change these first if wrong)

1. **The version number is 5, not 4.** [The workflows document](../dev-pm-workflows.md) says D5 and D11 "share note schema version 4", but version 4 is already the toggle block: `internal/notes/document.go:50-56` and `:220-226` (`version = max(version, 4)`), `web/src/notes/schema-version.ts:10-13`, migration `0035` (`db/migrations/0035_*.sql:1-4`, check `IN (1, 2, 3, 4)`), [notes contract](../notes-contract.md) "Toggle blocks (schema version 4)". The next number is **5**. This storyboard uses 5 (open question 1).
2. **The decision log is derived and nothing is copied**, as Tasks is ([tasks contract](../tasks-contract.md), first paragraph). Hand-written decisions are read from the note's own blocks; meeting conclusions are read from the meeting's stored minutes. No decisions table.
3. **No new keyboard shortcuts.** Slash menu, the palette (⌘K) and Tab cover every action, for the same Option-key reasons as the developer notes storyboard (assumption 3).
4. **Nothing leaves the server and no model is called.** The view reads what is already stored. Whether a conclusion is a "decision" is the minutes model's existing output ([meeting contract](../meeting-ai-contract.md), 313-333), not something this item judges.
5. **Both items are inherited by the Mac app** through the web view; the one native obligation is to preserve the new nodes (Parity).

---

## D11. Callouts

### What a callout is

A block with a **kind** (`note`, `tip`, `warning`, `risk`) and content of paragraphs and lists (bullet, numbered, checklist). It is a container like the toggle (`web/src/notes/toggle-node.ts:6-19`: `group: 'block'`, `defining: true`), without folding. It is for emphasis inside a spec: a note, a tip, a warning, a risk.

A checklist inside a callout is an ordinary `taskList`, so its items still appear in the Tasks view (Tasks walks every `taskItem` in a note: `internal/tasks/tasks.go:95-103`).

### Frames

1. **Typical.** Four callouts in a note (mockup frame 1). Each has a 4 px left bar and a faint tint in the kind colour, a glyph and the kind **word** ("Note", "Tip", "Warning", "Risk") at the start of the first line's header row, then the content. Colour is never the only cue.
2. **Empty.** A new callout holds one empty paragraph with the placeholder "Write a note" (kind word changes with the kind). An empty callout is stored; it is not removed automatically.
3. **Changing kind.** Click the glyph (a real button) to open a four-item menu (Note, Tip, Warning, Risk), as in the mockup. The content is untouched; only the `kind` attribute changes. The palette (⌘K) offers "Change callout to…" with the caret inside one.
4. **Lists inside.** A bullet, numbered or checklist inside a callout indents as it does in the page. A heading, code block, table, toggle, quote or another callout is **not allowed inside** (proposed, per the spec "paragraphs and lists"); see Stored and exported for what the server refuses and what paste does.
5. **Slash menu.** `/callout` lists the four kinds; `/tip`, `/warning`, `/risk` and `/note` filter to one. Each entry shows its glyph (mockup frame 2). Matching is the existing word filter over label and keywords (`web/src/notes/slash-commands.ts:31-35`).
6. **Phone at 320 px.** The bar and glyph stay; padding shrinks to 8 px; the kind menu is a 44 px-target list. No horizontal scroll.
7. **Offline.** A normal note edit saved to the device and synced later; no request is made.
8. **Read-only (shared, secret link, history preview).** Same look; the glyph is a static icon, not a button.
9. **Older client.** A client that only knows schema versions up to 4 refuses a version 5 note instead of opening it, as for tables and toggles (`internal/notes/document.go:50-56`).

### Interactions and shortcuts

- Insert: slash menu (`SlashMenu.tsx` handles one command id per case, for example `case 'toggle'` at `web/src/notes/SlashMenu.tsx:52`) or the "＋" block handle, which opens the same menu.
- Leaving a callout (proposed, to be confirmed in the browser): **Enter** on an empty last paragraph exits to a paragraph after the callout; **Backspace** at the start of an empty first paragraph unwraps it into a normal paragraph. Enter inside a list item behaves as in any list.
- Kind menu: Space/Enter opens, arrows move, Enter chooses, Esc closes and returns the caret to the text.
- Undo (⌘Z) undoes a kind change like any edit.
- **Shortcut check against `keymap.ts`:** none added.
- Typing `> [!NOTE]` does not convert on the fly (not proposed); only the import reads it.

### Accessibility

- The callout is a labelled group: role `group`, accessible name the kind word ("Warning"). The glyph button is named "Callout kind: Warning, change".
- Kind colours use existing tokens where possible (`--accent` note, `--danger` risk) plus the code-token greens and ambers used in the developer notes mockup for tip and warning. Contrast of text on the tint is **checked with a contrast tool during implementation** in both themes, not claimed here.
- Forced colours: the left bar keeps a system border.
- Hindi and other scripts: content is ordinary text; the kind words are interface text (translation is out of scope, as everywhere).

### Stored and exported

- Stored: `{"type":"callout","attrs":{"id":UUID,"kind":"note|tip|warning|risk"},"content":[paragraph, (paragraph|bulletList|orderedList|taskList)*]}`.
- Server validator (grounded in `internal/notes/document.go`):
  - the node is admitted in the parent switch beside `toggle` (`:99`), and gets its own parent case that accepts only `paragraph`, `bulletList`, `orderedList`, `taskList` (the pattern of the `table`/`tableRow` cases at `:111-122`);
  - it joins the id-bearing node list (`:152-158`: unique UUID `id`), with `kind` as an allowed attribute that must be one of the four values (pattern of `heading.level` at `:163-168`);
  - first child must be a paragraph (the rule for list items at `:217`);
  - `version = max(version, 5)` (pattern of `:225`); the default case at `:288` already refuses unknown node types, so older servers refuse callouts.
- Editor: a `CalloutNode` beside `ToggleNode` (`web/src/notes/editor-extensions.ts:8`, `:59`), added to the `blocks` list used by `UniqueID` (`:11`). It needs a small node view for the glyph button, built like the toggle's, whose `ignoreMutation` keeps the button out of the document (`toggle-node.ts:62-67`).
- **Markdown export** (`web/src/notes/export.ts:92-114` and the server writer `internal/portability/export/markdown.go:276-334`; both fall to a default that would drop the marker today, `export.ts:112`): a GitHub-style admonition, a blockquote whose first line is the marker.

  | Kind | Markdown first line |
  | --- | --- |
  | note | `> [!NOTE]` |
  | tip | `> [!TIP]` |
  | warning | `> [!WARNING]` |
  | risk | `> [!CAUTION]` |

  The rest of the content follows as quoted lines, exactly as a blockquote is written today (`export.ts:98`). **`risk` maps to `[!CAUTION]`**, the fifth marker of the GitHub alert syntax (from general knowledge of that syntax, not checked in this repository). Reason: it keeps all four kinds distinct, so export then import is lossless, and a Markdown viewer that knows the syntax shows a stronger style than a warning. A viewer that does not know it shows an ordinary quote starting with the marker text, which is readable.
- **Markdown import** (`internal/portability/markdown/convert.go:255-260`, the `ast.Blockquote` case): a blockquote whose first paragraph begins with `[!NOTE]`, `[!TIP]`, `[!WARNING]` or `[!CAUTION]` (case-insensitive) becomes a callout of that kind, the marker line removed. `[!IMPORTANT]` (also GitHub's) is imported as `warning`, written back as `[!WARNING]` (open question 3). An unknown marker stays a blockquote. If the quote holds anything other than paragraphs and lists (a heading, code, table), it stays a **blockquote** and the import report gets a warning, using the importer's existing `c.warn` mechanism (`convert.go:240-267`), so nothing is flattened silently.
- Plain-text export treats a callout as a block container like a quote (`web/src/notes/plain-text.ts:32`, one line each), with the kind word as a prefix ("Warning: ..."); the Go plain-text path is changed to match (to confirm in implementation).
- Git sync uses the same Markdown writer; JSON export keeps the node.
- Paste: HTML pasted from another page does not create callouts (the editor's `PlainPaste` is unchanged). Copy and paste inside Mindmax keeps the node.

### Parity

Inherited through the web view. Native editors outside the web view must preserve `callout` nodes (Schema version 5 below).

### Open questions (D11)

See the consolidated list: 1, 3, 4.

---

## D5. Decision log

### Node design: recommendation

**A separate `decision` node, not a callout variant.** Reasons:

1. **Different fields.** A decision has `kind` (five values: decision, conditional, rejected, proposal, open), `condition`, `replaces` and a date. A callout has four unrelated kinds and free content. Folding them together would need a node whose valid attributes depend on one of its attributes.
2. **Different content.** A decision's text is one line of inline text, like a heading (the validator's `paragraph`/`heading` inline case, `internal/notes/document.go:103-106`); a callout holds blocks. Keeping the text inline makes the log row and the export one line.
3. **Cheap to derive.** The log needs to find decisions without guessing. Tasks does this by walking for a single node type (`internal/tasks/tasks.go:95-103`, the SQL prefilter on the type name at `:158`). One node type keeps the same method; a callout with a "decision" kind would hide decisions among warnings.
4. **Matches the meeting vocabulary.** The kinds, `condition` and `replaces` are exactly the minutes conclusion fields (`internal/meetings/contract.go:176-184`), so both sources show the same row.
5. **Independent evolution.** Either node can later change without touching the other, and an older reader that refuses version 5 loses nothing it could have understood from a half-shared node.

Cost: two nodes instead of one, and `/decision` does not inherit the callout menu. Both small.

### Decision block: fields

`{"type":"decision","attrs":{"id":UUID,"kind":"decision|conditional|rejected|proposal|open","condition":text|null,"replaces":text|null,"date":"YYYY-MM-DD"|null},"content":[inline text]}`

- **kind** same five values and labels as the minutes (`internal/meetings/minutesnote.go:169`: Decision, Conditional, Rejected, Proposal (not accepted), Open). Default on insert: `decision`.
- **text** the inline content: one line, up to 500 characters in the view (as a task, `internal/tasks/tasks.go:23`), marks allowed as in a paragraph (so a decision can link to a note or an MR).
- **condition** optional plain text, 1 to 500 characters, no control characters. Shown only when kind is `conditional`, kept if kind changes (so switching and back does not lose it). The meeting contract requires it for `conditional` (`meeting-ai-contract.md:329-331`); for hand-written blocks it is not required, so a note can always be saved mid-edit (open question 5).
- **replaces** optional plain text, up to 500 characters: the earlier outcome this one changes, in words, as the minutes write it.
- **date** the day the decision was made, `YYYY-MM-DD`, validated like a task's `due` (`internal/notes/document.go:372-378`). Set to today when the block is made, editable (open question 6).

### How it looks, and how it differs from a callout

- A callout is a **tinted band with a left bar** for emphasis. A decision is a **bordered card on the navigation surface** with a kind pill at its top-left ("Decision", "Conditional"...), the text in the normal size below, then small labelled field rows ("On condition", "Replaces", "Date") (mockup frame 3). Different shape, different weight, different words: the two are never confused.
- **Editing state.** The pill is a menu button (five kinds). The text is editable inline. "On condition" shows for conditional. "Replaces" and "Date" are quiet dashed chips when empty (as D2's "＋ Owner"), visible on hover, focus and touch. "Replaces" opens a small text field with "Pick an earlier decision" (open question 7).
- **Read state.** The same card, fields as plain text, no controls.
- **Slash command.** `/decision` (keywords: decide, agreed, adr) inserts a card with the caret in the text.
- **Meeting minutes.** The generated minutes keep their Conclusions **table** as today (`internal/meetings/minutesnote.go:250-258`); this item does not change how minutes are written.

### Decisions view

**Entry.** **Decisions** in the sidebar directly under **Tasks** (the sidebar's `Tasks` link is `web/src/notes/Notes.tsx:1516`; areas are a state value at `:142`, not a URL route, so "route" here means a new area `decisions`). Palette command "Go to Decisions" beside "Go to Tasks" (`:1422`). Not added to the phone bottom bar (Home, Search, New, Tasks, `:1834`); on a phone it is reached from the sidebar drawer.

**API (proposed, same shape as Tasks).** `GET /api/v1/decisions?kind=&project=&from=&to=` returns `{decisions, truncated}`, session required, capped like Tasks (2000, `tasks.go:23`). Row: `id, kind, text, condition, replaces, date, source{type:"note"|"meeting", noteId, noteTitle, meetingId?, meetingTitle?}, replacedBy{id, text, date}|null`. Read only; there is no POST or PATCH, because decisions are edited where they live (the note), and a meeting conclusion is edited by regenerating or correcting the minutes.

**Columns shown per row** (mockup frame 4):

| Field | From a hand-written block | From meeting minutes |
| --- | --- | --- |
| Kind pill | `kind` | `kind` |
| Text | block text | `text` |
| Condition line | `condition` | `condition` |
| Source | the note title (opens the note at the block) | "Meeting: <title>", opening the minutes note |
| Date | `date` | the meeting's date, in the meeting's own time zone (`internal/meetings/results.go:237` reads `timezone` and `created_at`) |
| Replaced by / Replaces | see Chains | see Chains |

**Where the data comes from, and what is deliberately not parsed.**

- Hand-written: every `decision` node in every live note of the member, in document order, found by the same prefilter-then-walk method as Tasks (`tasks.go:157-158`, `:95`).
- Meetings: the **structured** conclusions stored on the meeting record (`mindmax_meetings.minutes` jsonb, `db/migrations/0010_meetings.sql:25`; kinds, `condition`, `replaces`, `evidence`), not the minutes note's Conclusions table. The table merges the condition and replaces text into the sentence (`minutesnote.go:172-180`) and may be edited by the person; parsing it would guess. Consequence: an edit to the table is not reflected in the log (open question 8).
- A meeting in the trash, or whose host note is in the trash, is left out and returns with its note, as Tasks does ([tasks storyboard](tasks-storyboard.md), "Source trashed").
- Regenerated minutes: the log reads each meeting's **current** conclusions, so a "(regenerated ...)" sibling note is not a second source. (The sibling-note behaviour is in `dev-pm-workflows.md`, table row "Meeting follow-ups" and D3.)

**Merging and deduplication.** Every row has an identity from where it lives: `note:<noteId>:<blockId>` or `meeting:<meetingId>:<index>`. Rows are never merged by similarity. One exact rule only: if a hand-written block and a meeting conclusion have the **same text after trimming, collapsing whitespace and ignoring case**, and the block sits in the meeting's minutes note or in the note that holds the meeting block, the two are the same decision written twice. One row is shown, the hand-written one (the person's own words win), with a quiet "also in the meeting minutes" line. Anything else stays two rows; a near-duplicate is the person's to resolve.

**Filters** (a row of controls above the list; remembered per device, like the Tasks switches):

- **Kind:** toggle chips for the five kinds. Proposed default: Decision, Conditional and Rejected on; Proposal and Open off, because Open includes the minutes model's "no decision was reached" conclusion (`meeting-ai-contract.md:326-327`) and would fill the log with non-decisions (open question 8).
- **Project:** All, No project, or a project; a project means its whole branch, using the same scope rule as search (`internal/search/search.go:100-113`, `mindmax_project_branch`). A meeting's project is the project of the note holding the meeting block (to confirm how child notes resolve a project, since the index at `db/migrations/0027_projects.sql:18` is on top-level notes).
- **Date:** Any time, Last 7 days, Last 30 days, Custom range (two native date controls).
- **Show replaced decisions** switch, off by default (see Chains).

Filters are empty or combined with AND. The sort is newest date first, grouped by month with a heading per month, then document order.

**Chains: `replaces`.** The minutes write `replaces` as words describing the earlier outcome, not an id (`meeting-ai-contract.md:323-327`; `Conclusion.Replaces *string`, `contract.go:182-183`). So a chain can only be drawn by matching words:

- The **later** row always shows "Replaces: <text>" from its own field, whether or not the earlier row is found.
- A decision is marked **Replaced** when a later decision's `replaces`, normalised as above, equals its text exactly. The earlier row then shows a muted "Replaced by <text> · <date>" that scrolls to the later row. A person who picks the earlier decision in the "Replaces" picker gets an exact match by construction, because the picker copies its text.
- A `replaces` that matches nothing (typical for model-written paraphrases) is shown as text only, with the words "earlier outcome not in the log". No guess, no fuzzy matching.
- Replaced rows are hidden by default; the switch shows them, muted and struck through like closed tasks. A current row that replaces others shows a "Replaces N earlier" disclosure listing the chain oldest first (mockup frame 6). Cycles and two decisions replacing the same one are shown as given; the newest is "current".

**States** (mockup frame 5; wording follows the Tasks view):

- **Empty (no decisions at all):** "No decisions yet. Type /decision in any note, or generate minutes from a meeting."
- **Nothing matches the filters:** "No decisions match these filters." with a "Clear filters" button.
- **Loading / error:** a status line; an inline message with Retry; never a blank screen.
- **Truncated:** "Showing the newest 2000 decisions."
- **Offline:** shows the hand-written decisions in notes cached on this device and says "Showing this device's copy" (the Tasks pattern, `docs/tasks-contract.md:34-42`). Meeting conclusions are not assumed to be on the device (only the minutes note's table is a cached note), so the view says "Decisions from meetings need a connection". To confirm in implementation (open question 10).
- **Conflict / revisions:** none, because the view is read only.
- **Phone at 320 px:** one column; the pill and date on the first line, text below, source and chain controls below that, 44 px targets; filters collapse into a "Filters" button opening a sheet.
- **Read-only users:** a member sees only their own notes' decisions, as in Tasks (`tasks.go:158`, `owner_id=$1 AND workspace_id=$2` plus membership). Notes shared with them are not included in this stage (open question 10).

**Scope and permissions.** Session required; scoped to the member's workspace and own notes; trashed notes excluded; nothing crosses accounts. Cross-account access gets an integration test in the new package, as every feature package has. No new permission.

**Accessibility.** The list is a list of articles; each row's accessible name starts with the kind and the text. Kind and "Replaced" are words, not colour. Filter chips are toggle buttons with `aria-pressed`. A polite live region announces "12 decisions" after a filter change. Focus stays on the control just used. All controls reachable by keyboard at 320 px.

### Stored and exported (decision block)

- Server validator: `decision` joins the id-bearing node list (`internal/notes/document.go:152-158`), with `kind`, `condition`, `replaces`, `date` allowed (patterns: `taskItem` owner/due at `:195-209`, `validTaskDue` at `:372`), inline-only children (the `paragraph`/`heading` case at `:103-106`) and `version = max(version, 5)`.
- **Markdown export:** a bold lead line then plain lines, for example `**Conditional decision (2026-12-03):** Ship the retry change.` then `On condition: the load test passes.` and `Replaces: Retry only on 503.` Markdown has no equivalent node, so there is **no import back** (the same stance as `meetingBlock`, which is export-only text at `export.ts:101-104`); a re-imported file shows ordinary text. Plain-text export writes the same lines.
- JSON export and Git sync keep the node.

### Parity

Inherited. The view and the block live in the web app, which the Mac hosts. Meeting conclusions reach the server from Mac-produced minutes through `/results` with the same fields ([parity ledger](../parity.md) row "Action items and conclusions v2 (P4.6/P4.7)", `parity.md:50`), so the log is the same for them. A native client that edits notes outside the web view must preserve `callout` and `decision` nodes and state `schemaVersion: 5` when present (the rows at `parity.md:30-31` are the precedent). Add a ledger row when built.

---

## Schema version 5 (what changes together)

D5 and D11 together raise the document to **version 5** (open question 1). As for version 3 and 4, all of these change in the same change, because an old cached web shell must refuse such notes rather than open and rewrite them ([notes contract](../notes-contract.md), tables and toggle sections):

| Place | What changes | Reference |
| --- | --- | --- |
| Server validator | admit `callout` and `decision`; parent cases; attributes; `version = max(version, 5)`; update the version comment | `internal/notes/document.go:50-56, :99, :152-158, :217-226` |
| Database | new migration allows `schema_version` 5 (next after `0038_minutes_note_fingerprint.sql`); the toggle migration is the precedent. Check every other table with a stored schema version (history snapshots, change feed) in the same migration | `db/migrations/0035_*.sql:4` |
| Editor | `CalloutNode`, `DecisionNode`, slash entries and cases, ids in `blocks`, command typings | `web/src/notes/editor-extensions.ts:11, :45-63`; `slash-commands.ts:13`; `SlashMenu.tsx:52`; `toggle-node.ts:74-78` |
| Version derivation | `SchemaVersion` becomes `1..5`; `schemaVersionFor` returns early at `toggle` with "nothing needs more" and must keep scanning | `web/src/notes/schema-version.ts:12-13, :31-44` |
| Device store | allowed attributes per node, parent rules, per-node checks, version check | `web/src/offline/device-store.ts:65-67, :84, :126, :164` |
| Exporters | Markdown (web and server), plain text | `web/src/notes/export.ts:92-114`; `internal/portability/export/markdown.go:276-334`; `web/src/notes/plain-text.ts:32` |
| Importer | admonition quotes become callouts | `internal/portability/markdown/convert.go:255-260` |
| Shared fixtures | `callout-*.json` and `decision-*.json` valid and invalid, validated by the Go validator and the web validators, like the existing `internal/notes/testdata/task-*.json` | `docs/notes-contract.md:125-150` |
| Contracts | notes contract (two new sections), new decisions contract, tasks-style offline notes, parity ledger | `docs/notes-contract.md`; new `docs/decisions-contract.md` |
| Decisions API | new `internal/decisions` package beside `internal/tasks`, wired like `taskRoutes` | `cmd/mindmax/main.go:211-213` |

Version rules: a note is 5 exactly when it contains a `callout` or a `decision`; otherwise its version is what it is today. A note that loses its last one goes back down (the rule already stated for tables). Plain notes stay readable by older clients. Queued drafts state the version their own content needs, and the device store accepts 1 to 5.

## Frames (match the mockup)

1. **Callouts in a note**, four kinds, light and dark.
2. **Slash menu**: `/callout` with four entries, and the kind menu opened from the glyph.
3. **Decision block**: editing state (focused, conditional, Replaces field open) and read state.
4. **Decisions view** with filters, light and dark; a phone-width view at 320 px.
5. **Empty states**: no decisions at all, and no match for the filters.
6. **Replaced-decision chain**: current decision with the disclosure open and earlier rows muted.

## Shared checks (both items)

- **Light and dark:** every frame appears with the tokens `--canvas`, `--nav`, `--text`, `--sec`, `--accent`, `--div`, `--danger`; real contrast is checked in the running app.
- **320 px:** no horizontal page scroll; chips wrap.
- **Reduced motion:** no animation proposed.
- **Mac menus:** no new ⌘ keys.
- **Implementation checks, not done:** keyboard and screen-reader pass, real Hindi text in a decision and a callout, 320 px layout in the running app, offline pass on the built Go server, Mac web view pass, a Go integration test for cross-account isolation and one for dedup and chains.

## Consolidated open questions for the owner (all recommendations accepted, 4 December 2026)

1. **Schema version number.** `dev-pm-workflows.md` says version 4, but 4 is the toggle block (`document.go:220-226`, migration 0035). Recommended: **5**, and correct the wording in the workflows document and plan when this is approved.
2. **One node or two.** Recommended: a separate `decision` node and a separate `callout` node (reasons in "Node design"), not a callout variant. Confirm.
3. **Risk and Markdown markers.** Recommended: export `risk` as `[!CAUTION]`, import `[!CAUTION]` as `risk`, import `[!IMPORTANT]` as `warning`; unknown markers stay quotes. Alternative: write `risk` as `[!WARNING]` with a bold "Risk" first line (more portable, but import cannot tell it from a warning).
4. **Callout contents and placement.** Recommended: paragraphs and lists only (as the spec says), allowed at the top level of a note and inside a toggle, not inside list items, quotes or other callouts. Pasting a callout that holds other blocks into a callout is refused. Alternative: allow any block, like a toggle.
5. **Decision kinds and the condition.** Recommended: all five kinds (as the minutes), and a `conditional` block does **not** require a condition, so a note never fails to save mid-edit; the view shows "Add what this depends on" on such a row. Alternative: a smaller kind set (decision, conditional, rejected).
6. **Decision date.** Recommended: a stored `date` attribute, set to today when the block is made and editable, because a note's last-changed time is not when something was decided. Alternative: derive the date from the note (no attribute, but dates drift whenever the note is edited).
7. **How `replaces` links.** Recommended: text only (same as the minutes), with a picker that copies the earlier decision's exact text so the chain matches exactly; unmatched text is shown as text, never fuzzy-matched. Alternative: also store the earlier block's id (stronger link for hand-written chains, nothing for meeting ones, one more attribute).
8. **What the log shows by default, and its meeting source.** Recommended: kinds Decision, Conditional and Rejected on, Proposal and Open off; replaced decisions hidden behind a switch; meeting rows read from the stored structured conclusions, so edits to the minutes note's table do not appear. Alternative: parse or write back the table.
9. **Duplicates.** Recommended: only the exact-text rule described above (a hand-written block in the minutes note or its host note, same normalised text as a conclusion, collapses to the hand-written row); everything else stays separate.
10. **Scope, placement and offline.** Recommended: own notes only, as Tasks (shared notes later); a sidebar link under Tasks and a palette command, not on the phone bottom bar; offline shows hand-written decisions from cached notes and says meeting conclusions need a connection.
