# UI refresh storyboard

27 November 2026 · **Approved** (owner, 27 November 2026: "all, go ahead and build them in order") · Fictional example content ·
[Static mockup](ui-refresh.html)

Goal: a Mindmax that is very easy to use and that people want to open every day, on the web
and in the Mac app. Sources: the [AFFiNE and Notion pattern study](affine-reference-study.md),
the [Notion editing study](notion-reference-study.md), an audit of the running app (below), and
the existing [design system](design-system.md), [interaction spec](interaction-spec.md),
[storyboard](storyboard.md) and [editor refinement](editor-refinement.md).

All fourteen ranked proposals are approved and are being built in order; the build status
below records each one as it lands. The answers to §5 are taken as the recommendations
(order as ranked; `icon` field yes; journal under a Journal note; Save button removed, ⌘S
kept; hidden Mac title bar). Effort is a rough size: **S** ≈ a day,
**M** ≈ a few days, **L** ≈ a week or more, each including tests and the parity entry.

Principles carried from the studies, kept in Mindmax's own calm look:

- **Your things first.** Opening the app shows your recent work and today's tasks, not a prompt.
- **One place to go and do.** ⌘K finds a note, creates one, or runs a command.
- **Quiet chrome, controls on demand.** Actions live in hover rows and a ⋯ menu; status shows
  only when it needs you.
- **Every action reversible and acknowledged.** Short past-tense toasts with Undo.
- **Same behaviour on web and Mac.** The Mac app adds native menus, shortcuts and window chrome
  on top of the shared web UI; it never forks it.

## Build status

