# Ask AI contract (P3.5)

26 November 2026 · Built: answer a question from notes the person selects, with citations. Code: `internal/answers`,
migration `0021_ask_consent.sql`, `meetings.Handler.AskConfig/Chat`, web `src/answers/` (an Ask AI panel in search results).

## Flow

1. **Explicit.** Nothing is sent while searching. In search results, **Ask AI about these notes** opens a panel: the
   top five results are ticked (at most 8), the question starts as the search text, and **Ask** sends the request.
   **Cancel** aborts it; the server stops the provider call when the request ends. The panel then says it was cancelled
   and that a question already sent still counts toward the text budget.
2. **Permission.** Each selected note is checked on the server: an own live note, or a note readable through a live share
   (the shared note, or a live sub-note when the share includes sub-notes). Any other note refuses the whole request
   before anything is sent (404). Trashed notes and revoked shares are refused the same way.
3. **Bounded context.** Notes are cut with the semantic chunker; every selected note contributes its best-matching
   chunk, then the best chunks overall fill the budget: at most **12,000 characters and 24 passages**, numbered S1…, in
   note order. Matching counts question words found as word prefixes (no provider call).
4. **Model and consent.** The summary (chat) model from AI settings answers, with its own permission **"Send the notes you
   tick, and your question … when you use Ask AI"** (off by default, separate from sending transcripts for minutes).
   One text request is reserved against the monthly text budget first. Timeout: 90 seconds (504).
5. **Honest answers.** The model is told to use only the sources, cite `[S#]` after every sentence, and set
   `insufficient` when the sources are not enough. The server keeps only citations of passages it sent, removes others,
   and turns an answer with no valid citation into "not enough evidence" without showing the uncited text. A reply
   that is not the expected JSON is refused (502).

## Response

`POST /api/v1/ask {question, sources: [{noteId, shareId?}]}` → `{answer, insufficient, citations: [{id, noteId, shareId?,
title, chunkIndex, text}], passages: [...], model}`. The UI shows the answer with clickable `S#` markers that open the
cited note, the quoted passages, and "Check the sources; AI answers can be wrong."

## Usage

Usage is tracked per workspace (one person per personal workspace) in `mindmax_ai_usage` as text requests, shown in AI
settings with the budget. There is no per-question log of questions or answers; nothing is stored.

## Tested

`TestAskIntegration` (PostgreSQL, fake model): the answer cites the passage; only selected notes are sent; another
account's note, a note without a share, an unrelated note through a share, a non-included sub-note, a revoked share and
a trashed note are refused before anything is sent; an included sub-note works; consent off sends nothing; cancelling
stops at once; a timeout answers 504. Unit tests: citation validation (invented sources removed, uncited answers refused,
honest "insufficient" kept, fenced JSON, non-JSON refused) and bounded, deterministic passages covering every source.
Web tests: citation markers and the request. **Not done:** a real model, a browser pass of the panel, answer quality.
