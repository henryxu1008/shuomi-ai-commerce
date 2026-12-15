package einomodel

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

type channelReaderFixture struct {
	secret      credential.Secret
	unavailable bool
	reads       int
}

func testChannelReader(org, id, endpoint string) *channelReaderFixture {
	m := (credential.Metadata{OrganizationID: org, ConnectionID: id, Provider: "fixture-provider", Channel: "fixture-channel", Account: "fixture-account", Region: "fixture-region", BaseURL: endpoint, Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	return &channelReaderFixture{secret: credential.Secret{Metadata: m, APIKey: "synthetic-organization-key"}}
}

func (r *channelReaderFixture) Resolve(_ context.Context, org, id, ref string) (credential.Secret, error) {
	r.reads++
	if r.unavailable {
		return credential.Secret{}, credential.ErrUnavailable
	}
	if org != r.secret.Metadata.OrganizationID || id != r.secret.Metadata.ConnectionID {
		return credential.Secret{}, credential.ErrNotFound
	}
	if ref != r.secret.Metadata.Reference || !r.secret.Metadata.Enabled {
		return credential.Secret{}, credential.ErrChanged
	}
	return r.secret, nil
}

func fixtureChannelPolicy(p aicapability.ModelProfile, r *channelReaderFixture) RoutePolicy {
	p.ConnectionID, p.CredentialVersion = r.secret.Metadata.ConnectionID, r.secret.Metadata.Reference
	return RoutePolicy{Profile: p, AdmittedCredentialVersion: p.CredentialVersion, AdmittedEndpointIdentityDigest: endpointDigest(r.secret.Metadata.BaseURL)}
}

func TestSharedChannelKeepsModelAndOrganizationExecutionIdentity(t *testing.T) {
	reader := testChannelReader("org", "one-channel", "https://example.org/v1")
	p := testTextProfile(reader.secret.Metadata.BaseURL)
	policy := fixtureChannelPolicy(p, reader)
	second := policy
	second.Profile.ModelID = "another-admitted-model"
	second.Profile.ClientName = "second-binding"
	second.Profile.OfficialTariff.Model = second.Profile.ModelID
	r, err := NewOrganizationRouteResolver(reader, map[RouteKey]RoutePolicy{{OrganizationID: "org", Operation: aicapability.OperationProductAgentDecision}: policy, {OrganizationID: "org", Operation: aicapability.OperationProductContentDecision}: second})
	require.NoError(t, err)
	first, err := r.Resolve(context.Background(), aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "member-a", Operation: aicapability.OperationProductAgentDecision})
	require.NoError(t, err)
	next, err := r.Resolve(context.Background(), aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "member-b", Operation: aicapability.OperationProductContentDecision})
	require.NoError(t, err)
	require.Equal(t, first.APIKey, next.APIKey)
	require.Equal(t, first.Profile.CredentialVersion, next.Profile.CredentialVersion)
	require.NotEqual(t, first.Profile.ModelID, next.Profile.ModelID)
	a, _ := first.Profile.Digest()
	b, _ := next.Profile.Digest()
	require.NotEqual(t, a, b, "a shared key cannot share a model execution/cache identity")
	_, err = r.Resolve(context.Background(), aicapability.TextInputIdentity{OrganizationID: "other-org", Operation: aicapability.OperationProductAgentDecision})
	require.ErrorIs(t, err, ErrNotDispatched)
	reader.secret.Metadata.Enabled = false
	require.Equal(t, RouteNeedsConfiguration, r.Readiness(context.Background(), aicapability.TextInputIdentity{OrganizationID: "org", Operation: aicapability.OperationProductAgentDecision}))
}

func TestListingMaterialsRouteDoesNotBorrowContentOrTitlePolicy(t *testing.T) {
	rd := testChannelReader("org", "channel", "https://example.org/v1")
	r, err := NewOrganizationRouteResolver(rd, map[RouteKey]RoutePolicy{{OrganizationID: "org", Operation: aicapability.OperationListingMaterialsDecision}: fixtureChannelPolicy(testTextProfile(rd.secret.Metadata.BaseURL), rd)})
	require.NoError(t, err)
	for _, op := range []aicapability.Operation{aicapability.OperationProductAgentDecision, aicapability.OperationProductContentDecision} {
		require.Equal(t, RouteUnavailable, r.Readiness(context.Background(), aicapability.TextInputIdentity{OrganizationID: "org", Operation: op}))
	}
}

func TestMissingChannelSecretReaderKeepsConstructionAndRejectsExecution(t *testing.T) {
	r, err := NewManagedOrganizationRouteResolver(nil, &changingPolicies{missing: true})
	require.NoError(t, err, "metadata/history construction must not require an executable secret reader")
	_, err = r.Resolve(context.Background(), aicapability.TextInputIdentity{OrganizationID: "org", Operation: aicapability.OperationProductAgentDecision})
	require.ErrorIs(t, err, ErrNotDispatched)
}

func TestBailianSkillAuthoringPreservesWiderAdmittedRoute(t *testing.T) {
	const endpoint = "https://workspace.cn-beijing.maas.aliyuncs.com/compatible-mode/v1"
	reader := testChannelReader(credential.PlatformOwner, "uc-5006eec4-1bf9-88a3-9bd0-ab2bfdcc3f4d", endpoint)
	meta := reader.secret.Metadata
	meta.Provider, meta.Channel, meta.Region = credential.BailianResponsesProvider, credential.BailianResponsesChannel, credential.BailianResponsesRegion
	reader.secret.Metadata = meta.WithIdentity()
	profile := testTextProfile(endpoint)
	profile.ProviderID, profile.ModelID = meta.Provider, credential.BailianResponsesModel
	profile.AdapterKind, profile.AdapterPolicyVersion = string(AdapterBailianResponses), BailianShortBusinessPolicy
	profile.BillingMode, profile.UsageMappingVersion = aicapability.ModelPlatformPoints, aicapability.ReferenceTextTotalsV1
	profile.OfficialTariff.Model, profile.OfficialTariff.Channel = profile.ModelID, meta.Channel
	profile.Currency, profile.OfficialTariff.Currency = "CNY", "CNY"
	profile.OfficialTariff.UsageVersion = profile.UsageMappingVersion
	profile.CostPricingVersion = profile.OfficialTariff.PriceVersion
	profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = profile.OfficialTariff.Rates.InputText, profile.OfficialTariff.Rates.OutputText
	input := aicapability.TextInputIdentity{OrganizationID: "org", Operation: aicapability.OperationAIWorkbenchSkillAuthoring}
	for _, example := range []struct {
		name                string
		inputCap, outputCap int64
		wantPolicy          string
	}{
		{"bounded", 8192, 2048, aicapability.BailianSkillAuthoringJSONPolicy},
		{"wider input", 8193, 2048, BailianShortBusinessPolicy},
		{"wider output", 8192, 2049, BailianShortBusinessPolicy},
	} {
		t.Run(example.name, func(t *testing.T) {
			p := profile
			p.MaximumPromptTokens, p.MaximumCompletionTokens = example.inputCap, example.outputCap
			policy := fixtureChannelPolicy(p, reader)
			policy.CredentialOwner = credential.PlatformOwner
			resolver, err := NewManagedOrganizationRouteResolver(reader, &changingPolicies{policy: policy})
			require.NoError(t, err)
			route, err := resolver.Resolve(context.Background(), input)
			require.NoError(t, err)
			want := policy.ShapeProfile()
			want.AdapterPolicyVersion = example.wantPolicy
			require.Equal(t, want, route.Profile)
		})
	}
}
