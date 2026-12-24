# Project Target Architecture

The current product uses a business-domain-first modular monolith. Product, Listing, Marketplace, Agent/Tool, Organization, commercial/resource, runtime and integration responsibilities have explicit owners. The [boundary rules](project-boundaries.md) describe dependency direction; the [repository map](../development/repository-structure.md#current-entrypoint-map) identifies real entrypoints.

## Product and fact ownership

- Product sourcing preserves source identity, immutable publication and lineage; Catalog owns canonical product versions and Asset owns approved assets.
- Listing owns current materials, drafts, records and submission intents. A platform adapter owns its wire protocol and pure platform rules, not Product or Asset facts.
- Store owns stored connections and scoped official observations. A stored connection does not itself grant an official application or permission to send.
- Organization identity, membership, scoped permissions and commercial/resource facts retain their current owners.
- Conversation owns the authorized user dialogue and exact references to the selected product/version, target platform/store, proposals, drafts and original submission receipts, as supported by admitted contracts. BusinessTask is a user-facing business projection; Project owns confirmed complex plans and their relationships. Neither is a second Product, Listing, execution or recovery authority. Temporal and other native executions keep their original status, cancellation and recovery facts.

## Agent and Tool boundary

`internal/commercetool` owns Tool Definition, Schema, Registry, Agent Allowlist, Invocation Policy and the Tool Audit Port. `modulecontract.Registry` performs startup contribution collection; it is not the Tool Runtime.

Agents call current Service/Query ports through the composition root. Tool effects remain explicit: read, compute, propose, write and publish have different permissions and confirmation requirements. The existing `depguard: commercetool_boundaries` rule enforces package direction.

`internal/aicapability` and the selected provider adapters own model invocation contracts. Provider outputs are candidates, not authorization, prices, resource grants, deterministic readiness decisions or permission to publish. Model routes, credentials, budgets and immutable execution identities remain server-owned.

Eino ADK is the sole general-purpose business Agent Runtime ([current runtime contract §5.5.2](product-agent-runtime-contract.md#552-product-agent-只执行-adk1795), [#1795](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1795)). The current source admits new registered Product Agent requests through ADK, not an optional Compose/ADK switch; the custom Compose Graph and its execution fallback are retired. Historical Compose records remain available for authorized reads, review and original invocation reconciliation, not start/resume or redispatch. Frozen ADK versions retain their original execution and checkpoint contracts. Reuse native lifecycle, model/tool loop, middleware and interruption; SDK Compose primitives used by ADK are not a second runtime. ADK does not own model admission, commercial facts or domain state. Model-neutral configuration and business contracts are tracked in [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781); use the [AI navigation](domains/ai/README.md) for applicable slices, not a new provider-specific business branch. Temporal and deterministic services are not replaced by ADK. No automatic model switching or extra paid calls. Source retirement does not establish deployment or business acceptance in every instance.

For the [conversational listing product goal](../product/ai-commerce-agent-platform-strategy.md), a clear, permitted request can call the existing domain operation directly; only genuine uncertainty requires model reasoning or a bounded tool loop. Draft creation, approval/application, publication and recovery use the current domain service and durable execution identity, not decisions reconstructed from conversation text. Platform-specific rules belong to Marketplace/Listing, provider wire formats belong to Integration, and business result validation belongs to its current domain owner. Do not require a separate Agent per platform, content field or model. See [AI Capability](domains/ai/ai-capability-platform.md) for the model/business split and [Workbench](domains/workbench/ai-workbench-chat-business-task.md) for user-facing continuity. This is an ownership and design rule, not admission of new actions or a declaration that every consumer already supports them.

## Commerce Harness delivery sequence

The Harness is the existing composition of Eino ADK, Workbench, governed model and tool calls, and domain services. It is not a new service or an authority above them. A content field defines its evidence, output and checks; language, count and style are inputs. A Skill can supply a versioned method but cannot grant an action. Only a genuinely different decision loop or tool/context boundary warrants a separate Agent. A deterministic domain operation needs neither an Agent nor a model call.

1. Consolidate how ordinary Chat selects already supported saved-product content methods. Start with title and selling points; use description to demonstrate reuse without another Chat branch. Preserve every existing admission boundary. See the [first implementation slice](domains/workbench/unified-saved-product-content.md#content-harness-first-slice).
2. Exercise the result in the original conversation: adopt content on the correct product version, reuse approved images, call the existing Listing service for a Shopify **draft**, reopen and read back that same draft. Reuse prior evidence for unchanged steps. Image work goes through its existing workflow only if needed; a draft is not a published product.
3. Apply the same test of reuse to research and selection: share request lookup/start/resume only where the two services have demonstrably identical behavior. Their evidence, permissions, domain validation and result owners remain distinct. Migrate another consumer only when it delivers a real user outcome; no platform-wide migration gate.

These are delivery priorities for the [existing roadmap](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1859), not permission to expose new operations. Gauge progress by whether a second admitted use can run through the same application path and the merchant can recover the correct result, not by the number of Agents, registries or wrappers added.

## Runtime and consistency

- `internal/app/*` assembles domain modules, native clients, database pools and workers. It does not absorb new domain policy.
- `internal/runtimeinfra/*` owns runtime mechanisms; `internal/integration/*` implements external protocols and persistence adapters.
- Temporal owns durable orchestration where it is already used. Agent Runtime does not replace it or create another submission/retry state machine.
- Same-database facts use their current transaction owner. Existing cross-owner receipt/proof boundaries retain original operation identity, UNKNOWN and recovery ownership.
- Neutral domain values remain independent of provider DTOs, browser state, HTTP middleware and persistence implementation details.

## Development basis

The [greenfield decision](../product/greenfield-no-legacy-migration.md) governs new work. There is no old-data migration, legacy ID mapping, compatibility facade or second fact source requirement. Only a new explicit user product decision can permit a compatibility exception.

Reuse current behavior at its correct owner and mature libraries. Requirements and priorities come from current Product Decisions and execution Issues, not a static phase roadmap. UI/IA uses the [current online prototype and product decisions](../product/final-ui-ia-authority.md) (older Figma is historical workflow evidence only); delivery, installation and real-platform acceptance remain separate states.

## Canonical inspection

`product.canonical.inspect` reads an authorized exact ProductSnapshot and the current `internal/listing/record` contract. It does not own a Task lifecycle, update Catalog facts or grant publication permission. The original permission and canonical-inspection import guards continue to apply.
