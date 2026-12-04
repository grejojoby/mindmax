# Meeting AI contract (FastRouter)

23 November 2026 · Shared by the web server and the native apps. Change this first,
then both clients. Facts about FastRouter come from its public docs read on this
date; items marked **unverified** have not been run against a real account.

> **Budgets (P3.1):** every provider request first reserves usage against the workspace's monthly budget; see the [AI settings contract](ai-settings-contract.md). Over budget, nothing is sent (`budget_exceeded`).

## Provider

- Base URL default `https://api.fastrouter.ai/api/v1`, configurable. `Authorization: Bearer <key>`.
- Models are pinned by explicit ID. Never `fastrouter/auto`. Transcription default
  `openai/gpt-transcribe` (since 26 November 2026; previously `openai/gpt-4o-transcribe`). OpenAI shuts down
  `whisper-1`, `gpt-4o-transcribe`, `gpt-4o-mini-transcribe` and `gpt-4o-transcribe-diarize` on **26 February 2027**
  (deprecations notice of 26 August 2026); settings on both clients warn when one of them is configured and offer
  `openai/gpt-transcribe`. Whether FastRouter serves `gpt-transcribe` is **unverified**. The summary model is a required setting (docs example
  `openai/gpt-5.1`; check `GET /models`, availability changes).
- Provider routing and retention per account are **unverified**; show that in settings.

## Consent defaults (both off)

- **Send audio to provider**: required for transcription. **Send transcript text to
  provider**: required for minutes. They are independent; text permission does not
  imply audio. With either off the app keeps recording and shows what is waiting.
- Before a first send, show provider host, model, what is sent (audio / transcript) and its size.
- The key is never logged, shown after saving, or placed in a URL. Native: Keychain.
  Web: stored server-side, encrypted, per workspace; the browser never receives it.

## Transcription request

`POST {base}/audio/transcriptions`, `multipart/form-data`:

| Field | Value |
| --- | --- |
| `model` | `openai/gpt-4o-transcribe` |
| `file` | AAC `.m4a`, mono, about 32 kbps, one slice (gateway cap 64 MiB; keep slices far smaller) |
| `response_format` | `json` for the `gpt-4o-*` models; **not sent** for `gpt-transcribe` (its default response is JSON) |
| `language` | **omitted when "Auto"**; otherwise an ISO-639-1 code (`en`, `hi`). For `gpt-transcribe` the field is `languages[]` (a list; never both) |

Response `{"text": "..."}`. This model returns **no timestamps and no speaker labels**.

**Auto language detection** is the provider's own, one decision per request. Mixed
Hindi/English within one slice is **unmeasured**; do not claim code-switching quality.

### Slicing

- Slice target 180 s; cut at the quietest ~50 ms window within the last 8 s before the
  target, so words are less likely to be cut. Slices are uploaded in order, one at a time.
- A failed slice is retried up to 2 times, then the whole transcription fails and keeps
  the audio. Partial transcripts are not saved.

### Timing (approximate, and marked as such)

Because no timestamps come back, each slice's text is split into sentences and each
sentence gets a start/end **estimated** by character position inside the slice's known
time range. The transcript carries `timing: "estimated"`. UI must not present these
times as exact, and citations point at sentence segments, accurate only to the slice.

Segment IDs are `s0001…` in order. `language` is unset unless the provider reports it.

## Minutes request

`POST {base}/chat/completions` with `model`, `temperature: 0`, and two messages
(`system` instructions, `user` transcript). No `response_format`; parse tolerantly.

System message (adapt only the output language):

> You write meeting minutes from a transcript. Write all output text in {language}, keeping names, numbers and negations exact. Only state what the transcript says. Never invent an owner or deadline: leave them null unless a speaker names them. Every item must cite the transcript segment ids it relies on, such as s0003. A proposal that was not accepted is kind "proposal", an agreed outcome is "decision", and anything unresolved is "open". Reply with one JSON object and nothing else.

User message: the schema below followed by `Transcript:` and one `[sNNNN] text` line per segment.

```json
{"summary":[{"text":"","evidence":["s0001"]}],
 "actionItems":[{"task":"","owner":null,"deadline":null,"evidence":["s0001"]}],
 "conclusions":[{"kind":"decision|proposal|open","text":"","evidence":["s0001"]}]}
```

