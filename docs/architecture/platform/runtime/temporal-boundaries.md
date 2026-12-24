# Temporal Boundaries

## Goal

This note defines the stable boundary for Temporal usage in this repository.
Temporal is an orchestration runtime, not a new business domain and not a
replacement for every asynchronous path.

Use `docs/architecture/project-boundaries.md` as the repository-wide entrypoint
for default package ownership and dependency direction. This document narrows
that baseline specifically for Temporal versus RabbitMQ and workflow-runtime
questions; it should not become a second general policy source for unrelated
package placement decisions.

The main risk to avoid is letting workflow or activity code absorb HTTP API
rules, service facade behavior, repository wiring, or platform business logic.

## Stable Layers

The intended direction is:

`HTTP API -> service facade -> workflow runtime -> domain services / ports`

Each layer should stay narrow:

- `HTTP API`
  - Accepts requests, validates request shape, and calls a service facade.
  - May start, query, or signal a workflow through a facade or explicit runtime
    adapter.
  - Should not contain workflow implementation logic.
- `service facade`
  - Owns business-facing use cases and translates user actions into runtime
    commands.
  - Keeps callers independent from Temporal SDK types.
  - Decides whether a use case belongs in Temporal, RabbitMQ, or a synchronous
    service path.
- `workflow runtime`
  - Owns workflow registration, activity registration, worker startup, workflow
    IDs, retry policy, and orchestration control flow.
  - Calls domain services through ports or small adapters.
  - Should not import HTTP API packages or define product-facing request
    contracts.
- `domain services / ports`
  - Own business rules, validation, persistence decisions, and platform-specific
    behavior.
  - Should not depend on Temporal SDK packages.

## Temporal Versus RabbitMQ

Temporal is appropriate when a flow needs durable orchestration, retries across
process restarts, activity history, or explicit long-running workflow state.

RabbitMQ remains appropriate for event fan-out, simple background jobs, queue
workers that do not need workflow history, and existing task-processing paths
where queue semantics are already the stable contract.

Choosing Temporal should be an architecture decision, not the default for every
new asynchronous feature.

### Temporal and Agent execution

[Eino ADK](../../product-agent-runtime-contract.md) owns the unified Agent
execution mechanism; Temporal owns durable business workflow orchestration and
schedule triggering. Do not introduce a second generic Agent loop in Temporal,
or replace an existing durable business workflow with an Agent loop merely to
adopt ADK. The runtime migration and frozen-version retirement are tracked in
[#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795).

| Boundary | Fact owner |
| --- | --- |
| Schedule and occurrence | [Workbench schedule contract](../../domains/workbench/ai-workbench-scheduled-tasks.md); Temporal triggers, not business authorization |
| Confirmed business intent | [BusinessTask](../../domains/workbench/ai-workbench-chat-business-task.md); references the actual run, not a second execution state |
| Agent run and checkpoint | [Agent Runtime](../../product-agent-runtime-contract.md); exact claim, version, CAS and authorized recovery |
| Report, image or other business result | Original domain owner; Temporal history alone is not a result receipt |
| Model dispatch and settlement | [AI Capability](../../domains/ai/ai-capability-platform.md) and original Resource ledger; UNKNOWN is not permission to retry a paid call |

Workflow retries must follow the owning operation's idempotency and recovery
contract. A workflow failure, timeout or missing response does not prove an
external effect was not dispatched. See the original owner before retrying;
never derive a new invocation identity from a retry attempt. No import-guard
exception or new runtime owner is granted by this distinction.

## Import Direction Rules

Default rules for new code:

1. HTTP API packages may depend on service facades or narrow runtime adapters.
2. Service facades should expose repository- and transport-neutral methods.
3. Workflow runtime packages may depend on domain ports and adapters.
4. Workflow runtime packages must not depend on HTTP API packages.
5. Domain packages must not import Temporal SDK packages.
6. Temporal SDK imports should stay in runtime or orchestration adapter packages.
7. Domain, product, and marketplace code should not depend on concrete Temporal worker bootstrap packages; keep Temporal startup details behind service facades or narrow runtime adapters.

## Current Allowed Runtime Areas

The current import guard permits the enumerated orchestration SDK/API imports in:

- `internal/app/runtime`
- `internal/imageagent/temporal`

`go.temporal.io/sdk/client` is additionally allowed only in
`internal/runtimeinfra/temporal/client.go` and its `client_test.go`; this is not a
blanket orchestration exception for `internal/runtimeinfra/temporal`.

These are runtime or orchestration adapters, not new business owners. Keep them
thin. The exact guarded imports and path exceptions are defined by
`TestTemporalSDKImportsStayInRuntimeAndOrchestrationAdapters` and
`temporalPlatformSDKClientAllowedFiles` in `tests/import_boundaries_test.go`;
this document does not expand those exceptions or restore retired ListingKit
runtime paths.

## Boundary Guards

The stable import boundaries are enforced by:

- `TestTemporalSDKImportsStayInRuntimeAndOrchestrationAdapters`
- `TestTemporalRuntimePackagesDoNotImportHTTPAPI`
- `depguard: temporal_runtime_httpapi`

Treat failures in these tests as architecture regressions, not as prompts to
broaden the allowed runtime surface without review.

## Review Questions

When reviewing a Temporal-related change, ask:

1. Is this workflow orchestration, or is it business logic that belongs in a
   service/domain package?
2. Is this flow durable and long-running enough to justify Temporal over
   RabbitMQ?
3. Does the HTTP API still call a facade instead of embedding workflow details?
4. Are Temporal SDK types kept out of domain-facing contracts?
5. Can the workflow runtime be tested without pulling in HTTP handlers or route
   builders?

## Working Rule

Use Temporal to coordinate durable workflows. Keep business decisions in domain
services, keep request/response behavior in HTTP API packages, and keep simple
queue work on RabbitMQ unless durable workflow history is the actual need.
