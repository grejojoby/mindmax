# Account onboarding verification

## 13 November update: password retry feedback

Reproduced the reported behavior with synthetic data: a 12-character password
followed by a 13-character password left the same generic error on screen, with
zero setup requests and an enabled submit button. A valid correction succeeded
on the original build. The observed problem was stale, uninformative validation
feedback rather than a permanently blocked request.

The form now shows the current character count, focuses the password field after
invalid submission, and derives a field-specific error from the edited value.
The error updates immediately and disappears when valid. Editing also clears
ordinary request errors while preserving the already-configured recovery action.
The server's 15–128-character password requirement is unchanged.

Fourteen client tests and the production build passed. New regression cases cover
successive corrections, both length boundaries and Unicode code-point counting.
In a disposable browser/database flow, 12→13 characters changed the remaining
count from three to two; a valid correction cleared the error and invalid-field
attribute before submission. A subsequent server 422 for a blank workspace was
corrected and retried successfully without reload: exactly two HTTP setup requests
(422 then 201), followed by the account-ready screen. No real account credentials
were used or copied into test artifacts. Independent review found no remaining
actionable issue; the locked dependency audit reported zero known vulnerabilities.

## 13 November update: browser-only setup

At the user's request, the setup key, server command and key validation were
removed. The current form accepts only name, email, password and workspace name.
The first successful submission becomes the installation owner and closes setup.
The revised mockup/storyboard preceded the UI change.

Go race tests and vet passed, along with both disposable database smoke suites
and all eleven web tests. The new version-2-to-3 migration test compared every
retained account, workspace, membership and session field before and after the
upgrade, then verified the old session cookie and password sign-in still work.
Concurrent setup produced exactly one 201 and one 409; repeated setup was
rejected. Existing Origin/Host, password, expiry and revocation checks still pass.

A separate browser test created an account using the four visible fields and
reached the account-ready screen without a server command. The running deployment
was rebuilt on port 9766 with its existing database volume. No test owner was
created in the real installation. The npm audit reported zero known issues.

The record below describes the original 12 November implementation; its key-related
checks are historical and no longer describe the current setup flow.

## Initial implementation

12 November 2026 · Preparatory P1.2 implementation, not a production release

The requested landing-page flow now includes first-account creation, returning
sign-in, sign-out and an account/workspace overview. The
[mockup](../design/onboarding.html) and [storyboard](../design/onboarding-storyboard.md)
preceded UI implementation. Independent Sol and Terra reviews covered the API,
session handling and responsive form. See the
[account boundary decision](../decisions/0003-account-onboarding.md) and
[getting-started instructions](../getting-started.md).

## Automated evidence

- Go race tests and vet passed for the application. The identity lifecycle test
  also ran against a newly owned disposable PostgreSQL database with `-race`.
- `scripts/auth_smoke.py` passed against the real binary: missing/incorrect,
  rotated and expired setup keys; weak password rejection; two simultaneous
  setup requests with exactly one success; repeated setup and configured-key
  refusal; cookie attributes; Host/Origin rejection; logout and copied-cookie
  revocation; normalized email sign-in; session expiry; refresh and process
  restart persistence; and terminal rate-limit rejection.
- `scripts/smoke.py` passed the expanded migration fixtures, concurrent/repeated
  migration, drift/newer-version/gap checks, embedded assets, database interruption
  and recovery, and graceful shutdown. Seven scratch cleanup unit tests passed.
- Eleven web tests passed, including malformed session responses, aborted/stalled
  requests and response bodies, safe setup failure, and malformed logout success.
  Type checking and production web builds passed.
- The npm audit of the pinned runtime and development dependencies reported zero
  known vulnerabilities through the configured public-package mirror. No new
  dependency was added.

All database tests used uniquely labelled, disposable containers with synthetic
identities; owned containers and anonymous volumes were removed. The real local
installation was not claimed by a test account. No external AI service was called.

## Browser and deployment evidence

Browser checks used a separate local app/database: landing CTA, labelled setup
fields, rejected setup-key error with retained entries, successful creation,
welcome details, reload persistence, sign-out returning to sign-in, rejected
password with retained email, and successful returning sign-in. Keyboard
focus moves to the new screen heading. A 320-pixel dark-mode layout check prompted
removal of the fixed body minimum width and added wrapping for setup instructions.
The deployed form then measured body/viewport width 305/305 CSS pixels inside a
320-pixel window with a scrollbar, with no horizontal overflow.

The combined application image was rebuilt for the local ARM64 Docker deployment
on port 9766; the existing PostgreSQL volume is retained. The public installation
is left ready for the user to create their own account. The deployed landing page,
liveness, readiness and anonymous session check returned 200; Docker reported the
app healthy with the existing `mindmax_postgres-data` volume. Broader native-host/TLS
proxy qualification, password recovery, team invitations, account export/deletion,
notes and AI remain later work. Phase 0 and the P1.1 dependency gate are not waived.