Parse: take the text from the first `{` to the last `}`; decode; anything else is a
bad-output failure (transcript unchanged, retry offered). Then **validate**: every
summary point, action item and conclusion needs at least one evidence ID, and every ID
must exist in the transcript. A conclusion `kind` other than `decision`, `proposal` or `open` is also rejected (web server, 23 Nov 2026). Output failing validation is rejected, never stored.
Transcripts up to 100,000 characters go in one request. **Longer ones (P4.5, web server, 26 November 2026)** are cut
at line boundaries into windows of up to 60,000 characters; each window gets the request above, validated against its
own lines; then one merge request sends the windows' minutes as JSON (`Parts:` after the schema) with: "You merge
meeting minutes that were written separately for consecutive parts of one meeting, given in order. … Combine items
that say the same thing into one item that keeps all of their evidence ids. When a later part changes, reverses or
decides something that an earlier part proposed or decided, keep only the later outcome and say what changed. Keep
anything still unresolved as kind "open". Do not add facts, owners or deadlines that are not in the parts. Use only
evidence ids that appear in the parts. …" The merged minutes may cite **only lines the windows cited**; anything else
is rejected. Each request reserves one text request and extends the job lease. Over about 500,000 characters is
rejected. Output languages: English (default), Hindi, Hinglish.

## Stored provenance

Store with each transcript/minutes: provider label (`fastrouter:<model>`), locale or
`auto`, `timing`, creation time. Never store the key or full request headers.

## Known limits (both clients)

