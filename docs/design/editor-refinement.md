# Compact editor refinement storyboard

Design review reference; dimensions describe the proposed CSS layout, not measured application behavior. See [the static mockup](editor-refinement.html).

1. **Empty workspace:** A 270px navigation sidebar leaves the writing surface calm and usable. A 44px status bar sits above a centered 720px content measure. The empty state uses a 40px/48px sans heading, a 14px/22px lead and one clear action.
2. **Writing:** A 40px/48px editable title leads into a 16px/24px body. The blank canvas says “Type / for commands”; contextual commands replace a permanent large toolbar. The slash popup uses compact, single-line command labels with borderless icons and Blocks / Formatting groups. Command descriptions remain available through tooltips and accessible descriptions. One Download control exposes a single popup with JSON, Markdown and Text. Both popups are shown expanded in the static writing state for review.
3. **Narrow screens:** Navigation collapses behind its menu. The page starts 32px below the top bar and retains 24px side gutters; controls remain at least 44px on mobile or coarse pointers. Long labels wrap without horizontal overflow at 320px.
4. **Keyboard and contrast:** Buttons and menus retain visible keyboard focus in both light and dark themes. The focused writing surface stays borderless, using the caret and native text selection as feedback. Checkbox labels retain a 44px interaction area. The mockup is a static composition, not evidence of accessible behavior.

Titles wrap and grow with the available width. Enter moves from the title to the
body outside composition; pasted line breaks become spaces. The reserved
navigation row keeps the writing position stable when a new note first saves.

## Proposed measurements

| Element | Size |
| --- | --- |
| Sidebar | 270px wide; 16px vertical and 12px horizontal padding |
| Brand | 18px text, 24px mark |
| New note | 32px desktop height; 24px top spacing |
| Navigation modes and rows | 30px high; 14px text |
| Top bar | 44px high |
| Content | 720px title box within 768px outer maximum; visible text inset 8px; 24px mobile gutters |
| Empty state | 11px eyebrow; 40px/48px heading; 14px/22px lead; 12px heading gap, 20px action gap |
| Writing | 40px/48px, weight 700 title; 16px/24px body; 2px paragraph padding and 2px adjacent margins; explicit blank paragraphs use 12px margins |
| Slash popup | 288px maximum width; 32px desktop rows; borderless 24px icons; single-line 14px labels at weight 400; 11px group labels and footer |
| Touch menus | 44px rows at widths up to 700px or on coarse pointers; popup width remains within the writing gutters at 320px |
| Body headings | Sans 30px/36px, 24px/31.2px and 20px/26px; H1 margins 32px/6px, H2 26px/6px, H3 20px/4px; 2px block padding |
| Vertical spacing | 48px reserved navigation slot plus 64px desktop page offset; 88px reserved mobile navigation slot plus 32px page offset; 4/8/12/16/24/32/48 scale |

Interaction: Typing `/` at the beginning of a block or after whitespace filters commands. `word/` stays ordinary text. Escape dismisses the popup and preserves `/query` as text. These existing behaviors remain unchanged by the density refinement.

Review: The composition reduces oversized gaps and headings while preserving a readable writing area. It does not validate mobile interaction, keyboard operation, or contrast in the running application; those require implementation checks.

The proposed system-first sans stack applies throughout the interface, with a Devanagari-capable fallback and no downloaded fonts. The italic brand mark remains distinct. Desktop geometry targets title top at 156px (44px bar + 48px reserved navigation slot + 64px offset); the slot prevents title movement as navigation appears. The 8px writing inset aligns visible text. Mobile uses an 88px reserved navigation slot, a 32px title and 44px controls; breadcrumbs use one line with ellipsis so wrapped actions do not move the title after the first save. Measurements are design targets informed by reference observations, not measured application results.

The title has 16px bottom margin. The editor establishes a flow root and has 6px horizontal padding; text blocks add 2px, aligning their visible text with the title’s 8px inset. The first heading retains its top margin. An explicit blank paragraph remains visibly distinct from ordinary adjacent paragraphs. These are proposed measurements; runtime and native input checks remain required.
