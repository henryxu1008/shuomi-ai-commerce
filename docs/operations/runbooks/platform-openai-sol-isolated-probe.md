# OpenAI Sol: isolated formal test and production stop point

The fixture proves the formal Responses maintenance flow on an enrolled
`gpt-6.2-sol` model. Its payer is an isolated PostgreSQL ledger and its supplier
is an in-process stand-in. The reviewed wire/price record is pinned, explicitly
injected from build-tagged test code, and cannot be minted by a Count result or
a deployment JSON file. The browser price and usage are synthetic and are not
an OpenAI quote. No normal startup path was added.

In the fixture a Count succeeds without an offer. A separate synthetic
approval enables the existing confirmation dialog. Confirm once to get the
fixed reply and usage, or a durable UNKNOWN when the fake supplier reply is
lost. The original invocation remains recoverable through the original confirmation receipt, and the same payer cannot send a new test while UNKNOWN
is unresolved. No receipt, publish, or budget record for enterprise or Mini is
changed; the model is still not open to enterprises.

```sh
go test -count=1 -tags=integration ./internal/app/httpapi \
  -run '^(TestPlatformSolFormalProbeConfirmationAndUnknownClosedLoop|TestPlatformSolFormalProbeDeniesUnreviewedInputAndCost|TestFixedMiniFormalDiagnostic)$'

# Requires the isolated frontend dependencies and Microsoft Edge.
RUN_PLATFORM_SOL_PROBE_EDGE=1 go test -count=1 -tags=integration ./internal/app/httpapi \
  -run '^TestPlatformSolFormalProbeConfirmationAndUnknownClosedLoop$'
```

## Original confirmation receipts and live stop point

The Sol receipt path is default off; normal startup cannot enable it. The
isolated fixture explicitly enables it on the formal probe owner. Its
confirmation and privacy checks are independent of any genuine supplier key:

- The same PostgreSQL payer transaction writes the original canonical UUID,
  project, registration version and offer into the immutable invocation.
  Org, actor, member, account, credential generation, model version and wire
  digest are already bound by that row. That transaction refuses a duplicate
  key across accounts or another key for the same account/model slot.
- The owning administrator reads `GET /platform-channels/:id/openai-text-probe/receipts/:key`.
  The lookup filters exact org/project/actor/member/account/original key and
  requires fresh authorization. It reads no API key and returns only the
  old model identity, outcome and available usage, never the offer payload or
  private ledger identifiers. A rotated or expired configuration does not
  invalidate access to an original historical receipt; it does not make that
  result evidence for the new configuration.
- The browser retains the original reference by account/operator, including
  across a credential change. A same-origin browser lock protects the original
  UUID against simultaneous confirmation in two tabs; if the lock cannot be
  used, it does not initiate a test. After an ambiguous send it does not offer to
  confirm again, does not POST on recovery, and cannot use the generic model
  status in place of the original receipt. A missing or inaccessible receipt
  is not evidence that the request never reached the supplier.

A production activation still requires an independently reviewed immutable
supplier deployment and full-bill upper bound for the exact official account,
endpoint, model and standard tier. Freeze the SDK Create digest, Count digest
and measured input if applicable, all billing terms and the short plan expiry.
Count is free for the submitted structure, but grants neither charge nor
generate and does not bind an unverified subsequent routing or fee decision.
No real supplier client, settings, configuration grant or payment approval is
installed here. A metered `incomplete:max_output_tokens` is an unpassed result,
not a reason to increase limits or retry.

References: [OpenAI input token counting](https://developers.openai.com/api/docs/guides/token-counting),
[OpenAI count pricing clarification](https://help.openai.com/en/articles/4936856-understanding-and-counting-tokens),
[model pricing and behavior](https://developers.openai.com/api/docs/models/gpt-6.2-sol).


## Read-only precheck in the provider detail

`测试模型 → 检查本地配置` uses a same-origin GET for the selected officially
registered Responses integration. The production path reads the current platform
maintainer scope, account registration metadata, selected model and held
authorization / reviewed tariff records. It exposes no keys, supplier request,
offer, receipt, pricing amount or usage. It does not invoke a provider SDK,
input-token count, secret resolver or invocation ledger. Published reference price
alone cannot establish a fixed model version or single-request cost ceiling.

The temporary PostgreSQL/GIN and real Edge desktop/mobile fixture proves that a
registered model may have its local Responses contract configured while still
lacking effective test approval and cost evidence. The UI reports those as
separate facts; none marks the model usable or opens it to enterprises.

```sh
RUN_PLATFORM_OPENAI_PRECHECK_EDGE=1 go test -count=1 -v -tags=integration ./internal/app/httpapi \
  -run '^TestPlatformSolFormalProbeDeniesUnreviewedInputAndCost$'
```
