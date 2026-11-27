# Security policy

## Reporting a vulnerability

Please report security problems privately, not in public issues. Use GitHub's private vulnerability reporting on
this repository: **Security → Report a vulnerability**. The repository owner must turn this on in the repository
settings before publication. Include the version or commit, the deployment type (Docker or native Linux), the steps
to reproduce, and the impact you expect.

You should get an acknowledgement within 7 days. Please allow time for a fix before you disclose. A fallback contact
address has not been chosen yet; see [decision 0008](docs/decisions/0008-open-source-license.md).

## Supported versions

Mindmax has no release line yet. Fixes land on `main` only. Once releases start, the latest minor release will
receive security fixes.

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
