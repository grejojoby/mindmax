# Markdown shortcuts and paste

Keep the editor's system body type and code monospace. Use the current canvas,
ink, border and accent tokens. All changes happen in the existing left-aligned
writing column through the current code, task, callout and table blocks.

````text
Type in the note             After the trigger             Undo
```go then Enter             Empty code block · Go         ```go
> [!warning] then Enter      Warning block · cursor inside > [!warning]
[x] then Space              Checked task · cursor inside  [x] plus the space
| Area | Owner | then Enter  Header row and empty cells    | Area | Owner |

Clipboard
## अगली बैठक                अगली बैठक                     One undo removes
- [ ] ईमेल भेजें              ☐ ईमेल भेजें                     the pasted content
````

The table puts the cursor in the first empty cell below the header. Code,
callouts and tasks put it in the new text area. At narrow widths the existing
table scrolls inside the note. Plain paste uses Shift–Command–V on Mac and
Control–Shift–V on other browsers. Undo restores the selection and replacement
text so a person can continue typing.

During composition, candidate text stays where the input method put it. Enter
can confirm a Hindi candidate, and later intentional typing can trigger a
shortcut. Do not add a popup or toast.

Review before implementation. The first pass considered showing a hint under
each conversion. That would shift the writing column on every task and offer no
help to keyboard users who already know the action. The converted block and
caret position give immediate feedback. Keep syntax guidance in Getting Started.
