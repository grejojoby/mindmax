# Projects at 320 px and accessibility checks (P7.7)

27 November 2026 · built server on a disposable database (`dist/mindmax serve`), the in-app browser at 320 × 700
and at desktop width. Data: two projects (one named "लॉन्च — a very long project name for a narrow phone screen"),
a Hindi-titled note in it, a note outside every project, a second person for sharing.

## Walkthrough

| Journey | 320 px result |
| --- | --- |
| Sidebar: Project selector, notes filtered by project, No project | **Fixed:** a long project name made the selector wider than the drawer (a select sizes to its longest option). It now fills the drawer and ends with an ellipsis. |
| Note in a project: action row with Project selector, Move dialog with preview | No overflow; the row wraps. |
| Search inside a project: scope line, Search everywhere, results | **Fixed:** the "·" separator wrapped onto its own line; the line now wraps cleanly without it. |
| Settings → Projects: New project, Rename, Archive, Share…, Export…, Delete… panels | No overflow; long and Hindi names wrap. |
| A note's Share panel with inherited project access | No overflow. |
| New project typed in Hindi ("भर्ती 2027") with the keyboard | Created and listed. |
| Offline journeys (selector, queued changes, notices) | Covered at desktop width in the P7.5 checks; the offline Project row reuses the same wrapping styles. |

## Automated checks

`scripts/a11y-check.js` (in page) on: the open sidebar, a note in a project, the Move dialog, the note Share panel,
Settings → Projects and its Share panel. Result: no unnamed controls, no unlabeled images, no duplicate ids, no
unnamed dialogs; the overflow check found nothing outside scrolling containers after the two fixes.

## Keyboard

From **＋ New meeting**, Tab reaches the Project selector, which shows a 2 px focus outline; arrow keys change the
filter. The New project field takes Enter to create.

## Not checked (owed for qualification)

- A screen reader (VoiceOver) pass, a real phone, contrast measurement, and a Hindi input method (only typed
  Devanagari text was used).
- Shared with me → shared project at 320 px (checked at desktop width in P7.4).
