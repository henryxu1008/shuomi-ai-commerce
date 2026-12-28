package routeconfiguration

import (
	"context"
	"errors"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// Borrow the deployed Chat task ceilings only. Authorization comes solely
// from the explicit image-question selection and the live vision proof.
func (c *SharedCatalog) chatVisionAnchor(org string) (Definition, bool) {
	if c == nil || c.Platform == nil || c.Catalog == nil || org == "" || org != c.Platform.PresetEnterpriseOrganization() || c.PurposeEnabled == nil ||
		!c.PurposeEnabled(org, ai.OperationAIWorkbenchChatPlan) || !c.PurposeEnabled(org, ai.OperationAIWorkbenchChatImages) {
		return Definition{}, false
	}
	scope := d.Scope{OrganizationID: org, Capability: string(ai.OperationAIWorkbenchChatPlan)}
	for _, id := range c.Catalog.Candidates(scope) {
		a := c.Catalog.definitions[scope][id]
		if a.Text != nil && a.Text.ShapeProfile().OfficialMiniTextShape() && a.Text.Profile.Currency == "USD" && a.MaximumCostMicros > 0 && a.MaximumMicropoints > 0 {
			return a, true
		}
	}
	return Definition{}, false
}

func (c *SharedCatalog) ChatVisionChoices(ctx context.Context, org string) ([]d.ModelQualification, error) {
	anchor, ok := c.chatVisionAnchor(org)
	if !ok || c.Prices == nil {
		return nil, nil
	}
	rows, err := c.Platform.admittedAbilities(ctx, org, "vision")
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
	out := make([]d.ModelQualification, 0, len(rows))
	for _, a := range rows {
		if q := a.chatVision(org, anchor, published.Payload.PlatformPrices.FX, time.Now()); q.Ready {
			out = append(out, q)
		}
	}
	return out, nil
}

func (a admittedAbility) chatVision(org string, anchor Definition, fx []d.PublishedFXRate, now time.Time) d.ModelQualification {
	t, m, r := a.Target, a.Target.meta, a.Rate
	q := d.ModelQualification{Category: d.ModelCategoryMultimodal, OrganizationID: org, ChannelName: a.Name, Channel: m.Channel, Model: t.model, Reason: "MODEL_EVIDENCE_MISSING"}
	if a.Owner != m.OrganizationID || a.Owner != org && a.Owner != cred.PlatformOwner || t.ability != "vision" || a.Proof == "" || a.Version == "" ||
		anchor.Scope.OrganizationID != org || anchor.Scope.Capability != string(ai.OperationAIWorkbenchChatPlan) || anchor.Text == nil ||
		r.Input <= 0 || r.Output <= 0 || r.ImageMicros != 0 || r.Provider != m.Provider || r.Model != t.model || !r.Until.IsZero() && !now.Before(r.Until) || !r.ValidBefore.IsZero() && !now.Before(r.ValidBefore) {
		return q
	}
	src := anchor.Text.Profile
	limits := ai.TextPurposeSpendLimits{MaximumCostMicros: anchor.MaximumCostMicros, MaximumMicropoints: anchor.MaximumMicropoints}
	prefix := "vision-"
	if a.Owner == org {
		prefix = "um-vision-"
	}
	q.Reference = d.ModelBindingReference{ID: ai.ScopedCommandID(prefix, ai.SharedChatVisionPolicy, org, m.ConnectionID, t.model), Version: "vision-v1-" + m.ConnectionID + "." + a.Version}
	p := ai.ModelProfile{ClientName: q.Reference.ID, ProviderID: m.Provider, ConnectionID: m.ConnectionID, CredentialVersion: m.Reference, EndpointIdentityDigest: m.EndpointDigest, ModelID: t.model, RoutingPolicyVersion: a.Version,
		PromptVersion: ai.ChatImagePromptVersion, OutputSchemaVersion: ai.ChatImageAnswerVersion, AdapterKind: string(governed.AdapterOpenAICompatible), AdapterPolicyVersion: ai.SharedChatVisionPolicy,
		MaximumPromptTokens: min(src.MaximumPromptTokens, r.EnterpriseMaxInput), MaximumCompletionTokens: min(src.MaximumCompletionTokens, 4096), MaximumInputBytes: ai.MaximumChatImageWire, MaximumOutputBytes: 16 << 10, DeadlineBound: src.DeadlineBound}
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
		for _, f := range fx {
			if f.Currency == "USD" && !now.Before(f.EffectiveFrom) && now.Before(f.EffectiveUntil) {
				if price.FXVersion != "" {
					return q
				}
				price.FXVersion, price.CNYMicrosPerCurrencyUnit = f.Version, f.CNYMicrosPerCurrencyUnit
			}
		}
		p.OfficialTariff = price
		p.InputMicrosPerMillion, p.OutputMicrosPerMillion, p.CostPricingVersion = r.Input, r.Output, a.Version
	case "bailian":
		price.UsageVersion, price.Currency, price.FXVersion, price.CNYMicrosPerCurrencyUnit = ai.ReferenceTextTotalsV1, "CNY", "cny-native-v1", 1000000
		p.OfficialTariff = price
		if _, ok := bindBailianCost(&p, fx, now); !ok {
			return q
		}
		if a.Owner == org {
			base := ownedInferenceBase(m)
			if base == "" {
				return q
			}
			p.OwnedInferenceDigest = governed.EndpointIdentityDigest(base)
		}
	default:
		return q
	}
	p.UsageMappingVersion, p.Currency = price.UsageVersion, "USD"
	if !price.Valid() || price.FXVersion == "" || limits.MaximumCostMicros <= 0 || limits.MaximumMicropoints <= 0 {
		return q
	}
	if a.Owner == org {
		// A usage-only invocation cannot carry any point tariff. Reduce the
		// token envelope until the entire possible call fits the Chat cap.
		for {
			cost, e := p.MaximumCost()
			points, pe := price.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
			if e != nil || pe != nil {
				return q
			}
			if limits.Covers(cost, points) {
				break
			}
			p.MaximumCompletionTokens /= 2
			if p.MaximumCompletionTokens < 16 {
				return q
			}
		}
		q.Source = "enterprise"
		p.BillingMode, p.Currency, p.CostPricingVersion = ai.ModelUsageOnly, "", ""
		p.OfficialTariff, p.InputMicrosPerMillion, p.OutputMicrosPerMillion = ai.OfficialModelTariff{}, 0, 0
	} else {
		p.BillingMode = ai.ModelPlatformPoints
		q.Source, q.CredentialOwner, q.Price = "platform", cred.PlatformOwner, price
		q.TextPurposeSpendLimits = map[string]ai.TextPurposeSpendLimits{string(ai.OperationAIWorkbenchChatImages): limits}
	}
	if !governed.ValidRouteProfile(p, ai.OperationAIWorkbenchChatImages) {
		return q
	}
	q.ProfileVersion, _ = p.Digest()
	q.BoundEvidenceVersion = a.Proof
	q.Text, q.TextProfiles = &p, map[string]ai.ModelProfile{string(ai.OperationAIWorkbenchChatImages): p}
	q.Ready, q.Reason = true, ""
	return q
}
