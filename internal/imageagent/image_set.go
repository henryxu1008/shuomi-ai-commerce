package imageagent

import (
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
)

const ImageSetSchema = "product-image-set-v1"
const InvalidGeneratedOutputCode = "invalid_generated_output"
const ImageProviderFailedCode = "image_provider_failed"

type ImageSourceContextKind string

const (
	ImageSourceAcquisition ImageSourceContextKind = "acquisition"
	ImageSourceListing     ImageSourceContextKind = asset.ImageDeliverySupplySource
	ImageSourceOwnProduct  ImageSourceContextKind = asset.ImageDeliveryCollectionSource
)

func (k ImageSourceContextKind) Valid() bool {
	return k == ImageSourceAcquisition || k.SupportsProductDelivery()
}

func (k ImageSourceContextKind) AllowsOwnedGeneration(autonomous bool) bool {
	return k == ImageSourceListing || k == ImageSourceOwnProduct && autonomous
}

func (k ImageSourceContextKind) SupportsProductDelivery() bool {
	return asset.ValidImageDeliverySource(string(k))
}

type ImageSourceBinding struct {
	OwnProduct                                    bool `json:",omitempty"`
	ContextKind                                   ImageSourceContextKind
	ProductID, OperationID, OriginalPublicationID string
	OriginalVersion, EffectiveVersion             uint64
	CatalogHash                                   string
	ApplyReceiptID                                string `json:",omitempty"`
}

// Target is an exact context, not a declaration that the generated image is
// publishable. The rule owner supplies its immutable requirement reference.
type ImageTarget struct {
	Platform, StoreID, Site, ApplicationID, ApplicationMode                 string
	CategoryID, ProductTypeID                                               int64
	AttributesDigest, VariantsDigest, RequirementDigest, RequirementVersion string
	RecordID                                                                string `json:",omitempty"`
}

type ImageSetPlan struct {
	Gallery                                                        *GalleryStage         `json:"gallery,omitempty"`
	Autonomous                                                     *AutonomousImageGrant `json:",omitempty"`
	PerSlotReferences                                              bool                  `json:",omitempty"`
	ColorImages                                                    *ColorImageSelection  `json:",omitempty"`
	Route                                                          *ImageRouteSelection  `json:",omitempty"`
	Text                                                           *ImageTextBinding     `json:",omitempty"`
	Method                                                         *ImageMethodBinding   `json:",omitempty"`
	ModeSnapshotRef                                                agent.ModeSnapshotRef `json:",omitzero"`
	Schema                                                         string
	Source                                                         ImageSourceBinding
	Target                                                         ImageTarget
	Configuration                                                  agent.ConfigurationSnapshotRef
	ConfigurationEpoch, ParametersDigest, InputDigest, QuoteDigest string
	MaxPoints                                                      int64                 "json:\",string\""
	Regeneration                                                   *ImageSetRegeneration `json:",omitempty"`
}

type ImageRouteSelection struct{ BindingID, RevisionID string }

func (r ImageRouteSelection) Valid() bool {
	return len(r.BindingID) > 0 && len(r.BindingID) <= 64 && len(r.RevisionID) > 0 && len(r.RevisionID) <= 128 && utf8.ValidString(r.BindingID+r.RevisionID) && strings.IndexFunc(r.BindingID+r.RevisionID, func(c rune) bool { return unicode.IsControl(c) || unicode.IsSpace(c) }) < 0
}

func CloneImageRoute(r *ImageRouteSelection) *ImageRouteSelection {
	if r == nil {
		return nil
	}
	v := *r
	return &v
}

type ImageSetRegeneration struct {
	RunID, ClosedEffectsDigest string
	ResultDigest               string                   `json:",omitempty"`
	ColorRework                *ColorImageReworkBinding `json:",omitempty"`
}

type ImagePlacement struct {
	Color     string `json:",omitempty"`
	Group     string
	Order     int
	VariantID string `json:",omitempty"`
}

// Official placement remains independent of the UI presentation group.
type OfficialImagePlacement struct {
	Group                string
	SKC, SKU, Type, Sort int
	Site                 string
}