No speaker labels, no word timestamps, no streaming, no live captions, no partial
results, no verified retention/privacy guarantee. (Long meetings: windowed minutes on the server since 26 Nov 2026, and in the Mac app since 27 Nov 2026 through `MindmaxCore.WindowedMinutes`, with 6,000-character windows for Apple's on-device model and merges done in halves when the parts do not fit.)
Quality is unmeasured; measure with consented audio and bilingual review before any claim.

## Web server notes (23 November 2026)

The web server follows this contract as written, with these server-specific details:
slices are encoded to AAC `.m4a` with `ffmpeg` (`-b:a 32k`, mono, 16 kHz source); audio
containers are identified from file content, never trusted by name; the base URL must be
https (http only for localhost) and redirects are not followed; the key is AES-256-GCM
encrypted with `MINDMAX_SECRET_KEY`; permissions are re-read when a job runs, so turning one
off after queueing stops the send. Recordings are limited to 2 hours and 512 MiB.

---

## Meetings live inside notes (decided 23 November 2026)

**Supersedes any separate Meetings area, list or tab on web and macOS.** There is no
Meetings section. A meeting is recorded from a note, and its minutes are ordinary notes.

### In the editor

- Slash command **`/meeting`** inserts a `meetingBlock` node (attrs `{ meetingId: uuid | null }`).
  The block holds the controls and status: Record, Upload audio, then timer/pause/stop,
  then Uploading, Queued, Preparing transcript, Writing minutes, Ready, Failed (retry,
  audio kept). When ready it shows a link to the minutes note. The privacy line and the
  consent rules above apply unchanged.
- Workspace AI settings (provider, key, models, language, the two consent switches) move to
  the ordinary settings screen. Not a meetings page.

### Minutes are a child note

When a meeting finishes, a **child note of the note containing the block** is created, titled
`<meeting title> — minutes` (meeting title defaults to `Meeting <local date time>`). Body, in order:

1. Heading 1 = the title; a paragraph with date, duration, provider label, spoken language
   (`auto` or code), output language, and, if `timing` is `estimated`, "Times are estimated".
2. Heading 2 **Summary**, table `# | Point | Source`.
3. Heading 2 **Action items**, a to-do list (task items, unchecked), so they appear in the Tasks view. A clean owner becomes the item's `owner`; a deadline written `YYYY-MM-DD` becomes its `due` (a note with either is schema version 3). A deadline that is not a date ("next Friday") or an owner that does not fit stays in the text as `(deadline next Friday; source ~00:12)`, never guessed. The cited source times are appended to the text the same way. Empty owner/deadline stay empty.
4. Heading 2 **Conclusions**, table `Type | Conclusion | Source` (`Decision`, `Proposal`, `Open`).
5. Heading 2 **Transcript**, table `Time | Text`, one row per segment.

`Source` cells list the cited segment times as `mm:ss` (`h:mm:ss` over an hour), prefixed
`~` when timing is estimated. The machine-readable evidence (segment IDs) stays on the
meeting record; the note carries only the readable form. Empty sections say "None found."
instead of an empty table. The note is a normal note: editable, searchable, movable, exportable.

**Regeneration** (new output language or retry) rewrites the minutes note only if it is still unedited:
its revision is unchanged since generation, or the only changes are task-item state (`checked`, `owner`, `due`).
The server stores a fingerprint (sha256 of the title and content with block ids and that task state normalised
away; migration 0038, `minutes_note_fingerprint`) each time it writes the note and compares it with the note's
current content. In the second case the replace is checked against the note's current revision in the same
transaction, and the person's state is carried onto matching items of the new content: same normalised text, or
else the same cited transcript lines when exactly one item on each side cites them. The person's owner and due win
over generated ones; an item that is gone from the new minutes loses its state. If the user edited anything else,
create a sibling note `<title> — minutes (regenerated <local time>)` instead. Never overwrite user edits. A meeting
without a fingerprint (written before migration 0038) uses the revision rule only.

### Table schema (new, additive)

Server validator, web editor and every exporter gain: `table` → `tableRow`+ → (`tableHeader` | `tableCell`)+,
each cell containing one or more `paragraph`s (text, hardBreak and the existing marks only; no nested
tables, lists or headings in cells). Cell attrs `colspan`, `rowspan` integers 1..8, `colwidth` null
or array of positive ints. Limits: 8 columns, 5000 rows per table, 20 tables per note. Markdown export:
GFM pipe table (a header row is required; the first row is promoted if none). Plain-text export:
tab-separated cells, one row per line. `meetingBlock` exports as a line `Meeting: <title>`; Markdown
adds a link to the minutes note when known. Clients that cannot render a node must **preserve it
unchanged** and show a labelled placeholder; never drop content. Check the notes contract for a
schema/version field and keep old cached web shells from corrupting notes that contain new nodes.

### Native bridge (macOS only; web feature-detects, never requires it)

The macOS app hosts the web app, so the web `meetingBlock` talks to native capabilities through
a `WKScriptMessageHandlerWithReply` named `mindmaxNative`. Native accepts messages only from the
main frame at the configured server origin. Detect with `window.webkit?.messageHandlers?.mindmaxNative`.

Requests (JS → native, each `{ cmd, ...args }`, replies are JSON or `{ error }`):

| cmd | args | reply |
| --- | --- | --- |
| `capabilities` | none | `{ recorder: true, onDevice: { transcription: bool, minutes: bool }, fastRouterOnDevice: bool }` |
| `record.status` | none | `{ state: "idle"\|"recording"\|"paused", meetingId, seconds }`; call on page load to resume the UI after a reload |
| `record.start` | `{ meetingId, title }` | `{ ok: true }` (or `{ error: "permission-denied" }`) |
| `record.pause` / `record.resume` | none | `{ ok: true }` |
| `record.stop` | none | `{ durationSeconds, chunks }` |
| `process.prepare` | `{ meetingId, engine? }` (FastRouter, or `engine: "sarvam"`) | `{ audioSeconds, textRequests }` after the native consent check and the user's confirmation, or `{ error }` |
| `process` | `{ meetingId, engine: "apple" \| "fastrouter" \| "sarvam", spokenLocale, outputLanguage }` | `{ transcript, minutes }` shaped as below, or `{ error }` |
| `local.audio` | `{ meetingId }` | `{ exists, bytes, keepAudio, audioDeleted }` for a meeting recorded on this Mac (P4.8 parity) |
| `local.keep` | `{ meetingId, keep }` | the same; a kept meeting's audio never expires on the Mac |
| `local.deleteAudio` | `{ meetingId }` | the same; deletes the Mac's audio, keeps its transcript and minutes |
| `local.delete` | `{ meetingId }` | `{ deleted: true }`; removes everything the Mac holds for the meeting (the page calls it after deleting the meeting on the server) |
| `local.retention` | `{ days: number \| null }` | `{ expired }`; the workspace's retention from AI settings. The Mac stores it and deletes local audio whose transcript is older, at launch and hourly, sparing kept meetings |

`meetingId` must be a canonical UUID (native rejects anything else with `bad-meeting-id`; it becomes a folder name). Error codes: `permission-denied`, `already-recording`, `not-recording`, `bad-meeting-id`, `bad-request`, `unknown-command`, `no-audio`, `busy`, `consent-off` (FastRouter selected but a native consent switch is off), `cancelled` (user declined a native confirmation), `no-result`, `not-prepared` (FastRouter `process` for a meeting that `process.prepare` did not just confirm), or a plain message. **Sarvam on the Mac (P4.3 parity, 27 November 2026):** `capabilities.sarvam` is true when the Mac app has a Sarvam key. `process.prepare` with `engine: "sarvam"` checks the app's own Sarvam audio consent (off by default), asks the user, and reports the audio seconds and `textRequests` 1 only when the minutes go to FastRouter (0 when Apple's on-device model writes them); the page reserves only a non-zero usage. `process` then runs one Sarvam batch job for the whole recording (encoded on the Mac as AAC .m4a), and the transcript carries `speaker` labels ("Speaker 1"…). **FastRouter budgets:** the page calls `process.prepare`, which checks consent, asks the user and reports the audio seconds still to transcribe (0 when a FastRouter transcript exists) and one text request; the page reserves that on the server with `POST /api/v1/meetings/{id}/reserve` (both capabilities together or neither; `409 budget_exceeded` sends nothing), and only then calls `process`. One reservation covers the whole recording; the Mac's own retries of a slice are not reserved again. An older Mac app without `process.prepare` cannot use FastRouter from the page. `process` shows the Apple speech-model download confirmation itself and reuses an existing local transcript from the same engine, so a retry does not re-transcribe. `capabilities.onDevice.minutes` is false when Apple Intelligence is unavailable on that Mac (it was on the development Mac); the page must then offer only engines that work.

