package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// GenerateNativeProductContent executes one governed model round for the
// admitted native title path. ADK owns tool dispatch and follow-up rounds.
// admitSpend must read current account/member authorization and capacity to
// spend without changing any counters or creating a hold. The caller supplies only accounts without an additional spending cap.
func (e *Executor) GenerateNativeProductContent(ctx context.Context, input aicapability.TextInputIdentity,
	messages []*schema.Message, source *schema.ToolInfo,
	admitSpend func(context.Context, aicapability.InvocationRecord) error,
) (*schema.Message, error) {
	p := input.Profile
	if e == nil || e.Ledger == nil || e.Admission == nil || e.Resolve == nil || e.Authorize == nil ||
		e.AuthorizeInvocation == nil || admitSpend == nil || !dispatchContextActive(ctx) ||
		input.Operation != aicapability.OperationProductContentDecision || input.InvocationID == "" || input.AgentRunID == "" ||
		input.OrganizationID == "" || input.ActorID == "" || input.MemberID == "" ||
		p.BillingMode != aicapability.ModelPlatformPoints || p.AdapterPolicyVersion != OpenAIMiniTextAdapterPolicy ||
		input.Image != nil || len(input.Images) != 0 || input.Budget != (aicapability.TextBudgetRequest{}) ||
		input.TaskBudget != (aicapability.TextTaskBudget{}) || !ValidRouteProfile(p, input.Operation) || p.MaximumPromptTokens <= 128 {
		return nil, ErrNotDispatched
	}
	metadata := admissionMetadata(input)
	ctx, cancel := context.WithTimeout(ctx, p.DeadlineBound)
	defer cancel()
	if err := e.Authorize(ctx, metadata); err != nil {
		return nil, errors.Join(ErrNotDispatched, err)
	}
	route, err := e.Resolve(ctx, metadata)
	if err != nil || route.CredentialOwner != credential.PlatformOwner || route.Endpoint != TitlePilotOpenAIEndpoint ||
		route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) ||
		!sameRoute(route, QualifiedRoute{CredentialOwner: route.CredentialOwner, Profile: p, Endpoint: route.Endpoint, APIKey: route.APIKey}) {
		return nil, errors.Join(ErrNotDispatched, err)
	}
	release, err := e.Admission.Acquire(ctx, metadata)
	if err != nil {
		return nil, errors.Join(ErrNotDispatched, err)
	}
	defer release()

	config := ComponentConfig{Adapter: AdapterOpenAICompatible, ProviderID: p.ProviderID, Endpoint: route.Endpoint, APIKey: route.APIKey,
		ModelID: p.ModelID, AdapterPolicyVersion: p.AdapterPolicyVersion, MaximumOutputTokens: int(p.MaximumCompletionTokens)}
	limits := GuardConfig{Adapter: config.Adapter, ProviderID: p.ProviderID, Endpoint: route.Endpoint, ModelID: p.ModelID,
		AdapterPolicyVersion: p.AdapterPolicyVersion, BillingUsageVersion: p.OfficialTariff.UsageVersion, Logger: e.Logger,
		MaximumOutputTokens: config.MaximumOutputTokens, MaximumResponseBytes: int64(p.MaximumOutputBytes),
		MaximumRequestBytes: min(int64(p.MaximumInputBytes), p.MaximumPromptTokens-128), Timeout: p.DeadlineBound}
	checkCurrent := func(ctx context.Context, fact aicapability.InvocationRecord) error {
		if !dispatchContextActive(ctx) {
			return ErrNotDispatched
		}
		if err := e.Authorize(ctx, metadata); err != nil {
			return err
		}
		current, err := e.Resolve(ctx, metadata)
		if err != nil || !sameRoute(route, current) || current.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) {
			return ErrNotDispatched
		}
		if err := e.AuthorizeInvocation(ctx, fact); err != nil {
			return err
		}
		if err := admitSpend(ctx, fact); err != nil {
			return err
		}
		if !dispatchContextActive(ctx) {
			return ErrNotDispatched
		}
		return nil
	}
	var fact aicapability.InvocationRecord
	claimed := false
	message, usage, err := GenerateProductContentToolRound(ctx, config, limits, e.BaseTransport, messages, source, func(ctx context.Context, hash string) error {
		fact = aicapability.InvocationRecord{
			SettlementVersion: aicapability.InvocationDirectSettlementV1, BillingMode: p.BillingMode,
			InvocationID: input.InvocationID, AgentRunID: input.AgentRunID, BusinessTaskID: input.BusinessTaskID,
			TenantID: input.OrganizationID, UserID: input.ActorID, MemberID: input.MemberID,
			Capability: capabilityFor(input.Operation), Operation: input.Operation, ProviderID: p.ProviderID, ModelID: p.ModelID,
			CredentialReference: p.CredentialVersion, ConfigurationVersion: p.RoutingPolicyVersion, PolicyVersion: p.CostPricingVersion,
			PromptKey: p.OutputSchemaVersion, PromptVersion: p.PromptVersion, PromptHash: hash, InputHash: hash, OfficialTariff: p.OfficialTariff,
			MaximumPromptTokens: p.MaximumPromptTokens, MaximumCompletionTokens: p.MaximumCompletionTokens,
			StartedAt: time.Now().UTC(), Attempt: 1, Outcome: aicapability.InvocationDispatched, Currency: p.Currency,
		}
		if err := checkCurrent(ctx, fact); err != nil {
			return err
		}
		acquired, err := e.Ledger.ClaimInvocation(ctx, fact)
		if err != nil || !acquired {
			return ErrOutcomeUnknown
		}
		claimed = true
		return checkCurrent(ctx, fact)
	})
	if !claimed {
		if errors.Is(err, ErrOutcomeUnknown) {
			return nil, ErrOutcomeUnknown
		}
		return nil, err
	}
	if !usage.Known {
		if errors.Is(err, ErrNotDispatched) && !errors.Is(err, ErrOutcomeUnknown) {
			fact.Outcome, fact.ErrorCode = aicapability.InvocationFailed, "rejected_before_dispatch"
			fact.FinishedAt, fact.UsageKnown = time.Now().UTC(), true
			if recordErr := e.terminal(ctx, fact); recordErr != nil {
				return nil, errors.Join(ErrOutcomeUnknown, recordErr)
			}
		}
		return nil, err
	}
	fact.FinishedAt, fact.UsageKnown = time.Now().UTC(), true
	fact.PromptTokens, fact.CompletionTokens, fact.TotalTokens = usage.PromptTokens, usage.CompletionTokens, usage.TotalTokens
	fact.BillableUsage = usage.BillableUsage
	if err != nil {
		fact.Outcome, fact.ErrorCode = aicapability.InvocationUsageObservedFailed, "native_content_output_invalid"
	} else {
		fact.Outcome = aicapability.InvocationSucceeded
		output, encodeErr := json.Marshal(message)
		if encodeErr != nil {
			fact.Outcome, fact.ErrorCode = aicapability.InvocationUsageObservedFailed, "native_content_output_invalid"
			err = ErrInvalid
		} else {
			fact.OutputHash = responseWireDigest(output)
		}
	}
	if settleErr := e.terminal(ctx, fact); settleErr != nil {
		return nil, errors.Join(ErrOutcomeUnknown, settleErr)
	}
	return message, err
}
