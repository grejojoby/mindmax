# Provider connection experiment

P0.5 implementation contract: a standalone probe using a fixed synthetic text
prompt. It does not read notes, recordings, consumer login files, or subscription
tokens. It is not wired into the application and is not a production AI gateway.

The default is a dry run with no credential lookup or network access. A live probe
requires both an explicit live flag and text-egress permission. Local text, audio,
embedding and agent-action permissions are independent; unknown capabilities fail
closed. Subscription connections are not interchangeable with API credentials.

The implementation uses fixed HTTPS destinations, explicit model/route choices,
no redirects, no retry or broader fallback, a bounded timeout/response, and
redacted results. Error bodies and generated text are never printed. Live probes
may incur provider charges and do not measure quality, privacy retention or
multilingual meeting accuracy. Authenticated checks remain unrun until separately
configured credentials and explicit execution are supplied.

## Run without sending data

From the repository root, using the mandated workstation Go toolchain:

```sh
GOCACHE=/private/tmp/mindmax-go-cache /Users/grejo.j/.gvm/gos/go1.25.5/bin/go test -race ./prototypes/providers/...
GOCACHE=/private/tmp/mindmax-go-cache /Users/grejo.j/.gvm/gos/go1.25.5/bin/go run ./prototypes/providers/cmd/probe -provider openrouter -model YOUR_MODEL_ID -route YOUR_PROVIDER_SLUG
GOCACHE=/private/tmp/mindmax-go-cache /Users/grejo.j/.gvm/gos/go1.25.5/bin/go run ./prototypes/providers/cmd/probe -provider anthropic -model YOUR_MODEL_ID -anthropic-version 2026-10-21
```

Both `go run` commands are dry runs. A successful report has `status: dry_run`; this only
validates the local configuration shape. Replace the placeholders with a currently
documented model and provider routing slug when preparing a real test. A model
ID may itself be a provider-maintained alias; string validation cannot prove a
fixed backend model, region, or privacy policy. Check the catalog and account first.
The probe rejects the `openrouter/*` and `fastrouter/*` virtual-model namespaces
and all colon modifiers such as `:free` and `:online`; those can introduce automatic
model/provider selection or extra processing. Future/custom aliases still require
catalog verification. This is a deliberately narrow supported surface.

## Opt-in authenticated check

To run a live check, explicitly supply both `-live` and `-allow-external-text`.
The selected API key must already be provided in exactly one environment variable:

| Connection | Selected environment variable | Extra required configuration |
| --- | --- | --- |
| OpenRouter | `MINDMAX_OPENROUTER_API_KEY` | Explicit `-route` routing slug |
| FastRouter | `MINDMAX_FASTROUTER_API_KEY` | Explicit `-route` routing slug |
| Anthropic API | `MINDMAX_ANTHROPIC_API_KEY` | Explicit `-anthropic-version`; `-workspace` for a multi-workspace key |

Do not put credentials in arguments, examples, reports or Git. The program does
not inspect another application's login or environment, read `.env` automatically,
or obtain credentials from browser sessions. It ignores inherited HTTP proxy
environment variables; a reviewed administrator proxy route is future work.
The probe has no subscription sign-in, automatic credential refresh, or shared
account pool. Use the [eligibility matrix](../../docs/evaluations/provider-eligibility.md)
for those separate product-integration gates.

Each live call sends one message, `Reply with exactly the word READY.`, with
`max_tokens: 32` and streaming disabled. It selects one API destination and makes
one request. There is no app data input, tool definition, external plugin, broader
retry, or fallback to a different billing route. The deadline is 30 seconds and
the JSON response limit is 64 KiB. A successful `ok` result establishes only HTTP
and text-response shape; `reply_matched` separately records whether the text was
exactly `READY`. Token truncation, tool output, malformed JSON, redirect and
provider errors fail the check; provider response bodies and credentials never
appear in reports. This intentionally does not support every model's reasoning,
streaming or response modality.

OpenRouter sends `provider.only`, `allow_fallbacks: false`, `zdr: true`,
`data_collection: deny`, and `require_parameters: true`. A broad provider slug
may cover multiple regions/endpoints; these fields do not prove account retention
settings or govern separate external tools. FastRouter sends `provider.only` and
`allow_fallbacks: false`; its documentation lists these parameters, but the exact
combined live request and key-level settings remain unverified. **No zero-retention
claim is made for FastRouter or Anthropic.** The Anthropic request uses `x-api-key`,
the explicitly selected documented version (`2023-06-01` or `2026-10-21`), and the
optional workspace header. A router must reject unavailable restrictions; the
probe never weakens them to retry.

Tests use fabricated HTTP responses and no credentials or provider connection.
They check separate permissions, no-network defaults, single-destination headers,
strict response handling, redirects/retries, cancellation and error redaction.
The CLI also checks that invalid/denied/dry runs never look up an API key. Live
authentication, real endpoint behavior, billing, retention, SDK isolation and
subscription eligibility remain unverified. This code is not a tenant boundary,
encrypted credential store, production agent executor or complete egress firewall.

Primary contracts and limitations are linked in the
[provider research](../../docs/evaluations/provider-eligibility.md).
