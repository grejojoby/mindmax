# Application foundation verification

12 November 2026 · P1.1 implementation evidence; release qualification remains open

The application now builds one Go executable containing its React welcome shell.
The shell offers a real readiness check and retry; it does not accept account,
note, audio or provider credential data. HTTP, database and web work were developed
in parallel using Sol/Terra, reviewed across agents, then integrated. The
[development guide](../development.md) documents the available commands and limits.

## Verified behavior

- A fresh detached checkout passed Go race tests before any web build. The build
  script then installed the pinned dependencies with scripts disabled, type-checked
  React, produced assets and built the executable. The checkout stayed clean.
- Go race tests and vet passed on the integrated tree, including existing server
  and provider experiments. Four web request-contract tests passed. npm's install
  audit reported zero known vulnerabilities; this is not a supply-chain guarantee.
- A newly created PostgreSQL 17.8 test container passed actual transaction rollback,
  concurrent/repeated migrations, checksum mismatch, missing-version and
  newer-version checks. The pool/TLS configuration checks also passed.
- The built binary reported liveness 200 and readiness 503 before migration,
  readiness 200 after explicit migration, and liveness 200/readiness 503 while
  PostgreSQL was stopped. After restart it reconnected and reported readiness 200
  with the existing migration ledger. SIGTERM produced a clean exit.
- Bundled HTML/JavaScript were served by Go. Unknown APIs, missing assets and private
  paths returned 404. Header, method, HEAD, timeout, redaction, concurrent asset
  requests and asset-path contracts have unit checks. Removing the asset-path guard made
  its regression test fail; it was restored.
- Seven smoke-runner tests cover startup timeout/failure, exact ownership checks,
  cleanup by immutable container ID and credential redaction. An initial real run
  exposed Docker's automatically assigned host port changing after restart. The
  test now explicitly pins a free loopback port and passed the complete scenario.
  The test also waits for TCP readiness, not the image's temporary initialization
  server. Only owned containers and their anonymous volumes are removed.

## Browser checks

The built binary was inspected in Aside/Chromium 154 on macOS, using an empty
migrated scratch database. Measured viewport widths of 1440, 1024, 768 and 320 CSS
pixels matched document widths, with no horizontal overflow. The retry control
was 44 CSS pixels high at each width. Light/dark backgrounds matched the design
tokens. The observed page resource entries were all from the local app origin.

Skip-to-workspace moved focus to the main landmark; Tab reached the retry button.
Enter completed a real readiness check. Review caught a focus loss caused by
temporarily disabling the button. The fixed control uses `aria-disabled` plus an
activation guard and retains button focus and a visible solid outline after the
request. The pending state is announced through the existing live region.
Holding one browser request, then repeating Enter, Space and a forced pointer
activation, produced exactly one request; releasing it preserved focus and returned
the control to its enabled state. The hold was test instrumentation in the browser;
the released request still reached the real local readiness endpoint.

These are recorded browser checks, not a screen-reader audit or an automated
production-web end-to-end suite. Native Hindi input, account flows and offline
editing are not present in this shell. The existing editor prototype's recovery
suite remains separate.

![Desktop welcome shell](images/foundation-1440.png)

[320-pixel light screenshot](images/foundation-320.png) ·
[320-pixel dark screenshot](images/foundation-dark.png)

## Scope and remaining gates

The final welcome shell bundle is approximately 227.73 kB JavaScript (70.94 kB
gzip) and 4.37 kB CSS. This measures this shell only; there is no app capacity,
meeting quality or search relevance claim. The pinned PostgreSQL/pgvector image
is reused from evaluation; this run does not install pgvector or choose the release
database version. No external AI request or real user content was involved.

P1.1 remains open pending its Phase 0/design qualification dependencies. The
[sequencing decision](../decisions/0002-foundation-sequencing.md) does not waive the
observed search resource target failure, multilingual model evaluation, human
conflict recovery or provider eligibility gates. Next implementation work is
local account bootstrap and secure sessions, followed by persistent notes.
