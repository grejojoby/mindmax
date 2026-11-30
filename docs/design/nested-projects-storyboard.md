# Nested projects storyboard

30 November 2026 · Rules approved by the owner ("go ahead with nested projects using your suggested rules");
screens follow the compact sidebar, Home and project page already built. Web, inherited by the macOS app.

## Rules

1. **Sharing a parent includes its sub-projects.** A read-only project grant covers notes in the project and in
   every project under it. Move previews (who gains or loses access) count grants on the target and its parents.
2. **Search in a project includes its sub-projects** (keyword, meaning search and Ask AI scope).
3. **Archiving a parent archives the branch**; restoring a parent restores the branch.
4. **Deleting a parent needs a choice for its sub-projects first**: *Move them up a level* (they join the parent's
   parent, or the top level) or *Delete them too* (each with the same keep-notes / trash-notes choice as the
   parent). Without a choice the server refuses with `has_subprojects`.

A note still belongs to exactly one project. A project's note count, its section's own notes and its page's note
cards are its own notes; sub-projects appear as their own sections and cards. Depth is limited to 6 levels; a
project cannot move under itself or its own descendants.

## Frames

1. **Sidebar.** Sub-project sections sit inside their parent's section, indented one step. A project's ⋯ menu adds
   *New sub-project…*, *Move into…* (choose a parent) and *Move to top level*. Dragging a project heading onto
   another places it just before that project, as its sibling (same parent).
2. **Settings → Projects.** Rows are indented under their parent; *New project* has an optional *Inside* choice.
   Delete on a parent shows the sub-project choice before the notes choice.
3. **Home.** Project cards show top-level projects, with "N notes · M sub-projects".
4. **Project page.** A path line (*Parent / Child*) above the title; a *Sub-projects* row of cards above Open
   tasks; New note and New meeting start in this project; *Search in project* includes sub-projects.

## Not in this slice

Offline creation of sub-projects (offline creates top-level projects, as now), and project archives (export and
import) keep one project per archive: a sub-project is exported on its own. Both are recorded in the contract.
