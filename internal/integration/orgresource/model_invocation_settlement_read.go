package orgresourceadapter

import (
	"context"
	"encoding/json"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
)

type modelPointFinalResult struct {
	State, Proof string
	Points       int64
	Estimate     modelPointEstimateResult `json:",omitzero"`
}

type modelPointEstimateResult struct {
	ReferenceMicropoints int64
	ReleasedMicropoints  int64
	PlatformMicropoints  int64
}

func modelPointResult(fact aicapability.InvocationRecord, state, proof string, actual int64, held bool) modelPointFinalResult {
	result := modelPointFinalResult{State: state, Proof: proof, Points: actual}
	if estimate := fact.TextEstimate; estimate != (aicapability.TextEstimate{}) && held {
		result.Points = min(estimate.CustomerMicropoints, actual)
		result.Estimate = modelPointEstimateResult{
			ReferenceMicropoints: actual,
			ReleasedMicropoints:  estimate.CustomerMicropoints - result.Points,
			PlatformMicropoints:  actual - result.Points,
		}
	}
	return result
}

// ConfirmModelInvocationNoDispatchRelease verifies the existing owner's
// immutable zero-consumption finalization without releasing anything.
func (r *GormModelInvocationRepository) ConfirmModelInvocationNoDispatchRelease(ctx context.Context, org, invocationID string) error {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return err
	}
	if (fact.Operation != aicapability.OperationAIWorkbenchStoreRoute && fact.Operation != aicapability.OperationAIWorkbenchChatIntent && fact.Operation != aicapability.OperationAIWorkbenchSkillAuthoring && fact.Operation != aicapability.OperationAIWorkbenchProjectPlan) || fact.AgentRunID != "" || fact.BusinessTaskID != "" {
		return orgresource.ErrInvalidOwnerProof
	}
	if err = r.authorizer.AuthorizeModelInvocation(ctx, fact); err != nil {
		return err
	}
	return r.confirmModelInvocationNoDispatchRelease(ctx, fact)
}

func (r *GormModelInvocationRepository) confirmModelInvocationNoDispatchRelease(ctx context.Context, fact aicapability.InvocationRecord) error {
	points, noDispatch, err := modelPointTerminal(fact)
	org, invocationID := fact.TenantID, fact.InvocationID
	if err != nil || !noDispatch || points != 0 {
		return orgresource.ErrInvalidOwnerProof
	}
	fact.StartedAt = fact.StartedAt.UTC().Truncate(time.Microsecond)
	fact.FinishedAt = fact.FinishedAt.UTC().Truncate(time.Microsecond)
	proof := modelPointFactHash(fact)
	var final organizationResourceOperationRow
	if err = r.db.WithContext(ctx).Where("organization_id=? AND operation_id=?", org, modelPointKey("finalize", invocationID)).Take(&final).Error; err != nil {
		return err
	}
	var result modelPointFinalResult
	if final.State != "succeeded" || final.OperationType != "model_point_finalize" || final.RequestFingerprint != proof || final.CompletedAt == nil || json.Unmarshal([]byte(final.ImmutableResult), &result) != nil {
		return orgresource.ErrInvalidOwnerProof
	}
	var reserve organizationResourceOperationRow
	if err = r.db.WithContext(ctx).Where("organization_id=? AND operation_id=?", org, modelPointKey("reserve", invocationID)).Take(&reserve).Error; err != nil {
		return err
	}
	if reserve.OperationType != "model_point_reserve" || reserve.RequestFingerprint != modelPointFingerprint(fact) ||
		result != modelPointResult(fact, "released", proof, 0, reserve.State == "succeeded") {
		return orgresource.ErrInvalidOwnerProof
	}
	if reserve.State == "failed" && reserve.FailureCode == "model_not_dispatched" {
		return nil
	}
	if reserve.State != "succeeded" {
		return orgresource.ErrInvalidOwnerProof
	}
	view, err := r.InspectModelInvocationReservation(ctx, org, invocationID)
	if err != nil || view.MemberID != fact.MemberID || view.State != "released" || view.SettledAt == nil || view.SettledAt.IsZero() {
		return orgresource.ErrInvalidOwnerProof
	}
	return nil
}

// ConfirmSkillAuthoringParameterRejection verifies the original zero-charge
// finalization of a request that OpenAI rejected after handoff.
func (r *GormModelInvocationRepository) ConfirmSkillAuthoringParameterRejection(ctx context.Context, org, invocationID string) error {
	return r.confirmWorkbenchParameterRejection(ctx, org, invocationID, aicapability.OperationAIWorkbenchSkillAuthoring)
}

func (r *GormModelInvocationRepository) ConfirmChatIntentParameterRejection(ctx context.Context, org, invocationID string) error {
	return r.confirmWorkbenchParameterRejection(ctx, org, invocationID, aicapability.OperationAIWorkbenchChatIntent)
}

