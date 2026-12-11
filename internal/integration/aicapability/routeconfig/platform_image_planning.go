package routeconfiguration

import (
	"context"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
)

func (s *PlatformChannels) CurrentProductImagePlanningDefault(ctx context.Context) (d.Revision, error) {
	return s.currentProductImage(ctx, d.PlatformProductImagePlanningDefaultScope())
}

func (s *PlatformChannels) PublishProductImagePlanningDefault(ctx context.Context, actor, key string, input PlatformProductImagePublishInput) (d.Revision, error) {
	return s.publishProductImage(ctx, actor, key, input, d.PlatformProductImagePlanningDefaultScope())
}

func (s *PlatformChannels) ProductImagePlanningDefaultReceipt(ctx context.Context, actor, key string) (d.Revision, error) {
	return s.productImageReceipt(ctx, actor, key, d.PlatformProductImagePlanningDefaultScope())
}

// QualifyProductImagePlanning reads a platform publication for the consuming
// organization. The image task owner checks live membership and product access.
func (c *SharedCatalog) QualifyProductImagePlanning(ctx context.Context, org string) (d.ModelQualification, error) {
	if c == nil || c.Platform == nil || !d.ValidFact(org, 128) || org == credential.PlatformOwner {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	r, err := c.Platform.CurrentProductImagePlanningDefault(ctx)
	if err != nil {
		return d.ModelQualification{}, err
	}
	selection := r.Payload.PlatformProductImagePlanningDefault
	if !selection.Enabled {
		return d.ModelQualification{}, d.ErrNotFound
	}
	return c.Platform.qualifyProductImagePlanningDefault(ctx, org, r.ID, *selection)
}

func (s *PlatformChannels) qualifyProductImagePlanningDefault(ctx context.Context, org, revision string, selection d.PlatformProductImageDefault) (d.ModelQualification, error) {
	if s.Catalog == nil || s.Catalog.Catalog == nil || s.Catalog.Managed == nil ||
		s.Catalog.Managed.Registrations == nil || s.Catalog.Credentials == nil ||
		selection.DeadlineSeconds > int64((2*time.Minute)/time.Second) {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	reg, err := s.Catalog.Managed.Registrations.Registration(ctx, credential.PlatformOwner, selection.ConnectionID)
	if err != nil {
		return d.ModelQualification{}, err
	}
	if (reg.Template != credential.OfficialMiniTemplate && reg.Template != credential.GRSaiResponsesTemplate && reg.Template != credential.BailianResponsesTemplate) || reg.OrganizationID != credential.PlatformOwner || reg.ConnectionID != selection.ConnectionID {
		return d.ModelQualification{}, d.ErrNeedsConfiguration
	}
	scope := d.Scope{OrganizationID: org, Capability: string(aicapability.OperationProductImagePlanning)}
	ref := d.ModelBindingReference{ID: d.PlatformProductImagePlanningDefaultBinding, Version: revision}
	profile := aicapability.ModelProfile{
		ClientName: ref.ID, ConnectionID: selection.ConnectionID, ProviderID: "openai",
		ModelID: aicapability.SingleImageMiniModel, AdapterKind: string(governed.AdapterOpenAICompatible),
		EndpointIdentityDigest: governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL),
		RoutingPolicyVersion:   revision, AdapterPolicyVersion: aicapability.ChatImageAdapterPolicy,
		PromptVersion: aicapability.ProductImagePlanningPromptVersion, OutputSchemaVersion: aicapability.ProductImagePlanningSchemaVersion,
		UsageMappingVersion: "openai-text-v1", BillingMode: aicapability.ModelPlatformPoints,
		MaximumPromptTokens: 45_000, MaximumCompletionTokens: 6_000, MaximumInputBytes: aicapability.MaximumChatImageWire,
		MaximumOutputBytes: 32 << 10, DeadlineBound: time.Duration(selection.DeadlineSeconds) * time.Second,
	}
	definition := Definition{
		Scope: scope, CredentialOwner: credential.PlatformOwner, ConnectionID: selection.ConnectionID, ConnectionProvider: "openai",
		Manufacturer: "openai", Region: "global", ServiceType: "standard-sync", Channel: credential.OfficialOpenAIChannel,
		PriceID: selection.PriceID, ReferenceVersion: revision, Text: &governed.RoutePolicy{Profile: profile, AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest},
		BoundEvidenceVersion: aicapability.ProductImagePlanningAllocationV1,
	}
	if reg.Template == credential.GRSaiResponsesTemplate {
		profile.ProviderID, profile.ModelID, profile.AdapterKind = "grsai", aicapability.GRSaiProductVisionModel, aicapability.GRSaiProductVisionAdapter
		profile.EndpointIdentityDigest = governed.EndpointIdentityDigest(aicapability.GRSaiProductVisionEndpoint)
		profile.AdapterPolicyVersion, profile.PromptVersion, profile.OutputSchemaVersion = aicapability.GRSaiPublicProductImageAdapterPolicy,
			aicapability.GRSaiPublicProductImagePromptVersion, aicapability.ProductImageEvidenceSchemaVersion
		profile.UsageMappingVersion = aicapability.ReferenceTextTotalsV1
		profile.MaximumPromptTokens, profile.MaximumCompletionTokens = aicapability.GRSaiPublicProductImageInputTokens, aicapability.GRSaiPublicProductImageOutputTokens
		definition.ConnectionProvider, definition.Manufacturer, definition.Channel = "grsai", "grsai", aicapability.GRSaiPublicProductImagePriceChannel
		definition.BoundEvidenceVersion = aicapability.GRSaiPublicProductImageAllocationV1
		definition.Text = &governed.RoutePolicy{Profile: profile, AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest}
	}
	if reg.Template == credential.BailianResponsesTemplate {
		managed := s.Catalog.Managed
		if managed.Metadata == nil {
			return d.ModelQualification{}, d.ErrNeedsConfiguration
		}
		meta, err := managed.Metadata.Metadata(ctx, credential.PlatformOwner, selection.ConnectionID)
		if err != nil || meta.OrganizationID != credential.PlatformOwner || meta.ConnectionID != selection.ConnectionID ||
			meta.Provider != credential.BailianResponsesProvider || meta.Channel != credential.BailianResponsesChannel ||
			meta.Region != credential.BailianResponsesRegion || !meta.Enabled || !meta.KeyPresent || meta.Reference == "" ||
			credential.BailianResponsesBaseURL(meta.BaseURL) != meta.BaseURL || meta.BaseURL == "" {
			return d.ModelQualification{}, d.ErrNeedsConfiguration
		}
		profile.ProviderID, profile.ModelID = credential.BailianResponsesProvider, aicapability.BailianProductVisionModel
		profile.EndpointIdentityDigest = governed.EndpointIdentityDigest(meta.BaseURL)
		profile.AdapterPolicyVersion, profile.PromptVersion, profile.OutputSchemaVersion = aicapability.BailianProductVisionPolicy,
			aicapability.GRSaiPublicProductImagePromptVersion, aicapability.ProductImageEvidenceSchemaVersion
		profile.MaximumPromptTokens, profile.MaximumCompletionTokens = aicapability.BailianProductVisionInputTokens, aicapability.BailianProductVisionOutputTokens
		definition.ConnectionProvider, definition.Manufacturer = credential.BailianResponsesProvider, "qwen"
		definition.Region, definition.Channel = credential.BailianResponsesRegion, aicapability.BailianProductVisionChannel
		definition.Text = &governed.RoutePolicy{Profile: profile, AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest, AdmittedCredentialVersion: meta.Reference}
	}
	q, err := s.Catalog.qualifyDefinitions(ctx, org, d.ModelCategoryMultimodal, ref, modelDefinitions{
		owner: credential.PlatformOwner, publication: revision, label: reg.Name,
		billingMode: aicapability.ModelPlatformPoints, values: []Definition{definition}, optionalScope: scope,
	})
	if err != nil {
		return q, err
	}
	if !q.Ready || q.Text == nil {
		return q, d.ErrNeedsConfiguration
	}
	return q, nil
}
