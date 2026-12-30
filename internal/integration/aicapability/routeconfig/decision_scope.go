package routeconfiguration

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"math/big"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// A decision borrows only the approved model and its payer. The original
// consumer defines the protocol, two-stage limits and deadline. Missing
// support for either stage never invalidates the base text qualification.
func (c *SharedCatalog) DecisionFromText(org string, op ai.Operation, q d.ModelQualification) d.ModelQualification {
	const content = string(ai.OperationProductContentDecision)
	src, ok := q.TextProfiles[content]
	ready := q.Ready
	q.Ready, q.Reason = false, "OPEN_CONSUMER_MISSING"
	if !ready || !ok || q.OrganizationID != org || q.Category != d.ModelCategoryText ||
		(op != ai.OperationProductResearchDecision && op != ai.OperationProductSelectionDecision) ||
		c == nil || c.Catalog == nil || c.PurposeEnabled == nil || !c.PurposeEnabled(org, op) ||
		!c.DecisionLimits.Valid() || c.DecisionLimits.ModelCalls < 2 ||
		src.ClientName != q.Reference.ID || src.ModelID != q.Model || src.OfficialTariff != q.Price ||
		!governed.ValidRouteProfile(src, ai.OperationProductContentDecision) {
		return q
	}
	scope := d.Scope{OrganizationID: org, Capability: string(op)}
	var bound *Definition
	for _, v := range c.Catalog.definitions[scope] {
		if v.Text == nil || v.Text.Profile.AdapterPolicyVersion != governed.OwnedDecisionPolicy {
			continue
		}
		if bound != nil {
			return q
		}
		bound = &v
	}
	if bound == nil {
		return q
	}
	envelope := bound.Text.Profile
	p := src
	p.PromptVersion, p.OutputSchemaVersion = envelope.PromptVersion, envelope.OutputSchemaVersion
	p.MaximumPromptTokens = min(src.MaximumPromptTokens, envelope.MaximumPromptTokens)
	p.MaximumCompletionTokens = min(src.MaximumCompletionTokens, envelope.MaximumCompletionTokens)
	p.MaximumInputBytes = min(src.MaximumInputBytes, envelope.MaximumInputBytes)
	p.MaximumOutputBytes = min(src.MaximumOutputBytes, envelope.MaximumOutputBytes)
	p.DeadlineBound = min(src.DeadlineBound, envelope.DeadlineBound)
	if !governed.SupportsSharedDecision(p, op) || !governed.ValidRouteProfile(p, op) {
		return q
	}
	// A narrower projection cannot bypass stale or incompatible published
	// capacity evidence. The decision uses its complete bounded envelope.
	capacity := q.TextCapacities[content]
	if capacity != (ai.TextCapacityEvidence{}) && (!capacity.CurrentAt(c.now()) ||
		!capacity.MatchesProfile(src) || capacity.InputTokens < p.MaximumPromptTokens ||
		capacity.OutputTokens < p.MaximumCompletionTokens ||
		capacity.ContextTokens-p.MaximumCompletionTokens < p.MaximumPromptTokens) {
		q.Reason = "MODEL_EVIDENCE_MISSING"
		return q
	}
	l := c.DecisionLimits
	q.Reason = "COST_BOUND_MISSING"
	if p.MaximumPromptTokens > l.Tokens/2-p.MaximumCompletionTokens || p.DeadlineBound > l.Runtime {
		return q
	}
	var limits ai.TextPurposeSpendLimits
	switch p.BillingMode {
	case ai.ModelUsageOnly:
		if q.CredentialOwner != "" || q.Source != "enterprise" || !p.OwnedEnterpriseText() || d.OwnedTextConnection(q.Reference) != p.ConnectionID {
			return q
		}
	case ai.ModelPlatformPoints:
		if q.CredentialOwner != cred.PlatformOwner || q.Source != "platform" || p.Currency != l.Currency || d.PlatformConnection(q.Reference.ID) != p.ConnectionID {
			return q
		}
		limits = ai.TextPurposeSpendLimits{MaximumCostMicros: min(bound.MaximumCostMicros, l.CostMicros/2), MaximumMicropoints: bound.MaximumMicropoints}
		prior := q.TextPurposeSpendLimits[content]
		if prior.MaximumCostMicros < 0 || prior.MaximumMicropoints < 0 || limits.MaximumMicropoints < 0 {
			return q
		}
		if prior.MaximumCostMicros > 0 {
			limits.MaximumCostMicros = min(prior.MaximumCostMicros, limits.MaximumCostMicros)
		}
		points, reason := fixedTextReservation(p, limits)
		if reason != "" {
			q.Reason = reason
			return q
		}
		if prior.MaximumMicropoints > 0 && points > prior.MaximumMicropoints {
			q.Reason = "POINT_BUDGET_EXCEEDED"
			return q
		}
		limits.MaximumMicropoints = points
		if p.PlatformOpenAIText() {
			p.PlatformTextLimits = limits
		}
		if !governed.ValidRouteProfile(p, op) {
			return q
		}
	default:
		return q
	}
	raw, err := json.Marshal(struct {
		Base, Component string
		Operation       ai.Operation
		Profile         ai.ModelProfile
		Limits          ai.TextPurposeSpendLimits
	}{q.ProfileVersion, governed.ComponentExecutionBinding(p), op, p, limits})
	if err != nil {
		return q
	}
	sum := sha256.Sum256(raw)
	return d.ModelQualification{OrganizationID: org, Category: q.Category, Reference: q.Reference, Channel: q.Channel, ChannelName: q.ChannelName,
		Model: q.Model, Ready: true, Source: q.Source, CredentialOwner: q.CredentialOwner, Price: q.Price,
		BoundEvidenceVersion: q.BoundEvidenceVersion, ProfileVersion: hex.EncodeToString(sum[:]),
		Text: &p, TextProfiles: map[string]ai.ModelProfile{string(op): p}, TextPurposeSpendLimits: map[string]ai.TextPurposeSpendLimits{string(op): limits}}
}

