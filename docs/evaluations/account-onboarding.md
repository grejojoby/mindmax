# Account onboarding verification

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
