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
	if r.plainReplyMetadata == nil || r.current == nil || !p.OwnedEnterpriseText() {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	m, err := r.plainReplyMetadata.Metadata(ctx, org, p.ConnectionID)
	if err != nil || m.OrganizationID != org || m.ConnectionID != p.ConnectionID || m.Provider != p.ProviderID ||
		!m.OwnedTextAccount() || m.Reference != p.CredentialVersion || m.EndpointDigest != p.EndpointIdentityDigest {
		return QualifiedRoute{}, RouteNeedsConfiguration, ErrNotDispatched
	}
	route := QualifiedRoute{Profile: p, Endpoint: m.BaseURL}
	if p.AdapterPolicyVersion == ai.PlatformBailianTextPolicy {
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
	digest := r.Profile.EndpointIdentityDigest
	if r.Profile.AdapterPolicyVersion == ai.PlatformBailianTextPolicy && r.Profile.OwnedEnterpriseText() {
		digest = r.Profile.OwnedInferenceDigest
	}
	return endpointDigest(r.Endpoint) == digest
}
