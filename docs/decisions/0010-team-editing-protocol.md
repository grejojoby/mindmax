# 0010 — Team editing: edit shares first, then ProseMirror step authority

27 November 2026 · **Status: proposed by Claude, awaiting the owner's review.** Backlog: L3 ("Team editing and richer
permissions, with the chosen collaboration protocol and migration plan").

## Context

Notes are saved whole, with an expected revision and an idempotent mutation receipt; a stale save gets `409` with the
server copy and the editor keeps both versions (notes and offline contracts). Sharing is read-only (P2.4, P7.4). The
web editor is TipTap (ProseMirror); the Mac app hosts the same editor (decision 0009). Offline editing with a
single-writer outbox is a core promise.

## Decision

L3 is built in two stages.

**Stage 1 — edit shares (built 27 November 2026).** A person share may allow editing. The recipient edits the shared
notes in place, online only, through the same revision-checked, idempotent save as the owner; the note stays the
owner's (owner, project, history, trash). A save that crosses someone else's keeps both versions exactly as today.
Links and project grants stay read-only. No new dependency, no change to stored documents.

**Stage 2 — simultaneous editing with a central step authority.** When two people need to type in the same note at
once, use ProseMirror's collaboration model: each client sends its steps with the version it was based on; the server
accepts them only on the current version, appends them to a per-note step log and broadcasts them; a client whose
steps were rejected rebases them over the confirmed ones and tries again. The server applies the steps to its own copy
(a Go implementation of the ProseMirror step types used by Mindmax's schema), so search, exports, history, sync feed
and validation keep working on the real document. A client that is too far behind the bounded step log (for example
after a long offline period) falls back to today's whole-note save and `409` recovery, so offline work is never lost.

## Why not the alternatives

- **Yjs (CRDT).** Strong for long offline divergence, but the shared state is binary CRDT data: the Go server cannot
  read or validate it without a Yjs implementation in Go (none is mature) or a JavaScript runtime on the server, and
  the stored document would need a second representation next to the JSON that search, exports and history use. It
  also adds `yjs`, `y-prosemirror` and a provider to the client.
- **Last write wins.** Loses work silently; against the project's rule to never overwrite unsent work.
- **Whole-note saves only (stage 1 forever).** Fine for taking turns; poor when two people type in the same note at
  the same time, which is what "team editing" means.

## Stage 2 gates (before building it)

1. A prototype of server-side step application in Go for the step types the schema uses (replace, replace-around,
   add/remove mark, node marks, attributes), checked against ProseMirror's own results on recorded editing sessions,
   including Hindi text.
2. A transport choice for pushing steps (Server-Sent Events plus `POST`, or WebSockets) behind the existing session,
   Origin and CSRF checks.
3. Step-log retention and the fallback point, measured with the soak tool.
4. Adding `prosemirror-collab` (MIT, by the ProseMirror author, a few hundred lines) to the web client.

## Migration plan

Stage 1 adds `can_edit` to person shares and `edited_by` to notes (migration 0031); existing shares stay read-only.
Stage 2 adds a step-log table keyed by note and version; notes keep their JSON content and revision, so no existing
data changes and stage 2 can be switched off by refusing step requests (clients fall back to whole-note saves).