type ImageSourceObservation struct {
	AssetID, SHA256, MediaType string
	Bytes                      int64
	Width, Height              int
}

type ImageGenerationQuote struct {
	Billing                                                   ImageBilling
	Provider, Model, Protocol, Resolution, Quality            string
	PriceVersion                                              string
	Points                                                    int64 "json:\",string\""
	RouteReference, CredentialReference, ConfigurationVersion string
	BillingMode                                               aicapability.ModelBillingMode `json:",omitempty"`
	ConnectionID                                              string                        `json:",omitempty"`
	ConfiguredMaximumReferences                               int                           `json:",omitempty"`
}

type ImageSlotRecipe struct {
	Purpose, Background, Language string
	Placement                     ImagePlacement
	OfficialPlacement             *OfficialImagePlacement `json:",omitempty"`
	PromptVersion, Prompt         string
	EvidenceDigest                string   `json:",omitempty"`
	TaskEvidence                  string   `json:",omitempty"`
	Composition                   string   `json:",omitempty"`
	VisibleText                   []string `json:",omitempty"`
	References                    []ImageSourceObservation
	Quote                         ImageGenerationQuote
}

type ImageGenerationProof struct {
	UnitVersion                                  string
	IntentID, Fingerprint, SettlementProofDigest string
	Points                                       int64  "json:\",string\""
	ProviderUsageProofDigest                     string `json:",omitempty"`
}

// A closure references the existing generation/resource owners. It is not a
// second settlement record and must be resolved by the worker/candidate reader.
type ImageSlotClosure struct {
	UnitVersion                                  string
	Kind                                         string
	IntentID, Fingerprint, SettlementProofDigest string
	Points                                       int64  "json:\",string\""
	ProviderUsageProofDigest                     string `json:",omitempty"`
}

func (q ImageGenerationQuote) Valid() bool {
	if !canonicalImageValue(q.RouteReference) || !canonicalImageValue(q.CredentialReference) || !canonicalImageValue(q.ConfigurationVersion) || q.Resolution != "1024x1024" {
		return false
	}
	if q.UsesAbilityImage() {
		return q.validAbilityQuote()
	}
	if q.Billing.OfficialTariff.UsageVersion == aicapability.OpenAIImageTokensV1 || q.Billing.OfficialTariff.IsPresetImage() {
		return false
	}
	if q.UsesProviderUsage() {
		if q.UsesOwnedFlare() && (!credential.IsRegisteredConnection(q.ConnectionID) || !generationDigest(q.RouteReference) || !generationDigest(q.ConfigurationVersion)) {
			return false
		}
		quality := aicapability.OwnedProductImageQuality(q.Provider, q.Model, q.Protocol, q.ConfiguredMaximumReferences)
		return quality != "" && q.Quality == quality && q.Points == 0 && q.PriceVersion == "" && q.Billing == (ImageBilling{}) && canonicalImageValue(q.ConnectionID)
	}
	if q.UsesPlatformGRSaiProductImage() {
		return q.Points > 0 && canonicalImageValue(q.PriceVersion) &&
			q.Billing.OfficialTariff.UsageVersion == aicapability.GRSaiImageCountV1 &&
			validImageBilling(q.Billing, q.Model, q.PriceVersion, q.Points)
	}
	return q.BillingMode == "" && q.ConnectionID == "" && q.ConfiguredMaximumReferences == 0 && validImageBilling(q.Billing, q.Model, q.PriceVersion, q.Points) && validGenerationRoute(q.Provider, q.Model, q.Protocol) && q.Quality == GenerationRouteQuality(q.Provider, q.Model, q.Protocol) && q.Points > 0 && canonicalImageValue(q.PriceVersion)
}

func (q ImageGenerationQuote) UsesProviderUsage() bool {
	return q.BillingMode == aicapability.ModelUsageOnly
}

func (q ImageGenerationQuote) UsesPlatformProductImageDefault() bool {
	return d.IsPlatformProductImageRouteReference(q.RouteReference) && !q.UsesProviderUsage() &&
		q.Provider == "openai" && q.Model == aicapability.FlareImageModel && q.Protocol == aicapability.FlareImageProtocol
}

