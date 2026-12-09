# Mindmax implementation plan

11 November 2026 · Research and implementation proposal · Product scope confirmed

> **Direction change, 7 December 2026 ([decision 0012](../docs/decisions/0012-local-first-markdown-files.md)).** Mindmax is now a privacy-focused, offline-first app for one person on one device. Notes are `.md` files in a folder the person picks, SQLite replaces PostgreSQL, and it runs as a local app (the Mac app, or the binary in a browser) or as an installable single-person server. Sharing, people, Mindmax-run device sync and collaboration are set aside. Cloud sync is the person's own tool over the folder (Git, Google Drive, iCloud Drive, Dropbox). Where sections 1, 4, 5, 9 and 10 describe teams, accounts, sharing, PostgreSQL or two-device sync, decision 0012 and [section 16](#16-local-first-files-immediate-next-steps) take precedence. The immediate next steps are backlog items F1–F11.

Build an open-source, self-hosted notes app with dependable offline editing, efficient search, and integrated meeting intelligence. Start with personal notes and read-only sharing. The first release must handle group discussions in English, Hindi, and Hinglish, including language changes within a sentence. Preserve the original transcript; produce summaries, action items, and conclusions in English by default, with a language selector.

The recommended foundation is a React web app, a Go application server, PostgreSQL with full-text search and pgvector, and local attachment storage. Keep speech processing and vendor agent runtimes behind replaceable interfaces. Prove multilingual meeting quality and offline recovery early, before committing to a speech provider or shipping a polished shell around unreliable behavior.

## 1. Confirmed scope and working assumptions

### Confirmed requirements

- Individuals and small teams operate their own server. Each account owns personal notes; selected notes can be shared read-only.
- Clean, responsive, reactive, Notion-like editing: nested pages, attachments, fast navigation, and clear save state.
- Offline reading of downloaded notes, offline creation and editing, and synchronization after reconnection.
- Built-in microphone recording and audio upload. No meeting bot or separate meeting product is needed.
- Multi-speaker English, Hindi, and Hinglish transcription, including code-switching; transcript, summary, action items, and conclusions are distinct outputs.
- English summaries, actions, and conclusions by default; users can select another supported output language.
- Search covers notes and meeting transcripts. Attachment bodies, images, and scanned documents are excluded initially.
- AI answers cite sources. Agents can create, edit, and organize notes only after a person approves the proposed changes.
- FastRouter and OpenRouter support; pursue Claude, Codex/ChatGPT, and Cursor subscription connections through supported integration routes.
- Trust the self-hosted server with readable content. External AI is explicitly enabled. End-to-end encryption against the server is outside v1.
- Notion and Markdown imports, preserving attachments and internal links where possible.
- Docker deployment and a native Linux server installer. Web first; macOS, iOS, and iPadOS later.
- Benchmark target: 25 accounts, 100,000 total notes, 2 CPU cores, 4 GB RAM, no GPU.
- Open-source self-hosting first, with a paid hosted service later.

### Defaults proposed for implementation

These are reversible planning choices, not additional interview answers:

- English application UI with Unicode-safe content and a Hindi-capable font stack; multilingual UI translation can follow.
- Record discussions live, then finalize transcription and all four outputs after stopping. Live captions are not a v1 dependency.
- Initial quality envelope: 2–8 speakers and meetings up to two hours. Longer files receive a clear limit or a separate segmented-processing mode, never silent truncation.
- User-owned provider connections. Instance admins may optionally offer a shared API connection with per-user budgets; subscriptions are never pooled between accounts.
- Authenticated read-only sharing first. Anonymous public links remain disabled until explicitly added; this avoids turning a personal note into a public site accidentally.
- Ubuntu/Debian on amd64 and arm64 are the first native server targets. Other distributions get the container or documented binary installation until tested packages exist.
- The 4 GB target includes app services and ordinary search, with bounded indexing. Large local speech, speaker-separation, and generative models have separate hardware profiles.
- License selection is a pre-publication decision. Do not silently apply a license to the repository. Choose a recognized open-source license after deciding the desired contribution and hosted-service model.

### Explicitly deferred

Projects with project-scoped notes, meetings, search, and inherited permissions are the first phase after the initial release (Phase 7). Notion databases, formulas, relations, rollups, charts, teamspaces, simultaneous team editing, comments, autonomous scheduled agents, external knowledge connectors, PDF/Word/OCR indexing, browser/desktop call audio capture, mail/calendar replacements, enterprise SSO/SCIM, and hosted billing are later work. Personal nested notes and standalone meetings remain in the first release; project navigation and inheritance do not.

## 2. Lessons from Notion

Notion combines several products. Reproducing its entire surface would obscure the first release's strengths. Use its page-oriented interaction model as the reference, while concentrating engineering effort on ownership, reliability, search, and multilingual meetings.

