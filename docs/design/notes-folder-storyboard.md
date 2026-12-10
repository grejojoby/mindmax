# Notes folder setup and saved-file conflicts

9 December 2026 · F3 · [Mockup](notes-folder.html) · [Files contract](../files-contract.md)

1. **Choose a notes folder.** In the existing setup shell, show where Markdown
   files and attachments will live. For a browser connected to a server, label the
   field “Folder on the server” and prefill the host’s recommended path. In the
   Mac app connected to a Mac-hosted loopback server, show the suggested Documents folder and open the native folder
   picker from “Choose folder”. “Use this folder” confirms the location and indexes
   existing Markdown. Focus the heading on entry and show any access error by the
   field without clearing the path.
2. **Open the workspace.** Once the folder is ready, use Mindmax’s existing note
   tree and editor. The ordinary save status follows the durable file write.
3. **Resolve a save conflict.** Reuse the existing side-by-side conflict view. Name
   the versions “Your draft” and “File on disk”. The first action opens the disk
   version. “Keep my draft as a separate note” preserves the editor version in the
   workspace. Show the location of the recovery draft when it is available. Use the
   existing download control for the draft.

Review the setup and conflict states at desktop and 320 px widths. The form and
actions stack on narrow screens, long paths wrap, and disk and draft versions
retain explicit labels independent of color. The Mac web view uses the same
conflict screen. F9 bundles and launches the on-device server.

## Outside changes (F4)

The clean editor keeps its note open and announces “Updated from disk.” The sidebar
shows the new title or location when a file moves. An editor with unsaved changes
uses the same side-by-side comparison with “Your draft” and “File on disk”. The
recovery path appears only if the server wrote a draft there. A deleted file closes
a clean view. If the editor has a draft, it stays visible with “Copy into a new
note” and the existing download action. A sync conflict copy has a short note below
its title. Unresolved Git merge markers appear in read-only Markdown source.
