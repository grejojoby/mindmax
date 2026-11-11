# Meeting evaluation corpus

11 November 2026 · P0.2 groundwork · **Real corpus and bilingual review pending**

The executable contract is [evals/meetings](../../evals/meetings/README.md). It
implements metadata and annotation integrity checks for the proposed
[meeting-quality specification](../meeting-quality.md). There are no real
recordings or model measurements in this change. Do not mark P0.2 complete from
the synthetic example or use its checks as evidence that a model meets a gate.

## Permissions and private storage

Keep real audio, transcripts, consent documents, participant mappings, annotation
reviews, manifests containing private speech, and evaluation reports outside Git.
Commit only schemas, code, and clearly fabricated fixtures. The directory ignore
rules are a backstop, not a complete detector of private files or formats.

Obtain permission from all participants before adding a real meeting. Record
`participant_consent: granted`, an opaque `consent_record_ref`, explicit
`allowed_uses`, `local_processing`, separate `external_audio` and `external_text`
booleans, a finite `retention_days`, and an opaque `permission_record_ref`. Keep the
actual signed permission and participant roster in controlled private storage.
Evaluation permission never implies training permission. General application
provider settings never override sample-specific permissions. Renew consent when
use changes; remove revoked samples from future manifests and private storage per
the agreed retention/deletion procedure. The validator checks declarations, not
legal sufficiency, revocation state, or deletion scheduling.

A recording is referenced by relative local `source.path` and a SHA-256 of the
original bytes. Use opaque filenames. Hash bytes before transcription or other
transformations; derived versions need a separately tracked provenance record.
Do not use web URLs. Use `--asset-root` to check bytes privately. This validator
has no network calls, upload path, model integrations, or data collection step.

## Splits and anonymous identities

Each meeting has a stable `id`, `discussion_id`, and `train`, `dev`, or `heldout`
split. Speakers have meeting-local `id` values and corpus-wide opaque
`participant_id` values (`p-` plus 16 random hexadecimal characters). Use randomly
assigned participant IDs, not names, email addresses, voiceprints, or hashes of
names. Maintain the cross-meeting participant registry privately. Reuse the same
opaque ID for the same participant across meetings so leakage checks work.
Never rotate a person's ID to make a heldout split appear independent.

Heldout speakers and discussions must be disjoint from both train and dev.
Duplicate source hashes cannot inflate coverage. IDs and references are checked
mechanically; a reviewer must verify that aliases, repeated discussion content,
or relabelled files do not evade isolation. Sharing a train/dev participant does
not by itself violate the heldout boundary. Keep heldout data out of tuning.

## Collection targets and coverage

The pilot target is at least 12 hours of real permissioned audio: at least four
hours each of English, Hindi, and Hinglish. Synthetic text contributes zero hours.
For an executable interpretation of the long-meeting requirement, v1 requires at
least one 60–120 minute meeting and one heldout meeting in each language. These
are corpus targets, not measured performance claims. The supported envelope is
2–8 speakers and no more than 120 minutes per meeting.

Across the real corpus, include 2-, 4-, and 6–8-speaker groups; Indian English,
room echo, quiet speakers, interruptions, similar voices, technical vocabulary,
names, amounts, dates, overlap, and code-switching. Conditions are explicit labels;
overlap and code-switching also need annotated spans. Keep clean and challenging
slices identifiable. Include silence/background media adversarial cases when
building the release regression set. Do not hide missing language coverage in
an overall average. The report lists missing slices and real hours by language.

Normal validation can pass while pilot coverage is incomplete. `--require-pilot`
fails until coverage, private file/hash checks, and declared bilingual annotation
review all pass. A valid permission declaration, label, or review-record reference
is not proof that the label or cited speech is correct; humans must verify it.

## Annotation and adjudication

Copy the versioned annotation template into the private meeting manifest. Each
annotation snapshot and all its turns share a positive `revision`. Regenerating
references after corrections requires a new snapshot; this contract cannot mix
stale turn revisions with current evidence. A citation is a turn ID scoped to its
meeting and revision; cross-meeting IDs cannot resolve.

Annotators retain original speech (Devanagari for native-script Hindi where
appropriate), language labels, meeting-local speaker labels, start/end seconds
on the original audio clock, uncertainty, overlapping turns, and mixed-language
spans. A person switching languages keeps the same speaker ID. Overlap spans
must be supported by simultaneous flagged turns from at least two speakers.
A code-switch span must fit inside a mixed-language turn by that same speaker.
All spans must satisfy `0 <= start < end <= duration`.

Actions include text, nullable owner, owner evidence, nullable spoken deadline and
normalized date, deadline evidence, uncertainty, and source turn IDs. An owner or
deadline assertion needs citations. Preserve relative speech such as “Friday nahi,
Monday”; leave `normalized_date` null without a known meeting date and IANA
timezone. Even with that context, normalize only when the spoken date is actually
unambiguous. The validator checks date format and prerequisites; bilingual humans
check that evidence supports responsibility, negation, acceptance, and dates.
A suggestion is not automatically a commitment; an absent owner remains null.

Conclusions are `agreed`, `conditional`, `rejected`, or `unresolved`, with explicit
conditions, uncertainty, evidence, and any `supersedes_ids` identifying earlier
conclusions in the same meeting. Reversals must cite later turns. Preserve both
the earlier proposal and the reversal. Human review verifies that disagreement
was not converted into consensus and that conditions were not dropped.

Bilingual annotators review all three language forms, compare labels against the
audio, and resolve disputes before setting `review_status: bilingual_adjudicated`
and a private `review_record_ref`. Keep reviewer identities and disagreement logs
private. Automated reference integrity does not establish semantic support.

## Remaining P0.2 work and later qualification

Collect and hash the consented real corpus, establish the private identity/consent
registry, fill missing language/condition/length/speaker slices, designate heldout
speakers and discussions, annotate real speech, and complete bilingual dispute
resolution. Run the private manifest with file verification and the pilot gate.
Those steps are pending; no new recordings or participant outreach are requested
by this scaffold.

P0.3 then needs pinned external/local speech and summary candidates, configuration
hashes, original and normalized transcript metrics by language/condition, entity
and diarization scoring policy, human action/conclusion/citation support scores,
critical translation regressions, measured cost/time/RAM/disk, and failure analysis.
Release qualification additionally requires all applicable meeting-quality gates,
including recovery, cancellation, correction invalidation, and adversarial cases.
The manifest validator deliberately reports model/release qualification as
`not_evaluated`; a covered corpus alone cannot qualify any pipeline.
