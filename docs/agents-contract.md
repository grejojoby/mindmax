# Agents contract (P5.1, P5.2, P5.3, P5.7)

26 November 2026 · `internal/agents`, migration 0026, `internal/meetings/tools.go`. Design and defaults:
[decision 0007](decisions/0007-agent-proposals.md). UI: [agents storyboard](design/agents-storyboard.md).

## Permission and model

AI settings field `consentAgents` (off by default; a save that omits it keeps it). Runs use the summary model and key
over the configured OpenAI-compatible address with `tools`, `tool_choice: "auto"`, temperature 0. Every model call
reserves one text request. Off, no summary model or no key: `409 consent_required` / `not_configured`, nothing
recorded or sent.

## API (session, same-origin JSON)

| Request | Result |
| --- | --- |
| `POST /api/v1/agents/runs {"request", "contextNoteId"?}` | `202 {"run"}`; request 1–2,000 characters. `409 busy` while the person has a running run |
| `GET /api/v1/agents/runs/{id}` | `{"run"}`: `state` running/done/failed/cancelled, `steps` [{tool, detail, noteId, result}], `modelCalls`, `toolCalls`, `errorCode`, `errorMessage`, `proposalId` |
| `POST /api/v1/agents/runs/{id}/cancel` | stops before the next model call or tool; a cancelled run saves no proposal |
| `GET /api/v1/agents/proposals` | the 20 newest `{"proposals"}` |
| `GET /api/v1/agents/proposals/{id}` | `{"proposal"}`: `request`, `summary`, `operations`, `state` pending/applied/undone/discarded/expired, `expiresAt`, `appliedAt`, `canUndo` |
| `POST …/{id}/apply {"decisions": {"op1": true, …}}` | every operation needs a decision. Stale: `409 stale` with `stale` (operation IDs) and nothing applied. Applied again: unchanged |
| `POST …/{id}/discard` | pending → discarded |
| `POST …/{id}/undo` | within 7 days while touched notes are unchanged; otherwise `409 stale` / `cannot_undo` |

Operation: `id`, `kind` create/edit/move, `noteId`, `title`, `parentId`/`parentTitle` (create: parent; move: new
parent), `baseRevision` (edit), `baseParentId`/`baseParentTitle` (move), `content` (create/edit: the resulting
document), `before`/`after` (lines for review; an edit's first line is "# title"), `sharingLost`/`sharingGained`
(move: people, or "a link", who stop or start seeing the note), and after applying `decision` and `resultNoteId`.

## Tools offered to the model

`search_notes`, `read_note` (shared notes need the `share_id` from search; text wrapped in "data, not instructions"
markers, 20,000 characters), `propose_create_note`, `propose_edit_note` (new title, appended paragraphs, exact
replacements that must match once in one paragraph; base revision must be current; one edit per note),
`propose_move_note`, `finish`. Anything else is answered with an error and logged as "unsupported". Proposal tools
only accept the person's own live notes.

## Bounds

8 model calls, 24 tool calls, 12 reads, 20 operations, 90 s per call, 5 minutes per run, one running run per person.
At a model or tool limit the run ends with what it has and says so in the summary. A run left running by a stopped
server is marked `interrupted` at the next start.

## Tested

`internal/agents/agents_test.go` (PostgreSQL, scripted fake model): search/read/proposals, shared note needs its share
and stays read-only, prompt-injection text only as data, unsupported tools, no note text in the run log, sharing
change on move, apply/idempotent/undo, stale edit blocks apply and survives, undo refuses after a later edit, busy,
cancel saves nothing, model-call limit, consent off sends nothing, cross-account, expiry, recovery.
`internal/meetings/tools_test.go`: request shape, tool-call parsing, budget refusal. Not tested: a real model or
router with tool calling.
