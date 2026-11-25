# Export notes — storyboard (web, inherited by macOS)

25 November 2026 · **Status: built, awaiting review.** Text only, reusing the Settings layout. Server behavior:
[export contract](../export-contract.md).

**Settings → Export notes**, below Import. One button, **Download Markdown zip**, with the line: "Download every note as
Markdown in a zip. Nested notes become folders, files sit beside their note, and links between notes keep working. A
manifest lists each note and file with a checksum. Notes in the trash are not included."

States: offline → button disabled with "Exporting needs a connection."; otherwise the browser's own download starts.
Failures after the download starts show in the browser's download list; `mindmax-export.json` names anything left out.

Not in this slice: choosing notes or a folder, HTML, the native format with history, progress for very large accounts.
