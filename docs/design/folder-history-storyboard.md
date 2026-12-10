# Folder note history

Use the History action in the existing note menu on web and macOS. The dialog keeps the recovery surface's system type, 14 px body text, visible focus, and compact controls. Use the existing light canvas (#fff), ink (#25272a), and quiet border (#dfe2e5). A green (#276749) addition and burgundy (#9b3038) removal each carry a text label.

```text
Note history                                         Close
[ Earlier version ▾ ]       [ Compare with Current ▾ ]

Changes to “Release checklist”
− Removed   Send build to the review group Friday
+ Added     Send build to the review group Thursday
            [ Restore earlier block… ]

[Preview version]                         [Restore version…]
```

1. Open History after the editor has saved. The most recent kept version is compared with the current note. Each selector uses dates and revisions. Earlier entries can be loaded in batches. The empty state explains when the first earlier version will appear.
2. Compare any two versions. Show changed blocks in document order with additions and removals labeled. A separate read-only preview renders the earlier version in its original formatting.
3. Restore the earlier whole version or one earlier block. Block restore is offered when comparing with the current note. Say whether it replaces or inserts a block. Confirm within the dialog. Restore leaves a new current revision and keeps the displaced text in history.
4. If the file changes again while History is open, require a fresh comparison before restoring. Keep the standard retry and discard controls for unknown outcomes.

At 320 px, stack the labeled selectors above the changes and wrap restore actions. The controls remain reachable by keyboard. Reuse the existing recovery dialog for focus and Escape.

Review before implementation. The first mockup put a scrolling revision list beside a split diff. Selecting two states and inspecting a narrow comparison would require extra scrolling. The stacked change list and two selectors keep the same reading order at both widths. The interaction uses the shared editor so web and macOS handle conflicts and keyboard focus the same way.

## Public landing page update

Keep the signed-out page's existing system type, canvas, and sidebar. Put the product description where the first account or sign-in action lives. Add a quiet footer on those states with Source code and Contribute links. At narrow widths, the links wrap before reaching the edge. This keeps account setup visible and directs prospective contributors to GitHub from the same page.
