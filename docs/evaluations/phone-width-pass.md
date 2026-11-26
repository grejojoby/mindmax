# Phone-width pass (320 px), 26 November 2026

Part of P6.4. A throwaway server driven in the desktop app's browser pane at a 320 × 700 viewport, dark theme, with
English and Devanagari notes and the local fake model. Not a screen-reader or keyboard audit and not a browser
matrix; those remain open.

| Screen | Result |
| --- | --- |
| Empty workspace | Fits. **New note** and **Import notes** touched each other; spaced 8 px apart (fixed) |
| Notes drawer (☰) | Fits; New note / New meeting full width; Devanagari titles render |
| Note with a meeting block (New meeting) | Fits; the note action row wraps to three lines but stays usable; the block's text wraps without overflow |
| Agent area, run and review | Fits; steps, before/after diff, Accept/Reject and the action buttons wrap without horizontal scrolling |

Earlier passes (desktop width) covered AI settings, search, Ask AI, retention controls and the transcript editor,
whose rows stack under 560 px by design.

Open: keyboard-only walkthrough, screen reader (VoiceOver), 200 % zoom, Safari and Firefox, automated accessibility
checks, the eight-hour soak and the load report.
