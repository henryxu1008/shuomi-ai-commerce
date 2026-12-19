# Fixed Mini text diagnostic (isolated acceptance)

This maintenance-only route is separate from the existing registered-text Responses probe. It tests only `gpt-5.4-mini-2026-03-17` on an exact registered, enabled and keyed official platform account. It neither publishes a text model nor opens enterprise permissions or charges enterprise points. No application startup configuration constructs the new service, and no production input-bound or supplier price approval is shipped. The endpoint returns unavailable rather than making a request in the normal application.

## Isolated contract

- The test fixture mounts GET and POST `/platform-channels/:id/openai-fixed-mini-diagnostic` within the existing maintainer scope; no UI or BFF route is added. GET quotes only the fixed wire; an explicit POST carries the signed expiring quote, current member/model/credential versions, and an original UUID key. Funding is the platform payer, separate from any enterprise budget.
- New quotes default to Responses using the pinned OpenAI SDK serializer and a fixed synthetic prompt. The old Chat Completions wire is preserved for an explicit legacy approval only. Receipts identify the actual wire version; changing it does not restore a consumed slot.
- A valid target is locked to the current official account and published USD default-tier price plus independently reviewed evidence of a full input ceiling of 128 and output cap of 32. The configured grant alone cannot prove either. The payer and current price row are checked within the send claim. The quote, role and price are checked again before handoff; expiry or missing proof refuses the request.
- Read the original key after uncertainty. A possibly sent request stays pending, cannot be resent with a new key, grant or protocol, and cannot certify the model. The current eligible maintainer cannot read another operator's receipt. Successful fixed sample proves only that this exact text request got the expected response, not enterprise or other model capabilities.
- The wire sends no tools, images, user data, provider state, search, server-side storage (request `store:false`) or background job. No WebSocket or streaming mode is used; no ZDR or residency claim is made. Unknown pricing is never filled by estimates or the configured currency conversion rate.

## Reproduction

Run the integration test against the project's disposable PostgreSQL fixture; it replaces the upstream transport and uses a synthetic credential, synthetic tariff and deliberately injected exact replay authority. It does not use a live API key, the application database, or network transport to OpenAI.

```text
go test -tags=integration ./internal/app/httpapi -run '^(TestFixedMiniFormalDiagnostic|TestOpenAIPlatformTextSelfVerificationSignedHTTP)$' -count=1
go test ./internal/integration/aicapability/einomodel ./internal/integration/aicapability/routeconfig -run 'TestFixedMini|TestOpenAITextProbe'
```
