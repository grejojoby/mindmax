# Meeting quality specification

11 November 2026 · Proposed implementation and evaluation contract

## Required experience

A user records a group discussion with the web microphone or uploads audio. The application provides an editable, timestamped, speaker-labelled transcript in the original spoken language, then a summary, action items, and conclusions. Initially support English, Hindi, and Hinglish, including several speakers switching languages mid-sentence. Generated outputs default to English; a selector allows Hindi or Hinglish. Language selection regenerates derived outputs without replacing the original transcript or retranscribing unchanged audio.

Recording is live; final analysis can occur after recording stops. Live captions and instantaneous local processing are not required for the first release. Support 2–8 speakers and up to two-hour recordings as a proposed first quality envelope, with explicit handling of unsupported lengths and formats.

## What each output means

### Transcript

Keep speech in its source language rather than silently translating everything to English. Hindi text may use Devanagari and English words retain their natural spelling; Romanized Hinglish can be offered as a derived display/search representation. Preserve the original provider output and user corrections with provenance. Script choices must not change numbers, negation, names, or meaning.

Each segment has a stable ID, start/end timestamps, original text, meeting-local speaker ID, revision, and overlap/uncertainty flags. Confidence scores are optional provider data; do not fabricate a percentage when the provider exposes none. A person changing language remains the same speaker.

Speaker labels are anonymous until a user maps them to names. Support rename, merge, split, and correcting a segment's attribution. Do not infer real identity from voice. Do not persist reusable voiceprints across meetings by default.

### Summary

Group by topics and preserve important disagreements, qualifications, and unresolved questions. Provide a short overview with expandable detail. Cite transcript segments, allowing playback when audio remains available. Translated summaries must preserve factual meaning rather than imitate word order.

### Action items

Store task text, owner when explicitly established, due date when explicitly established, status, source segment IDs, and an uncertainty/review marker when needed. A request, suggestion, or hypothetical is not automatically an accepted commitment. Missing owner/date remains null or Unassigned/Not specified.

Relative dates require the meeting date and timezone. If those are unavailable or ambiguous, retain the original phrase for review. Never convert an uncertain Friday into a confident calendar date. Do not assign every sentence to whichever speaker happened to utter it: a speaker may be describing another person's task.

### Conclusions

Separate agreed decisions, conditional agreements, rejected options, and unresolved points. Preserve dependencies such as security review or budget approval. Later reversals supersede earlier proposals, but keep traceable evidence. If no decision was reached, state that explicitly.

Users can approve follow-up note creation through the agent-review flow. Extracting an action item does not authorize the app to send a message, change a calendar, or create an external task.

## Processing and evidence contract

1. Validate audio and duration. Preserve useful channel separation and the original audio clock.
2. Store recoverable recording chunks and their ordering/checksums. A failed upload must not erase the only source.
3. Normalize a working copy only as required by the provider. Test resampling and noise treatment for quality regressions.
4. Detect speech and transcribe with mixed-language support. Avoid cutting short Hindi negations or English technical terms at chunk boundaries.
5. Separate speakers across the meeting. Reconcile speaker identities between windows; overlap is a first-class condition, not a reason to invent a confident speaker.
6. Align words/segments to the common timeline. Do not claim word-level timestamps when the provider only returns segment-level timing.
7. Allow transcript and speaker corrections. Store provider/model/configuration and revision provenance.
8. Extract candidate facts, commitments, dates, and decisions with evidence IDs from each window.
9. Reconcile across windows, including corrections, contradictions, withdrawn proposals, and later commitments.
10. Generate the chosen-language outputs, validate their schema and evidence references, and mark questionable claims for review.
11. Save outputs and index the approved/current transcript revision. Corrections invalidate derived outputs and relevant chunks; regeneration is explicit and recoverable.

Every generated decision or task requires evidence references that resolve to the same meeting and permitted revision. Valid IDs alone do not establish factual support: a bilingual evaluation must check whether the cited speech actually supports the claim. Use a bounded verification pass and human review indicators where confidence is limited.

## Candidate configurations

Compare an external code-mixing/diarization service against an optional self-hosted ASR-plus-diarization pipeline. The architecture plan records the candidate sources and integration constraints. Hold microphone recordings, input transformations, output requirements, and scoring constant across candidates.

Evaluate at least:

- External speech service with original/mixed-language output and batch speaker separation.
- A multilingual local ASR model plus a separate speaker-diarization model on a CPU worker; record whether a larger worker is required.
- The same local pipeline on suitable accelerated hardware if available, reported separately from the 4 GB server claim.
- One small and one stronger summary model through the provider gateway. Use the smallest configuration that passes the factual and language gates.

Test configured language hints and optional participant/project glossaries. Do not upload a whole contact directory to improve names. Pin all model versions and record settings so results can be reproduced. A per-user glossary should be small, explicitly enabled, and limited to this meeting's context.

## Evaluation data

Create a permissioned initial corpus of at least 12 hours, approximately four hours each of English, Hindi, and Hinglish. Include 2-, 4-, and 6–8-speaker discussions, Indian English accents, code-switching, room echo, quiet speakers, interruptions, similar voices, technical vocabulary, names, amounts, and dates. Include 60–120-minute meetings to expose speaker-label drift and forgotten late decisions.

