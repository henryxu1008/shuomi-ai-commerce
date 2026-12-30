package aicapability

import (
	"context"
	"strconv"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
)

type RouteOutcome string

const (
	RouteOutcomeActive RouteOutcome = "active"
)

type InvocationOutcome string

const (
	// InvocationDispatched is a durable provider-dispatch boundary. Once this
	// fact exists, retries must not issue the provider call again without a
	// provider-side idempotency contract.
	InvocationDispatched InvocationOutcome = "dispatched"
	InvocationSucceeded  InvocationOutcome = "succeeded"
	InvocationFailed     InvocationOutcome = "failed"
	// InvocationUsageObservedFailed is limited to current native structured-output failures
	// with trustworthy provider-observed tokens. It bills consumption without
	// claiming that the structured output was accepted.
	InvocationUsageObservedFailed InvocationOutcome = "usage_observed_failed"
)

// InvocationDirectSettlementV1 pins the observed-usage receipt protocol.
// ReserveBeforeSend identifies new dispatches that require a prior hold.
const InvocationDirectSettlementV1 = "actual-model-usage-v1"

// PlatformVerificationEvidence is the ledger envelope for a management probe.
// Only a separately versioned TextTest.Owned can carry a tenant-paid test.
// Neither owner stores the request or response body.
type PlatformVerificationEvidence struct {
	Reference     string                                `json:"reference"`
	ClaimRevision string                                `json:"claimRevision"`
	Account       string                                `json:"account"`
	ConnectionID  string                                `json:"connectionId"`
	EndpointSHA   string                                `json:"endpointSha"`
	SchemaSHA     string                                `json:"schemaSha,omitempty"`
	PriceID       string                                `json:"priceId"`
	Sent          bool                                  `json:"sent"`
	Passed        bool                                  `json:"passed"`
	OpenAI        *OpenAITextProbeEvidence              `json:"openAI,omitempty"`
	BailianPlain  *BailianPlainChatVerificationEvidence `json:"bailianPlain,omitempty"`
	TextTest      *TextTestEvidence                     `json:"textTest,omitempty"`
}

// PlatformVerificationInvocationID identifies the original slot even when a
// different administrator later opens the same verification receipt.
func PlatformVerificationInvocationID(reference, startRevision, probeVersion string, slot int) string {
	return ScopedCommandID("pv-", "bailian-platform-verification-v1", reference, startRevision, probeVersion+":"+strconv.Itoa(slot))
}

// InvocationTaskBudget is the original server-authorized run allowance; it
// never means a new per-round grant. Qualification is a non-secret digest.
type InvocationTaskBudget struct {
	MaxMicropoints int64
	Qualification  string
	// The original Chat task's reference USD limit, only for billed v2.
	MaxCostMicros int64 `json:",omitempty"`
	// CNY tariffs settle directly in points. This separate USD conversion is
	// frozen for the task allowance only. Older grants keep their exact JSON.
	CommerceFXMicros  int64  `json:",omitempty"`
	CommerceFXVersion string `json:",omitempty"`
}

type CommerceGoalUsage struct {
	// Server-side correlation with the original dispatched round, never a public ID list.
	ConfirmedIDs                                                                []string `json:"-"`
	Rounds, KnownRounds, PendingRounds, AwaitingSettlementRounds, NotSentRounds int
	CountWithoutGenerationRounds                                                int
	SettledMicropoints, ActualMicropoints, PlatformMicropoints                  int64
	BillingMode                                                                 ModelBillingMode
}

