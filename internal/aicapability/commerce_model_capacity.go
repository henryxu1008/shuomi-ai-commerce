package aicapability

import (
	"crypto/sha256"
	"encoding/hex"
	"time"
)

// CommerceModelCapacity binds either an official capacity or a local request
// envelope. Only the former describes the supplier's documented limits.
// The Responses API includes reasoning/formatting in its output token limit.
type CommerceModelCapacity struct {
	Version          string `json:"version"`
	PublicModel      string `json:"publicModel"`
	Snapshot         string `json:"snapshot"`
	ContextTokens    int64  `json:"contextTokens"`
	InputTokens      int64  `json:"inputTokens"`
	OutputTokens     int64  `json:"outputTokens"`
	PriceDocumentSHA string `json:"priceDocumentSha"`
	ModelCardSHA     string `json:"modelCardSha"`
	SourceSHA        string `json:"sourceSha"`
	ObservedAt       int64  `json:"observedAt"`
	ValidUntil       int64  `json:"validUntil"`
	Provider         string `json:"provider,omitempty"`
	Channel          string `json:"channel,omitempty"`
	EndpointDigest   string `json:"endpointDigest,omitempty"`
	InferenceDigest  string `json:"inferenceDigest,omitempty"`
	Currency         string `json:"currency,omitempty"`
}

const CommerceModelCapacityVersion = "openai-responses-capacity-v1"

// New counted executions bind adaptive allocation and the Responses transport
// to a single version. Absent preserves the historical frozen profile bytes.
const CommerceExecutionCountedStreamV1 = "commerce-counted-stream-v1"
const CommerceExecutionLongReplyV2 = "commerce-counted-long-reply-v2"
const CommerceExecutionExplicitCacheV3 = "commerce-counted-explicit-no-cache-v3"

// These are frozen execution-policy versions, not model-specific adapters or
// new provider qualifications.
func (p ModelProfile) AdaptiveCommerceExecution() bool {
	return p.CommerceExecutionVersion == CommerceExecutionBoundedV1 || p.CommerceExecutionVersion == CommerceExecutionCountedStreamV1 || p.CommerceExecutionVersion == CommerceExecutionLongReplyV2 || p.CommerceExecutionVersion == CommerceExecutionExplicitCacheV3
}

func (p ModelProfile) LongCommerceReplies() bool {
	return (p.CommerceExecutionVersion == CommerceExecutionLongReplyV2 || p.CommerceExecutionVersion == CommerceExecutionExplicitCacheV3) && p.CountedCommerceAction()
}

const CommerceModelCapacityLifetime = 24 * time.Hour

func (c CommerceModelCapacity) Valid() bool {
	if c.Version == CommerceBoundedCapacityV1 {
		return c.Bounded()
	}
	return c.Provider == "" && c.Channel == "" && c.EndpointDigest == "" && c.InferenceDigest == "" && c.Currency == "" && c.Version == CommerceModelCapacityVersion && ValidRegisteredPlatformTextModel(c.PublicModel) && ValidRegisteredPlatformTextModel(c.Snapshot) &&
		c.ContextTokens > 0 && c.ContextTokens <= 1<<30 && c.InputTokens > 0 && c.InputTokens <= c.ContextTokens && c.OutputTokens > 0 && c.OutputTokens <= c.ContextTokens &&
		validTextDigest(c.PriceDocumentSHA) && validTextDigest(c.ModelCardSHA) && validTextDigest(c.SourceSHA) && c.ObservedAt > 0 && c.ValidUntil > c.ObservedAt && c.ValidUntil-c.ObservedAt <= int64(CommerceModelCapacityLifetime/time.Second)
}

func (c CommerceModelCapacity) CurrentAt(at time.Time) bool {
	return c.Valid() && at.Unix() >= c.ObservedAt && at.Unix() < c.ValidUntil
}

// OwnedCommerceActionEvidence retains its persisted name for both payers. It binds the strict action receipt
// and official model/price facts, not the old ordinary-text qualification or
// a platform tariff. ModelProfile freezes the exact documented wire snapshot.
type OwnedCommerceActionEvidence struct {
	CacheGuideSHA        string `json:",omitempty"` // Current public guide, new execution profiles only; never part of provider qualification.
	SchemaVersion        string `json:",omitempty"`
	Capacity             CommerceModelCapacity
	ReceiptProof         string
	RegisteredModel      string
	ModelVersion         string
	CredentialRevision   int64
	RegistrationRevision int64
	PriceMaxInput        int64
	InputMicros          int64
	OutputMicros         int64
	CachedMicros         int64
}

