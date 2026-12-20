package imageagent

import (
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
)

func (q ImageGenerationQuote) UsesAbilityImage() bool { return q.Protocol == d.AbilityImageProtocol }

func (q ImageGenerationQuote) validAbilityQuote() bool {
	if q.Provider != "bailian" || !ai.ValidRegisteredPlatformTextModel(q.Model) || q.Quality != "auto" || !ai.IsScopedCommandID("media-", q.ConfigurationVersion) ||
		!cred.IsRegisteredConnection(q.ConnectionID) || q.ConfiguredMaximumReferences != 0 || d.ImageBindingAbility(q.RouteReference) == "" {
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

func validAbilityImageSuccess(s GenerationSuccess) bool {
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
