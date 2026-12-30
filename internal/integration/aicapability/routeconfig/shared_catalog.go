package routeconfiguration

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"slices"
	"sort"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

// SharedCatalog resolves admission metadata and published official price facts.
// It neither reads keys nor owns a second current selection or resource balance.
type SharedCatalog struct {
	CommerceDecisionEvidence   []CommerceDecisionEvidence
	ManualImageOrganization    string
	ProductVisionOrganization  string
	ProductVisionLimits        agent.Limits
	DecisionLimits             agent.Limits
	ContentTitleOnly           bool
	ExplicitTitleOrganizations []string
	TitleMaximumTokens         int64
	TitleMaximumCostMicros     int64
	TitleCurrency              string
	PurposeEnabled             func(string, aicapability.Operation) bool
	Platform                   *PlatformChannels
	Managed                    *ManagedDefinitions
	Catalog                    *Catalog
	Credentials                d.CredentialReader
	Prices                     *d.PlatformPricesService
	Now                        func() time.Time
	// ImagePurposeAccess must prove both current publications are open to this tenant.
	// The common platform defaults alone do not grant an explicit model choice.
	ImagePurposeAccess func(context.Context, string, d.ModelBindingReference, d.ModelBindingReference) error
}

func (c *SharedCatalog) FullCategoryOnly() bool { return c != nil && c.PurposeEnabled == nil }

func (c *SharedCatalog) PurposeAllowed(_ string, p string) bool {
	return !c.ContentTitleOnly || aicapability.PurposeOperation(p) != aicapability.OperationProductContentDecision || p == aicapability.ContentTitle
}
func (c *SharedCatalog) ModelOperations(org string) []aicapability.Operation {
	var ops []aicapability.Operation
	if c == nil || c.Catalog == nil {
		return nil
	}
	commerceTest := c.Platform != nil && c.Platform.OwnedCommerceActionEnabled(org)
	if c.PurposeEnabled == nil {
		if commerceTest {
			return []aicapability.Operation{aicapability.OperationCommerceGoalDecision}
		}
		return nil
	}
	for _, sc := range c.Catalog.Scopes(org) {
		op := aicapability.Operation(sc.Capability)
		if len(aicapability.OperationPurposes(op)) != 0 && c.PurposeEnabled(org, op) {
			ops = append(ops, op)
		}
	}
	if (c.commerceDecisionEnabled(org) || commerceTest) && !slices.Contains(ops, aicapability.OperationCommerceGoalDecision) {
		ops = append(ops, aicapability.OperationCommerceGoalDecision)
	}
	if c.UsesTitleScope(org) && c.PurposeEnabled(org, aicapability.OperationProductAgentDecision) && !slices.Contains(ops, aicapability.OperationProductAgentDecision) {
		ops = append(ops, aicapability.OperationProductAgentDecision)
	}
	if _, ok := c.chatVisionAnchor(org); ok && !slices.Contains(ops, aicapability.OperationAIWorkbenchChatImages) {
		ops = append(ops, aicapability.OperationAIWorkbenchChatImages)
	}
	return ops
}

// This optional consumer does not participate in the shared category's admission.
func (c *SharedCatalog) UsesTitleScope(org string) bool {
	return c != nil && org != "" && slices.Contains(c.ExplicitTitleOrganizations, org)
}

func (c *SharedCatalog) ExplicitTitleOptions(org string) []d.ModelOption {
	sc := d.Scope{OrganizationID: org, Capability: string(aicapability.OperationProductAgentDecision)}
	if !c.UsesTitleScope(org) || c.Catalog == nil || !c.Catalog.optionalTitles[sc] {
		return nil
	}
	var out []d.ModelOption
	for id, def := range c.Catalog.definitions[sc] {
		if d.ValidFact(def.ReferenceVersion, 128) {
			out = append(out, d.ModelOption{Category: d.ModelCategoryText, Reference: d.ModelBindingReference{ID: id, Version: def.ReferenceVersion}})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Reference.ID < out[j].Reference.ID })
	return out
}

