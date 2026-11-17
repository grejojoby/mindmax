# Published GitHub roadmap

117 canonical task issues published to [grejojoby/mindmax](https://github.com/grejojoby/mindmax/issues) and verified at 2026-11-11T06:55:23Z. All canonical issues remain open. Issue publication does not mean application implementation is complete.

The order is design work, first-release P0–P6, then Projects in P7, followed by native clients and the other later scopes. Provider eligibility gates and future-release boundaries remain explicit in the issues.

Sources: [issue manifest](../../tasks/github-issues.json), [publication receipt](publication.json), [publication/reconciliation guide](../github-issue-plan.md), [implementation plan](../../tasks/plan.md), and [design review](../design/index.html).

Verification covered the complete paginated marker inventory and a direct API read of every canonical issue: exact titles/bodies, unique stable markers, source links, dependency links, and open state.

Publication correction: [#40](https://github.com/grejojoby/mindmax/issues/40) was an accidental duplicate and is closed as not planned, with its original task body retained and machine marker removed. [#41](https://github.com/grejojoby/mindmax/issues/41) is the canonical open P5.1 task. The receipt records this correction separately; no implementation task was closed as complete.

## Design first

- [[D0.1] Produce section-specific interface mockups](https://github.com/grejojoby/mindmax/issues/1)
- [[D0.2] Storyboard the main knowledge and meeting journeys](https://github.com/grejojoby/mindmax/issues/2)
- [[D0.3] Review responsive layouts and failure states](https://github.com/grejojoby/mindmax/issues/3)

## Phase 0 — Resolve costly uncertainties

- [[P0.1] Evaluate the editor and offline recovery model](https://github.com/grejojoby/mindmax/issues/4)
- [[P0.2] Assemble the meeting evaluation manifest](https://github.com/grejojoby/mindmax/issues/5)
- [[P0.3] Compare speech pipelines](https://github.com/grejojoby/mindmax/issues/6)
- [[P0.4] Benchmark retrieval representations](https://github.com/grejojoby/mindmax/issues/7)
- [[P0.5] Validate provider connections](https://github.com/grejojoby/mindmax/issues/8)
- [[CP0] Accept phase 0 release evidence](https://github.com/grejojoby/mindmax/issues/9)

## Phase 1 — Own and edit notes

- [[P1.1] Establish the runnable application skeleton and contract checks](https://github.com/grejojoby/mindmax/issues/10)
- [[P1.2] Create and authenticate a local account](https://github.com/grejojoby/mindmax/issues/11)
- [[P1.3] Create and save one rich note end to end](https://github.com/grejojoby/mindmax/issues/12)
- [[P1.4] Navigate and organize notes](https://github.com/grejojoby/mindmax/issues/13)
- [[P1.5] Attach and retrieve a private file](https://github.com/grejojoby/mindmax/issues/14)
- [[P1.6] Restore a note revision and recover deleted notes](https://github.com/grejojoby/mindmax/issues/15)
- [[CP1] Accept phase 1 release evidence](https://github.com/grejojoby/mindmax/issues/16)

## Phase 2 — Work offline, share, and migrate

- [[P2.1] Persist notes and pending changes on device](https://github.com/grejojoby/mindmax/issues/17)
- [[P2.2] Synchronize pending changes safely](https://github.com/grejojoby/mindmax/issues/18)
- [[P2.3] Resolve stale and deleted-device state](https://github.com/grejojoby/mindmax/issues/19)
- [[P2.4] Share a note read-only](https://github.com/grejojoby/mindmax/issues/20)
- [[P2.5] Import Markdown folders](https://github.com/grejojoby/mindmax/issues/21)
- [[P2.6] Import a Notion export](https://github.com/grejojoby/mindmax/issues/22)
- [[P2.7] Export portable and native archives](https://github.com/grejojoby/mindmax/issues/23)
- [[CP2] Accept phase 2 release evidence](https://github.com/grejojoby/mindmax/issues/24)

## Phase 3 — Find information efficiently

- [[P3.1] Implement provider capability and privacy settings](https://github.com/grejojoby/mindmax/issues/25)
- [[P3.2] Search current authorized text](https://github.com/grejojoby/mindmax/issues/26)
- [[P3.3] Index changed semantic chunks](https://github.com/grejojoby/mindmax/issues/27)
- [[P3.4] Return hybrid results and source citations](https://github.com/grejojoby/mindmax/issues/28)
- [[P3.5] Answer a question from selected sources](https://github.com/grejojoby/mindmax/issues/29)
- [[CP3] Accept phase 3 release evidence](https://github.com/grejojoby/mindmax/issues/30)

## Phase 4 — Capture multilingual discussions

- [[P4.1] Record microphone audio recoverably](https://github.com/grejojoby/mindmax/issues/31)
- [[P4.2] Upload existing recordings and create durable jobs](https://github.com/grejojoby/mindmax/issues/32)
- [[P4.3] Produce a timestamped multi-speaker transcript](https://github.com/grejojoby/mindmax/issues/33)
- [[P4.4] Correct transcript text and speaker labels](https://github.com/grejojoby/mindmax/issues/34)
- [[P4.5] Generate evidence-backed summaries](https://github.com/grejojoby/mindmax/issues/35)
- [[P4.6] Extract action items](https://github.com/grejojoby/mindmax/issues/36)
- [[P4.7] Extract conclusions and unresolved points](https://github.com/grejojoby/mindmax/issues/37)
- [[P4.8] Apply meeting retention and regeneration](https://github.com/grejojoby/mindmax/issues/38)
- [[CP4] Accept phase 4 release evidence](https://github.com/grejojoby/mindmax/issues/39)

## Phase 5 — Act with approval

- [[P5.1] Expose scoped read and proposal tools](https://github.com/grejojoby/mindmax/issues/41)
- [[P5.2] Review and apply a proposal](https://github.com/grejojoby/mindmax/issues/42)
- [[P5.3] Connect supported API routers](https://github.com/grejojoby/mindmax/issues/43)
- [[P5.4] Add eligible Codex/ChatGPT access](https://github.com/grejojoby/mindmax/issues/44)
- [[P5.5] Add eligible Claude subscription access](https://github.com/grejojoby/mindmax/issues/45)
- [[P5.6] Add Cursor SDK access](https://github.com/grejojoby/mindmax/issues/46)
- [[P5.7] Bound and observe agent runs](https://github.com/grejojoby/mindmax/issues/47)
- [[CP5] Accept phase 5 release evidence](https://github.com/grejojoby/mindmax/issues/48)

## Phase 6 — Reliable self-hosting

- [[P6.1] Package the baseline Docker deployment](https://github.com/grejojoby/mindmax/issues/49)
- [[P6.2] Package the native Linux service](https://github.com/grejojoby/mindmax/issues/50)
- [[P6.3] Implement and test backup/restore and upgrades](https://github.com/grejojoby/mindmax/issues/51)
- [[P6.4] Meet resource and accessibility gates](https://github.com/grejojoby/mindmax/issues/52)
- [[P6.5] Prepare open-source publication](https://github.com/grejojoby/mindmax/issues/53)
- [[CP6] Accept phase 6 release evidence](https://github.com/grejojoby/mindmax/issues/54)

## Phase 7 — Projects, first post-release

- [[P7.1] Create and navigate personal projects](https://github.com/grejojoby/mindmax/issues/55)
- [[P7.2] Nest and move notes within project boundaries](https://github.com/grejojoby/mindmax/issues/56)
- [[P7.3] Capture and review meetings inside projects](https://github.com/grejojoby/mindmax/issues/57)
- [[P7.4] Scope project sharing search and AI context](https://github.com/grejojoby/mindmax/issues/58)
- [[P7.5] Synchronize project structure and membership offline](https://github.com/grejojoby/mindmax/issues/59)
- [[P7.6] Import and export complete project archives](https://github.com/grejojoby/mindmax/issues/60)
- [[P7.7] Refine responsive project journeys](https://github.com/grejojoby/mindmax/issues/61)
- [[CP7] Accept the first post-release Projects milestone](https://github.com/grejojoby/mindmax/issues/62)

## Later — macOS native client

- [[L1.1] Choose macOS editor architecture with fidelity evidence](https://github.com/grejojoby/mindmax/issues/63)
- [[L1.2] Ship macOS shell and secure server connection](https://github.com/grejojoby/mindmax/issues/64)
- [[L1.3] Persist and synchronize macOS notes offline](https://github.com/grejojoby/mindmax/issues/65)
- [[L1.4] Capture microphone meetings on macOS](https://github.com/grejojoby/mindmax/issues/66)
- [[L1.5] Add explicit macOS system-audio capture](https://github.com/grejojoby/mindmax/issues/67)
- [[L1.6] Search downloaded notes locally on macOS](https://github.com/grejojoby/mindmax/issues/68)
- [[L1.7] Evaluate optional on-device macOS speech](https://github.com/grejojoby/mindmax/issues/69)
- [[L1.8] Package and update the macOS client](https://github.com/grejojoby/mindmax/issues/70)

## Later — iPhone and iPad clients

- [[L2.1] Prove iPhone and iPad editor fidelity](https://github.com/grejojoby/mindmax/issues/71)
- [[L2.2] Build secure native iPhone and iPad navigation](https://github.com/grejojoby/mindmax/issues/72)
- [[L2.3] Make iOS and iPadOS offline changes durable](https://github.com/grejojoby/mindmax/issues/73)
- [[L2.4] Import content through iOS and iPadOS share extensions](https://github.com/grejojoby/mindmax/issues/74)
- [[L2.5] Record meetings with iOS and iPadOS platform APIs](https://github.com/grejojoby/mindmax/issues/75)
- [[L2.6] Search downloaded notes on iPhone and iPad](https://github.com/grejojoby/mindmax/issues/76)
- [[L2.7] Evaluate optional on-device mobile speech](https://github.com/grejojoby/mindmax/issues/77)
- [[L2.8] Localize shared interface copy for Hindi](https://github.com/grejojoby/mindmax/issues/78)
- [[L2.9] Release and update iPhone and iPad clients](https://github.com/grejojoby/mindmax/issues/79)

## Later — Team collaboration

- [[L3.1] Choose team collaboration protocol and migration](https://github.com/grejojoby/mindmax/issues/80)
- [[L3.2] Introduce teams and explicit membership lifecycle](https://github.com/grejojoby/mindmax/issues/81)
- [[L3.3] Enforce richer team note permissions](https://github.com/grejojoby/mindmax/issues/82)
- [[L3.4] Synchronize simultaneous team edits](https://github.com/grejojoby/mindmax/issues/83)
- [[L3.5] Add permission-aware note comments](https://github.com/grejojoby/mindmax/issues/84)
- [[L3.6] Organize teamspaces without implicit exposure](https://github.com/grejojoby/mindmax/issues/85)
- [[L3.7] Audit team changes and verify collaborative recovery](https://github.com/grejojoby/mindmax/issues/86)

## Later — Collections and databases

- [[L4.1] Add typed lightweight database collections](https://github.com/grejojoby/mindmax/issues/87)
- [[L4.2] Edit and import collection rows safely](https://github.com/grejojoby/mindmax/issues/88)
- [[L4.3] Add saved table and board views](https://github.com/grejojoby/mindmax/issues/89)
- [[L4.4] Add permission-aware relations between collections](https://github.com/grejojoby/mindmax/issues/90)
- [[L4.5] Evaluate formulas in a bounded typed runtime](https://github.com/grejojoby/mindmax/issues/91)
- [[L4.6] Compute relation rollups incrementally](https://github.com/grejojoby/mindmax/issues/92)
- [[L4.7] Add calendar and chart collection views](https://github.com/grejojoby/mindmax/issues/93)

## Later — Documents, OCR, and connectors

- [[L5.1] Extract document text through sandboxed jobs](https://github.com/grejojoby/mindmax/issues/94)
- [[L5.2] Run OCR for scanned pages and images](https://github.com/grejojoby/mindmax/issues/95)
- [[L5.3] Cite document pages in retrieval and answers](https://github.com/grejojoby/mindmax/issues/96)
- [[L5.4] Establish external connector permission contract](https://github.com/grejojoby/mindmax/issues/97)
- [[L5.5] Connect Google Drive documents with source ACLs](https://github.com/grejojoby/mindmax/issues/98)
- [[L5.6] Connect Notion pages incrementally](https://github.com/grejojoby/mindmax/issues/99)
- [[L5.7] Operate connector sync budgets and revocation](https://github.com/grejojoby/mindmax/issues/100)
- [[L5.8] Evaluate browser-assisted call audio capture](https://github.com/grejojoby/mindmax/issues/101)
- [[L5.9] Evaluate live multilingual meeting captions](https://github.com/grejojoby/mindmax/issues/102)
- [[L5.10] Define optional mail and calendar product boundaries](https://github.com/grejojoby/mindmax/issues/103)

## Later — Hosted service and operations

- [[L6.1] Validate commercial AI connection eligibility](https://github.com/grejojoby/mindmax/issues/104)
- [[L6.2] Provision and isolate hosted tenants](https://github.com/grejojoby/mindmax/issues/105)
- [[L6.3] Add hosted storage and usage quotas](https://github.com/grejojoby/mindmax/issues/106)
- [[L6.4] Introduce shared object storage for blobs](https://github.com/grejojoby/mindmax/issues/107)
- [[L6.5] Run background workers independently](https://github.com/grejojoby/mindmax/issues/108)
- [[L6.6] Scale application replicas and database connections](https://github.com/grejojoby/mindmax/issues/109)
- [[L6.7] Implement hosted billing and entitlements](https://github.com/grejojoby/mindmax/issues/110)
- [[L6.8] Operate managed backups and disaster recovery](https://github.com/grejojoby/mindmax/issues/111)
- [[L6.9] Add abuse controls and safe service limits](https://github.com/grejojoby/mindmax/issues/112)
- [[L6.10] Prepare hosted support and incident operations](https://github.com/grejojoby/mindmax/issues/113)
- [[L6.11] Support enterprise single sign-on](https://github.com/grejojoby/mindmax/issues/114)
- [[L6.12] Provision enterprise accounts with SCIM](https://github.com/grejojoby/mindmax/issues/115)
- [[L6.13] Schedule bounded reviewable agent workflows](https://github.com/grejojoby/mindmax/issues/116)
- [[L6.14] Evaluate specialized vector infrastructure only at measured limits](https://github.com/grejojoby/mindmax/issues/117)
- [[L6.15] Accept hosted release readiness evidence](https://github.com/grejojoby/mindmax/issues/118)

## Later editor enhancements

These three follow-ups are separate from the 117 canonical roadmap issues. Core notes, files, recovery and automatic local saving/outbox retry have implementation evidence; full P2.2 server change cursors are next, and P7 Projects remains the first post-release phase. See the [follow-up manifest](../../tasks/editor-followups.json) and [publication receipt](editor-followups.json).

- [[UI1.1] Add contextual selection formatting](https://github.com/grejojoby/mindmax/issues/119)
- [[UI1.2] Add block handles and safe reordering](https://github.com/grejojoby/mindmax/issues/120)
- [[UI1.3] Add touch-first block insertion](https://github.com/grejojoby/mindmax/issues/121)

## Recovery follow-up

This task is separate from the117 canonical roadmap issues. Reversible Trash
keeps notes/files until restored; it does not claim permanent erasure.
[Follow-up manifest](../../tasks/recovery-followups.json) · [Publication receipt](recovery-followups.json).

- [[R1.1] Remove notes and files permanently with reference-safe cleanup](https://github.com/grejojoby/mindmax/issues/122)