func (q ImageGenerationQuote) UsesPlatformGRSaiProductImage() bool {
	return q.BillingMode == aicapability.ModelPlatformPoints && credential.IsRegisteredConnection(q.ConnectionID) &&
		q.RouteReference == d.PlatformGRSaiProductImageRouteReference(q.ConnectionID) &&
		q.Provider == "grsai" && q.Model == aicapability.GRSaiFlareProductImageModel &&
		q.Protocol == aicapability.GRSaiProductImageProtocol && q.Quality == "auto" &&
		q.ConfiguredMaximumReferences > 0 &&
		q.ConfiguredMaximumReferences <= aicapability.GRSaiProductImageProtocolMaximumReferences
}

func (q ImageGenerationQuote) UsesOwnedFlare() bool {
	return q.UsesProviderUsage() && aicapability.IsOwnedFlare(q.Provider, q.Model, q.Protocol, q.ConfiguredMaximumReferences)
}

func (q ImageGenerationQuote) isProductRoute() bool {
	return q.UsesAbilityImage() || q.UsesProviderUsage() || q.UsesPlatformGRSaiProductImage() || q.UsesPlatformProductImageDefault()
}

func (q ImageGenerationQuote) UsesAsyncProductImage() bool {
	return q.UsesProviderUsage() && !q.UsesOwnedFlare() && !q.UsesAbilityImage() || q.UsesPlatformGRSaiProductImage()
}

func (q ImageGenerationQuote) AllowsProductImageSlotReferences() bool {
	return q.UsesAbilityImage() && d.ImageBindingAbility(q.RouteReference) == "editing" || q.UsesOwnedFlare() || q.UsesPlatformProductImageDefault() || q.UsesAsyncProductImage() && q.Provider == "grsai"
}

func (q ImageGenerationQuote) ProductImageReferenceLimit() int {
	if q.UsesOwnedFlare() {
		return min(q.ConfiguredMaximumReferences, agentconfig.MaxSetSourceReferences)
	}
	estimate := q.Billing.ReferenceEstimate
	if q.UsesPlatformProductImageDefault() && q.Billing.OfficialTariff.IsReferenceImageEstimate() && estimate.Validate() == nil {
		return min(estimate.MaximumReferenceImages, agentconfig.MaxSetSourceReferences)
	}
	if q.UsesAsyncProductImage() && q.Provider == "grsai" && q.Protocol == aicapability.GRSaiProductImageProtocol {
		if q.ConfiguredMaximumReferences != 0 {
			return q.ConfiguredMaximumReferences
		}
		return aicapability.GRSaiProductImageReferenceLimit(q.Model)
	}
	return 1
}

func canonicalImageValue(value string) bool {
	return value != "" && value == strings.TrimSpace(value) && len(value) <= 192 && agentconfig.ValidSetText(value, 192)
}

// Regeneration can select different original references and refresh official
// rules. Its product provenance and all other target dimensions stay fixed.
func SameImageSetRegenerationContext(original, current ImageSourceBinding, oldTarget, newTarget ImageTarget) bool {
	original.CatalogHash, current.CatalogHash = "", ""
	oldTarget.RequirementDigest, newTarget.RequirementDigest = "", ""
	oldTarget.RequirementVersion, newTarget.RequirementVersion = "", ""
	return original == current && oldTarget == newTarget
}

func SlotRoleForImagePurpose(purpose string) SlotRole {
	switch purpose {
	case "product_identity":
		return SlotRoleMain
	case "usage_scene", "use_scenario":
		return SlotRoleScene
	case "purchase_reason", "need_solution", "choice_reason", "key_benefits":
		return SlotRoleSellingPoint
	case "purchase_specs", "specification_dimensions":
		return SlotRoleSize
	default:
		return SlotRoleDetail
	}
}

func ValidateImageSetPlan(plan Plan) error {
	return validateImageSetPlan(plan, false)
}

