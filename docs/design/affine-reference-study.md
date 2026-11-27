# AFFiNE and Notion pattern study

27 November 2026 · Companion to the [Notion editing reference study](notion-reference-study.md) ·
Input to the [UI refresh storyboard](ui-refresh-storyboard.md)

This study covers AFFiNE in depth and extends the earlier Notion study beyond the editor:
sidebar, page header, ⌘K, onboarding, journals, whiteboard, database views,
micro-interactions, shortcuts, themes and mobile. It records **patterns and behaviour, not
branding, artwork or layout to copy**. Mindmax keeps its own look ([design system](design-system.md)).

How it was gathered: read-only web research on 27 November 2026 (Notion help pages and release
notes, AFFiNE release posts, and AFFiNE/BlockSuite source and UI strings on GitHub). Neither app
was signed into or driven for this pass. `docs.affine.pro` refused automated fetches, so AFFiNE
findings come from source and release notes: they prove a feature or label exists, not its exact
current layout. Recommendations drawn from this study, ranked for Mindmax, are in the storyboard.
## Evidence key

- **[D]**: documented on an official help page, docs site or release note (URL given).
- **[S]**: read from AFFiNE/BlockSuite source on GitHub (`toeverything/AFFiNE`, branch `canary`,
  fetched 2026-11-27). This includes the English UI string table
  `packages/frontend/i18n/src/resources/en.json`. It is strong evidence that a feature or label
  exists, but not proof of the exact current layout.
- **[I]**: inferred from adjacent evidence or general product knowledge. Not verified; check it
  against the live app before you rely on it.

Caveats:
- `docs.affine.pro` returned HTTP 402 to automated fetches. AFFiNE findings therefore come from
  source code, the i18n table, release-note blog posts and BlockSuite docs.
- Notion's help pages changed during 2025–2026. Home became a sidebar tab, with Chats and Meetings
  tabs beside it. Where the 2024 "Home page" and the current sidebar Home differ, both are noted.

---

## 1. Sidebar and navigation

### AFFiNE
- **Top-to-bottom order** [S] (`components/root-app-sidebar/index.tsx`):
  1. Workspace switcher and user info.
  2. A Quick search input with an adjacent "+" new-doc button.
  3. All docs, Journals, AI chat, Settings.
  4. A scrolling area: **Favorites**, **Organize** (folders), **Tags**, **Collections**.
  5. A collapsible **Others** section: Trash, Import, Invite, Templates, Learn more.
  6. A bottom area holding an audio player (for meeting recordings).
- **Each section header has its own "+" with a tooltip** [S]: Favorites/Organize/Tags rows say
  "New doc"; the section headers say "New folder", "New tag" and "New collection". A "+" on a doc
  row says **"New linked doc"**: a child is created as a linked doc rather than a separate
  hierarchy.
- **Docs nest by links** [S]: the setting "Show linked doc in sidebar" makes a doc's linked docs
  appear as expandable children. While they load, the row shows "Loading linked docs..."; with
  none, it shows "No linked docs". Hierarchy comes from links, and folders are a separate layer.
- **Drop effects are labelled** [S]: dragging shows **Move / Link / Copy** depending on the
  target. Rules are enforced with copy such as "Only doc can be placed on here" and "Only folder
  can be placed on here".
- **Folders (Organize)** [S][D]:
  - A folder's menu offers Create a subfolder, Add docs/tags/collections, New doc, Add to
    favorites and Remove from folder.
  - Deleting a folder shows a confirmation that it "will not delete any docs".
  - An empty folder shows "Empty folder" with an "Add pages" button.
  - Folders arrived with the Organize section in 0.16, along with drag and drop.
    https://affine.pro/blog/whats-new-affine-2024-08
- **Collections** [S]: a "smart folder". You add docs manually or "through rules", which are
  filter rules such as tag contains, created in the last 7 days, or is favourited.
- **Empty states for sections** [S]: "No favorites", "No folders" (with a "New folder" button),
  and Collections shows "Create your first collection here."
- **Navigation** [S]: ⌘[ / ⌘] go back and forward, and ⌘/ toggles the sidebar (see §9).
  - Tabs and split view: "Open in new tab", "Open in split view", "Solo view", Move left/right.
  - A split-view drag handle shows the tooltip "Click or drag".
  - Tabs shipped mid-2024. https://affine.pro/blog/whats-new-affine-2024-08
- **Floating table of contents** [D]: hovering a doc shows an outline at the right edge. Its
  "Title" entry scrolls back to the top. https://affine.pro/blog/whats-new-affine-2024-08
- **Sidebar look** [S]: "Translucent UI on the sidebar" and "Noise background on the sidebar" are
  appearance toggles.

### Notion
- **Sidebar sections and order** [D] https://www.notion.com/help/navigate-with-the-sidebar
  - Search sits at the top (⌘K). The workspace switcher is at the bottom.
  - Home tab sections, in default order: Upcoming events, Recents, Favorites, Agents, Teamspaces,
    Shared, Private, Notion apps.
  - Pinned at the bottom: My Tasks, Library, Marketplace, Help, Trash.