Events (native → JS): `window` event `mindmax-native` with `detail` of `{ type: "elapsed", seconds }`,
`{ type: "state", state: "recording"|"paused"|"stopped" }`, `{ type: "progress", stage: "transcribing"|"minutes", fraction? }`.

Native records locally (audio stays on the Mac) and processes on the device (Apple) or directly with
FastRouter using the Keychain key and the native per-send confirmation. The page then delivers the
result to the server. Uploading native audio for server-side processing is **not** in this phase
(flagged in parity); the web recorder is the route for that.

### Delivering results to the server

`POST /api/v1/meetings/{id}/results` (session + same-origin guard like the other meetings routes)

```json
{ "transcript": { "provider": "apple-speechtranscriber-ondevice", "locale": "en-IN", "timing": "exact",
                  "segments": [{ "id": "s0001", "start": 0.0, "end": 3.2, "text": "...", "language": null }] },
  "minutes": { "provider": "...", "outputLanguage": "English",
               "summary": [{ "text": "", "evidence": ["s0001"] }],
               "actionItems": [{ "task": "", "owner": null, "deadline": null, "evidence": ["s0001"] }],
               "conclusions": [{ "kind": "decision", "text": "", "evidence": ["s0001"] }] } }
```

The server re-validates everything (segment IDs unique `sNNNN`, times finite and ordered, evidence
present and existing, sizes bounded, provider matches `^(apple-[a-z0-9.-]+|fastrouter:[A-Za-z0-9._/:-]+)$`),
is idempotent per meeting id, creates the minutes note in one transaction with the meeting's
`ready` status, and stores provider provenance. The server does not hold the audio in this mode.
The audio-egress consent switch is irrelevant when nothing is uploaded; the text-egress switch is the
client's own concern here (the native app asks before it sends text to FastRouter).

### Web server details for the in-note flow (23 November 2026)

Clarifications the web implementation had to fix; none changes what the native app sends.

- `POST /api/v1/meetings` takes `{id, title, source: recording|upload|native, noteId, timezone}`. `noteId` is a
  saved note of the caller (the one holding the block), `timezone` an IANA name used for the "local" times
  in the minutes note. An empty title becomes `Meeting <yyyy-mm-dd hh:mm>` in that zone.
