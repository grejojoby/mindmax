# 0008 — Open-source licence

27 November 2026 · **Status: proposed, waiting for the owner's decision.** No `LICENSE` file is added until it is made.
The repository stays private until then.

## What constrains the choice

- Every shipped dependency is MIT or BSD-3-Clause ([inventory](../licenses.md)), so any of the options below can be used.
- Mindmax is a self-hosted server. Others may run modified copies as a service for other people.
- No model weights or speech models are distributed. Providers are reached over the network under the deploying
  person's own terms ([model notices](../model-notices.md)).
- Hosted Mindmax (L6) may come later.

## Options

| Licence | Effect | Fits if |
| --- | --- | --- |
| **AGPL-3.0-or-later** | Anyone who runs a modified Mindmax for other people must share their changes. | The goal is that improvements to a self-hosted server stay open, including hosted forks. |
| **Apache-2.0** | Permissive, with an explicit patent grant and patent-retaliation clause. | The goal is the widest adoption, including inside companies and in closed products. |
| **MIT** | Permissive and short; no patent wording. | Simplicity matters most. |

A paid hosted offering (L6) is possible under all three. Under AGPL, the hosted service would publish its own
changes. Dual licensing would need contributor agreements from the start.

## To decide

1. The licence.
2. Whether contributions need a DCO sign-off (lightweight) or a CLA (needed only for dual licensing).

When decided: add `LICENSE`, add the SPDX identifier to `README.md` and the web app's About text, and update this
record and [SECURITY.md](../../SECURITY.md) before the repository is made public.
