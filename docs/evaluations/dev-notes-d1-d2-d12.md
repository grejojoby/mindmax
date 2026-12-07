# Developer notes (D1, D2, D12): build record, 7 December 2026

Bundle size (`npm --prefix web run build`, before and after D1; bytes from the build output, minified, gzip in brackets):

| Chunk | Before | After |
| --- | --- | --- |
| meetings JS (holds the editor libraries shared with Notes) | 488.69 kB (154.34) | 568.63 kB (181.39) |
| Notes JS | 270.78 kB (83.38) | 269.25 kB (82.80) |
| index JS | 272.51 kB (84.83) | 272.51 kB (84.83) |
| Notes CSS | 38.78 kB (6.95) | 43.04 kB (7.73) |

Net JS: about +78 kB raw, +26 kB gzip (lowlight plus 11 grammars, D12 and D2 code included). Highlighting is skipped for blocks over 30,000 characters (threshold not yet measured against typing latency). Owed: browser, keyboard, screen-reader, contrast, 320 px, offline and Mac web view passes.
