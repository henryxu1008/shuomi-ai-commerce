package imageagent

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

func (q ImageGenerationQuote) UsesAbilityImage() bool {
	return q.Protocol == d.AbilityImageProtocol || d.SynchronousImage(q.Protocol)
}

func (q ImageGenerationQuote) UsesEstimatedImageCost() bool {
	return q.Billing.OfficialTariff.IsReferenceImageEstimate() || d.SynchronousImage(q.Protocol) && q.BillingMode == ai.ModelPlatformPoints
}

func (q ImageGenerationQuote) validAbilityQuote() bool {
	if !ai.ValidRegisteredPlatformTextModel(q.Model) || !ai.IsScopedCommandID("media-", q.ConfigurationVersion) ||
		!cred.IsRegisteredConnection(q.ConnectionID) || q.ConfiguredMaximumReferences != 0 || d.ImageBindingAbility(q.RouteReference) == "" {
		return false
	}
	if q.Protocol == d.PresetImageProtocol {
		return q.validPresetImage()
	}
	if q.Billing.ImageVariant != "" || q.Billing.ImageRoute != "" {
		return false
	}
	if q.Protocol == d.OpenAIAbilityImageProtocol {
		editing := d.ImageBindingAbility(q.RouteReference) == "editing"
		t := q.Billing.OfficialTariff
		if q.Provider != "openai" || q.Quality != "low" || t.UsageVersion != ai.OpenAIImageTokensV1 || t.PriceVersion != q.ConfigurationVersion ||
			q.Billing.UsageBound != ai.OpenAIImageEstimate(editing) {
			return false
		}
		if q.UsesProviderUsage() {
			return q.PriceVersion == "" && q.Points == 0 && q.Billing.ValidOwnedOpenAIImage(q.Model, editing)
		}
		return q.BillingMode == ai.ModelPlatformPoints && q.PriceVersion == q.ConfigurationVersion && q.Points == ai.OpenAIImageMaxMicropoints &&
			validImageBilling(q.Billing, q.Model, q.PriceVersion, q.Points)
	}
	if q.Provider != "bailian" || q.Quality != "auto" {
		return false
	}
	if q.UsesProviderUsage() {
		return q.Billing == (ImageBilling{}) && q.PriceVersion == "" && q.Points == 0
	}
	t := q.Billing.OfficialTariff
	return q.BillingMode == ai.ModelPlatformPoints && q.Points > 0 && q.PriceVersion == q.ConfigurationVersion &&
		t.Channel == providerpreset.PlatformBailianTextSetup && t.Currency == "CNY" && t.CNYMicrosPerCurrencyUnit == 1000000 && t.FXVersion == "cny-native-v1" && t.Model == q.Model && t.WireModel == "" &&
		t.UsageVersion == ai.QwenImageCountV1 && t.Rates.OutputImagePerItem > 0 && t.Rates == (ai.OfficialModelRates{OutputImagePerItem: t.Rates.OutputImagePerItem}) && q.Billing.UsageBound == singleImageUsage() &&
		validImageBilling(q.Billing, q.Model, q.PriceVersion, q.Points)
}

func singleImageUsage() ai.BillableModelUsage {
	return ai.BillableModelUsage{MappingVersion: ai.QwenImageCountV1, Complete: true, OutputImageItems: 1}
}

func (f GenerationFact) openAIImageOverage() (bool, error) {
	i := f.Intent
	if !d.SynchronousImage(i.Protocol) || f.State != GenerationSucceeded {
		return false, nil
	}
	t := i.Billing.OfficialTariff
	if !i.UsesProviderUsage() {
		actual, err := t.SettlementMicropoints(f.Success.BillableUsage)
		return actual > i.Points, err
	}
	if i.Protocol == d.PresetImageProtocol {
		plan := i.Billing.ImageTerms(i.Provider, d.ImageBindingAbility(i.RouteReference))
		actual, ok := plan.ObservedCost(f.Success.BillableUsage)
		if !ok {
			return false, ErrValidation
		}
		return actual > ai.TestAbilityLimit(i.Provider, i.Model, plan.Ability), nil
	}
	actual, ok := ai.OpenAIImageCost(t.Rates, f.Success.BillableUsage)
	bound, valid := ai.OpenAIImageCost(t.Rates, i.Billing.UsageBound)
	if !ok || !valid {
		return false, ErrValidation
	}
	return actual > bound, nil
}

