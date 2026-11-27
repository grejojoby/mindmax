# Threat model

27 November 2026 · for the self-hosted server ([docker.md](docker.md), [linux.md](linux.md)), the web app and the Mac
app. Mindmax is written for one installation run by someone the people using it trust (a person, a family, a small
team).

## Assets

Note content and its history; files and meeting audio; transcripts and minutes; who can see what (shares, project
grants); account credentials and sessions; provider API keys; the secret key (`MINDMAX_SECRET_KEY`); backups.

## Trust boundaries and defences

| Boundary | Threat | Defence |
| --- | --- | --- |
| Browser ↔ server | Session theft, cross-site requests | HttpOnly, SameSite=Strict session cookie (Secure over HTTPS); every API request checks the origin, and changes need a JSON content type (no simple cross-site form posts); non-loopback origins require HTTPS; security headers and a CSP; JSON errors only on API paths. |
| Account ↔ account | Reading or changing someone else's data | Every query is scoped by the signed-in account and workspace, with cross-account tests in each package's integration test. Another account's ids answer 404. |
| Owner ↔ share recipient | Access after revoking; seeing more than was shared | One access check per read (live share, active owner, note in the shared subtree or project); revoking takes effect on the next request. Read-only: no history, Trash or exports through a share. |
| Secret link holder | Guessing or leaking links | 256-bit random tokens, stored hashed, sent in a header and never in a server-visible URL; the link page sets `Referrer-Policy: no-referrer`. |
| Server ↔ AI providers | Note text sent without consent; key exposure | Nothing is sent until the matching permission is on (per capability); monthly budgets; provider keys sealed with the secret key and never returned to the browser. |
| Note text ↔ agents | Prompt injection in notes making the agent act | Agents only propose; a person reviews and applies; tools are read-only plus proposals; bounded runs; note text is passed as data. |
| Uploaded archives ↔ server | Zip bombs, path traversal, huge files | Archive limits (size, count, ratio, paths) checked before anything is stored; imports are resumable and can be undone. |
| Attachments ↔ browser | Stored XSS through files | Files are served as downloads (`application/octet-stream`, `nosniff`, `sandbox` CSP). |
| Device ↔ device (offline) | Another account on a shared browser reading cached notes | The device store is scoped by account and workspace and locks on sign-out; switching accounts never shows another account's copies. |
| Operator ↔ data at rest | Disk or backup theft | **Not defended by Mindmax:** notes, files and backups are stored unencrypted. Encrypt disks and backups ([operations.md](operations.md)). Provider keys are sealed with the secret key, which is not in backups. |

## Out of scope

- A malicious administrator or operator: they can read the database and files.
- A compromised server or host OS.
- End-to-end encryption.
- Denial of service beyond the per-endpoint limits: a reverse proxy or firewall should rate-limit public installations.
- Phishing for passwords: there is no second factor yet.

## Residual risks to watch

- Passwords are the only factor.
- The administrator's one-time passwords are shown on screen.
- `mindmax reset-password` prints the one-time password to the terminal of whoever runs it.
- Meeting audio stays on disk until the retention setting removes it.