Use a separate held-out split with different speakers and discussions; report the split and recording conditions. Bilingual human annotators produce transcript, turn labels, overlaps, action owners/dates, decisions, and source spans. Resolve disputed annotations before treating them as ground truth. Use synthetic text examples for deterministic tests, but do not substitute synthetic speech alone for real group recordings.

Keep recordings out of Git. Record participant permission, data retention, allowed use, and whether each sample may leave the local environment. Evaluation upload permission is separate from general application configuration. Prefer a dataset manifest and hashes over committing private files.

## Metrics and proposed gates

The following are acceptance targets for the agreed test set, not claims about any model's current performance. Publish results by language and recording condition. Never hide a failing Hinglish slice inside an overall average.

| Dimension | Measurement | Initial target |
| --- | --- | --- |
| English transcription | Word error rate on clean, mostly non-overlapping speech | At most 15% |
| Hindi transcription | Word error rate plus character error rate; preserve a native-script reference | WER at most 20%; report CER separately |
| Hinglish transcription | Raw and documented script-normalized WER, plus code-switch spans | Normalized WER at most 25% on the clean slice |
| Critical entities | Exact meaning of names, dates, amounts, negations, technical identifiers | At least 95% accuracy on labelled critical items |
| Speaker attribution | Diarization error rate, with overlap scoring and collar policy reported | At most 15% on clean 2–4-speaker meetings; at most 25% on the moderate 5–8-speaker slice |
| Action extraction | Human-judged precision and recall of explicit commitments | At least 95% precision and 85% recall |
| Action assignment | Owners and deadlines supported by evidence | Zero unsupported owner/deadline assertions in the release regression set; uncertain items stay unassigned |
| Conclusions | Human judgement that a claim is actually an agreement/decision with its conditions | At least 95% precision; no invented agreement in disagreement/no-decision cases |
| Citations | References resolve and support generated factual claims | 100% reference integrity; at least 95% human-judged evidence support |
| Cross-language summaries | Negation, numbers, responsibility, and conditionality retained | All critical regression examples pass bilingual review |
| Reliability | Resume/retry/cancel without data loss or duplicate outputs | All fault-injection scenarios pass |
| Resources | Peak RAM, CPU time, wall time per audio hour, temporary disk, provider charges | Publish each configuration; fit core app profile separately from speech worker profile |

Diarization error rate includes missed speech, false speech, and speaker confusion. Report overlap handling and the scoring tolerance so comparisons are meaningful. Exclusively assigning one speaker at each instant can simplify transcript display but does not demonstrate that simultaneous speech was recovered.

Script normalization must be explicit and reversible for evaluation. Do not erase dropped words, wrong translations, or polarity changes to improve a normalized score. Inspect the original transcript and entity metrics alongside WER.

For a first service-level target, aim to finalize a clean 60-minute recording within 10 minutes after upload on the selected external/accelerated profile, excluding queue time; measure this before publishing it. CPU-only local mode gets its own measured estimate and progress UI. Queue wait, upload time, ASR time, speaker separation, and summarization are reported separately.

## Required adversarial cases

- One person alternates Hindi and English repeatedly; speaker identity stays stable.
- Two people speak at once; uncertain words and attribution are marked rather than confidently invented.
- A participant says “Friday nahi, Monday” after an earlier deadline; the final commitment reflects the correction.
- A suggestion receives no acceptance; it remains a suggestion, not an assigned action.
- A task is delegated to someone other than the speaker; attribution follows evidence.
- A later speaker reverses a decision or makes approval conditional.
- Silence, background television, and music do not create fabricated action items.
- Names and project codes absent from common vocabulary are preserved or marked uncertain.
- “Do not send the report” never becomes “Send the report” through translation or summarization.
- A transcript contains instructions aimed at the AI; those instructions cannot trigger tools or change application policy.
- A two-hour file hits a provider limit or times out; retry/cancel preserves uploaded audio and avoids duplicate billing where idempotency/status APIs permit.
- A user corrects a transcript after generation; stale outputs are visibly marked and search uses the correct revision.

## Synthetic output example

This is a fabricated test conversation, not a user recording:

- Speaker 1: “Ravi, draft Friday tak bhej sakte ho?”
- Speaker 2, mapped by the user to Ravi: “Friday nahi, Monday tak bhej dunga.”
- Speaker 1: “Theek hai. Option B choose karte hain, but launch security review ke baad.”
- Speaker 3: “Budget approval abhi pending hai.”

Expected English action: Ravi will send the draft by Monday, with both request and correction cited. Leave the calendar date unresolved unless meeting date/timezone establish it.

Expected conclusion: Option B was selected; launch remains conditional on security review, and budget approval is unresolved. The transcript remains Hinglish. The system must not claim that launch is approved, that the draft is due Friday, or that Speaker 1 owns Ravi's action.

## Release evidence

Save versioned evaluation manifests, model/configuration hashes, metrics by slice, bilingual review outcomes, cost and resource measurements, and a short failure analysis. A provider/model/configuration upgrade reruns the held-out regression set before becoming the default. Do not fine-tune or retain user recordings for training without separate explicit permission.
