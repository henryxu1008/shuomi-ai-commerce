# Summary

- What changed?
- Why is this needed?

# Task and Acceptance

Follow [Issue-driven development V1](https://github.com/qq550723504/shuomi-ai-commerce/blob/main/docs/engineering/issue-driven-development.md) and [AGENTS.md](https://github.com/qq550723504/shuomi-ai-commerce/blob/main/AGENTS.md). Keep the complete current delivery summary in this PR; update Issue progress only at milestones.

- Execution Issue: Refs #<number>, or explicitly authorized bounded maintenance scope / authorization reference (no new Issue required for qualifying N/A changes).
- Parent Issue / slice (if applicable):
- Scope owner / implementing session / independent Reviewer:
- Acceptance covered by this PR; remaining slices or dependencies:
- Goal alignment: approved parent outcome / current user-visible result; explain any mismatch or narrower acceptance sample (do not promote sample constraints into product requirements).
- Reuse / simplest viable path: existing owner and component reused; explain only material new abstractions, special cases, extra model calls or user steps and why needed. Routine bounded changes: one short sentence or N/A with reason.

| Acceptance criterion (Issue or authorized maintenance scope) | Evidence / result | Verified SHA | Remaining limitation or blocker |
| --- | --- | --- | --- |
| Replace with each applicable criterion | Test / CI / review link, or NOT_RUN with reason | | |

Partial delivery uses Refs / Relates to and must not auto-close the parent Issue. Close an execution Issue only after all its acceptance is met and closure is authorized. Keep in-scope findings and CI fixes in this PR. Explicitly authorized local bugfixes that preserve business semantics, test repairs, documentation, copy, pure UI styling, and mechanical refactors may proceed within the existing scope/PR; record the authorization, scope, Design Basis: N/A rationale and validation here rather than creating a new Ready Issue or architecture document just for formality. Independent new product scope still requires the existing admission process; merge authorization is unchanged.

# Product Boundary

Fill this section for architecture-sensitive, security-sensitive, or product-contract changes. For routine bounded changes, write `N/A` where appropriate instead of inventing policy.

## Product Decisions

- Must:
- Should:
- Out of Scope:
- Accepted Risks:

## Threat Model

- Risks this change must protect against:
- Risks explicitly not being solved in this phase:

## Review State

- Architecture review round: `0 / 1 / 2 / frozen`
- Implementation status: `DESIGNING / IMPLEMENTATION_READY / IMPLEMENTING`

- [ ] Reviewer findings were classified before changing architecture.
- [ ] `BLOCKER` findings identify the concrete blocker category from the [architecture review checklist](https://github.com/henryxu1008/shuomi-ai-commerce/blob/main/docs/architecture/architecture-review-checklist.md#评审-finding-分类).
- [ ] `IMPLEMENTATION_TEST` is resolved through implementation and validation without reopening design; unmet current-slice Must requirements still block merge.
- [ ] `BACKLOG`, `ACCEPTED_RISK`, and `NOT_APPLICABLE` do not block implementation within approved boundaries; accepted-risk / non-applicable classifications cite the approved basis.
- [ ] Findings identify the affected Must and blocking level; two normal architecture review rounds do not waive later real Must defects.
- [ ] If the design is `IMPLEMENTATION_READY`, non-blocking findings did not create another versioned design document.

# Current Architecture

Use the current [domain boundary](https://github.com/henryxu1008/shuomi-ai-commerce/blob/main/docs/architecture/project-boundaries.md) and [greenfield baseline](https://github.com/henryxu1008/shuomi-ai-commerce/blob/main/docs/product/greenfield-no-legacy-migration.md). Reuse existing owners and keep authorization, canonical facts, transactions, idempotency and external-effect recovery intact. Pure documentation changes may state N/A; do not reconstruct a completed retirement project.

# Validation

- [ ] `go test ...`
- [ ] Other validation steps documented below when needed

Validation notes:

- 

# Final HEAD and Review Evidence

Maintain rolling evidence here, not in repository commits. Historical evidence is not approval of the current HEAD.

- Final HEAD (full SHA):
- Applicable CI runs / tested head or merge SHA / results:
- Independent Reviewer / reviewed SHA / review link / findings and disposition:
- NOT_RUN / limitations (separate local tests, fixtures, cross-platform compilation and real-environment acceptance):
- Remaining blockers: missing condition / owner / unblock condition / level (start, slice, merge, rollout), or none:

- [ ] Independent review examined the full slice diff and applicable call paths, including sibling success/failure paths and platform branches; resolved threads, green CI or a completed review alone are not full acceptance.
- [ ] Within the existing review, check the actual user outcome, approved scope/non-goals, test sample vs. product constraint, and unnecessary complexity or repeated implementation. Cite relevant evidence or N/A with reason; classify concrete findings using the existing rules. Do not add another review round or gate for this checklist.
- [ ] No duplicate review was triggered for an already-running review of the same SHA; final reviewed SHA is recorded and old Security Review is not presented as current approval.

# Merge and Production Authority

Default authority covers scoped implementation, isolated tests, commit, push and PR maintenance only. Labels, priority and ordinary comments do not grant merge, deployment, real-platform mutation, business data / profile / accounting operations or protection-rule changes.

- Merge approval record (PR number + final HEAD + action + designated executor), or NOT_AUTHORIZED:
- Production wiring / deployment / real-environment action authorization (separate references), or NOT_AUTHORIZED:
- Main/dependency changes checked and applicable combination validation before merge:
- After authorized merge only: actual merge commit / main CI evidence (not the old baseline result):

- [ ] Required repository documentation is delivered before requesting final approval.
- [ ] The designated executor must match the expected HEAD and obey branch protection; changed HEAD requires renewed verification and corresponding authorization. Apply an explicitly authorized bounded merge window only within the [Delivery Batch rules](https://github.com/henryxu1008/shuomi-ai-commerce/blob/main/docs/engineering/issue-driven-development.md#delivery-batch-与里程碑评审). No implied conditional or administrator merge permission.
- [ ] Merge, production wiring and actual environment operations have separate authority; merged does not mean production accepted, and “do not retain data” does not authorize immediate deletion.

# Architecture Checklist

Use this checklist for architecture-sensitive changes, especially changes touching `internal/app`, root `internal/listingkit`, marketplace/listing/product boundaries, Agent/Tool runtime, legacy drain paths, or runtime assembly.

- [ ] The change keeps assembly logic and domain logic separate.
- [ ] `internal/app/*` remains composition / assembly focused and does not absorb new business rules.
- [ ] No new code imports retired paths or recreates retired package roots.
- [ ] No domain `httpapi` package imports `github.com/henryxu1008/shuomi-ai-commerce/internal/app/httpapi`.
- [ ] No new centralized `build*Module` wiring was added where an existing composition contract should be reused.
- [ ] Product facts remain owned by current `internal/product/*` boundaries.
- [ ] Marketplace-specific rules land in the marketplace owner rather than root ListingKit.
- [ ] Internal Task/Workflow remains execution infrastructure; BusinessTask/product UI semantics are not implemented by renaming legacy Task.
- [ ] Agent/Tool code does not directly import GORM repositories, provider SDKs, marketplace clients, retired workflow owners, or legacy compatibility services.
- [ ] Deterministic validation remains outside model authority.
- [ ] No second submission state machine, durable retry owner, IAM/RBAC system, Tool Registry, Product/Listing/Asset fact source, or BusinessTask owner was introduced.
- [ ] If package boundaries changed, the corresponding current authority docs/guards were updated.

# Notes For Reviewers

- Risk areas:
- Follow-up work:
- Any intentional boundary exceptions:
- Finding classification notes (`BLOCKER / IMPLEMENTATION_TEST / BACKLOG / ACCEPTED_RISK / NOT_APPLICABLE`):

Relevant docs when needed:

- `AGENTS.md`
- `docs/product/greenfield-no-legacy-migration.md`
- `docs/architecture/project-target-architecture.md`
- `docs/architecture/project-boundaries.md`
- `docs/architecture/architecture-review-checklist.md`