- **Hover affordances** [D]:
  - "+" on a page row creates a nested child. "+" on Private or on a teamspace creates a top-level
    page there.
  - "•••" on a section header offers Sort (Manual or Last edited), Show N items (5 up to all) and
    Move section up/down.
  - "•••" on a row offers Remove from Favorites and Move to Trash.
- **Overflow** [D]: past the Show limit, a "More" link opens a pane with search, sort and a
  pin-open toggle.
- **Drag** [D]:
  - Dropping a page on another page nests it, and the target highlights blue. Dragging it out
    un-nests it.
  - Sections can be dragged to reorder.
  - Dropping on Trash deletes the page with its subpages.
  - Dragging a shared page into Private removes other people's access.
- **Collapse and resize** [D]: click a section title to collapse it. `<<`/`>>` or ⌘\ toggles the
  sidebar, and dragging the right edge resizes it.
- **Favorites** [D]: the ☆ in the page top bar favorites a page. The Favorites section appears
  only after the first favorite.
- **Trash** [D] https://www.notion.com/help/duplicate-delete-and-restore-content
  - Trash is a pane with search and filters (Last edited by, In, Teamspace).
  - Trashed pages are read-only until restored. Retention is 30 days, plus 30 more in a
    "deleted" stage.
  - There is no "empty trash" option.
- **Back/forward** [D]: ⌘[ / ⌘]. ⌘⇧U goes up one level in the hierarchy.
  https://www.notion.com/help/keyboard-shortcuts
- **Breadcrumbs** [I]: the top bar shows the ancestor path, collapsing middle levels behind "…".
  A `/bread` block puts a breadcrumb inside the page [D: keyboard-shortcuts page].

---

## 2. Page header, properties and width

### AFFiNE
- **Doc info and properties** [S][D]:
  - An "Info" entry in the top bar opens the doc's properties in both Page and Edgeless modes.
    https://affine.pro/blog/whats-new-affine-2024-08
  - The properties panel uses "Add property", "Create property" and a "Type" menu.
  - Types: Text, Number, Checkbox, Date, Select, Multi-select, Tags, Progress (0–100), Link,
    Image, Created/Updated, Created by/Last edited by, Doc mode, Page width, Edgeless theme,
    Journal and Template.
  - Each type has an explanatory tooltip.
- **Property visibility** [S]: "Always show", "Always hide", "Hide when empty" and "Hide in view".
  A collapsed panel shows "N more properties" and "hide N properties". The empty-value
  placeholder is "Empty".
- **Backlinks and outgoing links in Info** [S]: the Info panel lists "Backlinks" and "Outgoing
  links".
- **Icons** [S]: "Display add icon option" shows or hides the add-icon affordance on docs that
  have no icon, so the user controls header clutter.
- **Width** [S]:
  - "Full width layout" setting.
  - "Default page width" (Standard or Full width) applies to new pages, and each page can override
    it with its own "Page width" property.
  - All three are also commands in ⌘K.
- **Auto date title** [S]: "Auto-title new docs with current date", with a format choice
  (YYYY-MM-DD, DD-MM-YYYY, MM-DD-YYYY or Journal style).
- **Doc mode per doc** [S]: "Default to Page/Edgeless mode". Changing it shows the toast
  "Default mode has changed".
- **Read-only toggle** [S]: the header switches between "Read only" and "Editing".
- **Header "…" menu** [S]: Add tag, Duplicate, View table of contents, View all frames, Version
  history, Move to trash, Open in desktop app.

### Notion
- **Hover row above the title** [D]: hovering shows "Add icon" and "Add cover". Comments use ⌘⇧M
  on a selection. https://www.notion.com/help/customize-and-style-your-content
- **Icon picker** [D]:
  - Emoji and Icon tabs, a random (shuffle) button and an Upload tab (file or URL, 280×280
    recommended).
  - A checkbox adds an upload to the workspace emoji library.
  - Clicking the icon offers Remove.
- **Cover** [D]: choose from a gallery, upload, a link or Unsplash. Hovering the cover shows
  "Change cover". Covers scale with width, so the guidance is at least 1500px wide.
- **"•••" → Appearance & layout** [D]: font Default/Serif/Mono for the page, a Small text toggle,
  a Full width toggle (per page; there is no global default), and a table-of-contents toggle.
  These are desktop and web only.
- **Floating TOC** [D]: appears on the right when a page has two or more headings, and can be
  turned off per page. https://www.notion.com/help/columns-headings-and-dividers
- **Backlinks** [D]: a "N backlinks" label sits under the title and is hidden when there are none.
  Backlinks from private pages are labelled "Private".
  https://www.notion.com/help/create-links-and-backlinks
- **Database-page properties** sit under the title in the same area [D: same page].

---

## 3. Editor feel

