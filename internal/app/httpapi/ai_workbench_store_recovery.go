package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	orgresourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
)

func routingInvocationOperation(command aiworkbench.StoreRouteCommand) aicapability.Operation {
	if len(command.TurnInput) == 0 {
		return aicapability.OperationAIWorkbenchStoreRoute
	}
	var envelope aiworkbench.ChatTurnEnvelope
	if json.Unmarshal(command.TurnInput, &envelope) != nil || !envelope.ValidBudgetContract() {
		return ""
	}
	return aicapability.OperationAIWorkbenchChatIntent
}

// verifyStoreRouteSettlement never changes either owner. A successful model
// record alone is insufficient: resource settlement may have failed later.
func verifyStoreRouteSettlement(ctx context.Context, command aiworkbench.StoreRouteCommand,
	readInvocation func(context.Context, string, string) (aicapability.InvocationRecord, error),
	readReservation func(context.Context, string, string) (orgresourceadapter.ModelInvocationReservation, error),
) error {
	_, err := settledStoreRouteInvocation(ctx, command, readInvocation, readReservation, false)
	return err
}

func settledStoreRouteInvocation(ctx context.Context, command aiworkbench.StoreRouteCommand,
	readInvocation func(context.Context, string, string) (aicapability.InvocationRecord, error),
	readReservation func(context.Context, string, string) (orgresourceadapter.ModelInvocationReservation, error),
	requireSettlementOperation bool,
) (aicapability.InvocationRecord, error) {
	if ctx == nil || readInvocation == nil || command.Scope.OrganizationID == "" || command.Scope.ActorID == "" || command.InvocationID == "" || command.MemberID == "" || command.InputHash == "" {
		return aicapability.InvocationRecord{}, aiworkbench.ErrUnavailable
	}
	fact, err := readInvocation(ctx, command.Scope.OrganizationID, command.InvocationID)
	if err != nil || fact.TenantID != command.Scope.OrganizationID || fact.UserID != command.Scope.ActorID || fact.MemberID != command.MemberID || fact.InvocationID != command.InvocationID || fact.InputHash != command.InputHash || fact.Operation != routingInvocationOperation(command) || fact.Outcome != aicapability.InvocationSucceeded || !fact.UsageKnown {
		return aicapability.InvocationRecord{}, aiworkbench.ErrUnavailable
	}
	if fact.BillingMode == aicapability.ModelUsageOnly {
		if fact.OutputHash == "" {
			return aicapability.InvocationRecord{}, aiworkbench.ErrUnavailable
		}
		return fact, nil
	}
	if readReservation == nil || !fact.EstimatedCostKnown {
		return aicapability.InvocationRecord{}, aiworkbench.ErrUnavailable
	}
	reservation, err := readReservation(ctx, command.Scope.OrganizationID, command.InvocationID)
	if err != nil || reservation.OrganizationID != command.Scope.OrganizationID || reservation.InvocationID != command.InvocationID || reservation.MemberID != command.MemberID || reservation.State != "committed" || reservation.SettledAt == nil || reservation.SettledAt.IsZero() ||
		requireSettlementOperation && (reservation.SettlementOperationID == nil || *reservation.SettlementOperationID == "") {
		return aicapability.InvocationRecord{}, aiworkbench.ErrUnavailable
	}
	return fact, nil
}

func verifyStoreRouteDecision(ctx context.Context, command aiworkbench.StoreRouteCommand, decision aiworkbench.StoreRoute,
	readInvocation func(context.Context, string, string) (aicapability.InvocationRecord, error),
	readReservation func(context.Context, string, string) (orgresourceadapter.ModelInvocationReservation, error),
) error {
	parsed, err := aiworkbench.ParseStoreRoute([]byte(decision.RawOutput))
	if len(command.TurnInput) > 0 {
		var envelope aiworkbench.ChatTurnEnvelope
		if json.Unmarshal(command.TurnInput, &envelope) != nil || !envelope.ValidBudgetContract() {
			return aiworkbench.ErrUnavailable
		}
		parsed, err = envelope.ParseDecision([]byte(decision.RawOutput))
	}
	if err != nil || parsed.Kind != decision.Kind || parsed.Status != decision.Status {
		return aiworkbench.ErrUnavailable
	}
	fact, err := settledStoreRouteInvocation(ctx, command, readInvocation, readReservation, false)
	sum := sha256.Sum256([]byte(decision.RawOutput))
	if err != nil || fact.OutputHash != hex.EncodeToString(sum[:]) {
		return aiworkbench.ErrUnavailable
	}
	return nil
}