func (r *GormModelInvocationRepository) confirmWorkbenchParameterRejection(ctx context.Context, org, invocationID string, operation aicapability.Operation) error {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return err
	}
	if fact.Operation != operation || !fact.IsWorkbenchOpenAIParameterRejection() {
		return orgresource.ErrInvalidOwnerProof
	}
	if err := r.authorizer.AuthorizeModelInvocation(ctx, fact); err != nil {
		return err
	}
	return r.confirmModelPointFinalization(ctx, fact, string(orgresource.ReservationCommitted), 0)
}

// ConfirmModelInvocationSettlement verifies the original resource transaction's
// immutable receipt. An invocation result alone does not prove settlement.
func (r *GormModelInvocationRepository) ConfirmModelInvocationSettlement(ctx context.Context, org, invocationID, runID string) error {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return err
	}
	if runID == "" || fact.AgentRunID != runID {
		return orgresource.ErrInvalidOwnerProof
	}
	if err := r.authorizer.AuthorizeModelInvocation(ctx, fact); err != nil {
		return err
	}
	if fact.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
		return r.confirmDirectModelSettlement(ctx, fact)
	}
	points, noDispatch, err := modelPointTerminal(fact)
	if err != nil {
		return err
	}
	state := string(orgresource.ReservationCommitted)
	if noDispatch {
		if fact.TextEstimate != (aicapability.TextEstimate{}) {
			return r.confirmModelInvocationNoDispatchRelease(ctx, fact)
		}
		state = string(orgresource.ReservationReleased)
	}
	return r.confirmModelPointFinalization(ctx, fact, state, points)
}

// ConfirmProductImagePlanningNoDispatchRelease binds the original task and
// invocation to Resource's existing zero-consumption finalization.
func (r *GormModelInvocationRepository) ConfirmProductImagePlanningNoDispatchRelease(ctx context.Context, org, actor, member, task, invocationID string) error {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return err
	}
	if fact.Operation != aicapability.OperationProductImagePlanning || !fact.NotSent() || fact.AgentRunID != "" || fact.BusinessTaskID != task || task == "" ||
		fact.UserID != actor || fact.MemberID != member || fact.ProviderRequestID != "" ||
		!fact.TextEstimate.AllowsInvocation(fact) {
		return orgresource.ErrInvalidOwnerProof
	}
	return r.confirmModelInvocationNoDispatchRelease(ctx, fact)
}

// ConfirmProductImagePlanningRejectedSettlement reads the original zero-point
// settlement of a supplier rejection. Like the other task-bound reads, this
// validates the exact identities without requiring a browser session in workers.
func (r *GormModelInvocationRepository) ConfirmProductImagePlanningRejectedSettlement(ctx context.Context, org, actor, member, task, invocationID string) error {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return err
	}
	proof := fact.ProviderRejectionProof
	if proof == nil || !aicapability.ProductImagePlanningRejectionVersion(proof.Version) ||
		fact.UserID != actor || fact.MemberID != member || fact.BusinessTaskID != task ||
		aicapability.ValidateProviderRejection(fact) != nil {
		return orgresource.ErrInvalidOwnerProof
	}
	view, err := r.InspectModelInvocationReservation(ctx, org, invocationID)
	if err != nil || view.State != string(orgresource.ReservationCommitted) || view.SettledAt == nil ||
		view.SettlementOperationID == nil || *view.SettlementOperationID != modelPointKey("finalize", invocationID) {
		return orgresource.ErrInvalidOwnerProof
	}
	return r.confirmModelPointFinalization(ctx, fact, string(orgresource.ReservationCommitted), 0)
}