### Slash menu
- **AFFiNE groups** [S] (`blocksuite/affine/widgets/slash-menu`, `blocks/*/configs/slash-menu.ts`).
  Ordered group ids:
  - `0_Basic`: Text, H1–H3, an "Other Headings" submenu (H4–H6), Code Block, Divider, Quote,
    Inline equation, Callout.
  - `1_List`: Bulleted, Numbered, To-do (alias "checkbox").
  - `2_Align`: left, center, right.
  - `2_Style`: bold, italic and other marks.
  - `3_Page`: New Doc, Linked Doc.
  - `4_Content & Media`: Table, Image, Link, Attachment, PDF, Embed, YouTube, GitHub, Figma, Loom,
    Equation.
  - `6_Date`: Today, Tomorrow, Yesterday, Now. Each row shows the actual formatted date or time
    as its description, so you see the value before picking.
  - `7_Database`: Table View, Calendar View, Kanban View, and "Todo" (a data-view behind a
    feature flag).
  - `8_Actions`: Move Up, Move Down, Copy, Duplicate, Delete.
- **Rich tooltips** [S]: hovering a slash item shows a preview tooltip with a figure and caption
  after **800 ms** (`AFFINE_SLASH_MENU_TOOLTIP_TIMEOUT`). The menu's max height is **390 px**.
  Items carry `searchAlias` (for example "remove" finds Delete; mathBlock, latexBlock).
- **Notion** [D] https://www.notion.com/help/writing-and-editing-basics
  - `/` takes block names, actions (/delete, /duplicate, /moveto) and colours (`/red` colours the
    block).
  - **Recently and frequently used blocks appear at the top.**
  - Esc closes the menu.

### Block handle and margin "+"
- **Notion** [D]:
  - Hovering shows "+" (insert below) and "⋮⋮" in the left margin.
  - Clicking ⋮⋮ opens Turn into, Color, Copy link to block, Duplicate, Move to, Delete, Comment,
    Suggest edits, AI actions, and Word/character count.
  - Dragging ⋮⋮ shows a blue drop guide.
  - Dropping beside a block creates **columns**. Columns resize by dragging the gray gutter, and
    collapse to one column on mobile.
    https://www.notion.com/help/columns-headings-and-dividers
- **AFFiNE** [S][D]:
  - A drag handle widget moves blocks.
  - List items can contain nested blocks, rearranged by drag and drop.
  - A numbered list can start at any number.
    https://affine.pro/blog/whats-new-affine-2024-08
- **Turn into via keyboard** [D/S]:
  - Notion: ⌘/ on selected blocks opens Turn into, colour, duplicate and move. ⌘⌥0–9 picks a
    block type.
  - AFFiNE: ⌘⌥0 is Text, ⌘⌥1–6 are H1–H6, ⌘⌥8/9 are bulleted/numbered, ⌘⌥C is a code block and
    ⌘⌥D is a divider (`rich-text/src/conversion.ts`).

### Selection toolbar
- **Notion** [D]: selecting text shows an edit bar with formatting and a comment button 💬. Esc
  selects the whole block, and dragging in the margin selects whole blocks.
- **AFFiNE mobile keyboard toolbar** [S] (`widgets/keyboard-toolbar/src/config.ts`):
  - Groups: Basic, List, Page, Content & Media, Embeds, Date, Database, Turn into.
  - Formatting: Bold, Italic, Underline, Strikethrough, Code, Link, Color, Background.
  - This is the mobile replacement for the slash menu and the format bar.

### Markdown shortcuts
- **Notion** [D]:
  - Line starts: `*`/`-`/`+` + space for bullets; `[]` for a to-do; `1.`/`a.`/`i.` + space for
    numbers; `#`…`###` for headings; `>` + space for a toggle; `"` + space for a quote; `---` for a
    divider.
  - Inline marks: `**b**`, `*i*`, `` `code` ``, `~strike~`.
