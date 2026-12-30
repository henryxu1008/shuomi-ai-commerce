package routeconfiguration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

type visionCategoryFixture struct{ category d.ModelCategory }

func (f *visionCategoryFixture) ReadCategory(_ context.Context, _ string, category d.ModelCategory) (d.ModelQualification, string, error) {
	f.category = category
	return d.ModelQualification{TextProfiles: map[string]aicapability.ModelProfile{string(aicapability.OperationProductImageAnalysis): {ClientName: "mini"}}}, "same-enterprise-current", nil
}
func TestImageAnalysisReadsSharedMultimodalCategory(t *testing.T) {
	f := &visionCategoryFixture{}
	p, err := (SharedTextReader{Service: f}).ReadPolicy(context.Background(), governed.RouteKey{OrganizationID: "org", Operation: aicapability.OperationProductImageAnalysis})
	require.NoError(t, err)
	require.Equal(t, d.ModelCategoryMultimodal, f.category)
	require.Equal(t, "same-enterprise-current", p.Profile.RoutingPolicyVersion)
}

func TestVisionQualificationIsSeparateFromTextConsumersAndUsesOfficialPrice(t *testing.T) {
	now := time.Date(2026, 11, 3, 8, 0, 0, 0, time.UTC)
	ref := d.ModelBindingReference{ID: "mini", Version: "fixture-binding"}
	p := aicapability.ModelProfile{ClientName: ref.ID, ProviderID: "openai", AdapterKind: "openai-compatible", ModelID: aicapability.SingleImageMiniModel, EndpointIdentityDigest: governed.EndpointIdentityDigest("https://api.openai.com/v1"), CredentialVersion: "credential", RoutingPolicyVersion: "admission", AdapterPolicyVersion: aicapability.SingleImageMiniAdapterPolicy, PromptVersion: agentconfig.ImageAnalysisPromptVersion, OutputSchemaVersion: agentconfig.ImageAnalysisResultVersion, UsageMappingVersion: "openai-text-v1", CostPricingVersion: "channel-cost", Currency: "CNY", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000, MaximumPromptTokens: 8000, MaximumCompletionTokens: 1024, MaximumInputBytes: 1 << 20, MaximumOutputBytes: 16 << 10, DeadlineBound: time.Second}
	text := p
	text.AdapterPolicyVersion = "text-v1"
	text.PromptVersion = "prompt"
	text.OutputSchemaVersion = "schema"
	text.MaximumPromptTokens = 6_000 // the priced text envelope fits both published tariffs
	defs := []Definition{}
	for op, profile := range map[aicapability.Operation]aicapability.ModelProfile{aicapability.OperationProductAgentDecision: text, aicapability.OperationProductImageAnalysis: p} {
		defs = append(defs, Definition{Manufacturer: "openai", Region: "global", ServiceType: "standard-sync", Channel: "openai-direct", PriceID: "fixture-price", ReferenceVersion: ref.Version, BoundEvidenceVersion: "fixture-bound", Scope: d.Scope{OrganizationID: "org", Capability: string(op)}, Text: &governed.RoutePolicy{Profile: profile, AdmittedCredentialVersion: "credential", AdmittedEndpointIdentityDigest: p.EndpointIdentityDigest}, MaximumCostMicros: 10000})
	}
	catalog, err := NewCatalog(defs)
	require.NoError(t, err)
	for _, tc := range []struct {
		currency   string
		inputRate  int64
		outputRate int64
		fx         int64
		cnyInput   int64
		cnyOutput  int64
	}{
		{"CNY", 1_200_000, 1_500_000, 0, 1_200_000, 1_500_000},
		{"USD", 150_000, 200_000, 8_000_001, 1_200_001, 1_600_001},
	} {
		t.Run(tc.currency, func(t *testing.T) {
			published := d.PlatformPricesInput{Prices: []d.PublishedModelPrice{{
				ID: "fixture-price", Provider: "openai", Model: p.ModelID, Channel: "openai-direct", Region: "global", ServiceType: "standard-sync",
				Currency: tc.currency, UsageVersion: "openai-text-v1",
				Rates:     aicapability.OfficialModelRates{InputText: tc.inputRate, CachedInputText: 1000, OutputText: tc.outputRate},
				SourceURL: "https://developers.openai.com/api/docs/pricing", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour),
			}}}
			if tc.fx > 0 {
				published.FX = []d.PublishedFXRate{{
					Currency: tc.currency, CNYMicrosPerCurrencyUnit: tc.fx, SourceURL: "https://www.chinamoney.com.cn/chinese/bkccpr/",
					RateDate: "2026-11-03", VerifiedAt: now, EffectiveFrom: now, EffectiveUntil: now.Add(time.Hour),
				}}
			}
			prices, err := d.FreezePlatformPrices(published, "fixture-publication", nil, now)
			require.NoError(t, err)
			metadata := &sharedMetadataFixture{prices: prices, credential: d.Credential{OrganizationID: "org", EndpointDigest: p.EndpointIdentityDigest, Reference: "fixture", Enabled: true, KeyPresent: true}}
			bindTestChannel(catalog, &metadata.credential)
			shared := &SharedCatalog{Catalog: catalog, Credentials: metadata, Prices: &d.PlatformPricesService{Repository: metadata, Now: func() time.Time { return now }}, Now: func() time.Time { return now }}

			textQualification, err := shared.QualifyModel(t.Context(), "org", d.ModelCategoryText, ref)
			require.NoError(t, err)
			require.True(t, textQualification.Ready, textQualification.Reason)
			require.Len(t, textQualification.TextProfiles, 1)
			require.Contains(t, textQualification.TextProfiles, string(aicapability.OperationProductAgentDecision))

			q, err := shared.QualifyModel(t.Context(), "org", d.ModelCategoryMultimodal, ref)
			require.NoError(t, err)
			require.True(t, q.Ready, q.Reason)
			require.Len(t, q.TextProfiles, 1)
			operation := aicapability.OperationProductImageAnalysis
			profile := q.TextProfiles[string(operation)]
			limits := q.TextPurposeSpendLimits[string(operation)]
			require.EqualValues(t, 10_000, limits.MaximumCostMicros)
			require.EqualValues(t, 1_000_000, limits.MaximumMicropoints, "the dynamic point allowance cannot exceed the original amount")
			require.True(t, aicapability.SingleImageProfile(profile))
			require.Equal(t, tc.cnyInput, profile.InputMicrosPerMillion)
			require.Equal(t, tc.cnyOutput, profile.OutputMicrosPerMillion)

			input := aicapability.TextInputIdentity{
				OrganizationID: "org", ActorID: "actor", MemberID: "member", AgentRunID: "run", Operation: operation,
				System: "fixture", Prompt: "inspect this image", Profile: profile,
				Image: &aicapability.SingleImageInput{SelectionDigest: strings.Repeat("a", 64), ContentSHA256: strings.Repeat("b", 64), MediaType: "image/png", ByteLength: 100, Width: 1, Height: 1},
			}
			full, err := aicapability.QuoteText(input)
			require.NoError(t, err)
			promptTokens := full.MaximumTokens - profile.MaximumCompletionTokens
			oldCost, err := p.CostFor(promptTokens, 1)
			require.NoError(t, err)
			input.TaskBudget = aicapability.TextTaskBudget{Tokens: full.MaximumTokens, ModelCalls: 1, CostMicros: oldCost, Currency: "CNY"}
			input.Budget = aicapability.TextBudgetRequest{AllocationVersion: aicapability.ImageAnalysisAllocationV1, TokensRemaining: full.MaximumTokens,
				CostMicrosRemaining: oldCost, ModelCallsRemaining: 1, PointsRemaining: 100_000_000}
			_, err = aicapability.QuoteText(input)
			require.ErrorIs(t, err, aicapability.ErrTextBudgetInsufficient)

			input.Profile.InputMicrosPerMillion = p.InputMicrosPerMillion
			input.Profile.OutputMicrosPerMillion = p.OutputMicrosPerMillion
			_, err = aicapability.QuoteText(input)
			require.ErrorIs(t, err, aicapability.ErrTextProfile)
		})
	}
}
