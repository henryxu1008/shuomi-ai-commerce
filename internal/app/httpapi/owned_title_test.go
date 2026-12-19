package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	g "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

func TestOwnedTitleScope(t *testing.T) {
	c := productAgentCatalog{contentImageOnly: true, ownedResearchSelection: true}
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
