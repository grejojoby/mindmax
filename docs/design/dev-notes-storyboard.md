# Developer notes storyboard: code blocks, task chips, development links (web, inherited by macOS)

**Approved by the owner on 7 December 2026**, accepting every proposed default in the open questions: the curated language list as written (no additions), the language picker shown on hover and focus, no copy button, owner and due chips at the right end, the native date control only, no new shortcuts, chip text `repo!N` / `repo#N` / 7-character SHA (issues carry the repo name), GitHub Enterprise hosts left out, a click places the caret and ⌘/Ctrl-click opens the link, provider glyphs plus words in the tooltip, and a chip only when the link text equals the address. Nothing is built yet.

4 December 2026 · Covers backlog items **D1**, **D2** and **D12** ([workflows](../dev-pm-workflows.md), [backlog](../../tasks/todo.md)). Written before any UI, as AGENTS.md requires. Reuses the existing tokens, 720 px column and Tasks view chips ([design system](design-system.md), [tasks storyboard](tasks-storyboard.md), [editor refinement](editor-refinement.md)). See the [static mockup](dev-notes.html), which uses fictional content and has no network dependencies. All sizes in the mockup are proposals, not measurements.

## Requirement

Three small changes that make the editor better for developers and project managers, with no change to the note schema, the server API or the Markdown format:

- **D1** code blocks get syntax colours and a language picker.
- **D2** a task item in the editor gets owner and due-date chips.
- **D12** links to merge requests, issues and commits show a short chip.

## Assumptions to confirm (change these first if wrong)

1. **Nothing is stored that is not already stored.** D1 writes the existing `codeBlock.language` attribute (validated in `internal/notes/document.go`: up to 100 characters, no control characters). D2 writes the existing `taskItem.owner` and `due` attributes (schema version 3). D12 stores ordinary links. No migration, no new API, no schema bump.
2. **Highlighting and chips are display only.** They are decorations over the stored text. Copying, history, search, Git sync and export see the same text as today.
3. **No new keyboard shortcuts.** Everything is reachable with Tab and with the existing command palette (⌘K). This avoids clashes with `keymap.ts`, the Mac menus and Option-key typing (see Shortcuts below). The owner may ask for dedicated keys (open question 4).
4. **Nothing leaves the device.** Highlighting is bundled, so it works offline. D12 matches the address text only and makes no request. Titles or status of a merge request are part of D14/L5, not here.
5. **Chips are for web and Mac alike.** The Mac app hosts the web editor in a WKWebView, so these items are inherited.

---

## D1. Code highlighting and language picker

### Curated languages

| Picker label | Stored `language` | Also recognised when already stored |
| --- | --- | --- |
| Plain text | none (no attribute) | any unknown value |
| Bash | `bash` | `sh`, `shell`, `zsh` |
| Go | `go` | `golang` |
| TypeScript | `typescript` | `ts`, `tsx` |
| JavaScript | `javascript` | `js`, `jsx` |
| JSON | `json` | |
| YAML | `yaml` | `yml` |
| SQL | `sql` | |
| Python | `python` | `py` |
| Swift | `swift` | |
| Diff | `diff` | `patch` |
| Markdown | `markdown` | `md` |

Highlighting is **bundled** (a lowlight / highlight.js-style library with only these grammars registered, not its full language set) and works offline, including on the built Go server and in the Mac web view. The bundle-size change will be **measured during implementation** and recorded in the evaluation notes; no figure is proposed here.

### Frames