| # | Proposal | Status |
| --- | --- | --- |
| 1 | ⌘K palette | Built (web; the Mac app gets it through the web view, its menu item comes with 13) |
| 2 | Quiet note header | Built (web; Full width joins the ⋯ menu with 8) |
| 3 | Home | Built (web; server `GET /api/v1/meetings` for recent meetings; Today's note joins with 5) |
| 4 | Sidebar refresh | Built (web; server `hasChildren`; drag to nest stays a later stage; Today joins with 5) |
| 5 | Daily journal | Built (web; day notes have IDs derived from account, workspace and date, so two devices write the same note; an existing top-level "Journal" note is reused; the optional template is not built; a day whose note is in Trash must be restored to reuse it) |
| 6 | Keyboard set and shortcut sheet | Built (web; browsers keep ⌘N for a new window, so ⌥⌘N is the browser key and ⌘N works in the Mac app; ⌘⇧L arrives with 8; ⌘/ also opens the sheet) |
| 7 | Note icons | Built (web; server `icon` as navigation metadata, migration 0033; not yet in exports, search results or offline) |
| 8 | Appearance and tidy Settings | Built (web; A16 fixed: button colour tokens, every visible button measured at 4.5:1 or more in both themes; Settings uses a section list rather than a phone list → detail flow) |
| 9 | Feedback and Undo toasts | Built (web; Undo after Move to Trash restores the note and puts it back under its parent) |
| 10 | Links between notes and backlinks | Built (web; backlinks computed on request, no stored index; also fixed links failing to save because TipTap 3 adds a `title` attribute the schema lacks) |
| 11 | Editor affordances | Built (web): selection bubble with ⌥F10 (UI1.1), block handle menu with ⌥⇧↑/↓ and no drag (UI1.2), ＋ insert that opens the slash menu (UI1.3), sub-notes at the end of the page, click below to keep typing. UI1.1–UI1.3 stay open: their Hindi IME, real phone, screen-reader and save/reload evidence is not recorded, and they are not in `tasks/todo.md`, so `tasks/progress-status.json` has no entry for them |
| 12 | Tasks as a list | Built (web; tasks contract unchanged) |
| 13 | Mac window and menus | Built (Mac + web; `swift test` and `build-app.sh` pass; the app was not launched, so the menus, Dock menu and window chrome are unverified by hand) |
| 14 | Phone bottom bar | Built (web; checked at 320×640 in the browser pane, not on a real phone) |
| — | Follow-up, 28 November 2026 | Projects became collapsible sidebar sections (as in Notion and AFFiNE) instead of the Project selector; new notes start in a project only from its section; Search in this project is in the section's ⋯. Spacing pass on the sidebar and page. |

## 1. Audit of Mindmax as it is

Method: built `main` at `7dcaa46` into a throwaway binary, ran it on `127.0.0.1:9772`
against a disposable pgvector container with a fictional owner and six seeded notes
(two nested), and walked it in the in-app browser at 1280×800 (light) and 320×640.
Numbers below are DOM measurements from that run, not design targets. Not walked:
import upload, meeting recording, Ask AI with a model (no provider configured), the
Mac app itself (read from source).

| # | Area | What we saw | Effect on the user |
| --- | --- | --- | --- |
| A1 | Home | Signed-in home is "Choose a note." with New note / Import notes. No recent notes, no tasks due, no greeting. On a phone the notes are one drawer away. | Opening the app shows nothing of yours; nothing invites a return visit. |
| A2 | Sidebar top | Search field, ＋ New note and ＋ New meeting are three stacked full-width bordered boxes, then a Project select, then All notes / Favorites / Recent tabs. Notes start 210px down. | The tree, the thing you came for, is pushed below the fold on phones (≈ 430px down at 320px). |
| A3 | Tree rows | Every row shows ▸ whether or not it has sub-notes (children are unknown until expanded). No page icons, no hover ＋ / ⋯ on rows, no drag to nest. | Can't tell which notes have children; creating a sub-note means opening the note and using Move. |
| A4 | Section links | Tasks, Agent, Shared with me, Settings, Trash sit at the bottom in secondary grey, no icons. | Low contrast; reads as disabled. |
| A5 | Note action row | Eight text buttons + a select above every note: Add favorite, Move, Add meeting, Ask agent, Share, Project ▾, History, Move to trash. At 320px it wraps to four lines (≈ 270px) before the title. "History" sits 9px off the select's baseline. | Visual noise on every page; the title starts half-way down a phone screen. |
| A6 | Save | A "Saved" status *and* a Save button, although saving is automatic. | Suggests you must remember to save. |
| A7 | Breadcrumb | Top bar says "Notes"; the note's path is a second line under it. | Two header lines; the path is easy to miss. |
| A8 | Editor | Slash menu is clean (Blocks group, keyboard footer). No block handle, no hover ＋, no selection format bar, no `[[`/`@` page links, no callouts/toggles, sub-notes aren't listed inside the parent page, clicking below the last block does nothing. | Editing works but feels plain; structure has to be typed. |
| A9 | Task checkboxes | Checkbox centre 6px below the text centre. **Fixed in `6d46322`.** | Looked unpolished. |
| A10 | Search (⌘K) | ⌘K focuses the sidebar field and replaces the page with a results page. ↓/Enter work. No recent notes before typing, no "Create note '…'", no commands, no match highlight; the query stays in the field after you open a result. | Search is a destination, not a quick switcher; you lose your place. |
| A11 | Keyboard | Only ⌘K is global. No ⌘N, ⌘\\ (sidebar), ⌘[ / ⌘], ⌘⇧L or a shortcut sheet. | Keyboard users can't fly. |
| A12 | Tasks view | Every task shows an Owner text box and a date input at all times; Add is a separate form. | Reads as a form, not a list; hard to scan. |
| A13 | Settings | One 5,968px scroll with no section navigation; heading sizes jump (Projects 18px, AI settings 32px, Import 24px). No Appearance section: theme follows the system only. | Hard to find things; no light/dark choice. |
| A14 | Share dialog | Clear copy and preview of what is visible. The sub-notes checkbox sat 13px low (also AI settings, Git sync). **Fixed in `6d46322`.** | — |
| A15 | Mobile drawer | Disclosure buttons are 44px, leaving a wide gap before each title; the search field still says ⌘K. | Wasted width at 320px. |
| A16 | Dark theme | Follows `prefers-color-scheme`; first-run and setup pages read well. Primary buttons are pale blue with low-contrast labels in dark mode (e.g. "Retry device access"). **Fixed with UI refresh 8.** | Contrast check needed. |
| A17 | Mac app | A standard titled window (title bar + toolbar with only Reload) above the web app's own top bar; no File/View/Go menu commands; ⌘N/⌘\\ do nothing native. | Two layers of chrome; doesn't feel like a Mac app. |
| A18 | Writer lock | In the in-app browser pane the device-writer lock (`mindmax-device-writer-v1`) stayed held by a closed tab and the app showed "This workspace is open elsewhere" until a new origin was used. Reproduced on 28 November 2026: the browser does release a closed tab's lock, but the remaining tab never asked again and stayed blocked until Retry. **Fixed: a blocked tab now queues for the lock and takes over when the other tab closes.** | Could block editing after a crash. |

## 2. Ranked improvements

Ranked by how much they change the daily feel per unit of effort. "Web" is the shared web app
(which the Mac app hosts, so the Mac inherits it); "Mac" is what the native shell must add.
Server work is called out because it also needs a contract change first.

| Rank | Proposal | Why it helps | Effort | Web | Mac (native shell) |
| --- | --- | --- | --- | --- | --- |
| 1 | **⌘K palette** (frame 1) | One overlay to jump to a note, create one, or run a command, without losing your place. Both studied apps centre on it. Fixes A10. | M | New overlay over the existing search API; recents from the existing Recent list; command registry; keeps the full Search page for "See all results". | File ▸ Find… (⌘K) and ⌘P menu items that open the web palette; check WKWebView doesn't swallow ⌘K/⌘P. |
| 2 | **Quiet note header** (frame 2) | Replaces eight buttons and a Save button with path, ☆, Share and ⋯. Title moves up ≈ 220px on phones. Fixes A5–A7. | S | Re-layout only; every action stays, in a ⋯ menu. Save status shows only when saving, offline, failed or in conflict (rules from the [offline contract](../offline-contract.md) unchanged). ⌘S still saves now. | None beyond 13. |
| 3 | **Home** (frame 3) | Opening the app shows "Continue" (recent notes with times), today's and overdue tasks, today's journal and recent meetings: a reason to come back. Fixes A1. | M | New default view built from existing APIs (recents, tasks, navigation). Setting: start on Home or last note. | Same view; Go ▸ Home (⌘⇧H) menu item. |
| 4 | **Sidebar refresh** (frame 4) | Notes start near the top; rows get hover ＋ (new sub-note) and ⋯ (rename, favourite, move, trash); ▸ only when a note has sub-notes; Favorites as a section that appears after the first favourite; links with icons; ⌘\ hides the sidebar. Fixes A2–A4, A15. | M (+S server) | Re-layout; navigation API adds `hasChildren` (contract change). Drag-to-nest is a later stage with keyboard Move as the accessible alternative (already exists). | View ▸ Toggle Sidebar (⌘\\) menu item. |
| 5 | **Daily journal** (frame 5) | "Today" creates or opens one note per day under a Journal note, with a week strip. The single strongest habit loop in AFFiNE. | S–M | Client-side: find or create the day's note under a "Journal" parent using existing create and move APIs (idempotent by date, safe offline through the outbox). Optional template note. | File ▸ Today's note (⌘⇧J); Dock menu item. |
| 6 | **Keyboard set and shortcut sheet** (frame 6) | ⌘N new note, ⌘\\ sidebar, ⌘[ / ⌘] back/forward, ⌘⇧L theme, ⌘⇧J today, and ⌘? for a sheet listing every shortcut. Fixes A11. | S | One keymap module shared by the palette and the sheet; ignores keys during IME composition. | Native menus show and own the same keys (13), so the keys work even when focus is in native chrome. |
| 7 | **Note icons** (frame 2) | An emoji per note, shown in the sidebar, breadcrumb, palette, Home and tab title. Makes notes recognisable at a glance and personal. | M | "Add icon" in a hover row above the title; picker with search, recents and Remove; no remote images. **Server:** an optional `icon` on notes (migration, notes/navigation/sync/export/import contracts). | None (rendered by the web view). |
| 8 | **Appearance and tidy Settings** (frame 7) | Light / Dark / System, Sans / Serif / Mono, and full-width per note. Settings get a section list instead of one 6,000px page. Fixes A13, A16. | S–M | Theme and font stored per device first (`localStorage`, with safe fallbacks); full width per device per note. Fix heading sizes; contrast pass on dark primary buttons. | Theme follows the web choice; View ▸ Appearance menu mirrors it. |
| 9 | **Feedback and Undo toasts** | "Moved to Trash · Undo", "Added to favourites", "Moved to Launch plan · Undo". Makes actions feel safe and quick. | S | One toast region (polite live region) used by trash, move, favourite, restore. Undo calls the existing reverse action. | None. |
| 10 | **Links between notes and backlinks** | `[[` or `@` opens a note picker with `New "…" note`; the foot of each note lists "Linked from · N". Turns a pile of notes into a web of ideas. | L | Picker inserts the existing `#note=` link. **Server:** backlink index from link marks (contract change). | None. |
| 11 | **Editor affordances** | Selection format bar, block handles and a touch insert control are already backlog items [UI1.1–UI1.3](../../tasks/editor-followups.json). Add: list sub-notes at the end of the parent page with "＋ Add sub-note", and click below the last block to keep typing. | M each | As specified in those items. | None. |
| 12 | **Tasks as a list** | Owner and due become chips that appear when set or on hover; due chips turn red when overdue; the add row sits at the top of the list. Fixes A12. | S–M | View change only; tasks contract unchanged. | None. |
| 13 | **Mac window and menus** | Unified title bar with the web sidebar running under the traffic lights; native File / Edit / View / Go menus bound to the same commands; Dock menu "New note", "Today". Fixes A17. | M | Web adds a top drag region and left padding when the native bridge reports a hidden title bar. | `.windowStyle(.hiddenTitleBar)` (or full-size content view), `Commands` that call the web palette/commands through the bridge. Record in [parity](../parity.md). |
| 14 | **Phone bottom bar** | At ≤ 700px: Home, Search, New, Tasks; the drawer keeps the tree. One thumb reaches everything. | M | Responsive layout only. | Not applicable (Mac); the iPhone app (L2) should match. |

**Deferred, deliberately:**

- **Database views and properties** belong to L4, awaiting answers on
  [decision 0011](../decisions/0011-lightweight-databases.md). This storyboard doesn't duplicate it.
- **Edgeless/board view**: appealing but L-sized and unneeded for the "come back daily" goal.
  If wanted later, a per-note Board view laying out child notes as cards (positions only) is the
  low-risk version (see the study, §6).
- **Reminders and covers**: reminders need notifications on both platforms; covers add little
  for a private notes tool.
- **A18 writer lock**: a separate check that a closed tab always releases
  `mindmax-device-writer-v1`; it is a reliability item, not a UI one.

## 3. Storyboard

Frames describe intended behaviour. The [mockup](ui-refresh.html) shows frames 1–4 and the
320px versions; colours, spacing and type follow the [design system](design-system.md).

### Frame 1 — ⌘K palette

**Goal:** jump anywhere or do anything from the keyboard without leaving the current note.
**Frame:** a 560px panel centred 12vh from the top over a dimmed page. Field placeholder:
"Search notes or type a command". Before typing: **Recent** (up to 6 notes, icon, title,
"2 h ago"), then **Suggested** ("New note", "Today's note", "New meeting"). Typing "laun":
**Notes** (title matches with the match in bold, then body snippets as today), then
`＋ New note "laun"`, then **Commands** that match ("Go to Tasks", "Change theme to Dark").
Footer: "↑↓ to move · ↵ to open · ⌘↵ open in search · esc to close".

**Actions:** ↵ opens the note and closes the palette, returning focus to the editor.
`New note "…"` creates a note with that title and opens it. "See all results" (or ⌘↵) opens
today's Search page with the query, keeping meaning search and Ask AI there. Escape closes and
restores focus and caret to where they were. ⌘K with text selected inside the editor is left
free for a later "add link" command, as in both studied apps; the sidebar search field stays as
a button that opens the palette.

**Failure/offline:** offline searches notes saved on this device and says "Offline · searching
this device" (existing behaviour). No results: "No notes match "…"" with the create row still
offered. **Mobile:** full-screen sheet with the keyboard open; rows are 44px. **Accessibility:**
`role=dialog`, combobox + listbox with `aria-activedescendant`; group labels are announced.

### Frame 2 — Quiet note header and note icons

**Goal:** the page shows the writing, not the toolbar. **Frame (desktop):** the 44px top bar
holds the path "📓 Journal / 27 November 2026" (parents are links; middle levels collapse to "…"
when long), and at the right: status (empty when idle), ☆, "Share", "⋯". Hovering above the
title shows a faint row: "☺ Add icon". The ⋯ menu: Add meeting, Ask agent, Move to…, Project ▸,
History, Download ▸, Full width, Move to Trash (last, separated).

**Status rules:** nothing when saved and online; "Saving…" only after 1 s pending; "Offline ·
saved on this device"; "Couldn't save · Retry"; "Needs attention" for a conflict (opens the
existing review). The Save button goes; ⌘S still flushes the outbox and briefly shows "Saved".

