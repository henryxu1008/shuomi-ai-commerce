package httpapi

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	g "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/stretchr/testify/require"
)

func TestOwnedTitleScope(t *testing.T) {
	c := productAgentCatalog{contentOnly: true, imageOrganization: "org", ownedResearchSelection: true}
	old, err := c.ReadCatalog(t.Context())
	require.NoError(t, err)
	c.ownedTitleOptimization = true
	entries, err := c.ReadCatalog(t.Context())
	require.NoError(t, err)
	require.Len(t, entries, len(old)+1)
	for _, e := range entries {
		if e.Definition.ID != agentconfig.TitleAgentID {
			require.Contains(t, old, e)
		}
	}
	cfg := ProductAgentDependencies{ContentOnly: true, AllowedOrganizationIDs: []string{"org"}}
	key := g.RouteKey{OrganizationID: "org", Operation: ai.OperationProductAgentDecision}
	r := workbenchPilotTextReader{product: &cfg, current: protectedTextLegacyPolicy{policy: g.RoutePolicy{Profile: ai.ModelProfile{BillingMode: ai.ModelUsageOnly}}}}
	_, err = r.ReadPolicy(t.Context(), key)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	cfg.OwnedTitleOptimization = true
	_, err = r.ReadPolicy(t.Context(), key)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	key.OrganizationID = "other"
	r.current = nil
	_, err = r.ReadPolicy(t.Context(), key)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
}

func TestSharedTitleUsesScopedEnterpriseWithoutStaticPolicy(t *testing.T) {
	profile := ai.ModelProfile{
		ClientName:   ai.ScopedCommandID("um-", "fixture", "org", "owner", "model"),
		ConnectionID: ai.ScopedCommandID("uc-", "fixture", "org", "owner", "account"),
		ProviderID:   "openai", ModelID: ai.SingleImageMiniModel, AdapterKind: "openai-compatible",
		BillingMode: ai.ModelUsageOnly, AdapterPolicyVersion: g.OpenAIMiniTextAdapterPolicy, UsageMappingVersion: "openai-text-v1",
		CredentialVersion: "current-credential", EndpointIdentityDigest: g.EndpointIdentityDigest(credential.OfficialOpenAIBaseURL),
		PromptVersion: "product-title-agent-v1", OutputSchemaVersion: "product-title-action-v1", RoutingPolicyVersion: "title-purpose",
		MaximumPromptTokens: 16384, MaximumCompletionTokens: 4096, MaximumInputBytes: 65536, MaximumOutputBytes: 16384, DeadlineBound: time.Minute,
	}
	cfg := ProductAgentDependencies{ContentOnly: true, OwnedTitleOptimization: true, ContentImageConfigurationOnly: true, AllowedOrganizationIDs: []string{"org"}, Limits: agent.Limits{Tokens: 40960, CostMicros: 61440, Currency: "USD"}}
	key := g.RouteKey{OrganizationID: "org", Operation: ai.OperationProductAgentDecision}
	policy := g.RoutePolicy{Profile: profile, AdmittedEndpointIdentityDigest: profile.EndpointIdentityDigest, AdmittedCredentialVersion: profile.CredentialVersion}
	read := func(p g.RoutePolicy) error {
		r := workbenchPilotTextReader{product: &cfg, current: protectedTextLegacyPolicy{policy: p}}
		got, err := r.ReadPolicy(t.Context(), key)
		if err == nil {
			require.Equal(t, p, got)
		}
		return err
	}
	require.NoError(t, read(policy))
	cfg.AllowedOrganizationIDs = []string{"org-b", "org"}
	require.NoError(t, read(policy))
	key.OrganizationID = "org-c"
	require.ErrorIs(t, read(policy), d.ErrNeedsConfiguration)
	key.OrganizationID = "org"
	for name, alter := range map[string]func(*g.RoutePolicy){
		"wrong payer":        func(p *g.RoutePolicy) { p.CredentialOwner = credential.PlatformOwner },
		"wrong operation":    func(p *g.RoutePolicy) { p.Profile.PromptVersion = agentconfig.ContentPromptVersion },
		"pilot":              func(p *g.RoutePolicy) { p.Profile.AdapterPolicyVersion = g.TitlePilotOpenAIAdapterPolicy },
		"credential changed": func(p *g.RoutePolicy) { p.AdmittedCredentialVersion = "changed" },
		"oversize":           func(p *g.RoutePolicy) { p.Profile.MaximumPromptTokens = 40960 },
	} {
		t.Run(name, func(t *testing.T) {
			copy := policy
			alter(&copy)
			require.ErrorIs(t, read(copy), d.ErrNeedsConfiguration)
		})
	}
	cfg.OwnedTitleOptimization = false
	require.ErrorIs(t, read(policy), d.ErrNeedsConfiguration)
}

type titleReaderFailure struct{ err error }

func (r titleReaderFailure) ReadPolicy(context.Context, g.RouteKey) (g.RoutePolicy, error) {
	return g.RoutePolicy{}, r.err
}

func TestSharedTitleReadinessMissingAndFailure(t *testing.T) {
	for _, tc := range []struct {
		name   string
		reader g.RoutePolicyReader
		want   g.RouteReadiness
	}{
		{"no current eligible model", protectedTextLegacyPolicy{}, g.RouteNeedsConfiguration},
		{"revoked or over budget", titleReaderFailure{d.ErrNeedsConfiguration}, g.RouteNeedsConfiguration},
		{"repository failure", titleReaderFailure{d.ErrUnavailable}, g.RouteUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spy := &protectedTextLegacySecretReader{}
			reader := workbenchPilotTextReader{product: &ProductAgentDependencies{ContentOnly: true, OwnedTitleOptimization: true, AllowedOrganizationIDs: []string{"org"}}, current: tc.reader}
			resolver, err := g.NewManagedOrganizationRouteResolver(spy, protectedLegacyTextReader{reader: reader})
			require.NoError(t, err)
			key := ai.TextInputIdentity{OrganizationID: "org", Operation: ai.OperationProductAgentDecision}
			require.Equal(t, tc.want, resolver.Readiness(t.Context(), key))
			_, err = resolver.Resolve(t.Context(), key)
			require.ErrorIs(t, err, g.ErrNotDispatched)
			key.OrganizationID = "other"
			require.Equal(t, g.RouteUnavailable, resolver.Readiness(t.Context(), key))
			require.Zero(t, spy.reads)
		})
	}
}

func TestSharedTitleRoutesGlobalAdmission(t *testing.T) {
	for _, enabled := range []bool{false, true} {
		cfg := ProductAgentDependencies{ContentOnly: true, ContentImageConfigurationOnly: true, OwnedTitleOptimization: enabled}
		routes := append(agentAndPointRoutes(false, false), collectionhttp.Routes(nil, nil)...)
		routes = append(routes, productAgentProfileRoutes(nil, cfg.contentRoutesOnly())...)
		routes = append(routes, ownContentAgentRoutes(nil)...)
		routes = append(routes, productAgentReviewRoutes(nil, nil)...)
		routes = append(routes, aiWorkbenchRoutes(nil)...)
		options := currentApplicationOptionalRoutes{ProductAgent: true, ContentOnly: cfg.ContentOnly && cfg.contentRoutesOnly(), Collections: true, AIWorkbench: true}
		check := func() error {
			return validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, options)
		}
		require.NoError(t, check())
		if enabled {
			options.ContentOnly = true
			require.Error(t, check(), "original scope would reject the enabled title routes")
		}
	}
}