// ReadProductImagePlanningSettlement verifies the exact vision invocation and
// its original point settlement. It does not release or reprice anything.
func (r *GormModelInvocationRepository) ReadProductImagePlanningSettlement(ctx context.Context, org, actor, member, task, invocationID, inputHash, outputHash string) (int64, error) {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return 0, err
	}
	if fact.Operation != aicapability.OperationProductImagePlanning || fact.BillingMode != aicapability.ModelPlatformPoints ||
		fact.Outcome != aicapability.InvocationSucceeded || fact.AgentRunID != "" || fact.BusinessTaskID != task ||
		fact.UserID != actor || fact.MemberID != member || fact.InputHash != inputHash || fact.OutputHash != outputHash ||
		inputHash == "" || outputHash == "" ||
		fact.TextEstimate != (aicapability.TextEstimate{}) && (!fact.TextEstimate.AllowsInvocation(fact) || fact.ProviderRequestID == "") {
		return 0, orgresource.ErrInvalidOwnerProof
	}
	if fact.SettlementVersion == aicapability.InvocationDirectSettlementV1 {
		receipt, err := r.readDirectModelSettlement(ctx, fact)
		return receipt.Charged, err
	}
	points, noDispatch, err := modelPointTerminal(fact)
	if err != nil || noDispatch || fact.TextEstimate.AllocationVersion == aicapability.ProductImageTrialAllocationV1 &&
		points > fact.TextEstimate.CustomerMicropoints {
		return 0, orgresource.ErrInvalidOwnerProof
	}
	view, err := r.InspectModelInvocationReservation(ctx, org, invocationID)
	finalID := modelPointKey("finalize", invocationID)
	if err != nil || view.State != string(orgresource.ReservationCommitted) || view.SettlementOperationID == nil ||
		*view.SettlementOperationID != finalID || view.SettledAt == nil || view.SettledAt.IsZero() {
		return 0, orgresource.ErrInvalidOwnerProof
	}
	if err := r.confirmModelPointFinalization(ctx, fact, string(orgresource.ReservationCommitted), points); err != nil {
		return 0, err
	}
	if fact.TextEstimate != (aicapability.TextEstimate{}) {
		points = min(points, fact.TextEstimate.CustomerMicropoints)
	}
	return points, nil
}

// ConfirmWorkbenchIntentEstimateSettlement reads the original Resource receipt.
// The finalize transaction commits the customer settlement and risk closure together.
func (r *GormModelInvocationRepository) ConfirmWorkbenchIntentEstimateSettlement(ctx context.Context, org, invocationID string) error {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return err
	}
	if fact.Operation != aicapability.OperationAIWorkbenchChatIntent ||
		fact.TextEstimate.AllocationVersion != aicapability.WorkbenchSkillEstimateV1 || fact.Outcome != aicapability.InvocationSucceeded {
		return orgresource.ErrInvalidOwnerProof
	}
	if err = r.authorizer.AuthorizeModelInvocation(ctx, fact); err != nil {
		return err
	}
	points, noDispatch, err := modelPointTerminal(fact)
	if err != nil || noDispatch {
		return orgresource.ErrInvalidOwnerProof
	}
	view, err := r.InspectModelInvocationReservation(ctx, org, invocationID)
	finalKey := modelPointKey("finalize", invocationID)
	if err != nil || view.State != string(orgresource.ReservationCommitted) || view.SettlementOperationID == nil ||
		*view.SettlementOperationID != finalKey || view.SettledAt == nil {
		return orgresource.ErrInvalidOwnerProof
	}
	return r.confirmModelPointFinalization(ctx, fact, string(orgresource.ReservationCommitted), points)
}

func (r *GormModelInvocationRepository) confirmModelPointFinalization(ctx context.Context, fact aicapability.InvocationRecord, state string, points int64) error {
	fact.StartedAt = fact.StartedAt.UTC().Truncate(time.Microsecond)
	fact.FinishedAt = fact.FinishedAt.UTC().Truncate(time.Microsecond)
	proof := modelPointFactHash(fact)
	var final organizationResourceOperationRow
	if err := r.db.WithContext(ctx).Where("organization_id = ? AND operation_id = ?", fact.TenantID, modelPointKey("finalize", fact.InvocationID)).Take(&final).Error; err != nil {
		return err
	}
	var result modelPointFinalResult
	if final.State != "succeeded" || final.OperationType != "model_point_finalize" || final.RequestFingerprint != proof ||
		final.CompletedAt == nil || json.Unmarshal([]byte(final.ImmutableResult), &result) != nil ||
		result != modelPointResult(fact, state, proof, points, true) {
		return orgresource.ErrInvalidOwnerProof
	}
	return nil
}

// ReadStoreRouteDecisionSettlement verifies the original no-Run Choice fact
// and returns the already committed customer charge. Zero is a valid receipt.
func (r *GormModelInvocationRepository) ReadStoreRouteDecisionSettlement(ctx context.Context, org, actor, member, invocationID, inputHash, outputHash string) (int64, error) {
	fact, err := r.readFact(ctx, org, invocationID)
	if err != nil {
		return 0, err
	}
	if !fact.IsDirectStoreRouteDecision() || fact.UserID != actor || fact.MemberID != member ||
		inputHash == "" || fact.InputHash != inputHash || fact.OutputHash != outputHash ||
		(fact.Outcome != aicapability.InvocationSucceeded || outputHash == "") &&
			(fact.Outcome != aicapability.InvocationUsageObservedFailed || outputHash != "") {
		return 0, orgresource.ErrInvalidOwnerProof
	}
	receipt, err := r.readDirectModelSettlement(ctx, fact)
	if err != nil {
		return 0, err
	}
	return receipt.Charged, nil
}
