# Begin the application foundation while evaluation gates remain open

12 November 2026 · Accepted for preparatory development, not release qualification

The design and storyboard preceded coding. Phase 0 now has repeatable editor,
meeting-manifest, provider and search experiments, but real language quality,
human recovery review, supported subscription access and application resource fit
remain unqualified. The measured 3.62 GiB database-container peak exceeds the
proposed 3.2 GiB application target. Checkpoint 0 remains open.

P1.1 can begin with a deliberately narrow foundation: a Go process serving the
built React shell, separate liveness/readiness endpoints, explicit transactional
PostgreSQL migrations, and a clean-checkout build and disposable-database smoke
test. These pieces do not select a speech provider, embedding model, ANN index,
agent runtime or a note synchronization representation. No note, audio, account
or AI credential data is accepted by this slice.

The P1.1 dependency on Checkpoint 0 still governs qualification. Starting these
independent implementation pieces does not complete that checkpoint or waive its
criteria. Keep P1.1 open with its implementation evidence until dependencies are
reconciled. The next account and persistence slices require their own reviewed
contracts; do not promote the unauthenticated prototype endpoints into the app.

The initial database migration records only foundation schema metadata. The
search experiment's pinned PostgreSQL 17 image can verify transactions locally;
this is not a production PostgreSQL/pgvector version or capacity decision. Future
packaging must verify supported security patches, architectures, backup/restore
and the complete application resource profile. Docker and native Linux installers
remain Phase 6; Projects remain the first phase after release.