func validateImageSetPlan(plan Plan, singleSlotExecution bool) error {
	if plan.Set != nil && plan.Set.Route != nil {
		r := plan.Set.Route
		if !r.Valid() || len(plan.Slots) == 0 {
			return ErrValidation
		}
		if r.BindingID == d.PlatformGRSaiAutoFillBinding && (plan.Set.Autonomous == nil || !plan.Set.Autonomous.UsesDirectSettlement()) {
			return ErrCommandBlocked
		}
		var first ImageGenerationQuote
		for i, slot := range plan.Slots {
			if slot.Recipe == nil {
				return ErrValidation
			}
			q := slot.Recipe.Quote
			if i == 0 {
				first = q
			}
			if q != first || q.ConfigurationVersion != r.RevisionID {
				return ErrValidation
			}
			if (r.BindingID == d.PlatformProductImageDefaultBinding) != q.UsesPlatformProductImageDefault() ||
				d.IsPlatformGRSaiImageBinding(r.BindingID) != q.UsesPlatformGRSaiProductImage() {
				return ErrValidation
			}
			if q.UsesAbilityImage() && (d.ImageBindingAbility(r.BindingID) != "editing" || plan.Set.Autonomous != nil || plan.Set.Gallery != nil || len(slot.Recipe.References) != 1) {
				return ErrValidation
			}
			if (q.UsesProviderUsage() || q.UsesAbilityImage()) && q.RouteReference != r.BindingID {
				return ErrValidation
			}
			if !q.isProductRoute() &&
				(q.Provider != "grsai" || q.Model != "gpt-image-2-vip" || q.Quality != "medium" || q.PriceVersion != r.RevisionID) {
				return ErrValidation
			}
		}
	}
	if plan.Set != nil && plan.Set.Method != nil && !plan.Set.Method.Valid() {
		return ErrValidation
	}
	s := plan.Set
	if s == nil || s.Schema != ImageSetSchema || len(plan.Slots) > MaxPlanSlots || len(plan.StyleReferenceIDs) > 0 {
		return fmt.Errorf("%w: incomplete image set binding", ErrValidation)
	}
	if s.Text == nil {
		return ErrValidation
	}
	if !validGalleryMarks(plan, singleSlotExecution) {
		return ErrRevisionConflict
	}
	if s.Autonomous != nil {
		if err := s.Autonomous.CheckQuote(s.MaxPoints); err != nil {
			return err
		}
	}
	if s.Autonomous != nil && (plan.IdempotencyKey != s.Autonomous.RequestID() ||
		!s.Source.ContextKind.SupportsProductDelivery() || s.Target.Platform != "product" || !s.PerSlotReferences ||
		s.ColorImages != nil || s.Regeneration != nil || len(plan.Slots) == 0 || plan.Slots[0].Recipe == nil ||
		!plan.Slots[0].Recipe.Quote.AllowsProductImageSlotReferences() ||
		plan.Slots[0].Recipe.Quote.UsesProviderUsage()) {
		return ErrCommandBlocked
	}
	if s.Regeneration != nil && (!agentconfig.UUID(s.Regeneration.RunID) || !agentconfig.ImageDigest(s.Regeneration.ClosedEffectsDigest) || s.Regeneration.ResultDigest != "" && !agentconfig.ImageDigest(s.Regeneration.ResultDigest)) {
		return ErrValidation
	}
	if !s.Source.ContextKind.Valid() || !canonicalImageValue(s.Source.ProductID) || !canonicalImageValue(s.Source.OperationID) || !canonicalImageValue(s.Source.OriginalPublicationID) || s.Source.OriginalVersion == 0 || s.Source.EffectiveVersion == 0 || !validGenerationCatalogHash(s.Source.CatalogHash) {
		return fmt.Errorf("%w: incomplete image source binding", ErrValidation)
	}
	if s.Source.OriginalVersion > math.MaxInt64 || s.Source.EffectiveVersion > math.MaxInt64 || s.Source.EffectiveVersion < s.Source.OriginalVersion || (s.Source.EffectiveVersion > s.Source.OriginalVersion) != (s.Source.ApplyReceiptID != "") || s.Source.ApplyReceiptID != "" && !agentconfig.UUID(s.Source.ApplyReceiptID) {
		return fmt.Errorf("%w: effective image product requires its exact applied title receipt", ErrValidation)
	}
	if s.Configuration.Kind != agentconfig.SnapshotKind || !agentconfig.UUID(s.Configuration.ID) || !agentconfig.ImageDigest(s.Configuration.Digest) || !canonicalImageValue(s.ConfigurationEpoch) || !agentconfig.ImageDigest(s.ParametersDigest) || !agentconfig.ImageDigest(s.InputDigest) {
		return fmt.Errorf("%w: incomplete image configuration binding", ErrValidation)
	}
	if !agentconfig.ImageDigest(s.QuoteDigest) {
		return fmt.Errorf("%w: incomplete image quote binding", ErrValidation)
	}
	if s.Target.Platform != "product" {
		if !agentconfig.Platform(s.Target.Platform) || !canonicalImageValue(s.Target.RecordID) || !canonicalImageValue(s.Target.StoreID) || !canonicalImageValue(s.Target.Site) || !canonicalImageValue(s.Target.ApplicationID) || !canonicalImageValue(s.Target.ApplicationMode) || s.Target.CategoryID <= 0 || s.Target.ProductTypeID <= 0 || !agentconfig.ImageDigest(s.Target.AttributesDigest) || !agentconfig.ImageDigest(s.Target.VariantsDigest) || !agentconfig.ImageDigest(s.Target.RequirementDigest) || !canonicalImageValue(s.Target.RequirementVersion) {
			return fmt.Errorf("%w: target image requirements are unavailable", ErrValidation)
		}
	} else if s.Target != (ImageTarget{Platform: "product"}) {
		return fmt.Errorf("%w: generic material cannot claim platform requirements", ErrValidation)
	}
	positions := map[string]bool{}
	usageOriginals := map[string]ImageSourceObservation{}
	for _, slot := range plan.Slots {
		r := slot.Recipe
		if r == nil || !r.Quote.Valid() || strings.TrimSpace(r.Prompt) == "" || !agentconfig.ValidSetText(r.Prompt, 16<<10) || !agentconfig.ValidSetText(r.Background, agentconfig.MaxSetBackgroundBytes) || strings.TrimSpace(r.Background) == "" || !agentconfig.ValidSetText(slot.Brief, agentconfig.MaxSetBriefBytes) || len(slot.StyleReferenceIDs) > 0 || len(r.References) < 1 || len(r.References) > agentconfig.MaxSetSourceReferences || len(r.References) != len(slot.SourceAssetIDs) {
			return fmt.Errorf("%w: invalid image slot recipe", ErrValidation)
		}
		ownedRoute := r.Quote.isProductRoute()
		if ownedRoute != s.Source.OwnProduct || r.Quote.UsesProviderUsage() != ImageSetUsesProviderUsage(plan) {
			return ErrValidation
		}
		if s.ColorImages == nil && r.Placement.Color != "" || r.Composition != "" && ((s.ColorImageRework() == nil && s.Autonomous == nil) || !validImageComposition(r.Composition)) {
			return ErrValidation
		}
		productSource := s.Source.ContextKind.AllowsOwnedGeneration(s.Autonomous != nil)
		if ownedRoute && (s.Route == nil || !productSource || s.Target.Platform != "product" ||
			!s.PerSlotReferences && len(r.References) != 1 || r.Placement.VariantID != "" || r.OfficialPlacement != nil) {
			return ErrValidation
		}
		if len(r.VisibleText) > 2 {
			return ErrValidation
		}
		for _, label := range r.VisibleText {
			if !validReviewedImageText(label) {
				return ErrValidation
			}
		}
		if err := validateReviewedImageText(s, slot, nil); err != nil {
			return err
		}
		if r.Placement.Group != "carousel" && r.Placement.Group != "detail" || r.Placement.Order < 1 || r.Placement.Order > MaxPlanSlots || r.Placement.VariantID != "" && !canonicalImageValue(r.Placement.VariantID) {
			return fmt.Errorf("%w: invalid image presentation position", ErrValidation)
		}
		if r.Quote.UsesProviderUsage() && !s.PerSlotReferences {
			original := r.References[0]
			key := r.Placement.Group + "\x00" + r.Placement.Color
			if prior, exists := usageOriginals[key]; exists && prior != original {
				return ErrValidation
			}
			usageOriginals[key] = original
		}
		key := fmt.Sprintf("%s\x00%s\x00%s\x00%d", r.Placement.Group, r.Placement.Color, r.Placement.VariantID, r.Placement.Order)
		if positions[key] {
			return fmt.Errorf("%w: repeated image presentation position", ErrValidation)
		}
		positions[key] = true
		template := agentconfig.SetTemplate{Schema: agentconfig.ImageParameterSchema, Mode: "standard", Background: r.Background, Language: r.Language}
		task := agentconfig.ContentTask{ID: slot.ID, Purpose: r.Purpose, Brief: slot.Brief}
		if r.Purpose == "custom" {
			template.Mode = "custom"
		}
		if r.Placement.Group == "carousel" {
			template.Carousel = []agentconfig.ContentTask{task}
		} else {
			template.Detail = []agentconfig.ContentTask{task}
		}
		if template.Validate() != nil || r.Purpose != "custom" && slot.Role != SlotRoleForImagePurpose(r.Purpose) {
			return fmt.Errorf("%w: image purpose does not match its recipe", ErrValidation)
		}
		if evidence := agentconfig.RequiredTaskEvidence(r.Purpose); evidence != "" && !agentconfig.ImageDigest(r.EvidenceDigest) {
			return fmt.Errorf("%w: %s evidence is required", ErrValidation, evidence)
		}
		if s.Target.Platform == "product" && r.OfficialPlacement != nil || s.Target.Platform != "product" && r.OfficialPlacement == nil {
			return fmt.Errorf("%w: platform placement must come from actual requirements", ErrValidation)
		}
		seen := map[string]bool{}
		var sourceBytes int64
		for i, ref := range r.References {
			if ref.AssetID != slot.SourceAssetIDs[i] || !canonicalImageValue(ref.AssetID) || seen[ref.AssetID] || !agentconfig.ImageDigest(ref.SHA256) || ref.Bytes <= 0 || ref.Bytes > agentconfig.MaxSetSourceAggregateBytes || ref.MediaType != "image/png" && ref.MediaType != "image/jpeg" && ref.MediaType != "image/webp" || ref.Width <= 0 || ref.Height <= 0 {
				return fmt.Errorf("%w: invalid exact source observation", ErrValidation)
			}
			if r.Quote.UsesAsyncProductImage() && !validProviderUsageSource(ref) {
				return ErrValidation
			}
			seen[ref.AssetID] = true
			sourceBytes += ref.Bytes
			if sourceBytes > agentconfig.MaxSetSourceAggregateBytes {
				return fmt.Errorf("%w: source image aggregate is too large", ErrValidation)
			}
		}
		if d.SynchronousImage(r.Quote.Protocol) && (s.Route == nil || !s.Source.OwnProduct || s.Source.ContextKind != ImageSourceListing ||
			s.Target.Platform != "product" || validateOpenAIAbilityEdit(r.Prompt, r.References) != nil) {
			return ErrValidation
		}
		if r.Quote.UsesOwnedFlare() {
			if s.Source.ContextKind != ImageSourceListing || s.Route == nil || s.Target.Platform != "product" || s.Autonomous != nil || validateOwnedFlareInput(r.Quote, r.Prompt, r.References) != nil {
				return ErrValidation
			}
		}
		if r.Quote.UsesPlatformProductImageDefault() && len(r.References) > 1 {
			if err := validateFlareImageReferences(r.Quote.Billing.ReferenceEstimate, r.References); err != nil {
				return err
			}
		}
	}
	if !validFrozenSlotReferences(plan) || !validateColorImageSlots(plan, singleSlotExecution) {
		return ErrValidation
	}
	points, err := ImageSetPoints(plan)
	if err != nil || points != s.MaxPoints {
		return fmt.Errorf("%w: image set points do not match the frozen slot quotes", ErrValidation)
	}
	quoteDigest, err := ImageSetQuoteDigest(plan)
	if err != nil || quoteDigest != s.QuoteDigest {
		return fmt.Errorf("%w: image set quote digest does not match", ErrRevisionConflict)
	}
	return nil
}

