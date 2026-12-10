# 0008 — Not open source; the repository stays private

27 November 2026 · **Status: superseded by [decision 0013](0013-open-source-publication.md).**

Mindmax will **not** be published as open source for now. The repository stays private and carries no licence
file (all rights reserved). P6.5 ("Prepare open-source publication") is set aside.

The material prepared for it stays useful for running Mindmax privately: the [dependency and licence inventory](../licenses.md)
(every shipped dependency is MIT or BSD-3-Clause, which allows private and commercial use with their notices kept),
the [threat model](../threat-model.md), [supported platforms](../platforms.md), [AI model notices](../model-notices.md),
[recovering access](../admin-recovery.md) and [SECURITY.md](../../SECURITY.md).

## Future scope — noted only, not planned

The owner's longer-term idea is a **paid subscription** offering, which needs a hosted (SaaS) deployment. These points
are recorded so they are not lost; they are **not** part of the implementation plan or backlog and are not to be worked
on unless the owner asks:

- A hosted, multi-tenant deployment: tenant isolation, per-tenant storage and backups, upgrades without downtime.
- Sign-up, subscription plans and billing; trials, invoices, cancellation and data export on leaving.
- Operations for a service: monitoring, incident response, abuse prevention, support.
- Hosted AI: provider contracts and per-tenant usage metering in place of each person's own keys.
- Commercial terms, privacy policy and data-processing agreements.
- Revisiting this decision (for example a source-available or open-core model) if the subscription plan changes.