- `GET /api/v1/meetings?limit=N` (UI refresh 3, 27 November 2026) lists the caller's own latest meetings for Home:
  `{meetings: [meeting…]}`, newest `createdAt` first, `limit` 1–20 (default 3, otherwise `400 invalid_limit`).
  Meetings whose host note is in Trash are left out. Each entry is the same object `GET /api/v1/meetings/{id}` returns.
- Native meetings (`source: native`) are the only ones that accept `/results`; other sources answer 409. The meeting
  record keeps `transcript`, `minutes` and the note links; no audio is stored.
- `/results` is idempotent for an identical payload (200, nothing changes). A different payload replaces the results
  and refreshes the minutes note under the regeneration rule. `minutes` may be omitted (transcript only); `outputLanguage`
  must be `English`, `Hindi` or `Hinglish`. Limits: 20,000 segments, 5,000 characters each, 500,000 in total, 500 minutes items.
- The minutes note is written when the transcript exists (without the Summary, Action items and Conclusions sections,
  with "Minutes have not been written yet.") and rewritten when minutes arrive, by the same regeneration rule.
- Cell paragraphs carry IDs like all paragraphs. Notes are limited to 4 MiB and 200,000 nodes (raised from 1 MiB and
  5,000) so a long transcript table fits; native clients that write notes must use the same limits.
- A note holding a table or meeting block has `schemaVersion: 2`; clients must state the version their content requires.
- If the containing note is gone when minutes arrive, the minutes note is created at the top level.


## Audio retention and deleting a meeting (P4.8, 26 November 2026)

- **Retention** (AI settings, per workspace): source audio is kept for `audioRetentionDays` after a transcript is made:
  default **30**; `0` deletes it once the transcript is ready; `null` keeps it until deleted (0–3,650). A settings save
  that omits the field keeps the current value. Existing transcribed meetings started their clock at migration 0023.
- A meeting can **keep its audio** (`PUT /meetings/{id}/keep-audio {"keepAudio":bool}`) or **delete it now**
  (`POST /meetings/{id}/delete-audio`). Deleting audio removes the chunk files and rows, sets `audioDeletedAt` and
  `audioBytes` to 0, and keeps the transcript, minutes and segment IDs; a meeting without audio cannot be transcribed
  again (`409 audio_deleted`). The view adds `keepAudio`, `audioDeletedAt`, `audioExpiresAt` and status `audio_deleted`
  (audio deleted before any transcript).
- **Expiry** runs at start and hourly. It never deletes audio while a job is queued or running, or when the latest
  transcription failed (the audio may be needed to retry). Mac (`native`) meetings have no server audio and are skipped.
- **Delete meeting**: `DELETE /meetings/{id}?minutes=trash|keep` removes the meeting row, its jobs, transcript, minutes
  and audio; refused (`409 busy`) while a job is running. With `trash`, the latest minutes note moves to the Trash (it
  can be restored there; earlier "(regenerated …)" sibling notes are not tracked and stay). The block in the note is
  removed by the person ("Remove from note").
- Rows change in one transaction before files are removed; chunk files without a row and older than an hour are
  removed by the hourly sweep (an upload writes its file just before its row).

## Speech provider: Sarvam, with speakers (P4.3, 26 November 2026)

AI settings choose who transcribes server audio: `speechProvider` = `fastrouter` (default; text only, estimated
times) or `sarvam` (speaker turns with times). Minutes always use the FastRouter summary model. The OpenAI
speaker model (`gpt-4o-transcribe-diarize`) is **not** used: it shuts down on 26 February 2027 and OpenAI documents
no successor with speaker labels (decided with the owner 26 November 2026).

- **Key:** a separate write-only Sarvam key (`sarvamApiKey`, `clearSarvamApiKey`), sealed with
  `MINDMAX_SECRET_KEY` and bound to the workspace and purpose, so it cannot be opened as the FastRouter key. It goes
  only in the `api-subscription-key` header of calls to `https://api.sarvam.ai`, never to storage URLs.
