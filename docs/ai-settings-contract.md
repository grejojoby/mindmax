# AI provider capability, privacy and budget settings (P3.1)

26 November 2026 · Built on the workspace AI settings that meetings already used (`internal/meetings/settings.go`,
`budget.go`, migration `0019_ai_budgets.sql`; web Settings → AI settings). Applies to every provider request Mindmax makes.

## Capabilities and permissions

| Capability | What leaves the server | Permission (off by default) | Model setting |
|---|---|---|---|
| Audio | Meeting audio slices, for transcripts | "Send audio" | Transcription model |
| Transcript text | A transcript, for minutes | "Send transcript text" | Summary model |
| Ask AI | The ticked notes' passages and the question (P3.5) | "Send the notes you tick … Ask AI" | Summary model |
| Embeddings | Note text (P3.3 indexing) and the query when you choose "Also search by meaning" (P3.4) | "Send note text … embeddings" | Embedding model |

**Text provider (P5.5, 27 November 2026).** Transcript text, Ask AI and agents go either to the router's summary
model (default) or to the **Claude API** (`api.anthropic.com/v1/messages`, version `2026-10-21`, an Anthropic Console
API key, a `claude-…` model ID, default `claude-sonnet-5-5`). The choice is one setting (`textProvider`: `router` or
`anthropic`); transcription and embeddings always stay on the router (or Sarvam for speech). The Claude request sends
no `temperature`, puts system text in `system`, maps tool calls to `tool_use`/`tool_result` blocks and asks for one tool
call at a time. A missing Claude key makes minutes wait with `anthropic_key`. This is API billing, not a Claude
subscription: see [provider eligibility](evaluations/provider-eligibility.md#mindmax-status-27-november-2026).

Each permission covers only its own data. Models must be explicit IDs (no automatic routing). There is **no fallback**:
a refused, failed or over-budget request is never retried on another provider or model.

## Credentials

One router key per workspace, sealed with `MINDMAX_SECRET_KEY` (AES-GCM, bound to the workspace), never returned; the
settings show only whether a key is saved. The Sarvam and Claude keys are sealed separately, each bound to the
workspace and its purpose, so no key opens as another (`sarvamApiKey`/`clearSarvamApiKey`,
`anthropicApiKey`/`clearAnthropicApiKey`; omitted fields keep their saved values). Provider error messages keep the HTTP status only; keys are never logged
(existing tests: no key in failure messages, no redirect with the key).

## Budgets and usage

- Optional monthly budgets per workspace (calendar month, UTC): audio **minutes**, transcript-text **requests**,
  embedding **characters**. Empty means no limit; 0 sends nothing.
- Every request **reserves** its size before it is sent (each transcription attempt, including retries, reserves its
  slice's seconds; each minutes request reserves one request). The reservation is one atomic upsert that refuses to pass
  the budget, so concurrent jobs cannot overspend. A refused reservation sends nothing and fails the job with
  `budget_exceeded` ("This month's audio budget in AI settings is used up. Nothing more was sent; the audio and notes
  are kept."). A transcript is all-or-nothing, so a budget that runs out midway fails that transcription.
- Usage counts what was sent, including requests that then failed. It is shown in AI settings for the current month.
- Costs in money are not tracked: providers price differently and Mindmax does not read their bills.

## Tested

The Mac app's direct FastRouter path (its own key, in the Mac's Keychain) is metered against the same budgets: after
the Mac's confirmation the page reserves the recording's remaining audio seconds and one text request together with
`POST /api/v1/meetings/{id}/reserve`, and the Mac sends nothing unless that succeeds (see the meeting AI contract,
"Native bridge"). The Mac's on-device Apple engines send nothing and are not metered.

Pipeline (fake provider): an exhausted budget sends nothing for transcription or minutes; every retry is reserved; a
budget that runs out between retries stops them. PostgreSQL: atomic reservation at and over the budget, a single
oversized request, no limit, per-workspace and per-month budgets, refused reservations not counted. Web: defaults from
an older server and budget parsing. The settings screen was checked in a browser with a local fake provider on 26 November 2026 ([pass](evaluations/phase3-browser-pass.md)).
