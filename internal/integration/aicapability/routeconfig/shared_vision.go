package routeconfiguration

import (
	"context"
	"errors"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// Borrow only the deployed task ceilings. A zero per-purpose points
// cap keeps the original amount, member and wallet limits in force.
func (c *SharedCatalog) chatVisionAnchor(org string) (Definition, bool) {
	if c == nil || c.Platform == nil || c.Catalog == nil || org == "" || org != c.Platform.PresetEnterpriseOrganization() || c.PurposeEnabled == nil ||
		!c.PurposeEnabled(org, ai.OperationAIWorkbenchChatPlan) || !c.PurposeEnabled(org, ai.OperationAIWorkbenchChatImages) {
		return Definition{}, false
	}
	scope := d.Scope{OrganizationID: org, Capability: string(ai.OperationAIWorkbenchChatPlan)}
	for _, id := range c.Catalog.Candidates(scope) {
		a := c.Catalog.definitions[scope][id]
		if a.Text != nil && a.Text.ShapeProfile().OfficialMiniTextShape() && a.Text.Profile.Currency == "USD" && a.MaximumCostMicros > 0 && a.MaximumMicropoints >= 0 {
			return a, true
		}
	}
	return Definition{}, false
}

// Each operation keeps its own admission and limits. A chat authorization
// cannot enable an unconfigured product consumer, and vice versa.
func (c *SharedCatalog) visionAnchors(org string) []Definition {
	if c == nil || c.Platform == nil || c.Catalog == nil || c.PurposeEnabled == nil || org == "" || org != c.Platform.PresetEnterpriseOrganization() {
		return nil
	}
	var anchors []Definition
	if chat, ok := c.chatVisionAnchor(org); ok {
		anchors = append(anchors, chat)
	}
	for _, op := range []ai.Operation{ai.OperationProductImageAnalysis, ai.OperationOwnProductIntake} {
		if !c.PurposeEnabled(org, op) {
			continue
		}
		scope := d.Scope{OrganizationID: org, Capability: string(op)}
		// Never choose a more permissive limit from ambiguous deployment policies.
		ids := c.Catalog.Candidates(scope)
		if len(ids) == 0 {
			if budget, ok := c.productVisionBudget(scope); ok {
				anchors = append(anchors, budget)
			}
			continue
		}
		if len(ids) != 1 {
			continue
		}
		def := c.Catalog.definitions[scope][ids[0]]
		if def.Text != nil && def.MaximumMicropoints >= 0 && def.MaximumCostMicros > 0 && ai.VisionPurpose(def.Text.Profile.PromptVersion, def.Text.Profile.OutputSchemaVersion) == op {
			anchors = append(anchors, def)
		}
	}
	return anchors
}

// VisionChoices uses the same current proof and authorized price cache as
// grant publication. Only a chooser or a business read can refresh an
// anonymous rate. Revalidation inside the selection transaction stays local.
func (c *SharedCatalog) VisionChoices(ctx context.Context, org, binding string, refresh bool) ([]d.ModelQualification, error) {
	anchors := c.visionAnchors(org)
	if len(anchors) == 0 || c.Prices == nil {
		return nil, nil
	}
	rows, err := c.Platform.imageCandidates(ctx, org, "vision", binding, refresh)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	published, err := c.Prices.Current(ctx)
	if errors.Is(err, d.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if published.Payload.PlatformPrices == nil {
		return nil, d.ErrUnavailable
	}
	now := time.Now()
	var out []d.ModelQualification
	for _, a := range rows {
		if q := a.visionChoice(org, anchors, published.Payload.PlatformPrices.FX, now); q.Ready {
			out = append(out, q)
		}
	}
	return out, nil
}

func (a admittedAbility) visionChoice(org string, anchors []Definition, fx []d.PublishedFXRate, now time.Time) d.ModelQualification {
	var result d.ModelQualification
	for _, anchor := range anchors {
		var q d.ModelQualification
		if anchor.Scope.Capability == string(ai.OperationAIWorkbenchChatPlan) {
			q = a.chatVision(org, anchor, fx, now)
		} else {
			q = a.productVision(org, anchor, fx, now)
		}
		if !q.Ready {
			continue
		}
		if !result.Ready {
			result = q
			continue
		}
		for op, profile := range q.TextProfiles {
			result.TextProfiles[op] = profile
			if limits, paid := q.TextPurposeSpendLimits[op]; paid {
				result.TextPurposeSpendLimits[op] = limits
			}
		}
	}
	return result
}

func (a admittedAbility) productVision(org string, anchor Definition, fx []d.PublishedFXRate, now time.Time) d.ModelQualification {
	op := ai.Operation(anchor.Scope.Capability)
	if (op != ai.OperationProductImageAnalysis && op != ai.OperationOwnProductIntake) || anchor.Text == nil ||
		anchor.MaximumMicropoints < 0 || ai.VisionPurpose(anchor.Text.Profile.PromptVersion, anchor.Text.Profile.OutputSchemaVersion) != op {
		return d.ModelQualification{}
	}
	if op == ai.OperationOwnProductIntake {
		anchor.MaximumCostMicros = min(anchor.MaximumCostMicros, 300_000)
		if anchor.MaximumMicropoints > ai.ProductVisionMaxMicropoints {
			return d.ModelQualification{}
		}
	}
	if anchor.MaximumMicropoints == 0 {
		// Use the existing product-vision ceiling for either payer. The
		// selected tariff must still cover the whole per-request envelope.
		anchor.MaximumMicropoints = ai.ProductVisionMaxMicropoints
	}
	return a.visionFor(org, anchor, op, fx, now)
}

func (a admittedAbility) chatVision(org string, anchor Definition, fx []d.PublishedFXRate, now time.Time) d.ModelQualification {
	if anchor.Scope.Capability != string(ai.OperationAIWorkbenchChatPlan) {
		return d.ModelQualification{}
	}
	return a.visionFor(org, anchor, ai.OperationAIWorkbenchChatImages, fx, now)
}

func visionBinding(org, owner, conn, model string) string {
	prefix := "vision-"
	if owner == org {
		prefix = "um-vision-"
	}
	return ai.ScopedCommandID(prefix, ai.SharedChatVisionPolicy, org, conn, model)
}

func (a admittedAbility) visionFor(org string, anchor Definition, op ai.Operation, fx []d.PublishedFXRate, now time.Time) d.ModelQualification {
	t, m, r := a.Target, a.Target.meta, a.Rate
	q := d.ModelQualification{Category: d.ModelCategoryMultimodal, OrganizationID: org, ChannelName: a.Name, Channel: m.Channel, Model: t.model, Reason: "MODEL_EVIDENCE_MISSING"}
	if a.Owner != m.OrganizationID || a.Owner != org && a.Owner != cred.PlatformOwner || t.ability != "vision" || a.Proof == "" || a.Version == "" ||
		anchor.Scope.OrganizationID != org || anchor.Text == nil ||
		r.Input <= 0 || r.Output <= 0 || r.ImageMicros != 0 || r.Provider != m.Provider || r.Model != t.model || !r.Until.IsZero() && !now.Before(r.Until) || !r.ValidBefore.IsZero() && !now.Before(r.ValidBefore) {
		return q
	}
	src := anchor.Text.Profile
	limits := ai.TextPurposeSpendLimits{MaximumCostMicros: anchor.MaximumCostMicros, MaximumMicropoints: anchor.MaximumMicropoints}
	if a.Owner == org {
		q.SourceVersion = t.version
	}
	q.Reference = d.ModelBindingReference{ID: visionBinding(org, a.Owner, m.ConnectionID, t.model), Version: "vision-v1-" + m.ConnectionID + "." + a.Version}
	p := ai.ModelProfile{ClientName: q.Reference.ID, ProviderID: m.Provider, ConnectionID: m.ConnectionID, CredentialVersion: m.Reference, EndpointIdentityDigest: m.EndpointDigest, ModelID: t.model, RoutingPolicyVersion: a.Version,
		PromptVersion: ai.ChatImagePromptVersion, OutputSchemaVersion: ai.ChatImageAnswerVersion, AdapterKind: string(governed.AdapterOpenAICompatible), AdapterPolicyVersion: ai.SharedChatVisionPolicy,
		MaximumPromptTokens: min(src.MaximumPromptTokens, r.EnterpriseMaxInput), MaximumCompletionTokens: min(src.MaximumCompletionTokens, 4096), MaximumInputBytes: ai.MaximumChatImageWire, MaximumOutputBytes: 16 << 10, DeadlineBound: src.DeadlineBound}
	if op != ai.OperationAIWorkbenchChatImages {
		p.AdapterPolicyVersion = ai.SharedProductVisionPolicy
		p.PromptVersion, p.OutputSchemaVersion = src.PromptVersion, src.OutputSchemaVersion
		p.MaximumInputBytes, p.MaximumOutputBytes = min(src.MaximumInputBytes, 1<<20), min(src.MaximumOutputBytes, 1<<20)
	}
	price := ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: a.Version, Channel: m.Channel, Model: t.model, Rates: ai.OfficialModelRates{InputText: r.Input, OutputText: r.Output}}
	q.Reason = "COST_BOUND_MISSING"
	switch m.Provider {
	case "openai":
		if m.BaseURL != cred.OfficialOpenAIBaseURL || m.Channel != cred.OfficialOpenAIChannel || m.Region != "global" {
			return q
		}
		p.VisionSnapshot = t.model
		if r.Snapshot != "" && r.Snapshot != t.model {
			p.VisionSnapshot, price.Model, price.WireModel = r.Snapshot, r.Snapshot, t.model
		}
		price.UsageVersion, price.Currency, price.Rates.CachedInputText = "openai-text-v1", "USD", r.Cached
	case "bailian":
		price.UsageVersion, price.Currency = ai.ReferenceTextTotalsV1, "CNY"
		if a.Owner == org {
			base := ownedInferenceBase(m)
			if base == "" {
				return q
			}
			p.OwnedInferenceDigest = governed.EndpointIdentityDigest(base)
		}
	default:
		desc, ok := providerpreset.PlatformTextProfile(m.Channel)
		if !ok || !t.preset || !desc.SupportsVision() || !r.VisionInput || desc.BillingService != m.Provider || desc.BaseURL() != m.BaseURL || desc.Region != m.Region {
			return q
		}
		p.AdapterKind = desc.Protocol
		price.UsageVersion, price.Currency = ai.ReferenceTextTotalsV1, desc.Currency
	}
	if price.Currency == "USD" {
		for _, f := range fx {
			if f.Currency == "USD" && !now.Before(f.EffectiveFrom) && now.Before(f.EffectiveUntil) {
				if price.FXVersion != "" {
					return q
				}
				price.FXVersion, price.CNYMicrosPerCurrencyUnit = f.Version, f.CNYMicrosPerCurrencyUnit
			}
		}
	} else if price.Currency == "CNY" {
		price.FXVersion, price.CNYMicrosPerCurrencyUnit = "cny-native-v1", 1_000_000
	} else {
		return q
	}
	p.OfficialTariff, p.UsageMappingVersion, p.Currency = price, price.UsageVersion, src.Currency
	p.InputMicrosPerMillion, p.OutputMicrosPerMillion, p.CostPricingVersion = r.Input, r.Output, a.Version
	if !price.Valid() || price.FXVersion == "" || limits.MaximumCostMicros <= 0 || limits.MaximumMicropoints < 0 {
		return q
	}
	if p.Currency != price.Currency {
		if p.Currency == "USD" {
			if _, ok := bindBailianCost(&p, fx, now); !ok {
				return q
			}
		} else if p.Currency == "CNY" {
			var e error
			if price.IsReferenceEstimate() {
				p.InputMicrosPerMillion, p.OutputMicrosPerMillion, e = price.ReferenceCNYTextRates()
			} else {
				p.InputMicrosPerMillion, p.OutputMicrosPerMillion, e = price.NativeCNYTextRates()
			}
			if e != nil {
				return q
			}
		} else {
			return q
		}
	}
	minimum := int64(16)
	if p.ProviderID == "bailian" {
		minimum += ai.BailianPlainChatVerificationOutputTolerance
	}
	if op == ai.OperationAIWorkbenchChatImages {
		// Reject an unusable context before offering either billing source.
		cost, e := p.CostFor(ai.SharedChatVisionMinimumPrompt, minimum)
		points, pe := price.ReserveTextMicropoints(ai.SharedChatVisionMinimumPrompt, minimum)
		if e != nil || pe != nil || !limits.Covers(cost, points) {
			return q
		}
	}
	if op != ai.OperationAIWorkbenchChatImages {
		// Only the explicit trial has an adjustable envelope. Existing
		// product bindings keep their original fixed bounds. The actual
		// request must always fit in full, without truncating business data.
		if anchor.productVisionTrial && !fitProductVisionBudget(&p, limits) {
			return q
		}
		cost, e := p.MaximumCost()
		points, pe := price.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
		if e != nil || pe != nil || !limits.Covers(cost, points) {
			return q
		}
		if a.Owner == org {
			// Retain the identity of both the native tariff and the task
			// currency conversion, even when a new FX revision rounds to
			// the same ceiling. Never put a point tariff on a direct call.
			digest, err := price.Digest()
			if err != nil {
				return q
			}
			p.RoutingPolicyVersion = ai.ScopedCommandID("cost-", "owned-product-vision-v1", org, p.CostPricingVersion, digest)
			p.DirectVisionCurrency, p.DirectVisionMaxCostMicros = p.Currency, cost
		}
	}
	if a.Owner == org && op == ai.OperationAIWorkbenchChatImages {
		// A usage-only invocation cannot carry any point tariff. Reduce the
		// token envelope until the entire possible call fits the Chat cap.
		// Preserve the original prompt envelope whenever the minimum answer
		// fits. Otherwise shrink the accepted input too, never the spend cap.
		for p.MaximumPromptTokens > ai.SharedChatVisionMinimumPrompt {
			cost, e := p.CostFor(p.MaximumPromptTokens, minimum)
			points, pe := price.ReserveTextMicropoints(p.MaximumPromptTokens, minimum)
			if e != nil || pe != nil {
				return q
			}
			if limits.Covers(cost, points) {
				break
			}
			p.MaximumPromptTokens = max(ai.SharedChatVisionMinimumPrompt, p.MaximumPromptTokens/2)
		}
		for {
			cost, e := p.MaximumCost()
			points, pe := price.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
			if e != nil || pe != nil {
				return q
			}
			if limits.Covers(cost, points) {
				break
			}
			if p.MaximumCompletionTokens <= minimum {
				return q
			}
			p.MaximumCompletionTokens = max(minimum, p.MaximumCompletionTokens/2)
		}
	}
	if a.Owner == org {
		q.Source = "enterprise"
		p.BillingMode, p.Currency, p.CostPricingVersion = ai.ModelUsageOnly, "", ""
		p.OfficialTariff, p.InputMicrosPerMillion, p.OutputMicrosPerMillion = ai.OfficialModelTariff{}, 0, 0
	} else {
		p.BillingMode = ai.ModelPlatformPoints
		q.Source, q.CredentialOwner, q.Price = "platform", cred.PlatformOwner, price
		q.TextPurposeSpendLimits = map[string]ai.TextPurposeSpendLimits{string(op): limits}
	}
	if !governed.ValidRouteProfile(p, op) || op != ai.OperationAIWorkbenchChatImages && !validVisionConsumer(string(op), p) {
		return q
	}
	q.ProfileVersion, _ = p.Digest()
	q.BoundEvidenceVersion = a.Proof
	q.Text, q.TextProfiles = &p, map[string]ai.ModelProfile{string(op): p}
	q.Ready, q.Reason = true, ""
	return q
}