- **Settings:** `sarvamModel` (default `saaras:v4`), `sarvamMode` (`transcribe` original script · `codemix` ·
  `translit` Roman script · `verbatim`). The transcript language setting maps to `language_code` `<xx>-IN`; Auto
  sends `unknown` (**unverified** for saaras:v4 batch). A settings save that omits these fields keeps them.
  Missing key: waiting reason `sarvam_key`. The audio permission applies to whichever speech provider is chosen.
- **Job (Batch API, docs read 26 November 2026; unverified against a real account):** the whole recording is
  encoded once to AAC `.m4a` (mono, 32 kbps) on disk. `POST /speech-to-text/job/v1` with
  `{"job_parameters":{"model","mode","language_code","with_diarization":true}}` → `job_id`;
  `POST …/upload-files {"job_id","files":["meeting.m4a"]}` → presigned `file_url`; `PUT` the file there with
  `x-ms-blob-type: BlockBlob` and `Content-Type: audio/mp4`; `POST …/{job_id}/start`; `GET …/{job_id}/status` every
  5 s (extending the job lease) until `Completed`/`PartiallyCompleted` (or `Failed`); `POST …/download-files` for the
  first output file; `GET` it. Storage URLs must be https (http only on loopback), carry no credentials, and are
  never redirected. A job is bounded to 3 hours.
- **Budget:** the recording's seconds are reserved once, before the upload (one job is one request).
- **Result:** `diarized_transcript.entries[]` (`transcript`, `start_time_seconds`, `end_time_seconds`,
  `speaker_id`) become segments `s0001…` with `speaker` "Speaker 1", "Speaker 2"… in order of first appearance; times
  are clamped to the recording and kept in order. Without entries, `timestamps.chunks` (or `words`) with their times
  are used, then the plain `transcript`. Provenance `sarvam:<model>:<mode>`, `timing: "exact"` (provider times,
  shown without `~`), locale from `language_code`.
- **Segments** may now carry an optional `speaker` (≤ 40 characters; also accepted in Mac results). The minutes
  prompt prefixes lines with the speaker and adds: "Lines may start with an anonymous speaker label such as
  "Speaker 1"; never use such a label as an owner's name." The minutes note's Transcript table gains a Speaker column.
- Errors never show Sarvam's response text: a rejected key, rate limiting, a failed job and unreadable output each
  have their own message, and the audio is kept.

## Correcting a transcript (P4.4, 26 November 2026)

- `PUT /meetings/{id}/transcript` with `{"expectedRevision": n, "segments": [{"id","text","speaker"}, …]}` replaces
  every line's text (1–5,000 characters) and speaker label (≤ 40 characters, spaces collapsed; empty for none). The
  lines must be exactly the transcript's segment IDs in order. Renaming, merging and splitting speakers are label
  changes. IDs, times, languages and provenance never change, so evidence links stay valid. An unchanged request
  creates no revision. `{"expectedRevision": n, "restoreOriginal": true}` restores the provider's original.
- `transcriptRevision` starts at 0 for every new transcript; each correction or restore adds 1. A different
  expected revision is `409 conflict`; a running job is `409 busy`. The original is kept from the first correction
  (`transcriptEdited`), and the transcript carries `editedAt`.
- Minutes record the transcript revision they were written from; `minutesStale` is true once the transcript has
  changed since. The block then says so and allows regenerating in the same language; regenerating also rewrites
  the minutes note (unless it was edited, as before). Not built: audio seek from a line (no playback exists).

## Action items and conclusions, second version (P4.6/P4.7, 26 November 2026)

Supersedes the system message and schema above (both clients; additive, so older minutes stay valid).

- System message: as before, plus, when the meeting date is known, " The meeting took place on {Weekday D Month YYYY,
  time zone Zone}; use it to resolve relative dates." Then: "Never invent an owner or deadline. Action items are only
  commitments someone accepted; a request, suggestion or hypothetical is not one unless someone agreed to it. The
  owner is the person who committed, who may not be the speaker; leave owner null unless the transcript makes it
  clear. Give deadline as YYYY-MM-DD only when the transcript fixes the date unambiguously; otherwise give the words
  used, such as "next Friday", or null. Set review to a short reason whenever the owner, the deadline or the
  commitment itself is uncertain; otherwise null. Conclusions: an agreed outcome is kind "decision"; an agreement
  that depends on something is "conditional", with the dependency in condition; an option that was explicitly turned
  down is "rejected"; a proposal that was neither accepted nor rejected is "proposal"; anything unresolved is "open".
  When a later outcome changes or reverses an earlier one, give only the later outcome, describe the earlier one in
  replaces, and cite both. If the meeting reached no decision, add an "open" conclusion that says so." The exact text
  lives in `internal/meetings/contract.go` (`minutesSystem`) and `MinutesParsing.system` (Mac); they must match.
