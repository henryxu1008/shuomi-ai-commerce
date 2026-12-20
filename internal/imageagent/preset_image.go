package imageagent

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

func (q ImageGenerationQuote) validPresetImage() bool {
	b := q.Billing
	t := b.OfficialTariff
	kind := d.ImageBindingAbility(q.RouteReference)
	plan := b.ImageTerms(q.Provider, kind)
	if !plan.Matches(q.Provider, q.Model, kind) || q.Quality != "low" || t.UsageVersion != plan.Bound.MappingVersion || t.Currency != plan.Currency() ||
		t.UnitVersion != ai.AIPointMicrounitV1 || t.WireModel != "" || t.PriceVersion != q.ConfigurationVersion ||
		!canonicalImageValue(b.BoundEvidenceVersion) || b.ReferenceEstimate != (ai.ReferenceImageEstimate{}) {
		return false
	}
	cost, ok := plan.Cost(b.UsageBound)
	if !ok || cost > ai.TestAbilityLimit(q.Provider, q.Model, kind) {
		return false
	}
	profile, found := providerpreset.PlatformTextProfile(t.Channel)
	if q.Provider == "grsai" && q.UsesProviderUsage() {
		if t.Channel != cred.GRSaiImageChannel {
			return false
		}
	} else if !found || profile.BillingService != q.Provider {
		return false
	}
	if q.UsesProviderUsage() {
		return q.PriceVersion == "" && q.Points == 0 && t.FXVersion == "" && t.CNYMicrosPerCurrencyUnit == 0
	}
	if t.Currency == "CNY" && (t.CNYMicrosPerCurrencyUnit != 1_000_000 || t.FXVersion != "cny-native-v1") {
		return false
	}
	return q.BillingMode == ai.ModelPlatformPoints && q.PriceVersion == q.ConfigurationVersion && q.Points == ai.OpenAIImageMaxMicropoints && validImageBilling(b, q.Model, q.PriceVersion, q.Points)
}
