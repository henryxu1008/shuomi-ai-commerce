package imageagentworker

import (
	"context"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	openai "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/openai"
)

func platformProductImagePurpose(input imageagent.SlotExecutionInput, selection *imageagent.ImageRouteSelection) bool {
	if selection == nil || !d.IsPlatformProductImageBinding(selection.BindingID) {
		return true
	}
	return input.Artwork == nil && input.ImageSet != nil && input.ImageSet.Source.OwnProduct &&
		input.ImageSet.Source.ContextKind.AllowsOwnedGeneration(input.ImageSet.Autonomous != nil) &&
		input.ImageSet.Target.Platform == "product" && input.TargetPlatform == "product"
}

func (f generationProviderFactory) resolvePlatformProductImage(ctx context.Context, selected imageagent.ImageRouteSelection, send bool) (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
	invalid := func() (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
		return nil, imageagent.GenerationProviderMetadata{}, imageagent.ErrImageRouteChanged
	}
	reader, ok := f.current.(d.ProductImageDefaultReader)
	identity, verified := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !f.price.PlatformDefaultProductImage || !ok || !verified || identity.TenantID == "" || identity.EffectiveOrganizationID != identity.TenantID {
		return invalid()
	}
	q, digest, err := reader.ReadProductImageDefault(ctx, identity.TenantID)
	if err != nil || !q.Ready || q.Image == nil || q.OrganizationID != identity.TenantID || q.CredentialOwner != credential.PlatformOwner ||
		q.Category != d.ModelCategoryImage || q.Reference.ID != selected.BindingID || digest == "" || selected.RevisionID != digest {
		return invalid()
	}
	p := q.Image
	if !credential.IsRegisteredConnection(p.ConnectionID) || p.EndpointDigest != governed.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL) ||
		p.Provider != "openai" || p.Protocol != aicapability.FlareImageProtocol || p.Model != aicapability.FlareImageModel ||
		p.Points <= 0 || p.Points > f.price.MaximumMicropoints || p.DeadlineSeconds < 1 || p.DeadlineSeconds > 300 ||
		!q.Price.IsReferenceImageEstimate() || p.Billing.OfficialTariff != q.Price {
		return invalid()
	}
	metadata := imageagent.GenerationProviderMetadata{
		Provider: p.Provider, Model: p.Model, Protocol: p.Protocol, RouteReference: d.PlatformProductImageRouteReference(p.ConnectionID),
		CredentialReference: p.CredentialReference, ConfigurationVersion: digest, PromptVersion: openai.SourceImagePromptVersion,
		PriceVersion: p.PriceVersion, Points: p.Points, Billing: p.Billing,
	}
	if !metadata.ImageQuote().Valid() {
		return invalid()
	}
	if f.platformStop == nil {
		return invalid()
	}
	stopped, err := f.platformStop.PlatformProductImageDispatchStopped(ctx, imageagent.GenerationIntent{
		Provider: p.Provider, Model: p.Model, Protocol: p.Protocol, RouteReference: metadata.RouteReference, Billing: p.Billing,
	})
	if err != nil {
		return invalid()
	}
	if stopped {
		return nil, imageagent.GenerationProviderMetadata{}, imageagent.ErrReferenceImageBindingStopped
	}
	cfg := &openai.ClientConfig{APIStyle: "openai", Model: p.Model, Timeout: time.Duration(p.DeadlineSeconds) * time.Second}
	if !send {
		return cfg, metadata, nil
	}
	resolver, ok := f.credentials.(organizationCredentialAdmission)
	if !ok {
		return invalid()
	}
	secret, err := resolver.resolvePlatformProductImage(ctx, p.ConnectionID, p.CredentialReference)
	if err != nil || secret.APIKey == "" || secret.Metadata.OrganizationID != credential.PlatformOwner || !secret.Metadata.Enabled ||
		secret.Metadata.ConnectionID != p.ConnectionID || secret.Metadata.Reference != p.CredentialReference ||
		secret.Metadata.BaseURL != credential.OfficialOpenAIBaseURL || secret.Metadata.EndpointDigest != p.EndpointDigest {
		return invalid()
	}
	cfg.APIKey, cfg.BaseURL = secret.APIKey, secret.Metadata.BaseURL
	return cfg, metadata, nil
}