**Icons:** clicking "Add icon" opens a 320px picker: search field, Recent row, emoji grid by
category, "Remove". The icon then sits 64px tall above the title and 16px in the sidebar,
breadcrumb, palette and Home. Notes without an icon show nothing (no placeholder glyph) in the
sidebar. **Mobile (320px):** top bar shows ☰, the current note title (truncated), ☆, ⋯; Share
moves into ⋯. Title starts directly below the bar. **Accessibility:** all header controls are
named buttons; the ⋯ menu is a menu with arrow-key movement; the icon picker is a dialog
whose emoji have names ("Notebook").

### Frame 3 — Home

**Goal:** opening Mindmax shows your things and one obvious next step. **Frame:** "Good
evening, Asha" (time of day from the device clock; name from the account), then:

1. **Continue** — up to 6 recent notes as compact cards (icon, title, "Edited 2 h ago"); a row,
   not a dashboard grid; wraps on narrow screens.
2. **Today** — "Today's note" button (or the note's first lines if it exists), then tasks due
   today and overdue from the Tasks view, each with its checkbox and source note. Overdue dates
   in the error colour with text "Overdue".
3. **Recent meetings** — the last three meeting notes with date and status (hidden when none).

**Actions:** every item opens its note; ticking a task saves through the normal note save
path. **Empty:** a new account sees "A place for your thinking." with New note, Today's note and
Import notes (replacing "Choose a note."). **Settings:** "Open Mindmax on: Home / Last note".
**Mobile:** sections stack; Home is the first thing after sign-in instead of a hidden drawer.

### Frame 4 — Sidebar

**Frame, top to bottom:** brand row with a ✎ "New note" icon button (⌘N) at the right;
a search row "Search ⌘K" that opens the palette; links **Home**, **Today**, **Tasks**,
**Shared with me** (16px line icons, primary text colour, 30px rows); project selector
(compact, only when projects exist); **Favorites** section (only after the first favourite);
**Notes** section with the tree; bottom: **Settings**, **Trash**, account.

**Rows:** 30px desktop / 44px touch; 16px disclosure that appears only for notes with
sub-notes; icon; title; on hover or focus, ＋ (new sub-note, opened at once) and ⋯ (Rename,
Add to favourites, Move to…, Copy link, Move to Trash). Section titles collapse their section;
the choice is remembered on the device. "New meeting" moves into ⋯ ▸ / the palette / the note
header (it remains one click from any note). ⌘\\ hides the sidebar; a ☰ at the top left brings
it back.

**Later stage:** drag a row onto another to nest (target highlighted, "Move into Launch plan"
label), between rows to reorder at the top level only if the navigation contract gains an order;
Move… remains the keyboard alternative. **Mobile:** the drawer uses the same structure with
20px disclosures, so titles no longer start 64px in.

### Frame 5 — Today's note

**Frame:** "Today" in the sidebar, Home and palette opens "27 November 2026" under a "Journal"
note (created on first use, with a 📓 icon once icons exist). Above the title a week strip
(Mon–Sun, dots on days with a note; ← → for weeks); clicking a day opens that day's note,
creating it only when you start typing (no empty notes). **Template (optional):** Settings ▸
Journal ▸ "Start new days from: [note]" copies that note's content. **Offline:** works through
the outbox; a second device creating the same day later is resolved by title + parent lookup,
and duplicates are shown on the strip as "2 notes" rather than merged silently.

### Frame 6 — Keyboard

The shortcut sheet (⌘? or "Keyboard shortcuts" in the palette) lists, grouped:
**General** ⌘K palette, ⌘N new note, ⌘⇧J today's note, ⌘\\ sidebar, ⌘⇧L light/dark;
**Navigate** ⌘[ back, ⌘] forward, ⌘⇧H home; **Write** the editor's existing marks and `/`.
Windows/Linux show Ctrl. Shortcuts never fire during IME composition (Hindi input) and never
override a browser shortcut the user is likely to need (⌘T, ⌘W, ⌘L stay the browser's).

### Frame 7 — Appearance and Settings layout

Settings get a left section list on desktop (General, Appearance, Projects, People, AI, Meeting
audio, Import & export, Git sync) and a list → detail flow on phones. Appearance: Theme
(System / Light / Dark), Font (Sans / Serif / Mono, applied to note text only), Text size
(Default / Small). Full width is a per-note toggle in ⋯. All appearance options are also
palette commands ("Change theme to Dark"). Headings follow one scale (page 32px, section 18px).

## 4. Parity

Every proposal lands in the web app and reaches the Mac app through the web view. The Mac shell
adds the native pieces in the table's last column. Rows to add to [parity](../parity.md) when
each item is built: native menus and window chrome (13), the Dock menu (5), and the iPhone
bottom bar (14), which waits for L2. Nothing proposed is web-only by necessity.

## 5. Questions for the owner

1. Approve the order above, or move Home (3) or the journal (5) ahead of the palette?
2. Note icons need a small server and contract change (an optional `icon` field). Yes or no?
3. Should "Today's note" live under a "Journal" parent note, or at the top level?
4. Is the Save button safe to remove now that saving is automatic (⌘S remains)?
5. For the Mac app, is a hidden title bar (web sidebar under the traffic lights) the look you
   want, or keep the standard title bar and only add menus?