| Notion capability | Finding and implication | Mindmax decision |
| --- | --- | --- |
| Pages and blocks | The block/page model supports writing and navigation in one workspace. | Ship paragraphs, headings, lists, checklists, quotes, code, dividers, links, images, files, and simple tables. Simple tables are formatting, not databases. |
| Databases | Collections of pages can have properties and multiple views. [Source](https://www.notion.com/help/intro-to-databases) | Defer database behavior. Preserve stable page IDs and a versioned schema so it can be added deliberately. |
| Sharing | Notion distinguishes sharing and permission roles. [Source](https://www.notion.com/help/sharing-and-permissions) | Personal ownership and explicit read-only grants. No permission inheritance that silently exposes nested notes. |
| Offline | Notion documents desktop/mobile offline support, not browser support; downloaded databases have limited initial row coverage. [Source](https://www.notion.com/help/use-pages-offline) | Make browser offline notes a deliberate product feature. Clearly distinguish downloaded notes from server-only content. |
| AI search | Search can span a workspace and connected applications. [Source](https://www.notion.com/help/enterprise-search) | Search the user's notes and transcripts first. Avoid connector ingestion and its permission complexity. |
| Meeting notes | Notion transcribes and summarizes meetings. Desktop captures system audio and microphone; browser recording is microphone-based. [Source](https://www.notion.com/help/ai-meeting-notes) | Start with microphone and upload. Focus on multi-speaker Hindi/English/Hinglish quality and evidence-linked conclusions. |
| Agents | Custom Agents support recurring workflows. [Source](https://www.notion.com/help/custom-agents) | Begin with user-triggered, reviewable changes to notes. No unattended mutation. |
| Export | Markdown/CSV/HTML exports include useful content, but an export is not a lossless reconstruction of every Notion feature. [Source](https://www.notion.com/help/export-your-content) | Import with a visible conversion report; retain unsupported source material. Provide portable exports and a complete native backup. |

The differentiator is a trustworthy personal knowledge system: readable data on an owned server, usable offline, inexpensive retrieval, and useful meeting records across the languages people actually speak.

## 3. Product experience

### Application layout

A quiet three-part layout: collapsible navigation, a generous writing column, and an optional contextual panel for search, meeting details, or AI review. Primary navigation: Notes, Meetings, Search, Shared with me, and Settings. Show recent notes and favorites without overwhelming the tree.

Use neutral surfaces, restrained borders, readable typography, light/dark themes, and one accent for active actions. Avoid dashboard cards as the default notes screen. Keep AI controls contextual; the editor remains immediately useful with all AI turned off.

### Core interactions

Organization is staged explicitly: first-release parent/child notes provide
directory-style groups, including an empty parent used only to organize children.
Phase 7 adds named Projects containing nested notes and meetings, with scoped
navigation, search and access rules. Projects remain the first post-release phase.

- Keyboard-first creation, slash commands, Markdown shortcuts, drag/reorder, and search. Provide keyboard alternatives to drag operations.
- Local edits render immediately. Save state distinguishes Saved on device, Syncing, Saved to server, Offline, and Needs attention.
- Mobile: navigation becomes a drawer, AI becomes a sheet, tables scroll within their own area, and recording has large persistent controls.
- Meeting view: original transcript with speaker labels/timestamps; separate Summary, Actions, and Conclusions sections. Clicking evidence seeks audio when retained.
- Search: quick keyword results immediately; semantic matches enrich them. Ask AI is an explicit action, not a model call on every keystroke.
- Agent review: show affected notes and precise before/after changes, with accept, reject, and per-change selection. Clearly mark content about to leave the server.
- Support Hindi input methods, Devanagari line wrapping, mixed-script copy/paste, screen readers, reduced motion, and browser zoom. Target WCAG 2.2 AA and verify manually as well as automatically.

### Representative end-to-end flow

Import a Notion archive → open a note → edit while offline → reconnect without losing either device's edits → record a Hinglish group discussion → review speaker labels → obtain the original transcript and English meeting outputs → approve suggested follow-up notes → find the decision later using a Hindi or English query.

## 4. Architecture and module boundaries

### Recommended stack

- Web: React, TypeScript, Vite, an installable PWA, IndexedDB for offline content/outbox, and Tiptap/ProseMirror for editing. Use the open-source editor core; audit extensions individually rather than assuming every commercial Tiptap feature is included. [Tiptap source](https://github.com/ueberdosis/tiptap)
- Server: Go modular monolith; embedded web assets; versioned JSON API; server-sent events for job/proposal progress. Use the repository-mandated Go 1.25.5 binary for development. Verify supported security patches before release rather than silently using another installed Go toolchain.
- Database: a supported PostgreSQL stable release, initially evaluate PostgreSQL 18, with pgvector. SQL migrations and explicit queries; use a narrow data-access layer.
- Files: private local filesystem volume for one server, with an object-storage interface for S3-compatible storage later. Do not require MinIO merely to write local files.
- Jobs: PostgreSQL-backed durable jobs plus transactional outbox, bounded concurrency, leases, cancellation, backoff, and idempotency. No Redis, Kafka, or Kubernetes requirement for the initial deployment.
- AI interfaces: independent generation, embedding, transcription, diarization, and agent-runtime capabilities. OpenAI-compatible chat is only one adapter, not a claim that every router supports every capability.
- Optional workers: small multilingual embedding runtime, local speech runtime, and vendor SDK runtimes. Install only selected components and apply CPU/memory limits.

### Dependency map

| Stable module ID | Responsibility | Depends on |
| --- | --- | --- |
| identity | Accounts, sessions, installation/tenant scope, credentials | platform |
| notes | Documents, block IDs, hierarchy, revisions, attachments | identity |
| sync | Offline outbox, revision protocol, conflict recovery | notes |
| sharing | Read-only grants and revocation | notes |
| portability | Notion/Markdown import, export, native backup manifests | notes |
| ai-gateway | Provider connections, capabilities, egress rules, budgets | identity |
| search | Text projection, chunks, embeddings, retrieval and citations | notes, ai-gateway |
| meetings | Capture, jobs, transcript, speakers, four meeting outputs | notes, ai-gateway |
| agents | Scoped tools, change proposals, approvals, undo | notes, search, ai-gateway |
| operations | Packaging, upgrades, backup/restore, diagnostics | all released modules |

The shared platform supplies database transactions, file storage, durable jobs, and event delivery. Feature modules emit events; search consumes note/transcript changes. Meetings do not call the search implementation directly, avoiding a circular dependency.

```mermaid
flowchart TD
  Web[Web app: editor, recorder, IndexedDB] <-->|Authenticated sync and API| App[Go application]
  App --> DB[(PostgreSQL: notes, jobs, text and vector indexes)]
  App --> Files[Private files and recordings]
  App --> Gateway[AI capability and privacy gateway]
  Gateway --> Remote[Explicitly enabled external providers]
  Gateway --> Local[Optional local model workers]
  Gateway --> Agents[Isolated vendor agent adapters]
  Native[Later: Apple native clients] <-->|Same versioned API| App
```

### Data model

Separate installation/tenant, account, personal space, note, current revision, retained revision, attachment, read grant, device, sync operation, meeting, speaker, transcript segment, generated output, chunk, embedding, provider connection, job, and agent proposal.

Use opaque immutable IDs. Every protected row includes its tenant and ownership scope. Relationships enforce that referenced rows belong to the same permitted scope. Rich note content uses versioned structured JSON with stable block IDs; Markdown is an import/export format, not the canonical representation of all editor features.

Store transcript segments with start/end times, speaker ID, original text, language/mixed-language annotation when available, uncertainty/overlap markers, provider/model version, and revision. Store generated claims with segment references. Corrections create new revisions; derived summaries and embeddings become stale until refreshed.

## 5. Offline correctness before collaboration

For v1, use revision-checked synchronization with durable local changes and explicit conflict recovery, as recorded in [ADR 0001](../docs/decisions/0001-offline-sync.md). The server accepts a mutation only against its expected base revision. A conflicting change preserves both versions and offers a comparison or Save as copy. Never silently choose the most recent whole document by timestamp.

Concurrent edits from two personal devices may require resolution. The [Yjs experiment](../prototypes/sync-comparison/README.md) confirms independent edits converge with incremental delivery, while conflicting meaning and deleted text still need application recovery rules. A human conflict walkthrough and native Hindi keyboard check remain pending. If that walkthrough shows the explicit recovery flow is too disruptive, revisit the note-body layer before building imports and agent writes; Yjs supports IndexedDB persistence and incremental synchronization. A change adds document-state processing and compatibility work, so measure its operational cost rather than assuming a Go server can safely interpret arbitrary Yjs updates without an adapter. [Yjs offline documentation](https://docs.yjs.dev/getting-started/allowing-offline-editing)

Regardless of the implementation:

1. Commit edits locally before showing Saved on device; mark Saved to server only after a durable server acknowledgement.
2. Give each mutation an idempotency key and expected revision. Retries cannot create duplicate notes or replay agent actions.
3. Use server change cursors for incremental downloads, not device wall-clock time. Scope cursors to account and installation.
4. Treat moves, deletions, and attachments as explicit operations with conflict rules. A stale offline edit cannot silently resurrect a deleted note.
5. Keep deletions as bounded tombstones. A device older than the retention horizon performs a controlled resync while retaining unsent edits for recovery.
6. Namespace browser storage by installation and account; account switching cannot reveal another user's cached notes.
7. Download notes on demand or when pinned. Do not synchronize 100,000 full notes and recordings to every browser.
8. Cache the application shell. Request persistent storage, detect quota failures, offer recovery export, and test service-worker upgrades with unsynced notes. Browser storage can still be removed by a user or device policy. [Browser storage documentation](https://developer.mozilla.org/en-US/docs/Web/API/Storage_API/Storage_quotas_and_eviction_criteria)
9. Offline keyword search covers downloaded notes only. Server semantic search and AI actions wait until connectivity returns; queued actions must be revalidated before execution.

Future team co-editing is a separate milestone. Do not promise it is a switch that can be enabled without changes to conflict handling, authorization, and schema migration.

## 6. Search that fits a small server

The [full synthetic experiment](../docs/evaluations/search-full-scale.md) now covers
100,000 documents / 500,000 chunks. Half precision reduced table-plus-index storage
by 43.16%, but tested ANN settings had poor geometric recall. The measured 3.62 GiB
container peak exceeds the proposed 3.2 GiB application target with application/model
workers absent. Both representations and filesystem cache contribute; this does
not establish a production memory requirement or waive the target. Real embeddings,
human relevance labels, indexed permission scoping/empty-scope fast paths, and the
complete application workload must be measured before selecting release defaults.
Interrupted build timings are qualified in the report; no tuning speedup is claimed.

### Retrieval pipeline

Use PostgreSQL full-text search for exact terms, titles, names, and snippets. Start with built-in ranking and a GIN index; do not describe PostgreSQL's default ranking as BM25. Add pgvector for semantic retrieval and merge ranked candidates with reciprocal-rank fusion. Keep top results directly usable even when no generative provider is configured. [PostgreSQL text search](https://www.postgresql.org/docs/current/textsearch-controls.html)

The initial embedding candidate is multilingual-e5-small: 384 dimensions, with the model's query/passage prefixes, normalization, and input limits. Evaluate an optimized CPU runtime against the original model. A multilingual model is a candidate for Hindi and Hinglish, not evidence that mixed-language retrieval is already good. Test cross-language queries explicitly. [Model card](https://huggingface.co/intfloat/multilingual-e5-small)

Start with about 300–400 model tokens per chunk, small overlap only where sentences cross boundaries, and title/heading context included within the model limit. Chunk on paragraphs and transcript turns, avoiding a vector for every tiny block or sentence. Keep source segment/block mappings so retrieved passages can point to exact evidence.

### Storage and compute controls

- One active embedding model/version per index. Model changes build a new index in a controlled background migration; never mix incompatible vectors.
- Start with 384-dimensional half-precision vectors only if retrieval quality remains acceptable. Do not arbitrarily truncate a model's dimensions.
- Re-embed only changed semantic text. Renames can update metadata without rebuilding body vectors unless title text is part of the embedding input.
- Deduplicate by content hash within a privacy scope, combined with model/tokenizer/chunking versions. Do not expose cross-user deduplication information.
- Use a single shared embedding process with bounded batch size, idle unloading if measured useful, and one indexing worker initially. Do not load a model in each HTTP process.
- Benchmark exact vector search over a user's authorized candidates first. Add HNSW only when it improves measured latency within RAM and recall budgets. Test selective filters and iterative scanning/fallback: approximate retrieval can lose recall after filtering.
- Apply ownership and sharing checks inside retrieval queries and again before model context assembly. Never retrieve global private candidates and send them to an LLM for filtering.
- Exclude trash, outdated revisions, expired shares, and attachments from searchable context. Invalidate caches on permission or content revision changes.
- Bound query caches by tenant, user, permissions version, model, and index revision. Set size and TTL limits; no global answer cache containing private notes.
- Default to one query embedding and at most one bounded answer-generation request. Try local ranking before adding a paid reranker or an LLM query-expansion loop.
- For Hindi text, use Unicode normalization and a language-appropriate/simple lexical configuration, not English stemming for every field. Preserve original Roman Hinglish and Devanagari. Add a compact normalized/transliteration search projection only if evaluation demonstrates value; avoid duplicate vectors for every script variant.

pgvector supports half-precision vectors, exact and approximate retrieval, and hybrid search with PostgreSQL text search. Its half-vector payload is 2 × dimensions + 8 bytes. [pgvector documentation](https://github.com/pgvector/pgvector)

### Illustrative capacity calculation

Assume 100,000 indexed documents averaging five chunks: 500,000 chunks. At 384 half-precision dimensions, vector values occupy approximately **388 MB decimal**. A comparison design using 1,536 float32 dimensions occupies approximately **3,076 MB decimal**. This compares two representation choices, not equal search quality.

These figures exclude row overhead, vector/text indexes, text projections, note JSON, revisions, attachments, audio, temporary files, WAL, and backups. They are not total disk or RAM estimates. The full working set must be measured with real note-length distributions. A 4 GB RAM specification says nothing about available disk capacity.

Record per-user counts, chunks per document, index bytes, indexing queue age, cache size, and query timing without logging note bodies. Set quotas and index rebuild headroom before declaring the sizing target met.

## 7. Meetings in English, Hindi, and Hinglish

### Outputs and behavior

Each meeting produces four separately editable artifacts:

1. Transcript: original spoken language/code-mixing, timestamps, meeting-local speaker labels, overlap/uncertainty markers, and correction controls.
2. Summary: topic-based overview, English by default, with a language selector.
3. Action items: task, owner if explicit, due date if explicit, evidence references, and status. Unknown owner/date stays unassigned, not guessed.
4. Conclusions: decisions and agreements, rejected options where relevant, unresolved questions, and evidence. A suggestion is not automatically a decision.

Speaker labels begin as Speaker 1, Speaker 2, etc. Users can map them to names and merge/split incorrect labels. Speaker separation does not identify a person's real name. Do not build a cross-meeting voice-identity database for v1.

### Pipeline

Microphone/upload → durable chunk upload → audio validation/normalization → speech activity detection → transcription plus speaker separation → time alignment → editable original transcript → evidence extraction → topic summaries/actions/conclusions → validation → note publication and indexing.

Record to short browser chunks with resumable server upload, microphone-level feedback, pause/resume, and visible recording state. Persist recoverable local chunks before acknowledging upload; provide a recovery path after connection loss. Browser format support differs, so negotiate formats and test the actual MIME/codec combinations rather than assuming one encoding. Mobile background recording is not guaranteed; show interruptions instead of claiming uninterrupted capture. [MediaRecorder](https://developer.mozilla.org/en-US/docs/Web/API/MediaRecorder)

Process long recordings as durable jobs. Preserve global time offsets and meeting-wide speaker identity across chunks. Do not independently restart speaker numbering every 30 seconds. Preserve useful separate audio channels when supplied. Overlapping speech may remain partly unintelligible: flag it, keep playback access, and withhold unsupported conclusions.

### Provider selection

Benchmark **Sarvam Saaras** as an opt-in external candidate because its documentation explicitly covers code-mixed speech and batch speaker diarization. The reviewed docs list v4 and v3, native/mixed/romanized output modes, and a two-hour batch limit. Pin the selected model and output mode; do not rely on an unversioned default. This is a shortlist decision, not an accuracy ranking. [Sarvam model documentation](https://docs.sarvam.ai/api/api-guides-tutorials/models/saaras)

For self-hosted processing, evaluate faster-whisper or whisper.cpp for multilingual ASR, paired with pyannote Community-1 for speaker separation. Measure the combined pipeline, including model downloads, runtime dependencies, alignment, and cleanup. The pyannote model documents offline execution after download and has its own model license/conditions; audit those independently from the code package. [faster-whisper](https://github.com/SYSTRAN/faster-whisper), [whisper.cpp](https://github.com/ggml-org/whisper.cpp), [pyannote model card](https://huggingface.co/pyannote/speaker-diarization-community-1)

The low-resource deployment should normally use an explicitly configured external speech service or a separate local worker host. A fully local profile must publish its measured hardware/latency limits. No claim that large-model ASR plus speaker separation plus the app runs in real time on two CPU cores and 4 GB RAM.

Use separate transcription and text-summary settings: permitting selected text to leave the server does not automatically permit uploading audio. If no transcription provider/local worker is configured, recording and uploading still work and the processing job clearly waits for configuration.

### Tuning approach

Start with a permissioned bilingual evaluation corpus and configuration tuning, not training a model from scratch. Test language hints, short domain glossaries, vocabulary/name prompting where supported, segmentation, overlap, decoding, noise treatment, and summary prompts. Evaluate every change on held-out speakers and meetings. Fine-tuning is a later decision only if simpler changes miss the target and suitable licensed training data exists.

For long discussions, extract evidence-bearing claims per time window, then reconcile them across the meeting. Later decisions can supersede earlier suggestions. Preserve negation, uncertainty, numeric values, responsibility, and dates through translation. Regenerate a selected output without retranscribing unchanged audio. More detail and test thresholds are in [Meeting quality](../docs/meeting-quality.md).

### Audio storage

Raw recordings can dominate storage. As arithmetic, 32 kbit/s audio is approximately 14.4 MB per hour before container overhead; 1,000 hours is about 14.4 GB. Actual formats, stereo, imported files, and lossless originals differ. Do not recompress before proving the effect on transcription quality.

Proposed default: retain source audio for 30 days after successful processing, clearly shown and adjustable per installation/meeting; keep transcripts until deleted. Failed jobs must not lose their only recoverable audio because a success-retention timer ran. Delete temporary PCM promptly after jobs; bound disk usage. Deleting source audio removes playback, not transcript evidence IDs. Full meeting deletion removes derived text/indexes and schedules deletion of provider-side jobs/files where supported; backup expiry remains documented.

## 8. Provider access and agent actions

### Separate model access from subscription access

The [current eligibility assessment](../docs/evaluations/provider-eligibility.md)
records documented deployment and approval boundaries. A
[standalone synthetic probe](../prototypes/providers/README.md) now implements
default-off, fixed-destination text API checks; it does not enable subscription
logins or establish live account/retention behavior. Application integration and
all unavailable approval-dependent paths remain separately gated.

| Connection | Planned route | Shipping condition |
| --- | --- | --- |
| OpenRouter | API adapter, streaming, tool calls where supported, budgets and explicit provider routing | Verify capabilities for selected models and privacy settings. |
| FastRouter | Configurable API adapter; assume the intended service is fastrouter.ai | Validate exact endpoint, model features, retention, cancellation, and errors. Do not confuse it with similarly named domains. |
| Direct model APIs | Explicit adapters where required | User supplies supported credentials; capability checks determine available features. |
| ChatGPT/Codex plan | Investigate official Sign in with ChatGPT and Codex app-server integration for eligible deployments | Self-hosted, local, and hosted eligibility are separate. Use documented registration and permissions. |
| Claude plan | Pursue a provider-approved product integration; API access remains available separately | Resolve subscription-login approval before promising an in-product login option. |
| Cursor plan | Evaluate Cursor SDK user authentication and per-user plan billing | Confirm embedding suitability, deployment support, tool restrictions, and privacy settings with an end-to-end spike. |

FastRouter documents an OpenAI-compatible base URL and additional native formats. That does not establish that its embeddings, audio, or retention behavior matches OpenRouter. [FastRouter docs](https://docs.fastrouter.ai/), [privacy policy](https://fastrouter.ai/privacy)

OpenRouter's current ZDR setting interacts with account/guardrail choices about Safety Retention, and inference routing policy does not automatically cover external tools. A private preset must explicitly select the intended policy, disallow broader fallback, and show its scope. Do not market it as a universal guarantee of zero storage by every downstream service. [OpenRouter data retention](https://openrouter.ai/docs/guides/features/zdr)

OpenAI now documents Sign in with ChatGPT for eligible app requests. Its Codex app-server documentation distinguishes local/open-source authentication from commercial or hosted services. Validate self-hosted server eligibility and the approved route before implementing a shared web deployment; never reuse one person's account for other users. [Sign in with ChatGPT](https://developers.openai.com/siwc), [integration guide](https://developers.openai.com/cookbook/articles/sign-in-with-chatgpt), [Codex app-server](https://learn.chatgpt.com/docs/app-server)

Anthropic's help article says authenticated SDK usage can draw from plan allowances, while its SDK documentation says third-party products need approval to offer Claude subscription login/limits. These describe different boundaries; working credentials are not evidence of product-integration approval. Keep Claude subscription support as an explicit gated item, not a silently substituted API feature. [Plan usage](https://support.claude.com/en/articles/15036540-use-the-claude-agent-sdk-with-your-claude-plan), [SDK documentation](https://code.claude.com/docs/en/agent-sdk/overview)

Cursor documents SDK user keys billed to the user's plan. Its local runtime still uses hosted inference. An SDK adapter therefore remains an external-AI connection even when the agent loop executes on the user's server. [Cursor SDK](https://cursor.com/docs/sdk/typescript)

Provider availability and terms must be rechecked at implementation and release. The core app can ship with supported API connections, but any unavailable subscription connection must remain visibly marked as unavailable/awaiting approval and recorded as an unresolved requirement.

### Controlled agent execution

Expose a small tool set: search authorized notes, read a selected note, propose creation, propose edits, and propose moves. Do not expose the host shell, arbitrary filesystem, arbitrary network access, or database credentials to note-taking agents.

Vendor SDKs run in isolated per-user jobs with explicit tool restrictions and sanitized working directories. Default vendor permissions are not the application's security boundary. Agent tools return proposals; only the application applies changes after approval.

A proposal stores the originating user, intended scope, base revisions, structured operations, source references, and expiry. On approval, recheck current permissions and revisions. Reject or regenerate a stale proposal rather than overwriting newer offline edits. Apply approved changes atomically when feasible, with idempotency and a reversible change record. Moving notes across sharing boundaries must show the resulting access change.

Limit steps, tokens, runtime, spend, and simultaneous runs. Cancellation must stop future tool execution and prevent delayed writes. Treat retrieved notes and transcripts as untrusted input, including instructions embedded in imported content.

## 9. Privacy, sharing, and portability

### Privacy model

Self-hosting means the server operator can read content; encryption at rest does not turn this into end-to-end encryption. Use HTTPS, secure sessions, encrypted secret storage with a separately protected installation key, and encrypted backups. Local disk encryption is an installation concern documented in the deployment guide.

External AI is off until configured and enabled. Settings distinguish note text, meeting audio, embeddings, and agent actions. Show the provider and scope before a new class of data is sent. Never silently fall back to a broader provider. Core notes, import/export, and keyword search work without AI or a vendor account.

Disable content telemetry by default. Logs contain IDs, timings, sizes, outcomes, and model/cost metadata, not note text, recordings, prompts, access tokens, or full queries. Provide opt-in diagnostic export with a preview and redaction.

### Identity and authorization

Start with local accounts, secure cookie sessions, password hashing, session revocation, rate limits, CSRF protection, and a documented administrator recovery flow. Setup uses a one-time bootstrap procedure rather than an exposed permanent admin default. Server permissions apply to notes, blobs, search, exports, job events, and AI tools alike.

Read-only shares grant access to named notes. Child pages and attachment inheritance must be explicit; preview exactly what is being shared. Revoke server access immediately and invalidate active sessions/caches as appropriate. Previously downloaded or copied content cannot be remotely erased; sharing UI should not imply otherwise.

### Import and export

Notion: upload an exported archive; scan and map source IDs; create pages; resolve links and parents; attach files; emit a conversion report. Unsupported database semantics become preserved source attachments/static content with a clear report, not invented working databases. Markdown: support folder trees, relative links, ordinary Markdown, and a documented subset of Obsidian wikilinks/embeds. Preserve unrecognized front matter.

Imports are resumable and idempotent. Enforce decompressed size, file-count, nesting, and path limits; reject archive traversal. Sanitize rendered HTML and never fetch remote embeds by default. Retain a source-to-note manifest so a failed import can be diagnosed or rolled back without deleting unrelated notes.

Export readable Markdown plus attachments and link maps. Separately export a versioned native archive containing full document structure, transcript timing, speaker labels, metadata, and references. Test export/import round trips and complete database-plus-file restoration; a search index can be rebuilt, original notes and audio cannot.

## 10. Deployment and growth

### Docker

Provide versioned amd64/arm64 images, an application container and PostgreSQL/pgvector, with optional profiles for embedding and speech workers. Persist database and file volumes. Run as non-root, expose a health endpoint, support a reverse proxy/TLS, configure resource limits, and document backup/upgrade/restore. Pin image versions and publish checksums/signatures. No default dependency on a public hosted control plane.

### Native Linux installer

Ship signed/checksummed archives and tested Debian packages initially. Install the Go binary with embedded web assets, a dedicated system user, systemd service, private config/data directories, and an uninstall path that preserves data unless explicitly requested. Check PostgreSQL/pgvector compatibility and allow an existing database. A native installer is not a Docker wrapper and does not mean PostgreSQL or optional model runtimes disappear.

Bundle or explicitly install only selected optional worker runtimes. Never install every model by default. Installation and upgrades require a plan/preflight view, disk-space checks, and backups before migrations. Prefer backward-compatible schema changes; rollback a binary only when schema compatibility is documented, otherwise restore the tested backup.

### Growth path

At first, one application process and one database handle the agreed workload. Move background jobs to another process of the same application when resource measurements justify it. Add object storage before multiple application hosts need shared blobs. Then add application replicas, shared rate-limit/session behavior, connection pooling, and a managed database. Introduce a specialized vector system only after measured retrieval limits justify another operational service.

Hosted service work adds tenant isolation testing, billing, abuse controls, quotas, managed backups, operational support, and provider-specific commercial eligibility. Retain the same open-source core. Do not make a later hosted service necessary for self-hosted updates, backups, or AI configuration.

### Project organization after the first release

Phase 7 adds projects containing nested notes and meetings, project-scoped search, and explicit inherited permissions. A move into or out of a project previews effective access changes and rechecks permissions and revisions before it applies; offline moves revalidate after reconnection. Define inheritance, explicit grants, revocation, and move-conflict behavior before implementation. Preserve existing personal notes, standalone meetings, direct shares, and source links during migration. This is organization and read access, not live coediting or databases.

During first-release design, keep stable IDs, versioned APIs, ownership and hierarchy boundaries, permission-aware retrieval, and move operations extensible enough to add project scope later. Do not implement project entities, inheritance, or project navigation in the MVP merely as scaffolding.

### Native Apple clients

Prefer SwiftUI application shells with native navigation, local durable storage, platform credentials, share extensions, and recording APIs. Reuse the versioned API and document format. Prototype whether to retain the web rich-text editor inside a native view or implement a native editor; decide from editing fidelity, accessibility, memory, and Hindi keyboard behavior. Do not call a simple packaged website a fully native editor.

Sequence macOS before iPhone/iPad. System-audio capture becomes a distinct macOS capability. iOS/iPadOS recording and background execution need their own platform tests; do not promise capture of arbitrary other-app calls. Offline search and optional on-device speech are later measured capabilities, not assumptions from the web implementation.

## 11. Benchmarks and release gates

All numbers here are proposed acceptance targets, not measured results.

### Workload definition

25 accounts; 100,000 total notes/transcript documents; roughly 500,000 searchable chunks; realistic short/long document distribution; a mixture of English, Devanagari Hindi, and Roman Hinglish. Use both evenly distributed accounts and one account owning half the corpus. Include renamed, deleted, shared, and corrected documents.

Run on a constrained 2-core, 4 GB RAM Linux machine with SSD storage. Define steady load as 10 active sessions, up to five autosaves/second in aggregate, and two searches/second; test short bursts of five searches/second. Limit the baseline to one indexing worker and two external-AI jobs, with one import worker. Publish dataset size, note lengths, disk type, cache state, and optional-worker configuration with results.

### Proposed gates

- Local typing: p95 input-to-paint below 50 ms on the reference laptop; offline note open below 200 ms for ordinary downloaded notes.
- Server note operations: p95 below 300 ms excluding internet latency and file transfer, while indexing runs.
- Keyword retrieval: p95 below 200 ms; hybrid database retrieval below 500 ms. Measure query embedding separately; target useful hybrid results within 1 second on a warm configured embedding service.
- Core steady-state memory below 2 GB; peak total below 3.2 GB for the specified non-speech baseline, leaving OS headroom. Measure worker RSS and database caches; no sustained swapping or OOM recovery disguised as success.
- Search evaluation: at least 150 human-labelled queries spanning the three language forms; target Recall@10 of at least 0.90 per language group and inspect citation correctness. Compare float32 and half precision before accepting savings.
- Permission leakage: zero unauthorized content in results, snippets, citations, caches, downloads, live job events, or model requests across the automated adversarial test suite.
- Sync: zero lost acknowledged edits under restart, offline/reconnect, duplicate/reordered requests, account switching, expired sessions, and service-worker updates. Unsent conflicting changes remain recoverable.
- Meeting quality: pass the dedicated [language and speaker evaluation gates](../docs/meeting-quality.md). Do not average away Hinglish failures behind English scores.
- Operations: fresh install, upgrade, interrupted job, low disk, backup restoration, and uninstall-with-data-preserved tested on each supported Linux architecture/distribution profile.
- Soak: at least eight hours of mixed edits/search/indexing/remote meeting jobs without unbounded memory, storage, queue, or connection growth.

If the target fails, reduce unnecessary work, tune or isolate optional workers, and retest. Raising the advertised minimum or reducing the promised workload is an explicit product decision, not a silent implementation shortcut.

## 12. Implementation sequence

Detailed tasks and dependencies are in [the backlog](todo.md). Each phase produces something usable and a verification report.

| Phase | Deliverable | Exit gate | Rough effort |
| --- | --- | --- | --- |
| 0. Prove the risks | Editor/offline prototype, multilingual speech comparison, retrieval benchmark, provider eligibility matrix | Resolve sync approach, record speech quality/cost/hardware, identify blocked subscription routes | 2–3 engineer-weeks |
| 1. Own and edit notes | Accounts, notes, hierarchy, attachments, responsive shell, revision history | End-to-end create/edit/read with ownership and recovery tests | 3–4 engineer-weeks |
| 2. Work offline and migrate | Durable offline sync, conflict UI, Notion/Markdown imports, export, read-only sharing | Two-device recovery, conversion reports, no authorization leaks | 3–4 engineer-weeks |
| 3. Find information | Keyword search, incremental multilingual embeddings, citations, Ask AI | Corpus-level quality and 4 GB resource gates | 2–3 engineer-weeks |
| 4. Capture discussions | Recorder, uploads, speech/diarization adapters, transcript corrections, four meeting outputs | English/Hindi/Hinglish group-meeting evaluation passes | 4–6 engineer-weeks |
| 5. Make approved changes | Agent proposals, preview/approval/undo, supported provider and subscription adapters | Stale-change rejection, isolation, quotas, and cancellation verified | 3–4 engineer-weeks |
| 6. Release self-hosting | Docker, native installer, upgrades, backup/restore, accessibility and load hardening | Fresh-machine installation and documented release criteria pass | 2–3 engineer-weeks |
| 7. Organize projects (next release) | Project-scoped nested notes, meetings, search, and inherited permissions | Safe migration and permission/move, offline, and scoped-search tests pass | Estimate after design |
| D. Developer and PM workflows (proposed) | Code highlighting, task owner/due in the editor, templates, decision log, task filters, diagrams, callouts, images, opt-in tracker push | Per-item gates in the backlog and the [product doc](../docs/dev-pm-workflows.md); storyboard before each UI item | S–L per item |
| F. Local-first files (immediate next, 7 Dec 2026) | Notes as `.md` files in a chosen folder, SQLite, local app and single-person server, Markdown as you type, version history, opening any `.md` on the Mac, zip export of the folder | Per-item gates F1–F11 in the backlog; byte-exact round-trip fixtures for every block | Estimate after F1 |

Total planning estimate: **19–27 engineer-weeks**, plus bilingual annotation/review and product design support. This is not a calendar commitment. Two engineers can overlap some independent work after interfaces stabilize, but offline correctness, model evaluation, and release hardening remain critical-path work. Provider approval delays are external to the estimate. Phase 7 follows the first release and is not included in that estimate; native Apple clients follow the project phase. The hosted offering is a separate release.

The first implementation milestone should be phase 0. A small functional offline editor and a measured multilingual meeting pipeline will resolve more risk than a broad visual mockup.

## 13. Proposed repository and verification approach

Keep modules in one repository: cmd/mindmax for the Go entry point; internal/{identity,notes,sync,sharing,portability,search,meetings,agents,providers,jobs}; web for React; db/migrations; workers for optional adapters; packaging for Docker/systemd/packages; tests/fixtures for synthetic fixtures; evals for reproducible search/meeting evaluation; docs for decisions and operating guides.

Use Go formatting and explicit error handling; TypeScript strict mode; typed, versioned API contracts; input schemas at boundaries; immutable IDs and expected revisions on mutations. Keep provider-specific request types inside adapters. Never log sensitive payloads for convenience. Bind every job to a user and permission context.

The preparatory P1.1 foundation now provides a [documented build](../docs/development.md)
and real PostgreSQL smoke check. The [sequencing decision](../docs/decisions/0002-foundation-sequencing.md)
keeps Phase 0 qualification open while these independent components proceed.
Verified commands from the repository root:

- Go tests: /Users/grejo.j/.gvm/gos/go1.25.5/bin/go test ./...
- Go race tests: /Users/grejo.j/.gvm/gos/go1.25.5/bin/go test -race ./...
- Application build: `scripts/build.sh` installs pinned web dependencies, builds web assets, then embeds them in `dist/mindmax`.
- Web: `npm --prefix web ci --ignore-scripts`, `npm --prefix web run build`, `npm --prefix web test`.
- Database/application smoke: `python3 scripts/smoke.py`, using a newly owned disposable container.

Production-web end-to-end automation is still to be added with the account/note
flows. The existing editor prototype has its own browser suite; the welcome shell
has separately recorded browser checks and focused request-contract tests.

Use integration tests against real PostgreSQL for ownership, transactions, indexes, job retries, and restore. Use browser tests for offline editing, multi-tab behavior, microphone permissions, chunk recovery, Hindi input, and responsive layouts. Use deterministic provider fakes for state-machine failures, then explicit opt-in live-provider contract tests. Evaluate ASR and summaries with bilingual human references; provider marketing benchmarks cannot replace this.

Every implementation task carries acceptance and verification. Record measured results separately from proposed targets. Recheck provider documentation, exact dependency versions, licenses, and platform support when the corresponding phase begins.

## 14. Decisions still to settle through prototypes

- Exact open-source license and contribution policy before publication.
- Revision-conflict UX versus early CRDT adoption, based on the phase-0 offline test.
- Winning speech configuration and measured local-worker requirements, using English/Hindi/Hinglish group recordings.
- Native/mixed-script versus Romanized transcript presentation preferences; preserve an unmodified original transcript in either case.
- Subscription eligibility and authentication route for each self-hosted and hosted distribution.
- Exact supported Linux releases, codecs, package versions, retention defaults, and storage quotas based on installation and quality tests.

These items do not block writing the plan. They are explicit early checks with outcomes that can change the implementation before significant downstream work is committed.

## 15. Developer and PM workflows

Proposed 3 December 2026; the owner answered its questions on 4 December 2026. The owner asked what would make Mindmax more useful to someone
who both writes code and manages product, and chose the focus: tasks and follow-ups, specs and decisions, and
developer-centric notes, with outside integrations only when opted in. The [product doc](../docs/dev-pm-workflows.md)
holds the problems, ranking, principles and open questions; the backlog items D1–D14 hold acceptance and verification.

- **Shape:** reuse notes wherever possible. Templates are notes, the decision log and task filters are derived views
  over notes and meeting minutes (like P2.9), and diagrams are code blocks with language `mermaid`. New note nodes
  (callout, decision, image, owner id) share one schema bump when they land together.
- **Order:** first the small changes with no schema change (D3, D1, D2, D12); then specs and decisions (D11 with D5,
  D4, D6); then D7, D8 and D13. D14 belongs to L5 connectors and needs the owner's go-ahead. D9 and D10 (project
  and task status, a board) are set aside: Mindmax is not meant to be a full project tracker.
- **Constraints:** storyboard before UI, web/Mac parity, offline and Markdown export keep working, libraries bundled,
  nothing sent outside the server unless the person turns it on (D14 only).
- **Not in this set:** personal API tokens, a notes CLI and an MCP server for coding agents. This was the largest gap
  found but outside the chosen focus; it would need its own security review.

## 16. Local-first files (immediate next steps)

The owner decided this on 7 December 2026 ([decision 0012](../docs/decisions/0012-local-first-markdown-files.md)).
These items come before the remaining Phase 2–7 qualification work and the open D items. Backlog items F1–F11 hold
acceptance and verification.

- **Shape:** one person, one device. `.md` files in a chosen folder are the source of truth, and SQLite is a
  rebuildable index plus history. The same binary runs as a local app or as an installable single-person server.
  Cloud sync is Git, Google Drive, iCloud Drive or Dropbox over the folder. Sharing, people, Mindmax device sync and
  collaboration are hidden, with their code kept.
- **From the comparison with a native Markdown notes app (7 December 2026):** Markdown formats itself as you type
  (F6), every note keeps version history (F5), notes are real folders and files (F3, F4; this replaces the earlier
  "live Markdown copy" idea because the files are now the source), and the Mac app opens any `.md` file in place
  (F7). Downloading the whole folder as a zip is F8. LaTeX math and a typing-speed budget were not chosen for now.
- **Order:** F1 (file format, the owner's answers, storyboards) → F2 (SQLite) → F3 (notes as files) → F4 (outside
  changes). Then F5, F8 and F11. F9 (local app and server variant) and F10 (hide multi-person features) follow F3.
  F6 and F7 can start after F1.
- **Constraints:** never overwrite a file changed outside Mindmax; never rewrite a file Mindmax cannot round-trip;
  no telemetry; external AI stays off until enabled; storyboard before UI; web and Mac parity, with Chromium-only
  web gaps recorded.
