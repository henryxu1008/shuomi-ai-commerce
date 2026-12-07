# Image Agent external-effect finalization design

## Goal

Make Image Agent v3 cancellation and elapsed-budget handling preserve a durable provider-effect outcome before a run becomes terminal. A provider request that may already have happened must finish as `settled`, `provider_not_dispatched`, or `provider_outcome_unknown`; it must never be hidden by a cancelled child workflow or activity timeout.

## Scope and compatibility

Original provider-only finalization contract, subsequently extended by [effect terminalization](image-agent-effect-terminalization.md) and [effect recovery](image-agent-effect-recovery.md). Current organization V3 execution retains its original version markers and obligations; [#994](https://github.com/henryxu1008/shuomi-ai-commerce/pull/994) and [#1001](https://github.com/henryxu1008/shuomi-ai-commerce/pull/1001) retired the old manual/raw execution paths and historical default-protocol replay commitment. This document does not authorize restoration, deployment or new provider reconciliation capabilities.

The existing provider-neutral effect repository remains the durable authority for provider claim, budget reservation, settlement, proven non-dispatch, and unknown outcomes. The implementation reuses its existing transitions rather than adding provider-specific storage.

## Design

### 1. Separate provider dispatch from finalization

`DeadlineAt` is the last instant at which a provider call may be dispatched. It is not the activity deadline.

The original ten-minute cap is [historical](https://github.com/henryxu1008/shuomi-ai-commerce/blob/06d77e15e920ef827881dddf6a93fcf7617cc352/docs/architecture/domains/ai/image-agent-effect-finalization.md#L19) and superseded by the [terminalization timeout contract](image-agent-effect-terminalization.md#timeout-contract). The fixed 60-second finalization grace does not extend the original provider dispatch deadline.

If the provider context returns a proven pre-dispatch failure, the activity records `provider_not_dispatched` and returns the existing retryable stable code. If it returns any ambiguous error, including cancellation or provider-deadline expiry after the provider boundary, the activity persists `provider_outcome_unknown` and retains an unknown budget reservation when applicable. If it returns generated output, it settles the usage before later staging steps.

All repository writes that finalize a claimed provider effect use the original bounded 60-second finalization context, preserving request identity but detached from activity cancellation. The former provider-only restriction is superseded by [terminalization](image-agent-effect-terminalization.md): recovery-bundle preservation and deterministic staging/publication finalization may use that same bounded context. It never starts a provider request or extends dispatch authority.

If the detached finalization write itself cannot complete in the bounded interval, the activity returns an error and the effect remains claimed. The parent does not write a terminal cancellation projection. The [effect recovery contract](image-agent-effect-recovery.md) owns the durable handoff for claims that cannot be terminalized; never invent a successful or cancelled outcome.

### 2. Cancellation becomes a two-step command saga

An accepted cancel command records its normal pending-command receipt and sets an in-memory cancellation intent, but does not persist `RunStatusCancelled` immediately.

The parent workflow stops launching new slot children and requests cancellation of in-flight children. It then waits for every started child to complete. The v3 child activity has the reconciliation grace described above, so each activity has time to durably record its provider-effect outcome after provider cancellation or expiry.

Only after every started child satisfies the durable effect-closure predicate may the command saga write the terminal cancelled projection; completion of the child alone is insufficient. The public cancellation update returns after Temporal accepts the command rather than waiting for completion; the workbench observes the pending command and terminal state through projection/SSE. A cancellation that cannot finish finalization remains a resumable pending command and must not report a cancelled run.

### 3. Terminal intent distinguishes reversible and irreversible work

The workflow effect owner must not treat a failed terminal projection write as a successful terminal effect. It records a terminal intent only after the associated terminal projection succeeds.

Approval has an irreversible boundary: after `PublishApproved` succeeds, the approval record is in `approval_persist_complete` and only the same approval action may resume its terminal projection write. A cancel command must be rejected at this point, because it cannot reverse the already published external effect.

A failed action that has not crossed an irreversible boundary may still be superseded by cancellation. This preserves cancellation recovery for ordinary failed commands while avoiding a local `cancelled` projection that contradicts an externally published approval.

## Error handling and invariants

- Cancellation and elapsed time stop provider dispatch; they do not erase an already claimed provider effect.
- No final run status is written while a started v3 child can still have an unrecorded provider outcome.
- A provider outcome that cannot be proved absent or settled becomes `provider_outcome_unknown`, which remains cancel-only.
- Budget accounting changes only through the existing transactional effect repository methods.
- A completed external approval is never reclassified as cancelled. Its matching approval action remains the only recovery command until the completed projection is durable.
- Preserve current applicable workflow version gates and deterministic current-protocol replay; retired history branches are not reintroduced.

## Tests

Tests must first reproduce each failure before implementation:

1. Cancelling an in-flight provider call still records provider-unknown/budget-unknown with a cancelled activity context, and only then permits the cancelled projection.
2. A `DeadlineAt` reached during provider execution leaves reconciliation grace for the durable unknown transition; no activity timeout may map it to `slot_execution_failed` first.
3. Publication success followed by a completed-projection failure rejects a different cancel action and permits only resume of the original approval without republishing.
4. A failed terminal projection before any irreversible external effect can still be superseded by cancellation.
5. Replay checks preserve supported current protocol markers and reject retired historical protocol branches as required by #994/#1001. Original pre-finalization replay obligations remain historical evidence.

Focused activity, child-workflow, parent-workflow, memory/GORM repository, and history-replay tests are required. Full local and remote CI remain separate verification gates.