func (i GenerationIntent) OpenAIImageOwner() string {
	if !d.SynchronousImage(i.Protocol) {
		return ""
	}
	if i.UsesProviderUsage() {
		return i.Identity.TenantID
	}
	return cred.PlatformOwner
}

func (i GenerationIntent) validAbilityIntent() bool {
	q := i.imageQuote()
	if !q.Valid() || !generationDigest(i.InputDigest) || i.PlatformTrial || i.SettlementVersion != "" {
		return false
	}
	owner := cred.PlatformOwner
	if q.UsesProviderUsage() {
		owner = i.Identity.TenantID
		if owner == cred.PlatformOwner || i.LimitVersion != 0 || !i.MonthStart.IsZero() {
			return false
		}
	} else if i.LimitVersion <= 0 || !validGenerationMonth(i.MonthStart) {
		return false
	}
	ability := d.ImageBindingAbility(q.RouteReference)
	if q.RouteReference != d.AbilityImageBinding(ability, owner, i.ConnectionID, i.Model) {
		return false
	}
	if ability == "editing" {
		return i.InputProtocol == ImageSetSchema && validImageSetPromptVersion(i.PromptVersion) && i.PromptVersion != galleryMarksPromptV1
	}
	catalog, err := NormalizeAssetCatalog(AssetCatalog{})
	return err == nil && i.InputProtocol == ArtworkSchema && i.PromptVersion == ArtworkSchema && i.CatalogHash == catalog.Manifest.Hash && i.SourceDigest == i.InputDigest
}

func (i GenerationIntent) validAbilityImageSuccess(s GenerationSuccess) bool {
	if i.Protocol == d.PresetImageProtocol {
		p := i.Billing.ImageTerms(i.Provider, d.ImageBindingAbility(i.RouteReference))
		u := s.BillableUsage
		_, ok := p.ObservedCost(u)
		in, out := u.TokenTotals()
		return ok && s.ProviderImageCount == 0 && s.ResultURL == "" && s.UsageKnown && s.InputTokens == in && s.OutputTokens == out &&
			(s.ResultUnavailable != "" || p.Deliverable(u)) && (s.RequestID != "" && s.RequestID == s.ResponseID || s.RequestID == "" && s.ResponseID == "sha256:"+s.ResultDigest) && validGenerationSuccess(s)
	}
	if i.Protocol == d.OpenAIAbilityImageProtocol {
		u := s.BillableUsage
		return s.ProviderImageCount == 0 && s.ResultURL == "" && s.UsageKnown && u.MappingVersion == ai.OpenAIImageTokensV1 &&
			u.Complete && u.Validate() == nil && (s.ResultUnavailable != "" || u.OutputImage > 0 && u.InputText > 0) &&
			(s.RequestID != "" && s.ResponseID == s.RequestID || s.RequestID == "" && s.ResponseID == "sha256:"+s.ResultDigest) &&
			validGenerationSuccess(s)
	}
	return s.BillableUsage == singleImageUsage() && s.ProviderImageCount == 0 && !s.UsageKnown &&
		s.RequestID != "" && s.RequestID == s.ResponseID && validGenerationSuccess(s)
}

func (q ImageGenerationQuote) ValidAbilityInput(input SlotExecutionInput) bool {
	if !q.Valid() {
		return false
	}
	if input.Artwork != nil {
		return q.ArtworkRoute() != nil && input.ImageSet == nil && input.Artwork.Quote == q
	}
	s := input.ImageSet
	return s != nil && s.Route != nil && s.Autonomous == nil && s.Gallery == nil && s.Source.OwnProduct && s.Source.ContextKind.AllowsOwnedGeneration(false) &&
		s.Target.Platform == "product" && input.TargetPlatform == "product" && input.Slot.Recipe != nil && input.Slot.Recipe.Quote == q &&
		len(input.Slot.SourceAssetIDs) == 1 && len(input.Slot.Recipe.References) == 1 && (q.UsesProviderUsage() && s.MaxPoints == 0 || !q.UsesProviderUsage() && s.MaxPoints >= q.Points) &&
		d.ImageBindingAbility(s.Route.BindingID) == "editing" && s.Route.BindingID == q.RouteReference && s.Route.RevisionID == q.ConfigurationVersion
}
