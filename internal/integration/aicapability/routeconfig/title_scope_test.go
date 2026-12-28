package routeconfiguration

import (
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestTitleUsesOriginalTextBillingAndLimits(t *testing.T) {
	const content = string(ai.OperationProductContentDecision)
	const title = string(ai.OperationProductAgentDecision)
	conn := ai.ScopedCommandID("uc-", "fixture", "org", "actor", "connection")
	catalog := SharedCatalog{ExplicitTitleOrganizations: []string{"org"}, TitleMaximumTokens: 40960, TitleMaximumCostMicros: 61440, TitleCurrency: "USD"}
	profile := ai.ModelProfile{
		ClientName: ai.ScopedCommandID("um-", "fixture", "org", "actor", "owned"), ConnectionID: conn, ProviderID: "openai", ModelID: ai.SingleImageMiniModel,
		AdapterKind: "openai-compatible", AdapterPolicyVersion: ai.OpenAIMiniTextPolicy, UsageMappingVersion: "openai-text-v1", BillingMode: ai.ModelUsageOnly,
		CredentialVersion: "channel-credential-v1:fixture", EndpointIdentityDigest: governed.EndpointIdentityDigest(cred.OfficialOpenAIBaseURL), RoutingPolicyVersion: "route",
		PromptVersion: agentconfig.ContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion, MaximumPromptTokens: 16384, MaximumCompletionTokens: 4096, MaximumInputBytes: 65536, MaximumOutputBytes: 16384, DeadlineBound: 30 * time.Second,
	}
	base := func(p ai.ModelProfile) d.ModelQualification {
		q := d.ModelQualification{OrganizationID: "org", Category: d.ModelCategoryText, Reference: d.ModelBindingReference{ID: p.ClientName, Version: "model-v1"}, Model: p.ModelID, Ready: true, ProfileVersion: "profile", Source: "enterprise", Price: p.OfficialTariff,
			Text: &p, TextProfiles: map[string]ai.ModelProfile{content: p}, PlainChatReady: true}
		if p.BillingMode == ai.ModelPlatformPoints {
			q.Source = "platform"
			q.CredentialOwner = cred.PlatformOwner
		}
		return q
	}
	check := func(q d.ModelQualification) d.ModelQualification {
		t.Helper()
		projected := catalog.titleFromContent(q)
		require.True(t, projected.Ready, projected.Reason)
		require.NotEqual(t, q.ProfileVersion, projected.ProfileVersion)
		require.Equal(t, q.Reference, projected.Reference)
		require.Equal(t, q.Price, projected.Price)
		require.Len(t, projected.TextProfiles, 1)
		require.Equal(t, *projected.Text, projected.TextProfiles[title])
		require.Equal(t, q.Text.CredentialVersion, projected.Text.CredentialVersion)
		require.Equal(t, "product-title-agent-v1", projected.Text.PromptVersion)
		require.Equal(t, "product-title-action-v1", projected.Text.OutputSchemaVersion)
		require.False(t, projected.PlainChatReady)
		require.Equal(t, agentconfig.ContentPromptVersion, q.TextProfiles[content].PromptVersion)
		return projected
	}
	require.NoError(t, profile.Validate())
	owned := base(profile)
	require.Equal(t, ai.ModelUsageOnly, check(owned).Text.BillingMode)
	owned.CredentialOwner = cred.PlatformOwner
	require.False(t, catalog.titleFromContent(owned).Ready)
	profile.BillingMode, profile.ClientName = ai.ModelPlatformPoints, (d.PlatformChannel{ConnectionID: conn}).Reference().ID
	profile.Currency, profile.CostPricingVersion, profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = "USD", "price", 750000, 4500000
	profile.OfficialTariff = ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: "price", FXVersion: "fx", Currency: "USD", CNYMicrosPerCurrencyUnit: 6706000, Model: profile.ModelID, Channel: "openai-direct", UsageVersion: "openai-text-v1", Rates: ai.OfficialModelRates{InputText: 750000, OutputText: 4500000, CachedInputText: 75000}}
	require.True(t, profile.PlatformMiniUSD())
	paid := base(profile)
	fixed := check(paid)
	require.Positive(t, fixed.TextPurposeSpendLimits[title].MaximumCostMicros)
	catalog.TitleMaximumTokens = 20479
	require.False(t, catalog.titleFromContent(paid).Ready)
	catalog.TitleMaximumTokens = 40960
	catalog.TitleMaximumCostMicros = 10000
	require.False(t, catalog.titleFromContent(paid).Ready)
	profile.ModelID = "future-model"
	profile.OfficialTariff.Model = profile.ModelID
	profile.ClientName = ai.PlatformTextBindingID(conn, profile.ModelID)
	profile.AdapterPolicyVersion, profile.AdapterKind = ai.PlatformOpenAITextPolicy, string(governed.AdapterOpenAIResponses)
	profile.PlatformTextLimits = ai.TextPurposeSpendLimits{MaximumCostMicros: 61440, MaximumMicropoints: 10000000}
	dynamic := base(profile)
	require.False(t, catalog.titleFromContent(dynamic).Ready)
	dynamic.TextPurposeSpendLimits = map[string]ai.TextPurposeSpendLimits{content: profile.PlatformTextLimits}
	projected := check(dynamic)
	require.Equal(t, ai.TextPurposeSpendLimits{MaximumCostMicros: 10000, MaximumMicropoints: 10000000}, projected.TextPurposeSpendLimits[title])
	require.Equal(t, projected.Text.PlatformTextLimits, projected.TextPurposeSpendLimits[title])
	catalog.TitleMaximumCostMicros = 15000
	require.NotEqual(t, projected.ProfileVersion, check(dynamic).ProfileVersion)
	catalog.TitleCurrency = "CNY"
	require.False(t, catalog.titleFromContent(dynamic).Ready)
}
