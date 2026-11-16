# Nested navigation verification

16 November 2026 · Preparatory P1.4 implementation

The existing notes mockup/storyboard and the
[navigation mockup](../design/notes-navigation.html) were reviewed before UI
implementation. The [navigation contract](../navigation-contract.md) defines
separate hierarchy/favorite/recent metadata, bounded lists and hierarchy moves.
Parallel Sol/Terra implementation and independent review resolved stale-mode,
pagination and stale-move UI issues before integration.

## Automated checks

- Full Go race tests and vet passed. The navigation integration tests also ran
  against a disposable PostgreSQL database with `-race`.
- Migration from the actual version-4 schema preserved existing note content,
  revisions and latest save receipts, initializing root/nonfavorite/unvisited
  navigation metadata. A composite foreign key enforces same-owner/workspace
  parents. Membership locks serialize content writes, moves and revocation.
- Database tests cover two-account isolation, pagination, concurrent opposite
  moves, stale-parent rejection, idempotent move replay, self/descendant cycles,
  the 32-level limit including subtree height, favorites and recent-50 ordering.
- `scripts/navigation_smoke.py` passed real API move, hierarchy, favorite, explicit
  view and process-restart checks. Content GET bytes and old exact save retries
  stayed identical after metadata changes.
- Foundation, account and notes smoke suites also passed with migration 5; their
  independently owned databases and anonymous volumes were removed.
- All 22 web tests, type checking and the production build passed. The configured
  npm audit mirror timed out; the public npm audit endpoint then reported zero
  known vulnerabilities. No dependency was added by this slice.

## Browser checks

A separate disposable account held two synthetic notes. The browser favorited a
note, moved it under another note, expanded the resulting hierarchy and opened
the parent through its breadcrumb. Favorites and Recent showed the expected
entries; clicking the selected Favorites mode again retained its list.

A self move returned a useful error and retained the Move dialog. Cancel restored
focus to Move. At 320 CSS pixels the editor measured body/viewport width 320/320.
The notes drawer opened and Escape closed it, restoring focus to its trigger.
Arrow Down moved focus between visible note entries, and Home returned to the
first entry without interfering with editor shortcuts.
No test notes or account were added to the user's deployment.

The local ARM64 Docker app was rebuilt and is healthy on port 9766. The web page,
liveness and readiness returned 200, and `mindmax_postgres-data` is retained. A
private SQL backup and previous application image were saved before migration.
This does not constitute a full backup-restore or production-capacity exercise.

## Boundaries

This is personal note organization. Sharing/inherited permissions, Projects,
attachments, manual ordering and offline hierarchy changes remain later work.
Recent is capped at the latest 50 visits; roots/children/favorites paginate by
UUID. Content saving retains its previous revision protocol. Phase 0 language,
resource and recovery qualification remains open; this is not a release claim.
