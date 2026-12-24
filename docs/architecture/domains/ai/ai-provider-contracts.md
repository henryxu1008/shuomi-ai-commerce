# Provider-Neutral AI Contracts Design

> Historical migration design, not a new implementation plan. The [complete original design](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/docs/architecture/domains/ai/ai-provider-contracts.md) remains available at its immutable commit. Current model integration follows [Eino admission](eino-model-admission.md), [AI Capability](ai-capability-platform.md), [model-neutral product planning](model-neutral-product-planning.md) and [#1781](https://github.com/henryxu1008/shuomi-ai-commerce/issues/1781); this page does not grant new model qualifications.

## Context

The former OpenAI-named shared type package coupled otherwise independent provider adapters. The migration addressed that dependency, not provider feature parity.

## Goal

Keep shared contracts provider-neutral; preserve routing, identity, governance, settlement and actual wire behavior.

## Design

### Contract package

[Current shared image contracts](../../../../internal/imagecontract/contracts.go) in `internal/imagecontract` cover common image and usage types. The [current adapter import guard](../../../../internal/imagecontract/import_boundary_test.go) protects the separation. The [historical contract snapshot](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/internal/ai/contracts.go) and [historical guard snapshot](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/internal/ai/import_boundary_test.go) remain immutable source evidence, not new test results.
### Compatibility boundary

Do not recreate the former OpenAI alias migration cycle or historical ChatCompleter/ListingKit wiring.

### Provider adapters

Provider configuration and wire semantics remain in their respective adapters.

### Runtime wiring

Current text integration uses the existing [Eino component](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/internal/integration/aicapability/einomodel/component.go) with governed routing and exact purpose qualification.
### Error and security behavior

Preserve existing error, async capability and SSRF-safe image download boundaries; no provider-specific bypass.

## Data flow

Business contract → AI Capability/route qualification → provider adapter → supplier API. For Agent scheduling and recovery, use [the runtime contract](../../product-agent-runtime-contract.md); no second gateway or routing owner.

## Verification

Current source and applicable guards, not the old migration checklist, determine implementation evidence. The original checks are preserved in the [historical verification section](https://github.com/henryxu1008/shuomi-ai-commerce/blob/10f475bf5f3c170b1f6442dfe48da9dc10a63f05/docs/architecture/domains/ai/ai-provider-contracts.md#verification).

## Non-goals

No restored compatibility aliases, parallel provider abstraction, automatic model admission, new routing policy, or broader authority for provider calls. Historical design decisions do not authorize current runtime or deployment changes.