func (c *SharedCatalog) QualifyTitle(ctx context.Context, org string, ref d.ModelBindingReference, explicit bool) (d.ModelQualification, error) {
	sc := d.Scope{OrganizationID: org, Capability: string(aicapability.OperationProductAgentDecision)}
	if !c.UsesTitleScope(org) || c.Catalog == nil || c.PurposeEnabled == nil || !c.PurposeEnabled(org, aicapability.OperationProductAgentDecision) {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	if d.PlatformConnection(ref.ID) != "" || d.IsManagedBindingID(ref.ID) {
		if !c.PurposeEnabled(org, aicapability.OperationProductContentDecision) {
			return d.ModelQualification{}, d.ErrNeedsConfiguration
		}
		q, err := c.qualifyModel(ctx, org, d.ModelCategoryText, ref, explicit)
		if err != nil || !q.Ready {
			return q, err
		}
		return c.titleFromContent(q), nil
	}
	if !explicit || !c.Catalog.optionalTitles[sc] {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	def, ok := c.Catalog.definitions[sc][ref.ID]
	if !ok || def.Text == nil || def.Text.Profile.BillingMode == aicapability.ModelUsageOnly || def.Text.Profile.AdapterPolicyVersion == governed.TitlePilotOpenAIAdapterPolicy || def.Text.Profile.PromptVersion != aicapability.ProductTitleProfilePrompt || def.Text.Profile.OutputSchemaVersion != aicapability.ProductTitleProfileOutput {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	return c.qualifyDefinitions(ctx, org, d.ModelCategoryText, ref, modelDefinitions{values: []Definition{def}, optionalScope: sc})
}

func (c *SharedCatalog) now() time.Time {
	if c.Now != nil {
		return c.Now().UTC()
	}
	return time.Now().UTC()
}
func (c *SharedCatalog) ValidateDefaultChannel(ctx context.Context, org, channel string) error {
	if c == nil || c.Catalog == nil || ctx == nil || ctx.Err() != nil || !d.ValidFact(org, 128) {
		return d.ErrUnavailable
	}
	// The approved initial default remains visible before credentials are admitted.
	if channel == "openai-direct" {
		return nil
	}
	if channel == credential.CompatibleOpenAIChannel && c.Managed != nil {
		rows, err := c.Managed.Registrations.Registrations(ctx, org)
		if err != nil {
			return d.ErrUnavailable
		}
		for _, registration := range rows {
			if registration.OrganizationID == org && registration.Template == credential.CompatibleMiniTemplate {
				return nil
			}
		}
	}
	for _, scope := range c.Catalog.sharedScopes(org) {
		for _, def := range c.Catalog.definitions[scope] {
			if def.Channel == channel {
				return nil
			}
		}
	}
	return d.ErrNeedsConfiguration
}
func (c *SharedCatalog) QualifyModel(ctx context.Context, org string, category d.ModelCategory, ref d.ModelBindingReference) (d.ModelQualification, error) {
	return c.qualifyModel(ctx, org, category, ref, false)
}

func (c *SharedCatalog) QualifyExplicitText(ctx context.Context, org string, ref d.ModelBindingReference) (d.ModelQualification, error) {
	return c.qualifyModel(ctx, org, d.ModelCategoryText, ref, true)
}

func (c *SharedCatalog) qualifyModel(ctx context.Context, org string, category d.ModelCategory, ref d.ModelBindingReference, explicit bool) (d.ModelQualification, error) {
	q := d.ModelQualification{OrganizationID: org, Category: category, Reference: ref, Reason: "BINDING_NOT_ADMITTED"}
	if c == nil || c.Catalog == nil || ctx == nil || ctx.Err() != nil {
		return q, d.ErrUnavailable
	}
	if d.PlatformConnection(ref.ID) != "" {
		if category != d.ModelCategoryText {
			return q, d.ErrInvalid
		}
		if c.Platform == nil {
			return c.qualifyDefinitions(ctx, org, category, ref, modelDefinitions{owner: credential.PlatformOwner, reason: "PLATFORM_CHANNEL_UNAVAILABLE"})
		}
		resolved, err := c.Platform.admitted(ctx, org, ref, d.Scope{})
		if err != nil {
			return q, err
		}
		if (resolved.fixedMiniPurposes || resolved.enterpriseModelVersion != "") && !explicit {
			resolved.reason = "OPEN_CONSUMER_MISSING"
		}
		return c.qualifyDefinitions(ctx, org, category, ref, resolved)
	}
	defs := []Definition{}
	scopes := c.Catalog.sharedScopes(org)
	if conn, version := d.OwnedTextRegistration(ref); conn != "" {
		if category != d.ModelCategoryText {
			return q, d.ErrInvalid
		}
		r, err := c.Platform.ownedDefinitions(ctx, org, conn, version, ref, explicit)
		if err != nil {
			return q, err
		}
		return c.qualifyDefinitions(ctx, org, category, ref, r)
	}
	if d.IsManagedBindingID(ref.ID) {
		if category != d.ModelCategoryText {
			return q, d.ErrUnavailable
		}
		resolved, err := c.Managed.read(ctx, org, ref)
		if errors.Is(err, d.ErrNotFound) {
			return q, d.ErrUnavailable
		}
		if err != nil {
			return q, err
		}
		q.ChannelName, q.Source = resolved.label, "enterprise"
		if resolved.reason != "" {
			q.Channel, q.Model, q.Reason = resolved.values[0].Channel, OpenAIQueryModel, resolved.reason
			return q, nil
		}
		return c.qualifyDefinitions(ctx, org, category, ref, resolved)
	} else {
		for _, scope := range scopes {
			def, ok := c.Catalog.definitions[scope][ref.ID]
			if !ok || sharedDefinitionCategory(def) != category || scope.Capability == string(aicapability.OperationProductImagePlanning) {
				continue
			}
			defs = append(defs, def)
		}
	}
	return c.qualifyDefinitions(ctx, org, category, ref, modelDefinitions{values: defs})
}

func (c *SharedCatalog) UsesOptionalProjectPlan(org string) bool {
	scope := d.Scope{OrganizationID: org, Capability: string(aicapability.OperationAIWorkbenchProjectPlan)}
	return c != nil && c.Catalog != nil && c.Catalog.optionalProjectPlans[scope]
}

func (c *SharedCatalog) QualifyOptionalProjectPlan(ctx context.Context, org string, ref d.ModelBindingReference) (d.ModelQualification, error) {
	if !c.UsesOptionalProjectPlan(org) || d.PlatformConnection(ref.ID) == "" || c.Platform == nil {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	scope := d.Scope{OrganizationID: org, Capability: string(aicapability.OperationAIWorkbenchProjectPlan)}
	resolved, err := c.Platform.admitted(ctx, org, ref, scope)
	if err != nil {
		return d.ModelQualification{}, err
	}
	return c.qualifyDefinitions(ctx, org, d.ModelCategoryText, ref, resolved)
}

func (c *SharedCatalog) qualifyDefinitions(ctx context.Context, org string, category d.ModelCategory, ref d.ModelBindingReference, resolved modelDefinitions) (d.ModelQualification, error) {
	q := d.ModelQualification{OrganizationID: org, Category: category, Reference: ref, ChannelName: resolved.label, Reason: "BINDING_NOT_ADMITTED", CredentialOwner: resolved.owner}
	if resolved.owner == credential.PlatformOwner {
		q.Source = "platform"
	} else if d.IsManagedBindingID(ref.ID) {
		q.Source = "enterprise"
	}
	if resolved.reason != "" {
		q.Channel, q.Model, q.Reason = "UNKNOWN", "UNKNOWN", resolved.reason
		if resolved.model != "" {
			q.Model = resolved.model
		} else if resolved.reason != "PLATFORM_ACCESS_WITHDRAWN" && resolved.reason != "PLATFORM_BINDING_REPLACED" && resolved.reason != "PLATFORM_CHANNEL_UNAVAILABLE" && resolved.reason != "MODEL_EVIDENCE_MISSING" {
			q.Model, q.UnregisteredPlaceholder = OpenAIQueryModel, true
		}
		return q, nil
	}
	defs, scopes := resolved.values, c.Catalog.sharedScopes(org)
	enterpriseText := resolved.enterpriseModelVersion != ""
	paidOpenAI := enterpriseText && len(defs) > 0 && defs[0].Text != nil && defs[0].Text.Profile.AdapterPolicyVersion == aicapability.PlatformOpenAITextPolicy
	paidPreset := enterpriseText && len(defs) > 0 && defs[0].Text != nil && defs[0].Text.Profile.AdapterPolicyVersion == aicapability.PlatformPresetTextPolicy
	paidBailian := enterpriseText && !paidOpenAI && !paidPreset
	if resolved.fixedMiniPurposes || enterpriseText {
		scopes = []d.Scope{{OrganizationID: org, Capability: string(aicapability.OperationAIWorkbenchChatPlan)}, {OrganizationID: org, Capability: string(aicapability.OperationProductContentDecision)}}
	}
	if resolved.optionalScope != (d.Scope{}) {
		scopes = []d.Scope{resolved.optionalScope}
	}
	if len(defs) == 0 {
		q.Channel, q.Model = "UNKNOWN", "UNKNOWN"
		if ref.Version != "approved-default-v1" || ref.ID == "openai-mini" && category != d.ModelCategoryText && category != d.ModelCategoryMultimodal || ref.ID == "openai-flare" && category != d.ModelCategoryImage {
			return q, nil
		}
		switch ref.ID {
		case "openai-mini":
			q.UnregisteredPlaceholder = true
			q.Channel, q.Model = "openai-direct", "gpt-5.4-mini-2026-03-17"
		case "openai-flare":
			q.UnregisteredPlaceholder = true
			q.Channel, q.Model = "openai-direct", "gpt-image-2.5-flare-2026-09-08"
		default:
			return q, nil
		}
		if category == d.ModelCategoryImage {
			q.Reason = "PROTOCOL_AND_COST_BOUND_MISSING"
		} else if category == d.ModelCategoryMultimodal {
			q.Reason = "VISION_CONSUMER_NOT_IMPLEMENTED"
		}
		return q, nil
	}
	first := defs[0]
	q.Channel = first.Channel
	if q.Channel == "" {
		q.Channel = "unadmitted"
	}
	if first.Image != nil {
		q.Model = first.Image.Model
	} else {
		q.Model = first.Text.ShapeProfile().ModelID
	}
	if ref.Version != first.ReferenceVersion || !d.ValidFact(first.ReferenceVersion, 128) {
		return q, nil
	}
	q.BoundEvidenceVersion = first.BoundEvidenceVersion
	officialResponses := !paidOpenAI && first.Text != nil && governed.OfficialOpenAIResponsesPolicy(first.Text.Profile.AdapterPolicyVersion)
	bailianResponses := first.Text != nil && governed.IsBailianBusinessResponsesPolicy(first.Text.Profile.AdapterPolicyVersion)
	grsaiVision := first.Text != nil && first.Text.Profile.AdapterPolicyVersion == aicapability.GRSaiPublicProductImageAdapterPolicy &&
		ref.ID == d.PlatformProductImagePlanningDefaultBinding && resolved.owner == credential.PlatformOwner
	bailianVision := first.Text != nil && first.Text.Profile.AdapterPolicyVersion == aicapability.BailianProductVisionPolicy &&
		ref.ID == d.PlatformProductImagePlanningDefaultBinding && resolved.owner == credential.PlatformOwner
	usageOnly := resolved.billingMode == aicapability.ModelUsageOnly
	now := c.now()
	var price aicapability.OfficialModelTariff
	var automatic *d.AutomaticTextPrice
	var automaticCredential string
	var priceUntil time.Time
	var costFX []d.PublishedFXRate
	var referenceEstimate aicapability.ReferenceImageEstimate
	if trial := first.PrivateTrialPrice; !usageOnly && trial != nil {
		if len(defs) != 1 || now.Before(trial.NotBefore) || !now.Before(trial.NotAfter) {
			q.Reason = "PRICE_APPLICABILITY_MISSING"
			return q, nil
		}
		price = trial.Tariff
	} else if !usageOnly {
		if c.Prices == nil {
			q.Reason = "OFFICIAL_PRICE_MISSING"
			return q, nil
		}
		published, err := c.Prices.Current(ctx)
		if errors.Is(err, d.ErrNotFound) {
			q.Reason = "OFFICIAL_PRICE_MISSING"
			return q, nil
		}
		if err != nil {
			return q, err
		}
		applicable := false
		priceModel := q.Model
		if first.ManufacturerModel != "" {
			priceModel = first.ManufacturerModel
		}
		for _, entry := range published.Payload.PlatformPrices.Prices {
			if entry.PlatformConnectionID != "" && (resolved.owner != credential.PlatformOwner || entry.PlatformConnectionID != first.ConnectionID) ||
				(resolved.fixedMiniPurposes || paidOpenAI) && (entry.PlatformConnectionID != first.ConnectionID || entry.Currency != "USD" || entry.UsageVersion != "openai-text-v1") ||
				officialResponses && (entry.PlatformConnectionID != first.ConnectionID || entry.Currency != "USD" ||
					entry.UsageVersion != aicapability.ReferenceTextTotalsV1) ||
				paidPreset && (entry.PlatformConnectionID != first.ConnectionID || entry.UsageVersion != aicapability.ReferenceTextTotalsV1) ||
				(paidBailian || bailianResponses || grsaiVision) && (entry.PlatformConnectionID != first.ConnectionID || entry.Currency != "CNY" ||
					entry.UsageVersion != aicapability.ReferenceTextTotalsV1) ||
				bailianVision && (entry.PlatformConnectionID != first.ConnectionID || entry.Currency != "CNY" || entry.UsageVersion != "openai-text-v1") {
				continue
			}
			if entry.ID != first.PriceID || entry.Model != priceModel || entry.Channel != q.Channel || now.Before(entry.EffectiveFrom) || !now.Before(entry.EffectiveUntil) {
				continue
			}
			priceUntil = entry.EffectiveUntil
			applicable = d.ValidFact(first.Manufacturer, 64) && entry.Provider == first.Manufacturer && d.ValidFact(first.Region, 64) && d.ValidFact(first.ServiceType, 64) && entry.Region == first.Region && entry.ServiceType == first.ServiceType
			if category == d.ModelCategoryImage {
				applicable = applicable && entry.ServiceType == "image-sync" && entry.Image != nil && entry.Image.Width == 1024 && entry.Image.Height == 1024 && entry.Image.Quality == "auto"
				if applicable {
					referenceEstimate = entry.Image.ReferenceEstimate
				}
			} else {
				applicable = applicable && entry.ServiceType == "standard-sync" && entry.Image == nil
			}
		}
		if !applicable {
			q.Reason = "PRICE_APPLICABILITY_MISSING"
			return q, nil
		}
		price, err = published.Payload.PlatformPrices.Resolve(first.PriceID, priceModel, q.Channel, now)
		if a := findAuto(published.Payload.PlatformPrices, first.ConnectionID, priceModel); a != nil && a.Draft == nil && a.PriceVersion == price.PriceVersion {
			if c.Managed == nil || c.Managed.Metadata == nil || !resolved.fixedMiniPurposes && !officialResponses && !bailianResponses && !enterpriseText {
				q.Reason = "PRICE_APPLICABILITY_MISSING"
				return q, nil
			}
			m, e := c.Managed.Metadata.Metadata(ctx, credential.PlatformOwner, first.ConnectionID)
			if e != nil || m.Revision != a.CredentialRevision || !m.Enabled || !m.KeyPresent {
				q.Reason = "CREDENTIAL_NOT_ADMITTED"
				return q, nil
			}
			automatic, automaticCredential = a, m.Reference
		}
		if enterpriseText {
			if automatic == nil || paidPreset && automatic.PresetProtocol != aicapability.PlatformPresetTextPolicy || automatic.ModelVersion != resolved.enterpriseModelVersion || automatic.PriceID != first.PriceID || automaticCredential != first.Text.AdmittedCredentialVersion {
				q.Reason = "MODEL_EVIDENCE_MISSING"
				return q, nil
			}
			if paidOpenAI {
				if automatic.OpenAIProtocol != aicapability.PlatformOpenAITextPolicy {
					q.Reason = "MODEL_EVIDENCE_MISSING"
					return q, nil
				}
				if snapshot := automatic.OpenAISnapshot; snapshot != "" {
					price.Model, price.WireModel = snapshot, q.Model
				}
			} else {
				costFX = published.Payload.PlatformPrices.FX
			}
		}
		if err != nil || resolved.verifiedShortTaskPriceVersion != "" && price.PriceVersion != resolved.verifiedShortTaskPriceVersion {
			q.Reason = "PRICE_OR_FX_NOT_APPLICABLE"
			return q, nil
		}
		if priceModel != q.Model {
			price.WireModel = q.Model
		}
	}
	q.Price = price
	if !usageOnly && !price.IsReferenceEstimate() && !price.IsReferenceImageEstimate() && !d.ValidFact(first.BoundEvidenceVersion, 128) {
		q.Reason = "COST_BOUND_MISSING"
		return q, nil
	}
	q.TextProfiles = map[string]aicapability.ModelProfile{}
	var components []string
	for _, def := range defs {
		if def.ManufacturerModel != first.ManufacturerModel || def.ConnectionID != first.ConnectionID || def.ConnectionProvider != first.ConnectionProvider || def.Manufacturer != first.Manufacturer || def.Region != first.Region || def.ServiceType != first.ServiceType || def.Channel != q.Channel || def.PriceID != first.PriceID || def.ReferenceVersion != ref.Version || def.BoundEvidenceVersion != first.BoundEvidenceVersion {
			q.Reason = "CONSUMER_BINDING_MISMATCH"
			return q, nil
		}
		if !d.ValidFact(def.ConnectionID, 128) || !d.ValidFact(def.ConnectionProvider, 128) {
			q.Reason = "CREDENTIAL_NOT_ADMITTED"
			return q, nil
		}
		credentials := c.Credentials
		if credentials == nil {
			q.Reason = "CREDENTIAL_READER_MISSING"
			return q, nil
		}
		row, err := credentials.Credential(ctx, def.credentialOrganization(), def.ConnectionID)
		if errors.Is(err, d.ErrNotFound) {
			q.Reason = "CREDENTIAL_NOT_ADMITTED"
			return q, nil
		}
		if err != nil {
			return q, err
		}
		if automatic != nil && (automaticCredential == "" || row.Reference != automaticCredential) || (resolved.fixedMiniPurposes || d.OwnedTextConnection(ref) != "") && row.Reference != def.Text.AdmittedCredentialVersion {
			q.Reason = "CREDENTIAL_NOT_ADMITTED"
			return q, nil
		}
		binding, err := qualifyDefinition(def, ref.ID, row)
		if err != nil {
			q.Reason = "CREDENTIAL_NOT_ADMITTED"
			return q, nil
		}
		if binding.Model != q.Model {
			q.Reason = "CONSUMER_BINDING_MISMATCH"
			return q, nil
		}
		if binding.Image != nil {
			// This native response has a validated complete image-count dimension.
			// URL-only GRSAI responses cannot establish an actual customer charge.
			reference := binding.Provider == "openai" && binding.Model == aicapability.FlareImageModel && binding.Protocol == aicapability.FlareImageProtocol && price.IsReferenceImageEstimate() && referenceEstimate.Validate() == nil
			if !reference && (binding.Provider != "bailian" || price.UsageVersion != "qwen-image-count-v1") {
				q.Reason = "COMPLETE_BILLING_USAGE_MISSING"
				return q, nil
			}
			image := *binding.Image
			image.Billing.OfficialTariff = price
			image.Billing.BoundEvidenceVersion = def.BoundEvidenceVersion
			if reference {
				image.Billing.ReferenceEstimate = referenceEstimate
			}
			maximum, err := image.Billing.ReservationMicropoints(image.Model)
			if err != nil || maximum > def.Image.MaximumMicropoints {
				q.Reason = "COST_BOUND_MISSING"
				return q, nil
			}
			image.Points, image.PriceVersion, image.ConfigurationVersion = maximum, price.PriceVersion, ref.Version
			q.Image = &image
		} else {
			p := *binding.Text
			if automatic != nil && (p.MaximumPromptTokens <= 0 || p.MaximumPromptTokens > automatic.MaxInput) {
				q.Reason = "PRICE_APPLICABILITY_MISSING"
				return q, nil
			}
			p.BillingMode = resolved.billingMode
			if usageOnly {
				p.Currency, p.CostPricingVersion = "", ""
				p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 0, 0
				if category != d.ModelCategoryText || !governed.ValidRouteProfile(p, aicapability.Operation(def.Scope.Capability)) {
					q.Reason = "METERING_MAPPING_NOT_ADMITTED"
					return q, nil
				}
				q.TextProfiles[def.Scope.Capability] = p
				components = append(components, governed.ComponentExecutionBinding(p))
				if q.Text == nil {
					q.Text = &p
				}
				continue
			}
			// Each mapping has explicit fields and applicability. Reference
			// totals cannot qualify an unopened image or vision consumer.
			mappingReady := p.AdapterKind == string(governed.AdapterOpenAICompatible) && price.UsageVersion == "openai-text-v1"
			if paidOpenAI {
				p.OfficialTariff = price
				p.CostPricingVersion = price.PriceVersion
				p.InputMicrosPerMillion, p.OutputMicrosPerMillion = price.Rates.InputText, price.Rates.OutputText
				mappingReady = p.PlatformOpenAIText() && governed.ValidRouteProfile(p, aicapability.Operation(def.Scope.Capability))
				def.Text.Profile = p
			}
			if paidPreset && price.Currency == "USD" {
				p.OfficialTariff = price
				p.CostPricingVersion = price.PriceVersion
				p.InputMicrosPerMillion, p.OutputMicrosPerMillion = price.Rates.InputText, price.Rates.OutputText
				if !p.PlatformPresetText() || !governed.ValidRouteProfile(p, aicapability.Operation(def.Scope.Capability)) {
					q.Reason = "PRICE_OR_FX_NOT_APPLICABLE"
					return q, nil
				}
				def.Text.Profile = p
			}
			if paidBailian || paidPreset && price.Currency == "CNY" {
				p.OfficialTariff = price
				fx, ok := bindBailianCost(&p, costFX, now)
				if !ok || !governed.ValidRouteProfile(p, aicapability.Operation(def.Scope.Capability)) {
					q.Reason = "PRICE_OR_FX_NOT_APPLICABLE"
					return q, nil
				}
				if def.Scope.Capability == string(aicapability.OperationAIWorkbenchChatPlan) {
					q.CommerceFXMicros, q.CommerceFXVersion = fx.CNYMicrosPerCurrencyUnit, fx.Version
				}
				def.Text.Profile = p
			}
			if price.IsReferenceEstimate() {
				mappingReady = governed.ReferenceMappingReady(p)
			}
			if !mappingReady || p.AdapterPolicyVersion == governed.DashScopeDeepSeekV41FlashNonThinkingPolicy && !price.IsReferenceEstimate() {
				q.Reason = "METERING_MAPPING_NOT_ADMITTED"
				return q, nil
			}
			p.OfficialTariff = price
			if resolved.fixedMiniPurposes {
				p.CostPricingVersion = price.PriceVersion
				if automatic != nil {
					p.InputMicrosPerMillion, p.OutputMicrosPerMillion = price.Rates.InputText, price.Rates.OutputText
				}
				if !governed.ValidRouteProfile(p, aicapability.Operation(def.Scope.Capability)) {
					q.Reason = "COST_BOUND_MISSING"
					return q, nil
				}
			}
			publicImagePlanning := def.Scope.Capability == string(aicapability.OperationProductImagePlanning) &&
				resolved.owner == credential.PlatformOwner && ref.ID == d.PlatformProductImagePlanningDefaultBinding
			if publicImagePlanning {
				if grsaiVision {
					if c.Platform == nil || c.Platform.GRSaiProductImageRiskPolicy == nil {
						q.Reason = "COST_BOUND_MISSING"
						return q, nil
					}
					risk, err := c.Platform.GRSaiProductImageRiskPolicy(ctx)
					if err != nil {
						q.Reason = "COST_BOUND_MISSING"
						return q, nil
					}
					p.InputMicrosPerMillion, p.OutputMicrosPerMillion = price.Rates.InputText, price.Rates.OutputText
					p.Currency, p.CostPricingVersion = "CNY", price.PriceVersion
					def.Text = &governed.RoutePolicy{Profile: p, TextCapacity: aicapability.GRSaiPublicProductImageCapacity(p, risk, priceUntil.Unix())}
					if !def.Text.TextCapacity.CurrentAt(now) || !def.Text.TextCapacity.MatchesGRSaiProductImage(p) {
						q.Reason = "COST_BOUND_MISSING"
						return q, nil
					}
				} else {
					in, out, err := price.NativeCNYTextRates()
					if err != nil {
						q.Reason = "COST_BOUND_MISSING"
						return q, nil
					}
					p.Currency, p.CostPricingVersion = "CNY", price.PriceVersion
					p.InputMicrosPerMillion, p.OutputMicrosPerMillion = in, out
				}
				var err error
				def.MaximumCostMicros, err = p.MaximumCost()
				if err != nil {
					q.Reason = "COST_BOUND_MISSING"
					return q, nil
				}
				def.MaximumMicropoints, err = price.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
				if err != nil {
					q.Reason = "POINT_BUDGET_MISSING"
					return q, nil
				}
			}
			if def.Scope.Capability == string(aicapability.OperationProductImageAnalysis) && p.OfficialSingleImageAnalysisShape() {
				in, out, err := price.NativeCNYTextRates()
				if err != nil {
					q.Reason = "COST_BOUND_MISSING"
					return q, nil
				}
				p.InputMicrosPerMillion = max(p.InputMicrosPerMillion, in)
				p.OutputMicrosPerMillion = max(p.OutputMicrosPerMillion, out)
				p.CostPricingVersion = price.PriceVersion
			}
			operation := aicapability.Operation(def.Scope.Capability)
			advisory := operation == aicapability.OperationProductResearchDecision || operation == aicapability.OperationProductSelectionDecision
			if def.MaximumMicropoints < 0 {
				q.Reason = "POINT_BUDGET_MISSING"
				return q, nil
			}
			if officialResponses {
				in, out, err := price.ReferenceCNYTextRates()
				if err != nil {
					q.Reason = "COST_BOUND_MISSING"
					return q, nil
				}
				p.Currency, p.CostPricingVersion = "CNY", price.PriceVersion
				p.InputMicrosPerMillion, p.OutputMicrosPerMillion = in, out
				if !governed.ValidRouteProfile(p, aicapability.Operation(def.Scope.Capability)) {
					q.Reason = "CONSUMER_NOT_QUALIFIED"
					return q, nil
				}
			}
			if bailianResponses {
				p.Currency, p.CostPricingVersion = "CNY", price.PriceVersion
				p.InputMicrosPerMillion, p.OutputMicrosPerMillion = price.Rates.InputText, price.Rates.OutputText
				if !governed.ValidRouteProfile(p, operation) {
					q.Reason = "COST_BOUND_MISSING"
					return q, nil
				}
			}
			if p.Validate() != nil {
				q.Reason = "CONSUMER_NOT_QUALIFIED"
				return q, nil
			}
			if category == d.ModelCategoryMultimodal && (!validVisionConsumer(def.Scope.Capability, p) || p.MaximumPromptTokens <= aicapability.SingleImagePromptEstimate(p)+1024) {
				q.Reason = "VISION_PROTOCOL_NOT_ADMITTED"
				return q, nil
			}
			costLimit := def.MaximumCostMicros
			if p.AdapterPolicyVersion == governed.OpenAIMiniTextAdapterPolicy && !resolved.fixedMiniPurposes && !p.CNYRatesCoverUSDTariff() {
				q.Reason = "COST_BOUND_MISSING"
				return q, nil
			}
			if operation == aicapability.OperationProductImagePlanning && resolved.owner != credential.PlatformOwner {
				q.Reason = "CONSUMER_NOT_QUALIFIED"
				return q, nil
			}
			if aicapability.MultiImageTextOperation(operation) &&
				!grsaiVision && !bailianVision && !p.CNYRatesCoverUSDTariff() {
				q.Reason = "COST_BOUND_MISSING"
				return q, nil
			}
			if def.Scope.Capability == string(aicapability.OperationOwnProductIntake) &&
				def.Channel == "openai-direct" && p.AdapterPolicyVersion == aicapability.SingleImageMiniAdapterPolicy {
				costLimit = min(costLimit, 300_000)
				if !miniIntakeRatesCoverTariff(p) {
					q.Reason = "COST_BOUND_MISSING"
					return q, nil
				}
				if def.MaximumMicropoints > aicapability.ProductVisionMaxMicropoints {
					q.Reason = "POINT_BUDGET_EXCEEDED"
					return q, nil
				}
			}
			dynamicPurpose := paidOpenAI || paidPreset || operation == aicapability.OperationAIWorkbenchChatImages && p.SupportsChatImageAllocation() ||
				operation == aicapability.OperationProductImagePlanning && (p.SupportsProductImagePlanningAllocation() || grsaiVision) ||
				operation == aicapability.OperationProductImageAnalysis && p.SupportsImageAnalysisAllocation() ||
				(operation == aicapability.OperationAIWorkbenchStoreRoute || operation == aicapability.OperationAIWorkbenchSkillAuthoring) &&
					resolved.owner == credential.PlatformOwner && p.SupportsMiniTextAllocation() ||
				(operation == aicapability.OperationAIWorkbenchChatIntent || operation == aicapability.OperationAIWorkbenchSkillAuthoring) &&
					resolved.owner == credential.PlatformOwner && p.RequiresWorkbenchSkillBudget() &&
					def.Text.TextCapacity.UsesEstimate() && def.Text.TextCapacity.MatchesProfile(p) ||
				p.SupportsWorkbenchProjectPlanEstimate(operation) && resolved.owner == credential.PlatformOwner &&
					def.Text.TextCapacity.UsesEstimate() && def.Text.TextCapacity.CurrentAt(now) && def.Text.TextCapacity.MatchesProfile(p)
			maximum, err := p.MaximumCost()
			if err != nil || costLimit <= 0 || !dynamicPurpose && maximum > costLimit {
				q.Reason = "COST_BOUND_MISSING"
				return q, nil
			}
			// A fixed quote prices the whole approved token envelope. Dynamic
			// consumers still size the actual request inside both ceilings.
			// Never replace the configured scope (used for stronger planning
			// proofs and execution identity) with a calculated point amount.
			limit := def.MaximumMicropoints
			direct := !enterpriseText && !resolved.fixedMiniPurposes
			if advisory || direct && !dynamicPurpose && limit == 0 {
				if limit == 0 && !directReferenceFits(p, costLimit) {
					q.Reason = "COST_BOUND_MISSING"
					return q, nil
				}
				points, reason := fixedTextReservation(p, aicapability.TextPurposeSpendLimits{
					MaximumCostMicros: costLimit, MaximumMicropoints: limit,
				})
				if reason != "" {
					q.Reason = reason
					return q, nil
				}
				limit = points
			} else if limit > 0 || direct && dynamicPurpose {
				points, err := price.ReserveTextMicropoints(p.MaximumPromptTokens, p.MaximumCompletionTokens)
				if err != nil || points <= 0 || !dynamicPurpose && points > limit {
					q.Reason = "POINT_BUDGET_EXCEEDED"
					return q, nil
				}
				if limit == 0 {
					limit = dynamicPointCeiling(p, costLimit, points)
					if limit <= 0 {
						q.Reason = "COST_BOUND_MISSING"
						return q, nil
					}
				}
			}
			// Carry limits only to consumers that already use them. Fixed native
			// content and store choices require an empty budget on their signed
			// route. Their full quote has already been checked above.
			if advisory || paidBailian || dynamicPurpose || resolved.fixedMiniPurposes && operation == aicapability.OperationAIWorkbenchChatPlan ||
				bailianResponses && operation == aicapability.OperationProductContentDecision && def.Text.TextCapacity.UsesEstimate() {
				if q.TextPurposeSpendLimits == nil {
					q.TextPurposeSpendLimits = make(map[string]aicapability.TextPurposeSpendLimits)
				}
				q.TextPurposeSpendLimits[def.Scope.Capability] = aicapability.TextPurposeSpendLimits{
					MaximumCostMicros: costLimit, MaximumMicropoints: limit,
				}
			}
			q.TextProfiles[def.Scope.Capability] = p
			if capacity := def.Text.TextCapacity; capacity != (aicapability.TextCapacityEvidence{}) &&
				(officialResponses || bailianResponses || grsaiVision) {
				if q.TextCapacities == nil {
					q.TextCapacities = make(map[string]aicapability.TextCapacityEvidence)
				}
				q.TextCapacities[def.Scope.Capability] = capacity
			}
			components = append(components, governed.ComponentExecutionBinding(p))
			if def.ProductPlanningReady {
				q.ProductPlanningReady = true
				q.StrictProductPlanningBounds = qualifyStrictProductPlanning(def, p)
				components = append(components, aicapability.ProductPlanningSchemaVersion)
			}
			if def.ProjectSellingPointsPublished {
				q.ProjectSellingPointsPublished = true
				components = append(components, aicapability.ProjectSellingPointsContractVersion)
			}
			if def.ProjectSellingPointsReady {
				q.ProjectSellingPointsReady = true
				q.ProjectSellingPointsProofVersion = def.ProjectSellingPointsProofVersion
			}
			if q.Text == nil {
				q.Text = &p
			}
		}
	}
	if category == d.ModelCategoryText {
		for _, scope := range scopes {
			if scope.Capability != d.ImageCapability && !aicapability.VisionTextOperation(aicapability.Operation(scope.Capability)) {
				if _, ok := q.TextProfiles[scope.Capability]; !ok {
					q.Reason = "OPEN_CONSUMER_MISSING"
					return q, nil
				}
			}
		}
	}
	raw, _ := json.Marshal(struct {
		Definitions []Definition
		Price       aicapability.OfficialModelTariff
		Components  []string
		Owner       string `json:"Owner,omitempty"`
		Publication string `json:"Publication,omitempty"`
	}{defs, price, components, resolved.owner, resolved.publication})
	sum := sha256.Sum256(raw)
	q.ProfileVersion = hex.EncodeToString(sum[:])
	if chat, ok := q.TextProfiles[string(aicapability.OperationAIWorkbenchChatPlan)]; ok && chat.OutputSchemaVersion == "ai-workbench-plan-decision-v1" {
		q.PlainChatReady = resolved.fixedMiniPurposes && chat.PlatformMiniUSD() || enterpriseText && chat.UnifiedEnterpriseText() || chat.OwnedPlainMini()
	}
	q.Ready, q.Reason = true, ""
	return q, nil
}

// Mini's CNY quote must cover the same uncached input and output that the
// resource owner reserves from the current USD tariff and its frozen FX.
func miniIntakeRatesCoverTariff(p aicapability.ModelProfile) bool {
	return p.CNYRatesCoverUSDTariff()
}

func validVisionConsumer(capability string, p aicapability.ModelProfile) bool {
	if capability == string(aicapability.OperationProductImagePlanning) {
		return p.SupportsProductImagePlanningAllocation() || p.GRSaiPublicProductImageProfile()
	}
	if capability == string(aicapability.OperationAIWorkbenchChatImages) {
		return aicapability.ChatImageProfile(p) && p.PromptVersion == aicapability.ChatImagePromptVersion &&
			p.OutputSchemaVersion == aicapability.ChatImageAnswerVersion
	}
	if capability == string(aicapability.OperationOwnProductIntake) {
		return agentconfig.OwnIntakeProfile(p)
	}
	return capability == string(aicapability.OperationProductImageAnalysis) && aicapability.SingleImageProfile(p) && p.PromptVersion == agentconfig.ImageAnalysisPromptVersion && p.OutputSchemaVersion == agentconfig.ImageAnalysisResultVersion
}

func sharedDefinitionCategory(def Definition) d.ModelCategory {
	if def.Image != nil {
		return d.ModelCategoryImage
	}
	if aicapability.VisionTextOperation(aicapability.Operation(def.Scope.Capability)) {
		return d.ModelCategoryMultimodal
	}
	return d.ModelCategoryText
}
func (c *SharedCatalog) Options(ctx context.Context, org string) ([]d.ModelOption, error) {
	return c.options(ctx, org, "")
}
func (c *SharedCatalog) TextOptions(ctx context.Context, org string) ([]d.ModelOption, error) {
	return c.options(ctx, org, d.ModelCategoryText)
}
func (c *SharedCatalog) options(ctx context.Context, org string, only d.ModelCategory) ([]d.ModelOption, error) {
	refs := map[d.ModelCategory]map[d.ModelBindingReference]bool{}
	for _, cat := range []d.ModelCategory{d.ModelCategoryText, d.ModelCategoryImage, d.ModelCategoryMultimodal} {
		refs[cat] = map[d.ModelBindingReference]bool{}
	}
	refs[d.ModelCategoryText][d.ModelBindingReference{ID: "openai-mini", Version: "approved-default-v1"}] = true
	refs[d.ModelCategoryMultimodal][d.ModelBindingReference{ID: "openai-mini", Version: "approved-default-v1"}] = true
	refs[d.ModelCategoryImage][d.ModelBindingReference{ID: "openai-flare", Version: "approved-default-v1"}] = true
	for _, scope := range c.Catalog.sharedScopes(org) {
		if scope.Capability == string(aicapability.OperationProductImagePlanning) {
			continue
		}
		for id, def := range c.Catalog.definitions[scope] {
			if !d.ValidFact(def.ReferenceVersion, 128) {
				continue
			}
			cat := sharedDefinitionCategory(def)
			for old := range refs[cat] {
				if old.ID == id {
					delete(refs[cat], old)
				}
			}
			refs[cat][d.ModelBindingReference{ID: id, Version: def.ReferenceVersion}] = true
		}
	}
	if c.Managed != nil {
		bindings, err := c.Managed.Bindings.ManagedBindings(ctx, org)
		if err != nil {
			return nil, err
		}
		for _, binding := range bindings {
			refs[d.ModelCategoryText][binding.Reference()] = true
		}
	}
	if c.Platform != nil {
		// These references can be used only for explicit text purposes.
		if only == d.ModelCategoryText {
			if err := c.Platform.addOwnedReferences(ctx, org, refs[d.ModelCategoryText]); err != nil {
				return nil, err
			}
		}
		published, err := c.Platform.references(ctx, org)
		if err != nil {
			return nil, err
		}
		for _, ref := range published {
			refs[d.ModelCategoryText][ref] = true
		}
	}
	out := []d.ModelOption{}
	for category, values := range refs {
		if only != "" && only != category {
			continue
		}
		for ref := range values {
			q, err := c.QualifyModel(ctx, org, category, ref)
			if err != nil {
				return nil, err
			}
			if q.Reason == "PLATFORM_ACCESS_WITHDRAWN" {
				continue
			}
			option := d.ModelOption{Source: q.Source, Category: category, Reference: ref, Channel: q.Channel, Model: q.Model, Ready: q.Ready, Reason: q.Reason, ChannelName: q.ChannelName}
			if q.Price.Validate() == nil {
				p := q.Price
				option.Price = &p
			}
			out = append(out, option)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Category != b.Category {
			return a.Category < b.Category
		}
		if a.Reference.ID != b.Reference.ID {
			return a.Reference.ID < b.Reference.ID
		}
		return a.Reference.Version < b.Reference.Version
	})
	return out, nil
}

// qualifyStrictProductPlanning admits only the separately proven range whose
// maximum remains inside the original purpose's cost and point budgets.
func qualifyStrictProductPlanning(def Definition, profile aicapability.ModelProfile) aicapability.PlanningTokenBounds {
	bounds := def.Text.StrictProductPlanningBounds
	capacity := def.Text.TextCapacity
	if def.Scope.Capability != string(aicapability.OperationAIWorkbenchChatPlan) ||
		profile.AdapterPolicyVersion != governed.BailianShortBusinessPolicy ||
		bounds.InputTokens <= profile.MaximumPromptTokens && bounds.OutputTokens <= profile.MaximumCompletionTokens ||
		bounds.InputTokens > capacity.InputTokens || bounds.OutputTokens > capacity.OutputTokens ||
		capacity.UsesEstimate() || !capacity.CurrentAt(time.Now()) || !capacity.MatchesProfile(profile) {
		return aicapability.PlanningTokenBounds{}
	}
	profile.MaximumPromptTokens, profile.MaximumCompletionTokens = bounds.InputTokens, bounds.OutputTokens
	if !governed.ValidRouteProfile(profile, aicapability.OperationAIWorkbenchChatPlan) {
		return aicapability.PlanningTokenBounds{}
	}
	_, reason := fixedTextReservation(profile, aicapability.TextPurposeSpendLimits{
		MaximumCostMicros: def.MaximumCostMicros, MaximumMicropoints: def.MaximumMicropoints,
	})
	if reason != "" {
		return aicapability.PlanningTokenBounds{}
	}
	return bounds
}

type planningSourceKey struct{}

// WithWorkbenchPlanningSource binds a single server-selected consumer to
// the planning read. It is ignored by other operations and ordinary replies.
func WithWorkbenchPlanningSource(ctx context.Context, source string) context.Context {
	return context.WithValue(ctx, planningSourceKey{}, source)
}

// SharedTextReader preserves each opened Agent's existing prompt/schema and
// smaller budget. All operations obtain their chosen model from one current.
type SharedTextReader struct{ Service d.SharedCategoryReader }

func (r SharedTextReader) ReadPolicy(ctx context.Context, key governed.RouteKey) (governed.RoutePolicy, error) {
	if r.Service == nil {
		return governed.RoutePolicy{}, d.ErrUnavailable
	}
	if key.ChatPlainReply && key.Operation == aicapability.OperationAIWorkbenchChatPlan && key.ModelPurpose == "" {
		if shared, ok := r.Service.(*d.SharedModelService); ok && shared.RegisteredChat != nil {
			profile, err := shared.RegisteredChat.Resolve(ctx, key.OrganizationID)
			if err == nil {
				return governed.RoutePolicy{Profile: profile, AdmittedCredentialVersion: profile.CredentialVersion, AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest}, nil
			}
			if !errors.Is(err, d.ErrNotFound) {
				return governed.RoutePolicy{}, err
			}
		}
	}
	category := d.ModelCategoryText
	if aicapability.VisionTextOperation(key.Operation) {
		category = d.ModelCategoryMultimodal
	}
	var q d.ModelQualification
	var digest string
	var err error
	source, scoped := ctx.Value(planningSourceKey{}).(string)
	planning := scoped && key.Operation == aicapability.OperationAIWorkbenchChatPlan && !key.ChatPlainReply
	if planning {
		service, ok := r.Service.(interface {
			ReadWorkbenchPlanning(context.Context, string, string) (d.ModelQualification, string, error)
		})
		if !ok || key.ModelPurpose != "" || source == "" {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		q, digest, err = service.ReadWorkbenchPlanning(ctx, key.OrganizationID, source)
	} else if key.Operation == aicapability.OperationCommerceGoalDecision {
		service, ok := r.Service.(interface {
			CommerceDecisionRoute(context.Context, string) (d.ModelQualification, string, error)
		})
		if !ok || key.ModelPurpose != "" || key.ChatPlainReply {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		q, digest, err = service.CommerceDecisionRoute(ctx, key.OrganizationID)
	} else if key.Operation == aicapability.OperationProductImagePlanning {
		service, ok := r.Service.(interface {
			ReadProductImagePlanning(context.Context, string) (d.ModelQualification, string, error)
		})
		if !ok {
			return governed.RoutePolicy{}, d.ErrNeedsConfiguration
		}
		q, digest, err = service.ReadProductImagePlanning(ctx, key.OrganizationID)
	} else if service, ok := r.Service.(interface {
		ReadModelPurpose(context.Context, string, aicapability.Operation, string) (d.ModelQualification, string, error)
	}); ok {
		q, digest, err = service.ReadModelPurpose(ctx, key.OrganizationID, key.Operation, key.ModelPurpose)
	} else if service, ok := r.Service.(interface {
		ReadProjectPlan(context.Context, string) (d.ModelQualification, string, error)
	}); ok && key.Operation == aicapability.OperationAIWorkbenchProjectPlan {
		q, digest, err = service.ReadProjectPlan(ctx, key.OrganizationID)
	} else {
		q, digest, err = r.Service.ReadCategory(ctx, key.OrganizationID, category)
	}
	if errors.Is(err, d.ErrNotFound) || errors.Is(err, d.ErrNeedsConfiguration) {
		return governed.RoutePolicy{}, nil
	}
	if err != nil {
		return governed.RoutePolicy{}, err
	}
	if q.CommerceConfiguration != nil {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	if key.ChatPlainReply && q.CredentialOwner == credential.PlatformOwner && !q.PlainChatReady {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	p, ok := q.TextProfiles[string(key.Operation)]
	if !ok {
		return governed.RoutePolicy{}, d.ErrNeedsConfiguration
	}
	p.RoutingPolicyVersion = digest
	var strictBounds aicapability.PlanningTokenBounds
	if key.Operation == aicapability.OperationAIWorkbenchChatPlan {
		strictBounds = q.StrictProductPlanningBounds
	}
	var bailianOrganization string
	if p.SharedChatVision() || p.SharedProductVision() || p.PlatformEnterpriseText() && q.CredentialOwner == credential.PlatformOwner || p.OwnedEnterpriseText() && q.CredentialOwner == "" {
		bailianOrganization = key.OrganizationID
	}
	return governed.RoutePolicy{PlatformTextOrganization: bailianOrganization, TextPurposeSpendLimits: q.TextPurposeSpendLimits[string(key.Operation)], StrictProductPlanningBounds: strictBounds, CredentialOwner: q.CredentialOwner, Profile: p, TextCapacity: q.TextCapacities[string(key.Operation)],
		ChatTextSkillReady:               planning && source == string(aicapability.OperationCommerceGoalDecision),
		ProductPlanningReady:             q.ProductPlanningReady && key.Operation == aicapability.OperationAIWorkbenchChatPlan,
		ProjectSellingPointsPublished:    q.ProjectSellingPointsPublished,
		ProjectSellingPointsReady:        q.ProjectSellingPointsReady,
		ProjectSellingPointsProofVersion: q.ProjectSellingPointsProofVersion,
		AdmittedCredentialVersion:        p.CredentialVersion, AdmittedEndpointIdentityDigest: p.EndpointIdentityDigest}, nil
}
