package aicapability

import (
	"context"
	"errors"
	"time"
)

var ErrInvalidInvocationUsage = errors.New("invalid successful invocation usage")

// AllowsDirectModelSettlement limits the version to its admitted consumers.
// The invocation and Resource owners both check the exact same scope.
func (record InvocationRecord) AllowsDirectModelSettlement() bool {
	if record.Operation == OperationCommerceGoalDecision {
		return record.BillingMode == ModelPlatformPoints && record.ValidCommerceGoalBinding()
	}
	if record.IsDirectStoreRouteDecision() {
		return true
	}
	if record.Operation == OperationProductContentDecision {
		return true
	}
	if record.Operation != OperationProductImagePlanning || record.Capability != CapabilityProductImageAnalysis ||
		record.AgentRunID != "" || record.BusinessTaskID == "" || record.ProviderID != "bailian" ||
		record.ModelID != BailianProductVisionModel || !record.OfficialTariff.IsBailianProductVisionTariff() ||
		record.PromptKey != ProductImageEvidenceSchemaVersion || record.PromptVersion != GRSaiPublicProductImagePromptVersion ||
		record.InputHash == "" || record.PolicyVersion != record.OfficialTariff.PriceVersion || record.Currency != record.OfficialTariff.Currency {
		return false
	}
	if record.Outcome == InvocationSucceeded || record.Outcome == InvocationUsageObservedFailed {
		return record.ProviderRequestID != "" && record.OutputHash != ""
	}
	return true
}

// IsDirectStoreRouteDecision identifies the independently admitted, no-Run
// Choice operation. The frozen provider protocol and tariff must agree.
func (record InvocationRecord) IsDirectStoreRouteDecision() bool {
	return record.Operation == OperationAIWorkbenchStoreRoute && record.Capability == CapabilityDecision &&
		record.AgentRunID == "" && record.BusinessTaskID == "" &&
		record.BillingMode == ModelPlatformPoints && record.SettlementVersion == InvocationDirectSettlementV1 &&
		record.PolicyVersion == record.OfficialTariff.UsageVersion && record.PromptVersion == StoreRouteDecisionPromptVersion &&
		record.PromptKey == StoreRouteDecisionSchemaVersion && record.Currency == record.OfficialTariff.Currency &&
		record.OfficialTariff.MatchesStoreRouteChoice(record.ProviderID, record.ModelID) && record.ConfigurationVersion != "" &&
		record.CredentialReference != "" && record.InputHash != ""
}

// MatchesStoreRouteChoice recognizes the tariff for the exact provider protocol.
func (p OfficialModelTariff) MatchesStoreRouteChoice(provider, model string) bool {
	return p.Valid() && p.MatchesWireModel(model) &&
		(provider == "openai" && p.UsageVersion == DecisionChoiceUsageV1 ||
			provider == "bailian" && p.UsageVersion == BailianSystemOneChoiceUsageV1)
}

// ValidPointInvocationCapacity preserves the legacy technical bounds. Choice
// sends no completion limit and must not freeze a fabricated positive value.
func (record InvocationRecord) ValidPointInvocationCapacity() bool {
	if record.IsDirectStoreRouteDecision() {
		return record.MaximumPromptTokens > 0 && record.MaximumCompletionTokens == 0 &&
			(record.OfficialTariff.UsageVersion != BailianSystemOneChoiceUsageV1 || record.MaximumPromptTokens <= BailianSystemOneMaxInput)
	}
	return record.MaximumPromptTokens > 0 && record.MaximumCompletionTokens > 0
}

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
	if record.BillingMode == ModelUsageOnly || record.BillingMode == ModelPlatformVerification {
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

// ReservedDispatchMicropoints prices only newly held dispatches on the
// observed-usage protocol. It never changes the original tariff for settlement.
func (f InvocationRecord) ReservedDispatchMicropoints() (int64, error) {
	if !f.ReserveBeforeSend || f.SettlementVersion != InvocationDirectSettlementV1 ||
		f.BillingMode != ModelPlatformPoints || !f.AllowsDirectModelSettlement() ||
		!f.ValidPointInvocationCapacity() || f.TextEstimate != (TextEstimate{}) ||
		f.ProviderRejectionProof != nil || !f.OfficialTariff.Valid() || !f.OfficialTariff.MatchesWireModel(f.ModelID) {
		return 0, ErrInvalidInvocationUsage
	}
	t := f.OfficialTariff
	if !f.IsDirectStoreRouteDecision() {
		return t.ReserveTextMicropoints(f.MaximumPromptTokens, f.MaximumCompletionTokens)
	}
	// Both admitted Choice protocols charge input only. OpenAI may
	// charge a cache write at a higher rate than ordinary input.
	t.Rates.InputText = max(t.Rates.InputText, t.Rates.CachedInputText, t.Rates.CacheWriteInputText)
	return t.micropoints(BillableModelUsage{MappingVersion: t.UsageVersion, Complete: true, InputText: f.MaximumPromptTokens}, true)
}