func ImageSetPoints(plan Plan) (int64, error) {
	if len(plan.Slots) == 0 {
		return 0, ErrValidation
	}
	var total int64
	for _, slot := range plan.Slots {
		if slot.Recipe == nil || !slot.Recipe.Quote.Valid() || total > math.MaxInt64-slot.Recipe.Quote.Points {
			return 0, ErrValidation
		}
		total += slot.Recipe.Quote.Points
	}
	return total, nil
}

func ImageSetQuoteDigest(plan Plan) (string, error) {
	if plan.Set == nil || !plan.Set.Text.Valid(plan.Set.Source) || plan.Set.Method != nil && !plan.Set.Method.Valid() {
		return "", ErrValidation
	}
	type quotedSlot struct {
		SlotID            string
		Quote             ImageGenerationQuote
		CompositionDigest string `json:",omitempty"`
	}
	quotes := make([]quotedSlot, 0, len(plan.Slots))
	for _, slot := range plan.Slots {
		if slot.Recipe == nil || !slot.Recipe.Quote.Valid() {
			return "", ErrValidation
		}
		quoted := quotedSlot{SlotID: slot.ID, Quote: slot.Recipe.Quote}
		if slot.Recipe.Composition != "" {
			quoted.CompositionDigest = generationHash(slot.Recipe.Composition)
		}
		quotes = append(quotes, quoted)
	}
	if plan.Set != nil && plan.Set.Route != nil {
		return resultDigestSHA256(struct {
			Quotes []quotedSlot
			Route  *ImageRouteSelection
			Method *ImageMethodBinding `json:",omitempty"`
			Text   *ImageTextBinding   `json:",omitempty"`
		}{quotes, plan.Set.Route, plan.Set.Method, plan.Set.Text})
	}
	return resultDigestSHA256(struct {
		Quotes []quotedSlot
		Method *ImageMethodBinding `json:",omitempty"`
		Text   *ImageTextBinding
	}{quotes, plan.Set.Method, plan.Set.Text})
}