type InvocationRecord struct {
	PlatformVerification *PlatformVerificationEvidence `json:"-"`
	SettlementVersion    string                        `json:",omitempty"`
	// ReserveBeforeSend is part of the frozen dispatch identity. Original
	// direct receipts and already-dispatched calls keep their prior encoding.
	ReserveBeforeSend       bool                    `json:",omitempty"`
	TextEstimate            TextEstimate            `json:",omitzero"`
	BillingMode             ModelBillingMode        `json:",omitempty"`
	ProviderRejectionProof  *ProviderRejectionProof `json:"providerRejectionProof,omitempty"`
	BillableUsage           *BillableModelUsage     `json:"billableUsage,omitempty"`
	OfficialTariff          OfficialModelTariff
	MaximumPromptTokens     int64
	MaximumCompletionTokens int64
	InvocationID            string
	ParentInvocationID      string
	AgentRunID              string
	TenantID                string
	UserID                  string
	// MemberID is the canonical membership-grant identity used by commercial
	// allocation. It is intentionally distinct from the identity-provider user
	// subject.
	MemberID             string
	BusinessTaskID       string
	TraceID              string
	Capability           Capability
	Operation            Operation
	RouteMode            RoutingMode
	RouteOutcome         RouteOutcome
	CacheStatus          CacheStatus
	ProviderID           string
	ModelID              string
	RequestedRoutingKey  string
	RoutingKey           string
	CredentialReference  string
	PolicyVersion        string
	ConfigurationVersion string
	PromptKey            string
	PromptVersion        string
	PromptScope          string
	PromptHash           string
	StartedAt            time.Time
	FinishedAt           time.Time
	LatencyMilliseconds  int64
	Attempt              int
	FallbackIndex        int
	PromptTokens         int
	CompletionTokens     int
	TotalTokens          int
	ImageCount           int
	EstimatedCostMicros  int64
	EstimatedCostKnown   bool
	UsageKnown           bool
	Currency             string
	Outcome              InvocationOutcome
	ErrorCategory        ErrorCategory
	RouteErrorCategory   ErrorCategory
	ErrorCode            string
	ProviderRequestID    string
	UpstreamJobID        string
	InputHash            string
	OutputHash           string
}

type InvocationRecorder interface {
	RecordInvocation(context.Context, InvocationRecord) error
}

// HasZeroReferenceUsage is an explicitly observed zero under the admitted
// basic-totals policy. Missing counters or Go defaults cannot create this proof.
// Identity, dispatch matching, outcome and transaction checks remain the owners'.
func (r InvocationRecord) HasZeroReferenceUsage() bool {
	return r.OfficialTariff.IsReferenceEstimate() && r.hasExplicitZeroUsage()
}

func (r InvocationRecord) HasBillableZeroUsage() bool {
	return r.HasZeroReferenceUsage() || r.SettlementVersion == InvocationDirectSettlementV1 && r.hasExplicitZeroUsage()
}

func (r InvocationRecord) hasExplicitZeroUsage() bool {
	u := r.BillableUsage
	return r.UsageKnown && r.OfficialTariff.Valid() &&
		r.PromptTokens == 0 && r.CompletionTokens == 0 && r.TotalTokens == 0 && r.ImageCount == 0 &&
		u != nil && u.Validate() == nil && u.MappingVersion == r.OfficialTariff.UsageVersion && u.InputText == 0 && u.OutputText == 0
}

const CommerceCountWithoutGenerationCode = "commerce_count_without_generation"

// The supplier received an input-count request but no create request. Count
// is not model generation or generated billable usage; do not describe this
// terminal as if the input never left the organization.
func (r InvocationRecord) CommerceCountWithoutGeneration() bool {
	paid := r.BillingMode == ModelPlatformPoints && r.PromptKey == CommerceDecisionSchemaV2
	return r.ProviderID == "openai" && r.ValidCommerceGoalBinding() && (paid || r.BillingMode == ModelUsageOnly && IsScopedCommandID("um-commerce-", r.RoutingKey)) &&
		r.Outcome == InvocationFailed && !r.FinishedAt.IsZero() && r.ErrorCode == CommerceCountWithoutGenerationCode &&
		r.UsageKnown == paid && r.EstimatedCostKnown == paid && r.EstimatedCostMicros == 0 && r.BillableUsage == nil && r.TotalTokens == 0 && r.PromptTokens == 0 && r.CompletionTokens == 0 &&
		r.ProviderRequestID == "" && r.UpstreamJobID == "" && r.OutputHash == "" && !r.FinishedAt.Before(r.StartedAt)
}
func (r InvocationRecord) NotSent() bool {
	return r.CommerceCountWithoutGeneration() || r.Outcome == InvocationFailed && !r.FinishedAt.IsZero() &&
		(r.ErrorCode == "rejected_before_dispatch" || r.ErrorCode == "reservation_failed_before_dispatch")
}

