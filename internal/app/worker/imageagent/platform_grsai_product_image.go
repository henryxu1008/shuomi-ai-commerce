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

func (f generationProviderFactory) resolvePlatformGRSaiProductImage(ctx context.Context, selected imageagent.ImageRouteSelection, send bool) (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
	invalid := func() (*openai.ClientConfig, imageagent.GenerationProviderMetadata, error) {
		return nil, imageagent.GenerationProviderMetadata{}, imageagent.ErrImageRouteChanged
	}
	reader, ok := f.current.(d.PlatformGRSaiProductImageReader)
	identity, verified := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !f.price.PlatformDefaultProductImage || !ok || !verified || identity.TenantID == "" || identity.TenantID != identity.EffectiveOrganizationID {
		return invalid()
	}
	q, digest, err := reader.ReadPlatformGRSaiProductImage(ctx, identity.TenantID)
	if err != nil || !q.Ready || q.Image == nil || q.OrganizationID != identity.TenantID ||
		q.CredentialOwner != credential.PlatformOwner || q.Category != d.ModelCategoryImage ||
		selected.BindingID != d.PlatformGRSaiProductImageBinding || q.Reference.ID != selected.BindingID ||
		digest == "" || selected.RevisionID != digest {
		return invalid()
	}
	p := q.Image
	const endpoint = aicapability.GRSaiProductImageChinaBaseURL
	if !credential.IsRegisteredConnection(p.ConnectionID) || p.EndpointDigest != governed.EndpointIdentityDigest(endpoint) ||
		p.Points <= 0 || p.Points > f.price.MaximumMicropoints || p.DeadlineSeconds < 1 || p.DeadlineSeconds > 300 ||
		p.Billing.OfficialTariff != q.Price || p.ConfigurationVersion != digest {
		return invalid()
	}
	metadata := imageagent.GenerationProviderMetadata{
		Provider: p.Provider, Protocol: p.Protocol, Model: p.Model, RouteReference: d.PlatformGRSaiProductImageRouteReference(p.ConnectionID),
		CredentialReference: p.CredentialReference, ConfigurationVersion: digest, PromptVersion: imageagent.ImageSetSchema,
		Points: p.Points, PriceVersion: p.PriceVersion, Billing: p.Billing,
		ConnectionID: p.ConnectionID, BillingMode: aicapability.ModelPlatformPoints,
		ConfiguredMaximumReferences: aicapability.GRSaiProductImageReferenceLimit(p.Model),
	}
	if !metadata.ImageQuote().Valid() {
		return invalid()
	}
	cfg := &openai.ClientConfig{Model: p.Model, BaseURL: endpoint, Timeout: time.Duration(p.DeadlineSeconds) * time.Second}
	if send {
		cfg.APIKey, err = f.platformGRSaiProductImageKey(ctx, p.ConnectionID, p.CredentialReference)
		if err != nil {
			return invalid()
		}
	}
	return cfg, metadata, nil
}

func (f generationProviderFactory) platformGRSaiProductImageKey(ctx context.Context, connection, reference string) (string, error) {
	resolver, ok := f.credentials.(organizationCredentialAdmission)
	if !ok || !credential.IsRegisteredConnection(connection) {
		return "", imageagent.ErrImageRouteChanged
	}
	secret, err := resolver.resolvePlatformProductImage(ctx, connection, reference)
	m := secret.Metadata
	if err != nil || secret.APIKey == "" || !m.Enabled || m.OrganizationID != credential.PlatformOwner ||
		m.ConnectionID != connection || m.Reference != reference || m.Channel != aicapability.GRSaiPlatformImageChannel ||
		m.Provider != "grsai" || m.Region != "cn" || m.BaseURL != aicapability.GRSaiProductImageChinaBaseURL ||
		m.EndpointDigest != governed.EndpointIdentityDigest(aicapability.GRSaiProductImageChinaBaseURL) {
		return "", imageagent.ErrImageRouteChanged
	}
	return secret.APIKey, nil
}
