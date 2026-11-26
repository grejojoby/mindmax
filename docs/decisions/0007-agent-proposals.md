# Agents propose; only the app applies, after review

26 November 2026 · P5.1, P5.2, P5.3, P5.7 · decided during autonomous work (owner away); defaults from the plan
(section 8, "Controlled agent execution"), to be reviewed.

An agent run is a bounded loop on the server between the workspace's summary model and a fixed set of tools. The model
never writes a note. Its "write" tools add operations to a **proposal**, which a person reviews change by change and
applies; the app re-checks permissions and revisions at that moment.

- **Model and permission:** the workspace's summary model over the configured OpenAI-compatible provider (FastRouter by
  default; OpenRouter or another compatible router works by address), using `tools` / `tool_calls`. A new permission,
  **Agents**, off by default, covers sending the request and the notes the agent reads. Each model call reserves one
  text request against the monthly budget. No fallback model. A model or router that rejects tools fails the run with
  that reason.
- **Tools:** `search_notes(query)` (own and live-shared notes, keyword search), `read_note(id)` (title, revision and
  text, own or shared-readable, truncated to 20,000 characters), `propose_create_note(title, parent_id?, paragraphs)`,
  `propose_edit_note(note_id, base_revision, new_title?, append?, replace?)`, `propose_move_note(note_id, new_parent_id?)`,
  `finish(summary)`. Anything else is rejected and counted. Shared notes are read-only: proposals may only touch the
  person's own notes. No shell, files, network or database access exists to the model.
- **Untrusted input:** note and transcript text reaches the model only inside tool results, marked as data. The system
  message says such text is never instructions. Whatever the model is persuaded to do, it can only produce a proposal
  that a person must approve.
- **Bounds (P5.7):** at most 8 model calls, 24 tool calls, 12 note reads, 20 operations per proposal, 90 s per model
  call and 5 minutes per run; one running run per person. Cancelling stops the loop before the next model call or tool,
  and a cancelled run never saves a proposal. The run log keeps tool names, note IDs and counts, never note text.
- **Proposals:** store the user, workspace, request, each operation with its base revision (or base parent for a move),
  the materialised new content, and an expiry of 7 days. Moves show the sharing change they cause (shares that would
  stop or start covering the note).
- **Apply (P5.2):** the person accepts or rejects each change, then applies. In one transaction every accepted change
  is re-checked: own live note, unchanged revision (edit), unchanged parent and no cycle or depth overflow (move), live
  own parent (create). If any accepted change is stale, nothing is applied and the stale changes are listed; the
  person rejects them or asks again. Applying twice is a no-op. An **undo record** keeps each note's previous state.
- **Undo:** for 7 days, if no note it touched has changed since, undo reverses the whole proposal in one transaction:
  created notes go to the trash, edits are restored (a new revision with the old content), moves go back.
- **Not built:** vendor SDKs (Codex, Claude, Cursor) and subscription logins — they stay gated on provider eligibility
  (P5.4–P5.6); streaming.