// InvocationDispatchClaimer atomically inserts the existing dispatch fact.
// Only acquired=true with nil error grants permission for one provider attempt.
// Replays, conflicts and ambiguous writes never grant execution.
type InvocationDispatchClaimer interface {
	ClaimInvocation(context.Context, InvocationRecord) (acquired bool, err error)
}

// SupportsObservedUsageFailure deliberately allows only current consumers that
// preserve trustworthy provider usage when their structured output is rejected.
func SupportsObservedUsageFailure(operation Operation) bool {
	return operation == OperationCommerceGoalDecision || operation == OperationProductAgentDecision || operation == OperationProductContentDecision || operation == OperationListingMaterialsDecision || operation == OperationProductResearchDecision || operation == OperationProductSelectionDecision || operation == OperationShopDiagnosisDecision || VisionTextOperation(operation) || operation == OperationAIWorkbenchChatPlan || operation == OperationAIWorkbenchStoreRoute || operation == OperationAIWorkbenchChatIntent || operation == OperationAIWorkbenchSkillAuthoring || operation == OperationAIWorkbenchProjectPlan
}

// InvocationReplayReader is optional for non-durable test recorders. The
// production recorder implements it to close the provider retry boundary.
type InvocationReplayReader interface {
	FindInvocation(context.Context, string, string, string, string) (InvocationRecord, bool, error)
}

// InvocationRecovery is an owner-triggered terminal resolution for a durable
// dispatched invocation whose worker lost the provider response. The caller
// must supply an externally observed provider outcome; this interface never
// redispatches a provider call and never invents usage.
type InvocationRecovery interface {
	ResolveDispatchedInvocation(context.Context, InvocationRecord) error
}

// InvocationUsageReservation is the commercial owner boundary used before a
// provider dispatch. It reserves the caller-supplied conservative token upper
// bound; settlement releases the unused reservation and commits observed tokens.
type InvocationUsageReservation interface {
	ReserveAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error
	ReleaseAIInvocationUsage(context.Context, string, string) error
}

// EstimatedTextSendAuthorizer checks the original customer and risk holds at
// the transport gate. Only the existing unambiguous invocation claim may send.
type EstimatedTextSendAuthorizer interface {
	AuthorizeEstimatedTextSend(context.Context, InvocationRecord) error
}

// ValidForCommerceGoal binds the task approval to its native payer and monetary unit.
// The grant is a private claim input; it is not part of the public invocation fact.
func (b InvocationTaskBudget) ValidForCommerceGoal(r InvocationRecord) bool {
	if !r.ValidCommerceGoalBinding() || !validTextDigest(b.Qualification) {
		return false
	}
	t := r.OfficialTariff
	if t.Currency == "CNY" {
		_, _, ok := CommerceUSDRates(t.Rates.InputText, t.Rates.OutputText, b.CommerceFXMicros)
		if !ok || !validTextFact(b.CommerceFXVersion, 128) ||
			r.PolicyVersion != CommerceCostVersion(r.ProviderID, PlatformTextConnection(r.RoutingKey), t.PriceVersion, b.CommerceFXVersion) {
			return false
		}
	} else if b.CommerceFXMicros != 0 || b.CommerceFXVersion != "" {
		return false
	}
	if r.BillingMode == ModelUsageOnly {
		return b.MaxMicropoints == 0 && b.MaxCostMicros == 0
	}
	return b.MaxMicropoints > 0 && (r.PromptKey == CommerceDecisionSchemaV2 && b.MaxCostMicros > 0 || r.PromptKey == CommerceDecisionSchema && b.MaxCostMicros == 0)
}