- **AFFiNE** [S] (shortcuts hook):
  - `#`…`######` for headings, `***` for a divider, ```` ``` ```` + space for a code block.
  - Inline marks: `**b**`, `*i*`, `~u~` (underline), `~~s~~` (strike), `` `code` ``.
  - Note: AFFiNE's `>` makes a quote. Notion's `>` makes a toggle.

### @ mentions, links and dates
- **AFFiNE @ menu groups** [S] (`en.json` at-menu keys; `widgets/linked-doc/src/config.ts`):
  - **Recent**, then **Search for "query"** (fuzzy title match, excluding the current doc). It
    shows at most 6 matches plus an "N more docs" row.
  - **Journal / dates**: "Select a specific date".
  - **Mention Members**, **Tags**, **Collections**.
  - **New**: `New "name" page` and `New "name" edgeless`. The name is truncated to 8 characters
    plus "..", and the action creates the doc and inserts the link in one step.
  - **Import**.
  - The icon shows whether the target is a page or an edgeless doc.
- **Notion** [D] https://www.notion.com/help/create-links-and-backlinks and keyboard-shortcuts
  - `@`, `[[` and `+` all open a page picker. `@`/`[[` insert an inline link; `+` creates or
    inserts a subpage link.
  - `/link` inserts a "Link to page" block, which also shows in the sidebar under the current page.
  - `@today`, `@tomorrow`, `@next Wednesday` insert dates; `@remind …` sets a reminder.
  - Esc dismisses the menu and leaves a literal `@`.
- **Linked doc card vs inline link** [S][D]:
  - BlockSuite has three link forms: an inline link, an `EmbedLinkedDoc` card with style variants,
    and an `EmbedSyncedDoc` that embeds another doc and is editable in place.
    https://github.com/toeverything/AFFiNE/blob/canary/blocksuite/docs-site/components/blocks/link-blocks.md
  - Release 0.12 let users choose the link display, and cards show more than the title.
    https://affine.pro/blog/affine-0-12-0-launch-week-day1-3-a-new-frontier-in-note-taking-daily-notes-card-views-bookmarks-and-everything-in-between
- **Peek view** [S]:
  - Clicking a linked doc can open a center "peek" with controls: Open this doc, Open in new tab,
    Open in split view, Open doc info, Copy link, Close.
  - Database rows open in center peek too.
    https://affine.pro/blog/whats-new-affine-2024-08

### Backlinks panel
- **AFFiNE** [S] (`block-suite-editor/bi-directional-link-panel.tsx`):
  - Below the doc there is a bi-directional link panel with a **Show/Hide** toggle.
  - It contains "Backlinks · N", grouped by source doc with collapsible groups and context
    snippets, and "Outgoing links · N".
  - A setting, "Display bi-directional links", turns it off.
  - No "unlinked references" string exists in the English table [S, negative finding]. Do not
    assume AFFiNE has unlinked mentions.
- **Notion**: the "N backlinks" label sits under the title (see §2).

### Other blocks
- **Callout**: AFFiNE in Basic [S]. Notion sets the callout background through ⋮⋮ → Color [D].
- **Toggles**: Notion has toggle lists and toggle headings 1–3; ⌘⌥T expands or collapses all [D].
- **Equations**: inline and block in both [S][D] (`/equation`, `/math`).
- **Embeds**: AFFiNE has YouTube, GitHub, Figma and Loom cards; YouTube plays in place [D: 0.12
  post].
- **Code block defaults** [S]: AFFiNE settings set the default language, line numbers and wrap.

---

## 4. ⌘K quick search and command palette

### AFFiNE
Sources: [S] `com.affine.cmdk.*` and `com.affine.quicksearch.*` keys.
- **One palette for everything** [S]: the placeholder reads "Type a command or search anything...".
  Result groups:
  - **Recent**; **Docs**; Collections; Tags.
  - **Search for "q"**, with a "(locally)" variant when offline.
  - **New**: `New "q" page`, `New "q" edgeless`.
  - Commands, grouped as General, Navigation, Creation, Layout controls, Settings, Help, Updates,
    Doc commands, Edgeless commands and Insert object.
- **Commands appear as sentences** [S]:
  - "Change colour mode to Dark", "Change font style to Serif", "Change full width layout to ON".
  - "Collapse left sidebar", "Go to trash", "Go to Settings".
  - "Add to favourites", "Restore from trash", "Reveal doc history modal".
  - "Switch to Edgeless mode", "Start presentation", "Getting started", "What's new".
- **Link-insertion mode** [S]: the same palette, opened from the editor, uses "Search docs or
  paste link..." and offers `Create "q" doc and insert` and "Insert this link to the current doc".
- **Empty result copy** [S]: "No results found for …".
- **Trash state in a doc** [S]: a footer says the doc is in the trash and offers to restore or
  permanently delete it.

### Notion
Source: [D] https://www.notion.com/help/search
- **Opening** [D]: ⌘P, or ⌘K when the cursor is not in a block. (⌘K inside text makes a link.)
- **Empty state** [D]: recently visited pages with **when** you visited them. Badges such as
  "Most viewed" and "Popular this week" appear on some rows.
- **Filters** [D]: Title only; Created by; Teamspace; In (a page and its subpages); Date (Today,
  Last 7 days, Last 30 days, or a custom range).
- **Sorts** [D]: Best matches (default, recently edited ranks higher); Last edited newest or
  oldest; Created newest or oldest.
- **Query syntax** [D]: a "quoted phrase" gives an exact match.
- **Typing a destination** [D]: "home" or "settings" jumps there.
- **Result actions** [D]: ⌘-click opens in a new tab or window; on a hovered result, ⌘L or ⌘⇧C
  copies its link.
- **Global search** [D]: a desktop-only OS-level Command Search with its own shortcut and a menu-bar
  icon.
- **Find in page** [D]: ⌘F.
- **Not indexed** [D]: @mentions, comments, and select-property values. Date mentions are indexed.
- **Keyboard hints in the palette** [I]: ↑/↓ move, ↵ opens, Esc closes, and a footer shows hints.
  The help page does not document these.

---

## 5. Empty states and onboarding

- **AFFiNE empty-state copy** [S]. Each has a one-line purpose and a single primary action:
  - "Docs management" says "Create your first doc here." with a "New doc" button.
  - Trash says "Deleted docs will appear here."
  - An empty collection explains what a collection is and offers "Add docs" and "Add rules".
  - Tags says "Create a new tag for your documents."
  - Version history with no versions shows a playful line instead of a blank panel.
- **AFFiNE journal empty day** [S]: "No journal for this day", "Create one to start writing.",
  and a [Create journal] button.
- **AFFiNE journal template onboarding** [S]: "Set a Template for the Journal", with Select.
  Templates come from docs marked by the "Template" property ("Mark this doc as a template").
- **AFFiNE "Getting started"** [S]: a ⌘K command and a sidebar "Learn more" link. The onboarding
  content lives in a doc you can reopen, not a modal tour [I].
- **Notion new page** [D/I]:
  - Shows a list of page types (table, board, list) and a Templates button.
  - Typing a title and pressing Enter drops into an empty page.
  - Sources: https://www.notion.com/help/guides/creating-a-page and
    https://www.notion.com/help/start-with-a-template
- **Notion starter content** [D]: sidebar starter templates are chosen from onboarding answers
  and can be deleted. A "template button" block duplicates a chunk of content, with journaling as
  the example.
- **Notion Home empty widgets** [D]: Upcoming events shows "Connect to Google Calendar" until
  connected. https://thomasjfrank.com/notion-home-everything-you-need-to-know/

---

## 6. AFFiNE Edgeless (whiteboard)

### What it is
[D] https://github.com/toeverything/AFFiNE/blob/canary/blocksuite/docs-site/components/editors/edgeless-editor.md
and note-block.md:
- **The same document in two editors.** Page mode stacks note blocks vertically.
- **Edgeless positions the same notes** on an infinite canvas by `xywh`, with z-order.
- **Text notes sit beside canvas elements**: shapes, pen, connectors, text, frames, groups, link
  cards and mind maps.
- **Frames act as slides**, and presentation mode steps through them in order.
- **One note can be split** into several notes on the canvas.

### Interaction details
- **Switching** [S]:
  - The header toggle reads "View in Page mode" / "View in Edgeless Canvas". ⌥S switches.
  - A toast confirms the mode.
  - Each doc stores a primary mode (Page, Edgeless, or Auto).
- **Tool keys** [S]: V select, T text, S shape, I image, C connector, P pen, H hand, N note.
- **Zoom keys** [S]: ⌘+ and ⌘- zoom in and out; ⌥0 is 100%, ⌥1 fits all, ⌥2 fits the selection.
- **Grouping** [S]: ⌘G groups and ⌘⇧G ungroups.
- **Pie menu** [D] (`widgets/pie-menu.md`):
  - Hold a trigger key, move toward an action, and release to pick it.
  - Number keys pick an action directly.
  - A quick release keeps the menu open for several picks.
- **Per-tool defaults** [S]: editor settings hold style defaults for notes, shapes, connectors
  (curve, elbowed, straight), pen, text, frames and mind-map layout (left, right, radial).
  - There is a "Scribbled" hand-drawn style.
  - Scroll-wheel zoom is a toggle.

### Why it appeals [I]
- There is no export step between writing and spatial thinking: a doc becomes a board.
- A frame doubles as a slide.
- Sticky "notes" are real rich-text blocks, so they are searchable and linkable.

### A lightweight version for this app [I]
- (a) A per-note "Board" view that lays out the note's top-level blocks or child notes as cards
  on a pannable grid.
  - It stores only x/y per block in note metadata.
  - It has no freehand drawing at first.
  - Connectors could be added later as plain arrows between cards.
- (b) Alternatively, an Excalidraw/tldraw-style drawing *block* embedded in a note. This is lower
  coupling, but you lose the "same content, two layouts" property.
- Either option needs the doc-mode property and a header toggle, with ⌥S to match AFFiNE.

---

## 7. Database views

- **AFFiNE database block** [S][D]:
  - The block is inline in a doc. Each row is a paragraph or list block, so a row is real text.
  - Views: **Table**, **Kanban**, **Calendar** (`data-view/src/view-presets/{table,kanban,calendar}`).
  - Property types: text, number, checkbox, select, multi-select, date, progress, image.
  - It has filter, sort and group-by.
  - ⌘G turns the selected blocks into a database ("Group as database"). A list becomes a table
    without retyping.
  - Rows open in center peek and have drag handles.
    https://affine.pro/blog/whats-new-affine-2024-08
- **AFFiNE "All docs" explorer** [S]:
  - A "Display" menu offers Grouping and Ordering.
  - "Add filter" rules include relative-date presets (last 3/7/15/30 days, this week, month,
    quarter, year), "is empty", "contains one of", and Favourited/Shared flags.
  - "Save view" stores the result as a collection.
- **AFFiNE "Todo" data-view** [S]: a slash item behind the feature flag `enable_block_query`. It
  inserts a query-backed table of to-dos, which points toward cross-doc task roll-ups.
- **Notion** [D] https://www.notion.com/help/views-filters-and-sorts
  - Seven layouts: Table, Board, Timeline, Calendar, List, Gallery, Chart.
  - Views are tabs added with "+". Tabs can show the icon, the text or both; this is a personal
    setting. Views are reorderable and also appear nested in the sidebar.
  - Each view has its own layout, property visibility, filter, sort, group and sub-group.
  - **Open pages in**: Side peek, Center peek or Full page. Defaults: side peek for Table, Board,
    List and Timeline; center peek for Gallery and Calendar.
  - Simple filters are personal until "Save for everyone".
  - Advanced filters nest AND/OR groups up to 3 levels deep.
  - Multiple sorts apply in order and can be reordered by dragging.
  - Groups can be hidden, sorted, and set to hide when empty.
  - **Linked view**: a view of another database placed in the current page.

---

## 8. Micro-interactions and "come back" hooks

### Journals and daily notes (AFFiNE)
Sources: [D] 0.12 post; [S] journal files.
- **Where it lives**: a sidebar "Journals" entry opens today's journal.
- **Date strip**: a week strip sits at the top of the journal doc, and clicking a date creates the
  doc named for that date.
- **Today's activity**: the right panel has a calendar with tabs for **Created** and **Updated**
  that day.
  - Empty states: "You haven't created anything yet" / "You haven't updated anything yet".
  - If several docs claim the same date, the panel shows "N more articles" and a "Duplicated"
    marker with "Remove journal mark".
- **Mobile**: a Journal tab in the bottom bar, and a journal date picker.
- **Templates**: the journal template is picked once.
- **Planned shortcut**: "Append to daily note" exists in code but is commented out as not yet
  implemented [S].

### Notion Home (2024 page version)
[D] https://www.notion.com/releases/2024-06-11 and
https://thomasjfrank.com/notion-home-everything-you-need-to-know/
- **Greeting and recents**: a greeting with a nickname you can edit, then "Recently visited" with
  up to 20 pages. Recently visited cannot be hidden.
- **Upcoming events**:
  - Events from the connected calendar, shown for Today, Today & tomorrow, 3 days or a week.
  - Filters can hide all-day events, events with no participants, and events with no conferencing
    link.
  - "+" creates a 30-minute event.
- **My Tasks**: one view across task databases with Due and Status.
- **Other widgets**: Learn, Featured templates and pinned database views.
- **Customization**: widgets can be hidden but not reordered.
- **Start page**: the default start page can be Home, Last visited page, or Top page in sidebar.

### Notion Home (current sidebar version)
[D] https://www.notion.com/help/home-and-my-tasks
- Sections can be reordered and hidden, and you set how many items each shows.
- "Customize sidebar" and "Reset" are available.

### Reminders (Notion)
[D] https://www.notion.com/help/reminders
- `@remind tomorrow 9am` creates a blue chip. Clicking it opens a calendar for date, time, lead
  time, format and timezone.
- The chip **turns red** on the day or once it is overdue.
- Delivery: an Inbox badge, a desktop push, a mobile push within about 5 minutes, and email if the
  app is not open.
- There are no recurring reminders.

### Version history
- **Notion** [D] https://www.notion.com/help/duplicate-delete-and-restore-content
  - Snapshots are taken every 10 minutes during active editing, and 2 minutes after the last edit.
  - Diffs are highlighted. You can name or bookmark versions.
  - You can copy single blocks out of an old version, or Restore the whole page.
  - A restore can be undone by restoring again.
- **AFFiNE** [S]:
  - A "Version history" modal with "Restore current version" and "Load more".
  - A confirmation hint says a restore overwrites changes. "Back to doc" exits the modal.

### Toasts and feedback (AFFiNE)
[S] Short past-tense toasts:
- "Added to favorites", "Removed from favourites", "Moved to trash".
- "{title} restored", "Permanently deleted", "Successfully renamed".
- "Successfully added linked doc", "Successfully imported N Docs."
- Move to trash asks first: "Delete doc?" with "{title} will be moved to trash". Bulk deletes use
  "Delete N docs?".

### Saved indicator [I]
- Neither product shows a persistent "Saved" label; both save continuously.
- Notion shows offline or sync status only when relevant [I].
- For this app (revision-checked saves plus an offline outbox), a quiet status that appears only
  for *pending*, *offline* or *conflict* follows the same principle.

---

## 9. Keyboard flows

### AFFiNE
[S] Source: `packages/frontend/core/src/components/hooks/affine/use-shortcuts.ts`.
| Action | Mac | Win |
|---|---|---|
| Quick search / palette | ⌘K | Ctrl+K |
| New doc | ⌘N | Ctrl+N |
| Toggle sidebar | ⌘/ | Ctrl+/ |
| Back / forward | ⌘[ / ⌘] | Ctrl+[ / ] |
| Copy private link | ⌘⇧C | Ctrl+Shift+C |
| Switch Page↔Edgeless | ⌥S | Alt+S |
| Undo / redo | ⌘Z / ⌘⇧Z | Ctrl+Z / Ctrl+Y |
| Bold / italic / underline | ⌘B / ⌘I / ⌘U | Ctrl+… |
| Strikethrough | ⌘⇧S | Ctrl+Shift+S |
| Inline code | ⌘E | Ctrl+E |
| Code block | ⌘⌥C | Ctrl+Alt+C |
| Link (with selection) | ⌘K | Ctrl+K |
| Body text / H1–H6 | ⌘⌥0 / ⌘⌥1–6 | Ctrl+Shift+0–6 |
| Bulleted / numbered | ⌘⌥8 / ⌘⌥9 | (from conversion.ts) |
| Divider | ⌘⌥D | Ctrl+Shift+D |
| Indent / outdent | Tab / ⇧Tab | |
| Align left / center / right | ⌘⇧L / ⌘⇧E / ⌘⇧R | |
| Group as database | ⌘G | Ctrl+G |
| Cancel | Esc | |
| Edgeless tools | V T S I C P H N | |
| Edgeless zoom | ⌘+ / ⌘- / ⌥0 100% / ⌥1 fit / ⌥2 selection | |
| Edgeless group / ungroup | ⌘G / ⌘⇧G | |

Notes on the AFFiNE table:
- ⌘K is overloaded. With text selected it makes a link; otherwise it opens quick search.
- AFFiNE uses ⌘⇧L for align left, **not** dark mode.
- A shortcuts panel ("Check keyboard shortcuts quickly") is listed in Settings.

### Notion
[D] https://www.notion.com/help/keyboard-shortcuts
- **Navigation and app**:
  - ⌘P or ⌘K (outside a block) opens search. ⌘F finds in page.
  - ⌘[ / ⌘] go back and forward; ⌘⇧U goes up a level; ⌘L copies the page URL.
  - ⌘N makes a new page; ⌘⇧N opens a new window; ⌘T / ⌘⇧T open a new tab or reopen a closed one.
  - ⌘\ toggles the sidebar; ⌘⇧L toggles dark mode; ⌘+ / ⌘- zoom.
- **Text**:
  - ⌘B/I/U; ⌘⇧S strike; ⌘E inline code; ⌘K link.
  - ⌘⇧H applies the last colour; ⌘⇧M adds a comment.
  - ⇧↵ adds a soft line break; Tab / ⇧Tab nest and un-nest.
- **Blocks**:
  - ⌘⌥0 text; 1–3 headings; 4 to-do; 5 bullet; 6 number; 7 toggle; 8 code; 9 page.
  - Esc selects a block; ⇧↑/↓ extend the selection; ⌘D duplicates; ⌘⇧↑/↓ move.
  - ⌘/ opens Turn into, colour and actions on the selection.
  - ⌘↵ checks a to-do, opens a toggle or opens a page; ⌘⌥T expands or collapses all toggles.
  - ⌥-drag duplicates.
- **Inline triggers**: `/`, `@`, `[[`, `+`, `@remind`. Esc keeps the literal character.

---

## 10. Themes and appearance

- **AFFiNE** [S]:
  - Appearance:
    - Colour mode: Light, Dark, System (also "Auto").
    - Font style: **Sans / Serif / Mono** (app-wide).
    - Display language.
    - Translucent sidebar and noise background toggles.
    - Client border style.
    - "Customize Theme", which opens a theme-variable editor with "Reset all".
  - Editor: font family (with a custom family option) and **font size**, spell check, full width,
    default page width, display doc info, and display bi-directional links.
  - Edgeless default theme can follow the colour mode or be set explicitly.
  - Every appearance setting is also reachable from ⌘K ("Change … to …").
  - Settings can be exported and imported.
- **Notion** [D] https://www.notion.com/help/account-settings and keyboard-shortcuts
  - Settings → Preferences → Appearance: Use system setting, Light or Dark. ⌘⇧L toggles.
  - The theme applies across workspaces.
  - A high-contrast option was added in 2026 (desktop and web).
    https://www.notion.com/releases/2026-07-30
  - Font and size are **per page** (Default/Serif/Mono and Small text), not global.
  - Notion has no accent-colour setting [I].

---

## 11. Mobile behaviour

- **AFFiNE** [S] (`mobile/components/app-tabs/data.tsx`, `create.tsx`, keyboard-toolbar):
  - The bottom tab bar has **Home**, **All docs**, **Journal** and a **New** tab that creates a
    page immediately.
  - Separate screens: Search, Collections, Tags, Trash.
  - Editing uses a keyboard toolbar with grouped menus (Basic, List, Page, Media, Date, Database,
    Turn into, formatting and colours) instead of `/` and hover handles.
  - "Import" is hidden from the @ menu on mobile.
  - Mobile settings expose the same Appearance options (Color mode, Font style, Language).
- **Notion** [D] https://www.notion.com/help/notion-for-mobile and writing-and-editing-basics
  - There are no hover states, so "+" and "•••" are always visible.
  - Columns stack into one. There is no multi-block selection.
  - A keyboard toolbar offers @, comment, image, delete, indent/outdent, colour, duplicate and
    "•••" (copy block link).
  - "+" opens the full block menu.
  - Version history is available without diff detail.
  - Navigation changed over time. The 2020 version had a bottom bar for search, notifications and
    a one-tap new page (https://www.notion.com/releases/2020-02-19). The 2026 version has swipeable
    tabs for Home, Chats, Meetings and Inbox (https://www.notion.com/releases/2026-05-04; exact
    placement unverified).

---

## Patterns to adopt, ranked (for this app) [I: recommendations]

1. **A ⌘K palette that is also the command bar and the creator.**
   - Rows: Recent (with visit time) → Results → `New "query" note` → commands phrased as
     sentences ("Change theme to Dark", "Go to Trash").
   - Footer key hints.
2. **A creation row in every picker.** `@`/`[[` show Recent, then matches capped at 6 with
   "N more", then `New "query" note`, which creates and links in one step.
3. **Hover "+" and "…" on sidebar rows.** Section headers get their own "+".
   - Drag to nest, with a blue target highlight.
   - A labelled drop effect (Move/Link) and clear refusal copy.
   - Click a section title to collapse it; ⌘\ (or ⌘/) toggles the sidebar; drag the edge to
     resize.
4. **Margin "+" and ⋮⋮ handle.**
   - The handle menu: Turn into, Duplicate, Move to, Copy link to block, Delete.
   - Dragging beside a block creates columns. ⌘/ opens the same menu from the keyboard.
5. **A slash menu with fixed groups and recents first.**
   - Groups: Basic / List / Page / Media / Date / Tasks / Actions.
   - Date rows show the real formatted date. Search aliases. A delayed preview tooltip (about
     800 ms).
6. **Daily journal plus a "touched today" panel.**
   - Sidebar "Today" opens or creates today's note from a template.
   - A week strip at the top of the journal.
   - The side panel lists notes Created and Updated that day, plus meetings and tasks due.
7. **Backlinks panel at the foot of a note.** "Backlinks · N", grouped by source, with snippets;
   "Outgoing · N"; Show/Hide; a "N backlinks" chip near the title.
8. **Properties panel under the title.**
   - Typed properties with per-property Always show / Hide when empty.
   - "N more properties" collapse.
   - Tags with "Select tag or create one".
9. **Date and reminder chips.** `@today`, `@tomorrow` and natural language. Chips turn red when due
   or overdue. The same date powers task due dates.
10. **Saved views over notes.** Filters with relative-date presets → "Save view" becomes a
    collection-like smart list. Table and Board come first.
11. **Short past-tense toasts with Undo.** Trash is a pane with search, read-only previews and
    Restore. A single "pending/offline" save indicator appears only when it is not idle.
12. **Appearance in two layers.**
    - Global: Light/Dark/System, Sans/Serif/Mono, base font size, default width.
    - Per-note override: Full width.
    - All reachable from ⌘K; ⌘⇧L toggles dark mode (Notion convention; it conflicts with AFFiNE's
      align left).

---

## Sources

AFFiNE / BlockSuite:
- https://github.com/toeverything/AFFiNE (canary): source files read
  - `packages/frontend/i18n/src/resources/en.json` (UI strings: cmdk, quicksearch, journal,
    page-properties, rootAppSidebar, appearanceSettings, editorSettings, toastMessage, history,
    at-menu, filter, mobile)
  - `packages/frontend/core/src/components/hooks/affine/use-shortcuts.ts`
  - `packages/frontend/core/src/components/root-app-sidebar/index.tsx`
  - `packages/frontend/core/src/blocksuite/block-suite-editor/bi-directional-link-panel.tsx`
  - `packages/frontend/core/src/desktop/pages/workspace/detail-page/tabs/journal/index.tsx`
  - `packages/frontend/core/src/mobile/components/app-tabs/{data,create}.tsx`
  - `blocksuite/affine/widgets/slash-menu/src/{config,consts}.ts`
  - `blocksuite/affine/blocks/note/src/configs/slash-menu.ts` and other `configs/slash-menu.ts`
  - `blocksuite/affine/rich-text/src/conversion.ts`
  - `blocksuite/affine/widgets/linked-doc/src/config.ts`
  - `blocksuite/affine/widgets/keyboard-toolbar/src/config.ts`
  - `blocksuite/affine/blocks/{database,data-view}/src/configs/slash-menu.ts`
  - `blocksuite/affine/data-view/src/view-presets/`
  - `blocksuite/docs-site/components/{editors/edgeless-editor,blocks/note-block,blocks/database-block,blocks/link-blocks,widgets/pie-menu}.md`
- https://affine.pro/blog/affine-0-12-0-launch-week-day1-3-a-new-frontier-in-note-taking-daily-notes-card-views-bookmarks-and-everything-in-between
- https://affine.pro/blog/whats-new-affine-2024-08
- https://affine.pro/ (marketing page; little UX detail)
- https://docs.affine.pro: not reachable (HTTP 402 to automated fetch)

Notion:
- https://www.notion.com/help/keyboard-shortcuts
- https://www.notion.com/help/navigate-with-the-sidebar
- https://www.notion.com/help/home-and-my-tasks
- https://www.notion.com/help/customize-and-style-your-content
- https://www.notion.com/help/search
- https://www.notion.com/help/writing-and-editing-basics
- https://www.notion.com/help/create-links-and-backlinks
- https://www.notion.com/help/columns-headings-and-dividers
- https://www.notion.com/help/views-filters-and-sorts
- https://www.notion.com/help/reminders
- https://www.notion.com/help/duplicate-delete-and-restore-content
- https://www.notion.com/help/notion-for-mobile
- https://www.notion.com/help/start-with-a-template
- https://www.notion.com/help/guides/creating-a-page
- https://www.notion.com/help/account-settings
- https://www.notion.com/releases/2024-06-11 (Home launch)
- https://www.notion.com/releases/2020-02-19 and https://www.notion.com/releases/2026-05-04 (mobile nav)
- https://www.notion.com/releases/2026-07-30 (high contrast)
- https://thomasjfrank.com/notion-home-everything-you-need-to-know/ (third-party, 2024 Home detail)
