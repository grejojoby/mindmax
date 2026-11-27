# Notion editing reference study

16 November 2026 · Bounded interface study for the editor refinement

## Evidence and limits

The requested reverse-engineering workflow was used to separate observations,
inferences and unknowns. Read Notion's public
[writing and editing guide](https://www.notion.com/help/writing-and-editing-basics)
in the browser. The first browser session stopped at plan onboarding. The user
then opened an existing workspace in the in-app browser and authorized a
disposable page for interaction tests. Existing note content was not edited.
The original empty page was already in Trash, so a fresh study page was created,
tested and moved to recoverable Trash afterward. The existing reference page and
sidebar view were restored. No plan, account or sharing setting was changed. No installed
Notion desktop artifact was found at either standard Applications location.

REA's passive browser discovery could not read the available local browser
endpoint (`invalid_endpoint_response`). Consequently this pass has no successful
REA runtime Evidence ID, captured editor bundle, decompilation or internal
architecture finding. Public documentation and live UI/DOM were inspected
directly through the browser instead. These observations are browser evidence,
not REA Evidence records. Do not describe this as decoding Notion's source or
achieving full feature parity.

## Live observations

Measurements describe this account's rendered desktop view on this date, not a
universal Notion specification. A temporary 1440×900 viewport was used for layout
measurements and reset before the interaction tests.

- Sidebar width was 270px; navigation rows measured 30px; the top bar was 44px.
- Title, body and navigation used a system sans stack beginning with
  `ui-sans-serif, -apple-system, system-ui, "Segoe UI Variable Display",
  "Segoe UI", Helvetica`. Search/interface text measured 14px. This can resolve
  to different installed system fonts across operating systems.
- The editable title measured 720px wide, 40px/48px and weight 700. A section
  heading measured 24px/31.2px and weight 600; body text was 16px/24px.
  Contenteditable title and body elements had no rectangular outline.
- Selecting existing text displayed contextual formatting. Each visible block
  exposed its own textbox in the DOM, under the editor container. This describes
  accessible UI structure, not the internal document or synchronization model.
- Typing `/` in the disposable page opened a contextual dialog with a listbox,
  Suggested/Basic blocks/Media/Database groups, a live keyboard instruction,
  and an Escape close action. The filtered dialog measured 324px wide with
  32px rows and a 10px corner radius. Its full vocabulary exceeds Mindmax's
  current schema, including additional headings, toggles, tables and embeds.
- `/h2` filtered the commands; Enter removed the query and inserted a heading.
  Enter after heading text continued in a normal paragraph.
- Escape dismissed the slash menu and left the slash text in the document.
  Typing `word/` did not open the command menu.

Native input was used for the disposable tests after the browser's targeted
input helper could not maintain focus on Notion's nested editing surface.
No private page contents, account identifiers or workspace URLs are stored in
this study or the public task tracker.

## Supported findings

- **Documented:** Slash commands filter content types and actions. Headings,
  text, lists, checkboxes, quotes, dividers and code are part of that vocabulary.
  Mindmax exposes its existing supported blocks and marks through a filtered
  caret menu; unsupported Notion blocks are not shown as working commands.
- **Documented:** A plus control and block handle appear in the page margin
  contextually. Text selection exposes formatting. Mindmax removes the permanent
  large toolbar in this pass. Selection formatting and block handles are later
  work; keyboard formatting shortcuts remain available through the editor.
- **Documented:** Pages can contain subpages, and block/page organization is
  hierarchical. Mindmax's existing nested note and move APIs remain the source
  of truth; this UI change does not introduce a second hierarchy.
- **Documented:** Escape dismisses the slash menu. Mindmax preserves the typed
  text on dismissal, supports arrow/Enter selection and avoids interception in
  code or while composition is active.
- **Documented distinction:** Notion describes a different mobile editing
  toolbar. Mindmax's responsive web app retains slash commands with touchable
  choices. Native mobile interaction is not claimed to match Notion.

## Mindmax design decisions

The compact [mockup](editor-refinement.html) and
[storyboard](editor-refinement.md) were produced and reviewed before application
changes. At the user's further request, the final pass adopts the observed
270px navigation, 720px title box, 40px/48px desktop title, 14px interface text
and 16px/24px body. The system-first font stack also keeps a Devanagari fallback
for Hindi. No remote fonts are requested. The 44px desktop header, 8px text inset,
compact paragraph gaps and larger section-heading gaps follow the measured view.
The reserved navigation area keeps the title stable across the first save.

Mindmax retains its own colors and branding, a 32px mobile title, 24px outer
mobile gutters and larger touch targets. Those are deliberate responsive choices,
not a claim that every Notion setting or viewport uses these dimensions.

The title and writing body remain borderless when focused. Native caret and
selection indicate text editing; buttons and menus retain keyboard focus rings.
Desktop navigation is compact; mobile and coarse-pointer controls retain 44px
minimum heights. Menus use small, restrained surfaces rather than surrounding
the writing area with a box.

The single Download control is a requested Mindmax behavior: hover reveals JSON,
Markdown and Text, click/touch also opens it, arrows select formats, and Escape
dismisses it. Hover never moves keyboard focus. Exports use the current draft,
including edits not yet acknowledged by the server.

## Coverage and next passes

- **Answered from documentation and live UI:** command vocabulary, contextual
  editing, slash filtering/application, Escape dismissal and nested page concept.
- **Implemented independently:** compact spacing, borderless title/body,
  searchable slash commands and a three-format Download menu.
- **Partial:** focused keyboard and layout paths were observed in both apps;
  comprehensive Notion command, mobile, IME, selection and timing coverage remains
  unverified. Mindmax's reviewed menu refinement uses one-line command rows and
  borderless icons with larger touch targets.
- **Unresolved:** Notion's internal editor, synchronization, storage, permissions,
  search ranking, meeting pipelines and AI architecture. Public UI cannot prove
  these implementations.

Follow-up editor parity work should be separately scoped: selection formatting,
block handles and reordering, then touch-first insertion controls. The
[specific follow-up tasks](../../tasks/editor-followups.json) each require a
reviewed interaction storyboard and content-preservation checks. Private
attachments remain the next planned application slice (P1.5); projects and
project-scoped notes/meetings remain Phase 7 after the first release.

## Beyond the editor (27 November 2026)

The [AFFiNE and Notion pattern study](affine-reference-study.md) extends this study to Notion's
sidebar, page header, search palette, Home, reminders, version history, shortcuts, appearance
and mobile, from Notion's help pages and release notes (no live session this time). The
[UI refresh storyboard](ui-refresh-storyboard.md) turns both studies and an audit of the
running app into a ranked proposal awaiting review.
