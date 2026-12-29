package einomodel

import (
	"context"
	"strings"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
)

// Qualification checks the owning tenant and the model's verification proof.
// Before decryption recheck the entire registration against the frozen profile.
// A catalog URL is never itself a destination for a generation request.
func (r *OrganizationRouteResolver) ownedTextRoute(ctx context.Context, org string, p ai.ModelProfile, metadataOnly bool) (QualifiedRoute, RouteReadiness, error) {
	vision := p.BillingMode == ai.ModelUsageOnly && (p.SharedChatVision() || p.SharedProductVision())
	if r.plainReplyMetadata == nil || r.current == nil || !p.OwnedEnterpriseText() && !vision {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	m, err := r.plainReplyMetadata.Metadata(ctx, org, p.ConnectionID)
	if err != nil || m.OrganizationID != org || m.ConnectionID != p.ConnectionID || m.Provider != p.ProviderID ||
		!m.OwnedTextAccount() || m.Reference != p.CredentialVersion || m.EndpointDigest != p.EndpointIdentityDigest ||
		p.BoundedCommerceAction() && m.Channel != p.OwnedCommerceAction.Capacity.Channel {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	route := QualifiedRoute{Profile: p, Endpoint: m.BaseURL}
	if p.AdapterPolicyVersion == ai.PlatformBailianTextPolicy || vision && p.ProviderID == "bailian" {
		route.Endpoint = credential.EnterpriseBailianInferenceBase(m.BaseURL)
	}
	if route.Endpoint == "" || !route.hasBoundEndpoint() {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	if metadataOnly {
		return route, RouteAvailable, nil
	}
	reader, ok := r.credentials.(interface {
		ResolveOwnedText(context.Context, credential.Metadata) (credential.Secret, error)
	})
	if !ok {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	secret, err := reader.ResolveOwnedText(ctx, m)
	if err != nil || secret.Metadata != m || strings.TrimSpace(secret.APIKey) == "" {
		return QualifiedRoute{}, RouteUnavailable, ErrNotDispatched
	}
	route.APIKey = secret.APIKey
	return route, RouteAvailable, nil
}

func (r QualifiedRoute) hasBoundEndpoint() bool {
	if r.Profile.BoundedCommerceAction() {
		return endpointDigest(r.Endpoint) == r.Profile.OwnedCommerceAction.Capacity.InferenceDigest
	}
	digest := r.Profile.EndpointIdentityDigest
	if r.Profile.AdapterPolicyVersion == ai.PlatformBailianTextPolicy && r.Profile.OwnedEnterpriseText() ||
		r.Profile.ProviderID == "bailian" && r.Profile.BillingMode == ai.ModelUsageOnly && (r.Profile.SharedChatVision() || r.Profile.SharedProductVision()) {
		digest = r.Profile.OwnedInferenceDigest
	}
	return endpointDigest(r.Endpoint) == digest
}