1. **Typical.** A code block shows a small language label in its top-right corner (for example "Go"), a muted monospace body, and coloured tokens. The picker is a native select styled as a quiet text button. It appears on hover and when the block has focus, and is always visible on touch screens.
2. **Empty.** A new block from `/Code block` is Plain text. The picker reads "Plain text" and the block shows the placeholder-free empty box as today. Typing a fence with a name (` ```go `) sets the language, as the editor already does.
3. **Unknown language.** A note imported with ` ```rust ` keeps `rust`. The block is uncoloured; the picker shows "rust (no highlighting)" as an extra first option so the stored value is visible and is never silently rewritten. Choosing another language replaces it; choosing it again is a no-op.
4. **Invalid.** There is no free-text field, so an invalid `language` cannot be typed. A stored value the server would not accept cannot exist. If the stored value is over-long or odd, it is treated as unknown (frame 3) and left alone.
5. **Phone at 320 px.** The block scrolls sideways inside itself; the page does not. The picker is the platform's own select sheet (44 px target); the label never overlaps code (it sits in its own header row above the code at this width).
6. **Keyboard only.** See Interactions.
7. **Offline.** Identical to online; no request is involved. Editing the language is a normal note edit saved to the device and synced later.
8. **Read-only (shared, secret link, history preview).** Colours show; the language label is plain text, not a control. Nothing is focusable except the code for selection.
9. **Very large block.** Highlighting must not freeze typing. If a block is too large to highlight in time, it falls back to plain colour and keeps working. The threshold is chosen in implementation after measuring, and the block shows no error.

### Interactions and shortcuts

- Picker: click or Space/Enter opens the select; arrow keys move; type to jump ("Sw" → Swift); Enter chooses; Esc closes and returns focus to the code.
- From inside the code text, **Tab** leaves the editor text to the picker (Tab does not indent code today; unchanged). **Shift+Tab** returns to the text. To be confirmed in the browser during implementation.
- Command palette (⌘K): "Set code language…" when the caret is in a code block, opening the same picker.
- No auto-detection of language. The person chooses; guessing wrongly would colour misleadingly.
- **Shortcut check against `keymap.ts`:** none added. Existing combos (⌘K, ⌥⌘N, ⌘N, ⇧⌘J, ⌘\, ⇧⌘L, ⌘S, ⌘/, ⇧⌘?, ⌘[, ⌘], ⇧⌘H) and the editor keys (⌘B, ⌘I, ⇧⌘S, ⌘E, ⌘Z, ⇧⌘Z, ⇧⌘V) are untouched. A dedicated shortcut would have to avoid Option-letter combinations, because on a Mac ⌥ changes the typed character.

### Accessibility

- The picker has the accessible name "Language of this code block" and exposes its current value.
- Token colours carry no meaning on their own; the text is the same without them. Diff additions and removals are already marked by the `+` / `-` characters.
- Token colours are defined as tokens for light and dark (see mockup, proposed values). Each must reach 4.5:1 against the code background in both themes; this is **checked with a contrast tool during implementation**, not claimed here.
- Focus ring on the picker uses `--focus-ring`; forced-colors keeps a system outline and drops token colours to the system text colour.
- Colour-blind safety: tokens differ by lightness as well as hue; implementation check.

### Stored and exported

- Stored: `codeBlock.language`, existing attribute. Plain text stores no attribute.
- Markdown export: unchanged. The fence carries the language (`web/src/notes/export.ts` already strips it to `[\w+#.-]`); Plain text exports a bare fence. Git sync and plain-text export are unchanged.
- Markdown import: unchanged by this item; a fence name that is not in the list is stored as written (frame 3). To be checked in implementation.
- D8 (Mermaid) later adds `mermaid` to the picker; this item leaves room for it but does not include it.

### Parity

Inherited. In the Mac web view the select opens as a native popup. Nothing to flag. Add a `docs/parity.md` row when built.

### Open questions (D1)

1. Is the language list right? (The backlog list is used. Candidates to add: HTML/XML, CSS, Rust, Java, C/C++, Dockerfile, TOML, Mermaid with D8.) Each adds bundle weight.
2. Picker visible only on hover/focus (quieter, proposed) or always visible?
3. Do you want a copy button on code blocks? Not proposed; it is a separate small item.

---

## D2. Owner and due date inside the editor

### Frames

1. **Typical.** A task item shows its text, then at the right end up to two chips: owner (`@Priya`) and due (`Tomorrow`, `12 Dec`). They look and size like the Tasks view chips: 12 px text, pill shape, 1 px divider border, 26 px high with a mouse and 44 px on touch.
2. **Empty.** An item with no owner and no date shows nothing at rest. Dashed "＋ Owner" and "＋ Due" chips appear on hover and when the item has focus, and stay faintly visible on touch screens, as in the Tasks view.
3. **Editing owner.** Clicking the chip turns it into a small text field (placeholder "Owner", up to 100 characters). Enter saves, Esc cancels, leaving the field saves. Emptying the field clears the owner.
4. **Editing due.** Clicking the chip opens the native date control (`YYYY-MM-DD`, same validation as the Tasks view). A "Clear" button removes the date.
5. **Overdue.** An unchecked item whose date is past shows the chip in the danger colour with the words "Overdue · 2 Dec". Ticking the item removes the overdue styling; the chips stay.
6. **Invalid.** An owner with control characters, or only spaces, is refused with an inline message under the field: "That owner is not valid." The previous value is kept. A date that is not a real calendar date cannot be entered with the native control; if one arrives some other way, "That date is not valid."
7. **Phone at 320 px.** Chips wrap to a second line under the task text, left-aligned, at 44 px. Long owner names (including Hindi) truncate with an ellipsis in the chip and show in full in the field and the tooltip. No horizontal scroll.
8. **Keyboard only.** See Interactions.
9. **Offline.** Setting or clearing is a normal note edit saved to the device and synced later. No request is made.
10. **Read-only.** Chips are plain text with no buttons and no dashed placeholders. Overdue colour still shows, with the word "Overdue".
11. **Meeting action items.** Items written by minutes generation already have owner and due; they show the same chips and are edited the same way.

### Interactions and shortcuts

- Tab order inside a task item: checkbox, text, owner chip, due chip, then the next item. Shift+Tab reverses. Chips are real buttons with names.
- The chips are not text: they are not selected, copied or searched as note text. Copying the item as Markdown follows the existing export rule (owner and due as text after the task).
- Undo (⌘Z) undoes a chip change like any edit.
- Command palette (⌘K): "Set owner…" and "Set due date…" when the caret is in a task item.
- **Shortcut check against `keymap.ts`:** none added (see assumption 3). The Tab-based path and the palette cover keyboard-only use.
- Ticking, owner and due edits use the existing revision-checked save; a conflict is handled by the existing conflict flow, and nothing is overwritten.
- The editor shares `ownerOk`, `dueOk` and `dueLabel` from `web/src/tasks/logic.ts` with the Tasks view, so the two places agree. No second validator.

### Accessibility

- Names match the Tasks view: "Add an owner to <task text>", "Owner Priya, change", "Add a due date to <task text>", "Due Tomorrow, change". A polite live region announces "Owner set to Priya", "Owner removed", "Due 12 Dec", "Due date removed".
- Overdue is stated in words, not colour alone. Danger colour on the chip reuses `--danger` (light `#a43535`, dark `#ffaaaa`); contrast is checked during implementation.
- Focus returns to the chip after saving, and to the chip after Esc. Focus ring uses `--focus-ring`.
- Hindi and other scripts: text is shown as typed, no case changes, counted in characters as the validator does.

### Stored and exported

- Stored: `taskItem.owner` (text, up to 100 characters) and `due` (`YYYY-MM-DD`), existing schema version 3 attributes. Empty values are not stored (the editor already strips nulls).
- Markdown and plain-text export: unchanged from today (owner and due written as text after the task). History, Git sync and the Tasks view see the same values because it is the same attribute.
- D7 later links owners to people; this item stays free text, which D7 keeps for people outside the workspace.

### Parity

Inherited through the web view. The date control and select are native in WKWebView. No Mac-specific keys used. A native client that edits notes outside the web view must keep preserving `owner`/`due` (already recorded in `docs/parity.md`).

### Open questions (D2)

1. Chip placement: at the right end of the line (proposed, matches Tasks view) or directly after the text?
2. Date entry: native date control only (proposed, simplest), or also quick picks (Today, Tomorrow, Next Monday)?
3. Should an owner field suggest names already used in the note or workspace? Not proposed; D7 does this properly with the people directory.
4. Do you want dedicated keys for owner and due? Not proposed, for the reasons in assumption 3.

---

## D12. Short chips for development links

### What a chip is

A link whose visible text is its own address (typed, pasted, or auto-linked) and whose address matches a pattern below is shown as a short chip. The stored text and link are unchanged; the chip is decoration. The full address shows in the tooltip and is announced to screen readers. Links with their own wording (for example "see the login fix") are never replaced.

### URL patterns to chip text

Matching is on the path only, so a self-hosted GitLab is recognised without a host list. `repo` is the project name (the last path segment before the marker), not the full group path, which stays in the tooltip.

| Service | URL pattern | Chip text | Notes |
| --- | --- | --- | --- |
| GitLab (any host) | `/<group>/<repo>/-/merge_requests/N` | `repo!N` | also `.../diffs`, `.../commits` tabs and `#note_` anchors |
| GitLab (any host) | `/<group>/<repo>/-/issues/N` | `repo#N` | subgroups allowed: `/a/b/c/repo/-/issues/N` |
| GitLab (any host) | `/<group>/<repo>/-/commit/SHA` or `/-/commits/SHA` | `SHA7` | SHA of 7 to 40 hex digits, shown as the first 7 |
| GitHub (`github.com`) | `/<owner>/<repo>/pull/N` | `repo#N` | `/files`, `/commits` tabs and anchors ignored for the text |
| GitHub (`github.com`) | `/<owner>/<repo>/issues/N` | `repo#N` | |
| GitHub (`github.com`) | `/<owner>/<repo>/commit/SHA` | `SHA7` | |
| ClickUp (`app.clickup.com`) | `/t/<id>` or `/<team>/t/<id>` | `CU-<id>` | id as in the address, for example `86abc12` |
| ClickUp (`app.clickup.com`) | `/t/<team>/<CUSTOM-ID>` | `<CUSTOM-ID>` | for example `ENG-142` |
| Anything else | no match | normal link, unchanged | includes branch, tree, file, pipeline, wiki, `http` lookalikes, other hosts |

Rules: `http` and `https` only; query strings and fragments never change the chip text; a path that has extra text after the number that is not a known tab (for example `/pull/12abc`) is not matched; `javascript:` and other schemes are already refused by the editor's `safeLink`. A GitHub-style path on a non-`github.com` host (GitHub Enterprise) is **not** chipped unless the owner asks (open question 2).

### Frames

1. **Typical.** A pasted MR link shows `payments!482` with a small leading glyph that differs for merge request, issue and commit (the words are in the tooltip and accessible name, so the glyph is not the only cue). Chip: 13 px text, 6 px radius, secondary text on a quiet surface, link colour on hover.
2. **Empty.** No links, no chips. Nothing to show.
3. **Not recognised.** `https://example.test/some/page` stays an ordinary underlined link. No error, no half-chip.
4. **Editing.** When the caret is inside the link, or the person presses Backspace into it, the chip shows its full address so the text can be edited; moving away restores the chip.
5. **Invalid / odd addresses.** A malformed or partial address (`/pull/` with no number, a SHA of 5 digits) is not matched and stays a normal link.
6. **Phone at 320 px.** Chips are inline and wrap with the text; each is at least 44 px high as a touch target when it is a link. Long repo names truncate in the middle with an ellipsis; the tooltip equivalent is the accessible name, since there is no hover on touch.
7. **Keyboard only.** Chips are real links in the Tab order inside the note. Enter on a chip with the caret in the link follows existing link behaviour.
8. **Offline.** Pattern matching runs on the device; no request. Opening the link itself needs the network, as any link does.
9. **Read-only (shared, secret link).** Chips are links that open the address in a new tab with `noopener noreferrer`. The shared view reveals nothing the text did not already contain.

### Interactions

- No new shortcuts. The existing Link command and paste behaviour are unchanged.
- Click on a chip in the editor: follows the editor's present link behaviour (links are not opened on a plain click while editing; open with the existing gesture). To confirm (open question 3).
- Chips are not created by the server, are not stored, and do not change search: search still finds the address text.

### Accessibility

- Accessible name: "Merge request 482 in payments, link" (kind, number, repo); the tooltip shows the full address. The accessible name and visible text agree on the number and repo.
- Contrast: secondary text on the chip surface is checked at 4.5:1 in light and dark during implementation. Focus ring from `--focus-ring`.
- Forced colours: chip keeps a visible border.

### Stored and exported

- Stored: nothing new. The text and `link` mark stay as written.
- Markdown export: the address as it is stored (`[url](url)` or the text the person wrote); chips never appear in export. Plain-text export and Git sync are unchanged.

### Parity

Inherited. Opening a chip's address from the Mac app depends on how the web view hands external links to the default browser; to be checked when built and recorded in `docs/parity.md` if it differs from web.

### Open questions (D12)

1. Chip text: is `repo!N` for GitLab MRs, `repo#N` for issues (and GitHub pull requests), and the first 7 characters for commits right? The backlog sketch omitted the repo for issues and commits; including `repo` on issues is proposed because bare `#45` is ambiguous across repos.
2. Should self-hosted GitHub (Enterprise) hosts be recognised? That needs a host setting, so it is left out.
3. When editing, should a plain click on a chip open the address or only place the caret (proposed: caret, with Ctrl/⌘-click to open)?
4. Provider glyphs or text-only chips?
5. Chip only when the link text equals the address (proposed), or also replace custom link text? Proposed: never replace words the person wrote.

---

## Shared checks (all three)

- **Light and dark:** every frame appears in both themes in the mockup, using tokens (`--canvas`, `--navigation`, `--text`, `--secondary`, `--accent`, `--divider`, `--danger`). Real contrast is checked in the running app.
- **320 px:** no horizontal page scroll; code scrolls inside its block; chips wrap.
- **Reduced motion:** no animation is proposed.
- **Mac menus:** no new ⌘ keys. Existing menu keys (⌘N, ⇧⌘J, ⌘K, ⌘\, ⌘[, ⌘], ⇧⌘H, ⌘/, ⌘R) are untouched.
- **Implementation checks, not done:** keyboard and screen-reader pass, real Hindi input for owner names, 320 px layout in the running app, offline pass on the built Go server, Mac web view pass, bundle-size record for D1.

## Consolidated open questions for the owner (proposed defaults accepted, 7 December 2026)

1. D1 language list: right set, or add/remove any (HTML, CSS, Rust, Java, Dockerfile, TOML, Mermaid)?
2. D1 picker visibility: hover/focus only (proposed) or always visible?
3. D1 copy button: wanted as a separate item?
4. D2 chip placement: right end (proposed) or after the text?
5. D2 date entry: native control only (proposed) or quick picks too?
6. D2/D1: any dedicated keyboard shortcuts wanted, given the Option-key typing risk on Mac?
7. D12 chip text format (`repo!N`, `repo#N`, 7-character SHA) and whether issues carry the repo name.
8. D12 GitHub Enterprise hosts: recognise or leave out?
9. D12 click behaviour in the editor, and provider glyphs or text only.
10. D12 chip only when link text equals the address (proposed).