func ImageSetPlanDigest(plan Plan) (string, error) {
	if err := ValidatePlan(plan); err != nil {
		return "", err
	}
	return resultDigestSHA256(plan)
}

func CloneImageSlotRecipe(recipe *ImageSlotRecipe) *ImageSlotRecipe {
	if recipe == nil {
		return nil
	}
	clone := *recipe
	clone.VisibleText = append([]string(nil), recipe.VisibleText...)
	clone.References = append([]ImageSourceObservation(nil), recipe.References...)
	if recipe.OfficialPlacement != nil {
		position := *recipe.OfficialPlacement
		clone.OfficialPlacement = &position
	}
	return &clone
}

func CloneImageSetPlan(set *ImageSetPlan) *ImageSetPlan {
	if set == nil {
		return nil
	}
	clone := *set
	clone.Gallery = set.Gallery.clone()
	if set.Autonomous != nil {
		grant := *set.Autonomous
		clone.Autonomous = &grant
	}
	if set.ColorImages != nil {
		group := *set.ColorImages
		group.Groups = append([]ColorImageOriginal(nil), group.Groups...)
		clone.ColorImages = &group
	}
	clone.Route = CloneImageRoute(set.Route)
	clone.Text = CloneImageTextBinding(set.Text)
	if set.Method != nil {
		method := *set.Method
		clone.Method = &method
	}
	if set.Regeneration != nil {
		value := *set.Regeneration
		if value.ColorRework != nil {
			binding := *value.ColorRework
			value.ColorRework = &binding
		}
		clone.Regeneration = &value
	}
	return &clone
}