// ValidCommerceGoalBinding checks the invocation identity, not spend authorization.
// Aggregate micropoints are a different unit from token limits and CostMicros.
func (r InvocationRecord) ValidCommerceGoalBinding() bool {
	if r.Operation != OperationCommerceGoalDecision || r.Capability != CapabilityAIWorkbenchChatPlanning ||
		!validTextFact(r.AgentRunID, 128) ||
		r.BusinessTaskID != "" || r.PlatformVerification != nil ||
		r.TextEstimate != (TextEstimate{}) || r.ProviderRejectionProof != nil || r.ImageCount != 0 ||
		!validTextFact(r.RoutingKey, 128) ||
		!CommerceProtocolMatches(r.PromptKey, r.PromptVersion) ||
		!validTextFact(r.ModelID, 128) || !validTextFact(r.ConfigurationVersion, 128) ||
		!validTextFact(r.CredentialReference, 256) || !r.ValidPointInvocationCapacity() {
		return false
	}
	if r.ProviderID != "openai" {
		return r.validBoundedCommerceBinding()
	}
	switch r.BillingMode {
	case ModelUsageOnly:
		return (r.PromptKey == CommerceDecisionSchema || IsScopedCommandID("um-commerce-", r.RoutingKey)) && r.SettlementVersion == "" && r.OfficialTariff == (OfficialModelTariff{}) && r.PolicyVersion == "openai-text-v1" && (IsScopedCommandID("um-", r.RoutingKey) || IsScopedCommandID("um-commerce-", r.RoutingKey))
	case ModelPlatformPoints:
		t := r.OfficialTariff
		current := r.PromptKey == CommerceDecisionSchemaV2 && ValidRegisteredPlatformTextModel(r.ModelID) &&
			r.RoutingKey == PlatformTextBindingID(PlatformTextConnection(r.RoutingKey), r.ModelID)
		return (r.PromptKey == CommerceDecisionSchema || current) && r.SettlementVersion == InvocationDirectSettlementV1 && t.MatchesWireModel(r.ModelID) && t.Valid() &&
			t.Rates.InputText > 0 && t.Rates.OutputText > 0 && t.Rates.CachedInputText <= t.Rates.InputText &&
			t.Rates == (OfficialModelRates{InputText: t.Rates.InputText, OutputText: t.Rates.OutputText, CachedInputText: t.Rates.CachedInputText}) &&
			t.UsageVersion == "openai-text-v1" && t.Channel == "openai-direct" && t.Currency == "USD" &&
			r.PolicyVersion == t.PriceVersion && r.Currency == t.Currency
	}
	return false
}

func (r InvocationRecord) validBoundedCommerceBinding() bool {
	if r.PromptKey != CommerceDecisionSchemaV2 || !ValidRegisteredPlatformTextModel(r.ModelID) {
		return false
	}
	if r.BillingMode == ModelUsageOnly {
		p, known := providerpreset.PlatformTextService(r.ProviderID)
		return (r.ProviderID == "bailian" || known && p.SupportsBoundedCommerce()) &&
			IsScopedCommandID("um-commerce-", r.RoutingKey) && r.PolicyVersion == ReferenceTextTotalsV1 &&
			r.SettlementVersion == "" && r.Currency == "" && r.OfficialTariff == (OfficialModelTariff{})
	}
	t := r.OfficialTariff
	if r.BillingMode != ModelPlatformPoints || r.SettlementVersion != InvocationDirectSettlementV1 ||
		r.RoutingKey != PlatformTextBindingID(PlatformTextConnection(r.RoutingKey), r.ModelID) ||
		!t.Valid() || t.Model != r.ModelID || t.WireModel != "" || !t.IsReferenceEstimate() || r.Currency != "USD" ||
		t.Rates != (OfficialModelRates{InputText: t.Rates.InputText, OutputText: t.Rates.OutputText}) ||
		!(t.Currency == "USD" && r.PolicyVersion == t.PriceVersion ||
			t.Currency == "CNY" && t.CNYMicrosPerCurrencyUnit == 1_000_000 && IsScopedCommandID("cost-", r.PolicyVersion)) {
		return false
	}
	if r.ProviderID == "bailian" {
		return t.Channel == providerpreset.PlatformBailianTextSetup && t.Currency == "CNY"
	}
	p, ok := providerpreset.PlatformTextProfile(t.Channel)
	return ok && p.SupportsBoundedCommerce() && p.BillingService == r.ProviderID && p.Currency == t.Currency
}
