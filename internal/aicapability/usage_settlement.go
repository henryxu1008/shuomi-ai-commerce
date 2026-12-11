package aicapability

import (
	"context"
	"errors"
	"time"
)

var ErrInvalidInvocationUsage = errors.New("invalid successful invocation usage")

// InvocationUsageSettler is the narrow adapter boundary from observed AI
// facts to commercial usage accounting. It deliberately accepts no task or
// generation counters.
type InvocationUsageSettler interface {
	SettleAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error
}

// DueModelSettlement identifies the original invocation and the due time
// written by its current recovery worker.
type DueModelSettlement struct {
	TenantID, InvocationID string
	DueAt                  time.Time
}

// SettleSuccessfulInvocation forwards provider-observed, internally
// consistent token usage for successful invocations and current native structured-output
// failure terminals. Ordinary failures remain unbilled.
// The adapter is idempotent at the commercial owner using invocation identity.
func SettleSuccessfulInvocation(ctx context.Context, record InvocationRecord, settler InvocationUsageSettler) error {
	if record.BillingMode == ModelUsageOnly {
		return nil
	}
	if record.ErrorCode == SkillAuthoringOpenAIParameterRejectedV1 || record.ErrorCode == ChatIntentOpenAIParameterRejectedV1 {
		if !record.IsWorkbenchOpenAIParameterRejection() || settler == nil {
			return ErrInvalidInvocationUsage
		}
		return settler.SettleAIInvocationUsage(ctx, record.TenantID, record.MemberID, record.InvocationID, 0, record.FinishedAt.UTC())
	}
	if record.ProviderRejectionProof != nil {
		if ValidateProviderRejection(record) != nil || settler == nil {
			return ErrInvalidInvocationUsage
		}
		return settler.SettleAIInvocationUsage(ctx, record.TenantID, record.MemberID, record.InvocationID, 0, record.FinishedAt.UTC())
	}
	if record.Outcome == InvocationUsageObservedFailed && !SupportsObservedUsageFailure(record.Operation) {
		return ErrInvalidInvocationUsage
	}
	if record.Outcome != InvocationSucceeded && record.Outcome != InvocationUsageObservedFailed || !record.UsageKnown {
		return nil
	}
	if record.TenantID == "" || record.UserID == "" || record.MemberID == "" || record.InvocationID == "" || record.TotalTokens <= 0 && !record.HasBillableZeroUsage() || record.PromptTokens < 0 || record.CompletionTokens < 0 || record.PromptTokens+record.CompletionTokens != record.TotalTokens || record.FinishedAt.IsZero() {
		return ErrInvalidInvocationUsage
	}
	if settler == nil {
		return ErrInvalidInvocationUsage
	}
	return settler.SettleAIInvocationUsage(ctx, record.TenantID, record.MemberID, record.InvocationID, int64(record.TotalTokens), record.FinishedAt.UTC())
}
