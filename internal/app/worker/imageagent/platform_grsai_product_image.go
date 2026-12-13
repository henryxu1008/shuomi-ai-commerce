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
	identity, verified := authidentity.AuthenticatedIdentityFromContext(ctx)
	if !f.price.PlatformDefaultProductImage || !verified || identity.TenantID == "" || identity.TenantID != identity.EffectiveOrganizationID {
		return invalid()
	}
	var read func(context.Context, string) (d.ModelQualification, string, error)
	switch selected.BindingID {
	case d.PlatformGRSaiAutoFillBinding:
		reader, ok := f.current.(d.PlatformGRSaiAutoFillReader)
		if !ok || send || !f.price.PlatformImageActualUsageDebit {
			return invalid()
		}
		read = reader.ReadPlatformGRSaiAutoFill
	case d.PlatformGRSaiProductImageBinding:
		reader, ok := f.current.(d.PlatformGRSaiProductImageReader)
		if !ok {
			return invalid()
		}
		read = reader.ReadPlatformGRSaiProductImage
	default:
		return invalid()
	}
	q, digest, err := read(ctx, identity.TenantID)
	if err != nil || !q.Ready || q.Image == nil || q.OrganizationID != identity.TenantID ||
		q.CredentialOwner != credential.PlatformOwner || q.Category != d.ModelCategoryImage ||
		q.Reference.ID != selected.BindingID ||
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

func (f generationProviderFactory) checkAutoFill(ctx context.Context, input imageagent.SlotExecutionInput, expected imageagent.GenerationProviderMetadata) error {
	if f.authorizeAutoFill == nil {
		return imageagent.ErrCommandBlocked
	}
	if err := f.authorizeAutoFill(ctx, input); err != nil {
		return err
	}
	_, current, err := f.resolve(ctx, selectedImageRoute(input))
	if err != nil {
		return err
	}
	if current != expected {
		return imageagent.ErrRevisionConflict
	}
	return nil
}

func (f generationProviderFactory) checkClaimedAutoFill(ctx context.Context, input imageagent.SlotExecutionInput, expected imageagent.GenerationProviderMetadata) error {
	if f.facts == nil {
		return imageagent.ErrCommandBlocked
	}
	id := imageagent.SlotExternalEffectIdentity{
		RunScope:     imageagent.RunScope{TenantID: input.TenantID, OwnerUserID: input.UserID, RunID: input.RunID},
		PlanRevision: input.PlanRevision, SlotID: input.Slot.ID, Attempt: input.Attempt,
	}
	fact, err := f.facts.ReadGenerationFact(ctx, id)
	if err != nil {
		return err
	}
	// The original generation claim already validated this input against the
	// recipe. Compare its digest without repeating recipe validation here.
	inputDigest := imageagent.ImageGenerationInputDigestFromFingerprint(imageagent.SlotExecutionFingerprint(input))
	if fact.State != imageagent.GenerationDispatchStarted || fact.ProviderTask.ID != "" ||
		fact.Intent.Identity != id || fact.Intent.MemberID != input.OrganizationIdentity.MemberID ||
		fact.Intent.InputProtocol != imageagent.ImageSetSchema || fact.Intent.InputDigest != inputDigest || !fact.Intent.UsesDirectSettlement() ||
		!expected.ImageQuote().MatchesGenerationIntent(fact.Intent) {
		return imageagent.ErrCommandBlocked
	}
	return f.checkAutoFill(ctx, input, expected)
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
