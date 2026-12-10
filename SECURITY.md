# Security policy

Report vulnerabilities privately through [GitHub Security Advisories](https://github.com/grejojoby/mindmax/security/advisories/new).
Include the version or commit, the deployment type, steps to reproduce, and the
expected impact. Use synthetic examples and remove credentials or personal data
from any attachments.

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