func (e OwnedCommerceActionEvidence) Valid() bool {
	_, protocolOK := CommerceProtocolForSchema(CommerceEvidenceSchema(e.SchemaVersion))
	return protocolOK && (!e.Capacity.Bounded() || e.SchemaVersion == CommerceDecisionSchemaV2 && e.CachedMicros == 0 && e.CacheGuideSHA == "" && e.Capacity.InputTokens <= e.PriceMaxInput) && e.Capacity.Valid() && IsScopedCommandID("ability-", e.ReceiptProof) &&
		(e.RegisteredModel == e.Capacity.PublicModel || e.RegisteredModel == e.Capacity.Snapshot) &&
		validTextFact(e.ModelVersion, 79) && e.CredentialRevision > 0 && e.RegistrationRevision > 0 &&
		e.PriceMaxInput >= CommerceActionTestInput && e.PriceMaxInput <= 1_000_000_000 &&
		e.InputMicros > 0 && e.InputMicros <= 1e12 && e.OutputMicros > 0 && e.OutputMicros <= 1e12 &&
		e.CachedMicros >= 0 && e.CachedMicros <= e.InputMicros
}

// This checks the protocol, not the caller’s authority to use the credential.
func (p ModelProfile) countedCommerceShape() bool {
	e := p.OwnedCommerceAction
	if p.CommerceExecutionVersion == CommerceExecutionBoundedV1 || e.Capacity.Bounded() {
		return p.boundedCommerceShape()
	}
	endpoint := sha256.Sum256([]byte(OfficialOpenAITextEndpoint))
	cacheProofOK := e.CacheGuideSHA == ""
	if p.CommerceExecutionVersion == CommerceExecutionExplicitCacheV3 {
		cacheProofOK = validTextDigest(e.CacheGuideSHA)
	}
	switch p.BillingMode {
	case ModelUsageOnly:
		if !IsScopedCommandID("um-commerce-", p.ClientName) || p.ModelID != e.Capacity.Snapshot || p.PlatformTextLimits != (TextPurposeSpendLimits{}) {
			return false
		}
	case ModelPlatformPoints:
		// Validate calls this method. Only check the nonrecursive tariff binding here.
		t := p.OfficialTariff
		if e.SchemaVersion != CommerceDecisionSchemaV2 || !p.AdaptiveCommerceExecution() || !p.PlatformOpenAIShape() ||
			!t.Valid() || t.Channel != "openai-direct" || t.Currency != "USD" || t.Model != e.Capacity.Snapshot || !t.MatchesWireModel(e.RegisteredModel) ||
			t.UsageVersion != p.UsageMappingVersion || t.PriceVersion != p.CostPricingVersion || e.RegisteredModel != p.ModelID ||
			t.Rates != (OfficialModelRates{InputText: e.InputMicros, OutputText: e.OutputMicros, CachedInputText: e.CachedMicros}) ||
			p.InputMicrosPerMillion != e.InputMicros || p.OutputMicrosPerMillion != e.OutputMicros {
			return false
		}
	default:
		return false
	}
	return e.Valid() && cacheProofOK && p.CommerceDecisionEvidence == "" && !p.hasOwnedTextBinding() &&
		p.AdapterPolicyVersion == PlatformOpenAITextPolicy && p.ProviderID == "openai" &&
		p.AdapterKind == "openai-responses" && p.UsageMappingVersion == "openai-text-v1" &&
		IsScopedCommandID("uc-", p.ConnectionID) &&
		p.EndpointIdentityDigest == hex.EncodeToString(endpoint[:]) &&
		p.MaximumPromptTokens > 0 && p.MaximumPromptTokens <= e.Capacity.InputTokens &&
		p.MaximumPromptTokens <= e.PriceMaxInput && p.MaximumCompletionTokens >= 16 &&
		p.MaximumCompletionTokens <= e.Capacity.OutputTokens &&
		(p.AdaptiveCommerceExecution() && p.MaximumPromptTokens <= e.Capacity.ContextTokens-16 && p.MaximumCompletionTokens < e.Capacity.ContextTokens ||
			p.CommerceExecutionVersion == "" && p.MaximumPromptTokens <= e.Capacity.ContextTokens-p.MaximumCompletionTokens)
}

// UsesRemoteCommerceCount is limited to protocols that can leave the
// input-count request pending independently of the generation.
func (p ModelProfile) UsesRemoteCommerceCount() bool {
	return p.CommerceExecutionVersion != CommerceExecutionBoundedV1 && p.CountedCommerceAction()
}

// CountedCommerceAction describes the structural route for either payer. The current
// authority additionally checks freshness of its receipt and supplier facts.
func (p ModelProfile) CountedCommerceAction() bool {
	return CommerceProtocolMatches(p.OutputSchemaVersion, p.PromptVersion) && p.OutputSchemaVersion == CommerceEvidenceSchema(p.OwnedCommerceAction.SchemaVersion) && p.countedCommerceShape()
}
