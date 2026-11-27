# Security policy

Mindmax is private software ([decision 0008](docs/decisions/0008-open-source-license.md)). Report security problems
privately to the repository owner, never in an issue or a public channel. Include the version or commit, the
deployment type (Docker or native Linux), the steps to reproduce, and the impact you expect.

Fixes land on `main`; there is no release line yet.

## Scope

Accepted reports include:

- reading or changing another account's notes, files, meetings, projects or shares;
- bypassing the session, origin or CSRF checks;
- secret links or shares that keep working after they are revoked;
- leaking provider keys or the secret key;
- an import archive that writes outside its place;
- agents acting without the person's approval.

See the [threat model](docs/threat-model.md) for what Mindmax defends against and what it leaves to the person
running it.