// Fixed price checks must fit the full envelope, even for models
// that support a smaller dynamic quote in other operations. A configured
// point ceiling can only restrict the reservation, never set its amount.
func fixedTextReservation(p ai.ModelProfile, limits ai.TextPurposeSpendLimits) (int64, string) {
	cost, err := p.MaximumCost()
	if err != nil || cost <= 0 || cost > limits.MaximumCostMicros {
		return 0, "COST_BOUND_MISSING"
	}
	points, err := p.OfficialTariff.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
	if err != nil || points <= 0 {
		return 0, "POINT_BUDGET_MISSING"
	}
	if !limits.Covers(cost, points) {
		return 0, "POINT_BUDGET_EXCEEDED"
	}
	return points, ""
}

// Dynamic consumers may legitimately have capacity above one task's
// budget. Convert the original money limit down and keep the narrower
// full-price bound. The actual quote is still rounded up at reservation.
func dynamicPointCeiling(p ai.ModelProfile, cost, full int64) int64 {
	t := p.OfficialTariff
	fx := t.CNYMicrosPerCurrencyUnit
	if p.Currency == "CNY" {
		fx = 1_000_000
	} else if p.Currency != t.Currency {
		return 0
	}
	if cost <= 0 || full <= 0 || fx <= 0 {
		return 0
	}
	// One retail micropoint is 10^-8 CNY. Both inputs use millionths.
	ceiling := new(big.Int).Mul(big.NewInt(cost), big.NewInt(fx))
	ceiling.Quo(ceiling, big.NewInt(10_000))
	if !ceiling.IsInt64() {
		return full
	}
	return min(full, ceiling.Int64())
}

// Direct definitions may quote a retail reference independently of channel
// cost. Without a separate retail ceiling, both must fit the amount limit.
// This copy is only for the comparison. It never changes the frozen profile.
func directReferenceFits(p ai.ModelProfile, ceiling int64) bool {
	t := p.OfficialTariff
	if p.Currency == t.Currency {
		p.InputMicrosPerMillion, p.OutputMicrosPerMillion = t.Rates.InputText, t.Rates.OutputText
	} else if p.Currency == "CNY" && t.Currency == "USD" {
		rates := t.NativeCNYTextRates
		if t.IsReferenceEstimate() {
			rates = t.ReferenceCNYTextRates
		}
		in, out, err := rates()
		if err != nil {
			return false
		}
		p.InputMicrosPerMillion, p.OutputMicrosPerMillion = in, out
	} else {
		return false
	}
	cost, err := p.MaximumCost()
	return err == nil && cost > 0 && cost <= ceiling
}
