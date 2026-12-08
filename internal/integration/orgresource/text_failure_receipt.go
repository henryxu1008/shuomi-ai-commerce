package orgresourceadapter

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
)

type TextFailurePointReceipt struct {
	State       string
	Micropoints int64
}

// ReadTextFailurePointReceipt verifies a finalization against the exact
// invocation already authorized by the Workbench message or task reader.
// It does not acquire a new reservation or reconcile the original one.
func (r *GormModelInvocationRepository) ReadTextFailurePointReceipt(ctx context.Context, original aicapability.InvocationRecord) (TextFailurePointReceipt, error) {
	fact, err := r.readFact(ctx, original.TenantID, original.InvocationID)
	if err != nil {
		return TextFailurePointReceipt{}, err
	}
	if fact.UserID != original.UserID || fact.MemberID != original.MemberID ||
		fact.InputHash != original.InputHash || fact.AgentRunID != original.AgentRunID ||
		fact.Operation != original.Operation ||
		(fact.Operation != aicapability.OperationAIWorkbenchChatPlan && fact.Operation != aicapability.OperationProductContentDecision) {
		return TextFailurePointReceipt{}, orgresource.ErrInvalidOwnerProof
	}

	if fact.NotSent() {
		if err := r.confirmModelInvocationNoDispatchRelease(ctx, fact); err != nil {
			return TextFailurePointReceipt{}, err
		}
		return TextFailurePointReceipt{State: string(orgresource.ReservationReleased)}, nil
	}
	// A Workbench result may be unknown even though the model finished
	// successfully. modelPointTerminal validates both billable outcomes.
	points, _, err := modelPointTerminal(fact)
	if err != nil {
		return TextFailurePointReceipt{}, err
	}
	state := string(orgresource.ReservationCommitted)
	if err := r.confirmModelPointFinalization(ctx, fact, state, points); err != nil {
		return TextFailurePointReceipt{}, err
	}
	if fact.TextEstimate != (aicapability.TextEstimate{}) {
		points = min(points, fact.TextEstimate.CustomerMicropoints)
	}
	return TextFailurePointReceipt{State: state, Micropoints: points}, nil
}