- Schema: action items add `review`; conclusions add `condition` and `replaces`; kinds are `decision`,
  `conditional`, `rejected`, `proposal`, `open`. Validation: a `conditional` needs a condition; each optional text is
  at most 500 characters (empty becomes null). The merge for long meetings keeps these fields.
- Minutes note: action items add "needs review: …"; the Conclusions table labels Decision, Conditional, Rejected,
  Proposal (not accepted), Open, and adds "— on condition: …" and "(replaces: …)".
- Regression cases: `internal/meetings/testdata/minutes_regression.json` (eight synthetic English, Hindi and
  Hinglish cases: suggestion vs commitment, negation, relative deadline, another person's task, reversal,
  conditional, Hinglish owner, Hindi rejection). `TestMinutesRegressionLive` runs them against a real model when
  `MINDMAX_EVAL_CHAT_URL`, `_KEY` and `_MODEL` are set. Eight synthetic cases are not a quality claim.

## Mac recordings: processing choices (30 November 2026)

The Mac meeting block offers, in this order of preference:

1. **This server** (`engine: "server"`), shown when AI settings has a key. The Mac encodes the recording as one
   mono AAC `.m4a` (32 kbps, `audio.export`); the page reads it in pieces of at most 4 MiB (`audio.read`) and
   uploads them as part 0 of the meeting (`PUT /chunks/0/{i}`), finalizes, and calls `/process`. From then on
   the meeting is an ordinary server meeting: the configured provider transcribes it, minutes follow
   automatically when text permission and a summary model are set, and server audio retention applies.
2. **Apple, on this Mac**: on-device transcript and minutes (needs Apple Intelligence).
3. **FastRouter / Sarvam from the Mac**, with keys in the Mac app's own settings.
4. **Apple transcript only** (`engine: "apple-transcript"`): on-device speech without minutes; the result
   carries `minutes: null`, and the server's provider can write the minutes from the transcript.

A Mac meeting that has a transcript shows the server's "Write minutes" control, like any other meeting.

## Sarvam through FastRouter (30 November 2026)

A transcription model named `sarvam/…` (for example `sarvam/saaras:v3`, the one FastRouter documents) is sent to
FastRouter's `/audio/transcriptions` with the FastRouter key, on the server and in the Mac app alike:
`language_code` as BCP-47 (`en` → `en-IN`, `hi` → `hi-IN`; omitted for Auto), no `response_format`, and slices
of at most 25 seconds (Sarvam's own REST API takes about 30 seconds per request; FastRouter states no limit). The
response is text only: no speaker labels and estimated times. Speaker labels still need the Sarvam provider with a
Sarvam key. FastRouter's docs (read 30 November 2026) list no Sarvam chat model, so the minutes use the summary
model as before; not yet run against a live FastRouter account.

## At a glance, by speaker, folded transcript (30 November 2026)

Minutes JSON gains two optional fields: `glance` (2 to 4 short lines, each with evidence; more are cut to 4) and
`speakers` (`[{speaker, inferred, points:[{text, evidence}]}]`, at most 12 speakers of at most 12 points). When the
transcript has speaker labels the prompt asks for exactly those labels; otherwise it asks the model to tell
participants apart from the conversation and name them by a name the transcript uses or Speaker A, B….
`inferred` is set by the server, never trusted from the model: true unless the name is a transcript label. Long
meetings merge both fields. The minutes note now reads: title, facts, At a glance, Summary, By speaker (a heading
per speaker, "(inferred)" when inferred, with a short caution), Action items, Conclusions, then the transcript
table inside a toggle titled "Transcript · N lines". Minutes written before this keep their layout until
regenerated. The Mac app's own minutes engines (Apple, FastRouter from the Mac) do not produce `glance` or
`speakers` yet (see parity); the server's provider does.
