package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// NativeProductContentAdmission supplies the trusted payer policy and the
// Workbench checks around a single native round. AdmitSpend only reads current
// membership, balance and the authoritative absence of additional spend limits.
// BeforeSend checks the original business
// command outside the short payer transaction.
type NativeProductContentAdmission struct {
	Policy           func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error)
	AdmitSpend       func(context.Context) error
	BeforeSend       func(context.Context) error
	ValidateTerminal func(string) bool
}

// GenerateNativeProductContent executes one governed round. ADK owns tool
// dispatch and follow-up rounds, each using its original Invocation key.
func (e *Executor) GenerateNativeProductContent(ctx context.Context, input aicapability.TextInputIdentity,
	messages []*schema.Message, source *schema.ToolInfo,
	admission NativeProductContentAdmission,
) (*schema.Message, error) {
	if e == nil || e.Authorize == nil || ctx == nil ||
		input.Operation != aicapability.OperationProductContentDecision || input.InvocationID == "" ||
		input.AgentRunID == "" || input.BusinessTaskID == "" ||
		input.OrganizationID == "" || input.ActorID == "" || input.MemberID == "" {
		return nil, ErrNotDispatched
	}
	p := input.Profile
	if p.DeadlineBound > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, p.DeadlineBound)
		defer cancel()
	}
	metadata := admissionMetadata(input)
	lookupCtx, endLookup := context.WithTimeout(ctx, 3*time.Second)
	defer endLookup()
	if err := e.Authorize(lookupCtx, metadata); err != nil {
		// After revocation the caller cannot inspect the original key.
		// Return the same indeterminate result regardless of its existence.
		return nil, ErrOutcomeUnknown
	}
	original, ok := e.Ledger.(interface {
		HasInvocationID(context.Context, string) (bool, error)
	})
	if !ok {
		return nil, ErrOutcomeUnknown
	}
	exists, err := original.HasInvocationID(lookupCtx, input.InvocationID)
	endLookup()
	if err != nil || exists {
		return nil, errors.Join(ErrOutcomeUnknown, err)
	}

	bailianTitle := agentconfig.BailianNativeTitleProfile(p)
	bailianText := p.AdapterKind == string(AdapterBailianResponses) && p.AdapterPolicyVersion == BailianResponsesPolicy
	bailian := bailianTitle || bailianText
	routeProfile := p
	if bailianTitle {
		// Reuse the registered Beijing tariff and capacity checks without
		// registering a new general-purpose or production route.
		routeProfile.AdapterPolicyVersion = BailianResponsesPolicy
	}
	if e.Admission == nil || e.Resolve == nil || e.AuthorizeInvocation == nil ||
		admission.Policy == nil || admission.AdmitSpend == nil || admission.BeforeSend == nil || !dispatchContextActive(ctx) ||
		p.BillingMode != aicapability.ModelPlatformPoints || !bailian && p.AdapterPolicyVersion != OpenAIMiniTextAdapterPolicy ||
		bailian && admission.ValidateTerminal == nil ||
		bailianText && (source != nil || len(messages) != 2) ||
		input.Image != nil || len(input.Images) != 0 || input.Budget != (aicapability.TextBudgetRequest{}) ||
		input.TaskBudget != (aicapability.TextTaskBudget{}) || !ValidRouteProfile(routeProfile, input.Operation) || p.MaximumPromptTokens <= 128 {
		return nil, ErrNotDispatched
	}
	claimer, ok := e.Ledger.(aicapability.SharedPlatformDispatchClaimer)
	if !ok {
		return nil, ErrNotDispatched
	}
	route, err := e.Resolve(ctx, metadata)
	endpointOK := route.Endpoint == TitlePilotOpenAIEndpoint
	if bailian {
		endpointOK = ValidAdapterEndpoint(AdapterBailianResponses, route.Endpoint)
	}
	if err != nil || route.CredentialOwner != credential.PlatformOwner || !endpointOK ||
		route.TextPurposeSpendLimits != (aicapability.TextPurposeSpendLimits{}) ||
		!sameRoute(route, QualifiedRoute{CredentialOwner: route.CredentialOwner, Profile: p, Endpoint: route.Endpoint, APIKey: route.APIKey}) {
		return nil, errors.Join(ErrNotDispatched, err)
	}
	transport := e.BaseTransport
	if transport == nil && bailianTitle && credential.IsRegisteredConnection(p.ConnectionID) {
		transport = NewRegisteredChannelTransport()
	}
	if transport == nil {
		return nil, ErrNotDispatched
	}
	policy, err := admission.Policy(ctx, metadata)
	if err != nil || !policy.Valid() || policy.MaxInFlight != 1 {
		return nil, errors.Join(ErrNotDispatched, err)
	}
	if err := admission.AdmitSpend(ctx); err != nil {
		return nil, errors.Join(ErrNotDispatched, err)
	}
	release, err := e.Admission.Acquire(ctx, metadata)
	if err != nil {
		return nil, errors.Join(ErrNotDispatched, err)
	}
	defer release()

	config := ComponentConfig{Adapter: AdapterOpenAICompatible, ProviderID: p.ProviderID, Endpoint: route.Endpoint, APIKey: route.APIKey,
		ModelID: p.ModelID, AdapterPolicyVersion: p.AdapterPolicyVersion, MaximumOutputTokens: int(p.MaximumCompletionTokens)}
	if bailian {
		config.Adapter, config.AdapterPolicyVersion = AdapterBailianResponses, BailianShortBusinessPolicy
	}
	limits := GuardConfig{Adapter: config.Adapter, ProviderID: p.ProviderID, Endpoint: route.Endpoint, ModelID: p.ModelID,
		AdapterPolicyVersion: config.AdapterPolicyVersion, BillingUsageVersion: p.OfficialTariff.UsageVersion, Logger: e.Logger,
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
		return admission.AdmitSpend(ctx)
	}
	var fact aicapability.InvocationRecord
	writer := terminalWriter{ctx: ctx}
	defer writer.close()
	claimed := false
	var reserveErr error
	finalGate := func(ctx context.Context, hash string) error {
		fact = aicapability.InvocationRecord{
			SettlementVersion: aicapability.InvocationDirectSettlementV1, ReserveBeforeSend: true, BillingMode: p.BillingMode,
			InvocationID: input.InvocationID, AgentRunID: input.AgentRunID, BusinessTaskID: input.BusinessTaskID,
			TenantID: input.OrganizationID, UserID: input.ActorID, MemberID: input.MemberID,
			Capability: capabilityFor(input.Operation), Operation: input.Operation, ProviderID: p.ProviderID, ModelID: p.ModelID,
			CredentialReference: p.CredentialVersion, ConfigurationVersion: p.RoutingPolicyVersion, PolicyVersion: p.CostPricingVersion,
			PromptKey: p.OutputSchemaVersion, PromptVersion: p.PromptVersion, PromptHash: hash, InputHash: hash, OfficialTariff: p.OfficialTariff,
			MaximumPromptTokens: p.MaximumPromptTokens, MaximumCompletionTokens: p.MaximumCompletionTokens,
			StartedAt: time.Now().UTC(), Attempt: 1, Outcome: aicapability.InvocationDispatched, Currency: p.Currency,
		}
		if err := admission.BeforeSend(ctx); err != nil {
			return err
		}
		current := func(gateCtx context.Context) (aicapability.SharedPlatformSendPolicy, error) {
			if err := checkCurrent(gateCtx, fact); err != nil {
				return aicapability.SharedPlatformSendPolicy{}, errors.Join(aicapability.ErrSharedPlatformSendStopped, err)
			}
			live, err := admission.Policy(gateCtx, metadata)
			if err != nil || !dispatchContextActive(gateCtx) {
				return aicapability.SharedPlatformSendPolicy{}, errors.Join(aicapability.ErrSharedPlatformSendStopped, err)
			}
			return live, nil
		}
		acquired, err := claimer.ClaimSharedPlatformDispatch(ctx, fact, policy, current)
		if !acquired {
			if errors.Is(err, aicapability.ErrSharedPlatformSendStopped) {
				return err
			}
			return ErrOutcomeUnknown
		}
		claimed = true
		live, err := current(ctx)
		if err != nil || live != policy {
			return errors.Join(ErrNotDispatched, err)
		}
		reserveErr = e.reserveClaimedUsage(ctx, fact)
		if reserveErr != nil {
			return errors.Join(ErrNotDispatched, reserveErr)
		}
		if err := admission.BeforeSend(ctx); err != nil {
			return err
		}
		if !dispatchContextActive(ctx) {
			return ErrNotDispatched
		}
		return writer.reserve(ctx, e.Ledger, fact)
	}
	var message *schema.Message
	var usage ObservedUsage
	if bailian {
		var providerID string
		message, usage, providerID, err = generateBailianNativeContentRound(ctx, config, limits, transport, messages, source, finalGate)
		fact.ProviderRequestID = providerID
		if err == nil && len(message.ToolCalls) == 0 && !admission.ValidateTerminal(message.Content) {
			err = ErrInvalid
		}
	} else {
		message, usage, err = GenerateProductContentToolRound(ctx, config, limits, transport, messages, source, finalGate)
	}
	if !claimed {
		if errors.Is(err, ErrOutcomeUnknown) {
			return nil, ErrOutcomeUnknown
		}
		return nil, err
	}
	if !usage.Known {
		if errors.Is(err, ErrNotDispatched) && !errors.Is(err, ErrOutcomeUnknown) {
			fact.Outcome, fact.ErrorCode = aicapability.InvocationFailed, "rejected_before_dispatch"
			if reserveErr != nil {
				fact.ErrorCode = "reservation_failed_before_dispatch"
			}
			fact.FinishedAt, fact.UsageKnown = time.Now().UTC(), true
			if recordErr := e.terminal(writer.ctx, fact); recordErr != nil {
				return nil, errors.Join(ErrOutcomeUnknown, recordErr)
			}
			return nil, err
		}
		return nil, errors.Join(ErrOutcomeUnknown, err)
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
	if settleErr := e.terminal(writer.ctx, fact); settleErr != nil {
		return nil, errors.Join(ErrOutcomeUnknown, settleErr)
	}
	if err != nil {
		return &schema.Message{Role: schema.Assistant, ResponseMeta: &schema.ResponseMeta{Usage: &schema.TokenUsage{
			PromptTokens: usage.PromptTokens, CompletionTokens: usage.CompletionTokens, TotalTokens: usage.TotalTokens,
		}}}, errors.Join(ErrObservedInvalidSettled, err)
	}
	return message, err
}
