# Local installation owner and session boundary

13 November 2026 · Revised to browser-only setup at the user's explicit request

The landing page provides an owner-account form and returning sign-in. Setup now
happens entirely in the browser: the first successful submission creates the
installation owner. The earlier server-generated setup key and CLI command are
removed because they prevent ordinary users from completing setup on a deployed
app. This deliberately changes the trust boundary: access to the unconfigured
installation is sufficient to claim it. The deployer should complete setup before
sharing a fresh instance. A locked singleton row serializes competing requests;
account, workspace, owner membership, session and installation completion commit
atomically. Afterward setup returns a conflict and the UI presents sign-in.

Migration 0003 removes only the obsolete key columns. Existing owner accounts,
workspace memberships, sessions and the configured flag are retained. Previously
applied migrations stay immutable. Password, cookie, origin, input validation and
rate-limit controls remain in effect.

The setup form collects a display name, local login email, password and workspace
name. Email is a local identifier, not an email-verification or delivery service.
Names and email stay in this installation's PostgreSQL database. There is no
external identity provider, analytics or AI call in this flow. Only authenticated
sessions receive account/workspace details. Public setup status reveals only
whether initial setup is required.

Password hashing uses Go's standard-library PBKDF2-HMAC-SHA256 with 600,000
iterations, a random 16-byte salt, and a 32-byte result; the iteration count is
stored for future upgrades. This avoids adding a cryptography dependency to the
small self-hosted runtime. This is a deliberate tradeoff against Argon2id's
memory-hard protection, which OWASP prefers for new systems. It is not a claim of
FIPS certification. Passwords accept 15–128 Unicode code points without trimming.
See [OWASP's algorithm and work-factor guidance](https://cheatsheetseries.owasp.org/cheatsheets/Password_Storage_Cheat_Sheet.html)
and [Go's PBKDF2 API](https://pkg.go.dev/crypto/pbkdf2).

Sessions use random 256-bit opaque tokens, storing only their SHA-256 digests.
The host-only cookie is HttpOnly, SameSite=Strict, expires after seven days, and
uses Secure for HTTPS. Logout deletes the database session. Workspace membership
is checked when resolving a session; session identity carries both account and
workspace IDs for future authorization. No browser storage holds bearer tokens.
At most 20 sessions per account remain; each successful login also removes up to
100 expired rows. Account/workspace data persists until a later account lifecycle
feature removes it; export, deletion, recovery and invitations are not implemented
by this slice and remain release work.

`MINDMAX_PUBLIC_URL` fixes the browser origin. HTTP is allowed only for loopback
development; remote origins require HTTPS at a reverse proxy. API Host and
mutation Origin checks, JSON-only bodies, fetch-metadata checks, a restrictive
content security policy and SameSite cookies protect browser boundaries. Forwarded
headers do not weaken those checks. Two database-backed attempt counters limit
setup and login to ten attempts each per minute across app processes. This simple
global policy can temporarily affect all users on a small installation; it avoids
an unbounded IP-address table. Each process also permits only two concurrent
password calculations. Per-account abuse controls should be revisited before
broader team authentication is added.

The design mockup and storyboard preceded the UI implementation. Phase 0 quality
and resource gates remain open. Completing this slice does not qualify note
persistence, multilingual meetings, AI integrations or a production release.
