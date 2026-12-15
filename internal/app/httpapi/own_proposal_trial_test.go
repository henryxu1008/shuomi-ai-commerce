package httpapi

import (
	"context"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

type proposalPolicyReader struct {
	organization string
	policy       governed.RoutePolicy
}

func (r *proposalPolicyReader) ReadPolicy(_ context.Context, key governed.RouteKey) (governed.RoutePolicy, error) {
	if key.OrganizationID != r.organization || key.Operation != aicapability.OperationProductContentDecision {
		return governed.RoutePolicy{}, aiworkbench.ErrInvalid
	}
	return r.policy, nil
}

func TestOwnProductAnalysisQualifiesOnlyThePinnedEnterpriseConnection(t *testing.T) {
	const org = "test-org"
	connection := aicapability.ScopedCommandID("uc-", "test", org, "admin", "openai")
	const reference = "channel-credential-v1:fixture"
	endpoint := governed.EndpointIdentityDigest(governed.TitlePilotOpenAIEndpoint)
	reader := &proposalPolicyReader{organization: org, policy: governed.RoutePolicy{
		Profile:                   aicapability.ModelProfile{ConnectionID: connection, ProviderID: "openai", AdapterKind: "openai-compatible", BillingMode: aicapability.ModelUsageOnly, AdapterPolicyVersion: governed.OpenAIMiniTextAdapterPolicy, UsageMappingVersion: "openai-text-v1"},
		AdmittedCredentialVersion: reference, AdmittedEndpointIdentityDigest: endpoint,
	}}
	route := ownedProposalRoute{trial: aiworkbench.OwnProductAnalysis{Organization: org, Connection: connection, Credential: reference}, current: reader}
	key := governed.RouteKey{OrganizationID: org, Operation: aicapability.OperationOwnProductIntake}
	p, err := route.ReadPolicy(t.Context(), key)
	require.NoError(t, err)
	profile := p.ShapeProfile()
	require.True(t, profile.IntakeProposalProfile())
	require.Equal(t, "chat-own-intake-evidence-v2", profile.PromptVersion)
	require.Equal(t, "own-product-intake-proposal-v2-sources-3", profile.OutputSchemaVersion)
	require.Equal(t, connection, profile.ConnectionID)
	require.LessOrEqual(t, profile.MaximumPromptTokens+profile.MaximumCompletionTokens, int64(40960))
	for _, other := range []governed.RouteKey{{OrganizationID: "other", Operation: key.Operation}, {OrganizationID: org, Operation: aicapability.OperationAIWorkbenchChatImages}} {
		_, err := route.ReadPolicy(t.Context(), other)
		require.Error(t, err)
	}
	prior := reader.policy
	reader.policy.AdmittedCredentialVersion = "channel-credential-v1:changed"
	_, err = route.ReadPolicy(t.Context(), key)
	require.Error(t, err)
	reader.policy = prior
	reader.policy.AdmittedEndpointIdentityDigest = "wrong-endpoint"
	_, err = route.ReadPolicy(t.Context(), key)
	require.Error(t, err)
	reader.policy = prior
	reader.policy.Profile.ConnectionID = "different"
	_, err = route.ReadPolicy(t.Context(), key)
	require.Error(t, err)
	reader.policy = prior
	reader.policy.Profile.AdapterPolicyVersion = governed.RegisteredCompatibleMiniPolicy
	reader.policy.Profile.UsageMappingVersion = aicapability.ReferenceTextTotalsV1
	_, err = route.ReadPolicy(t.Context(), key)
	require.Error(t, err, "a compatible registration with the official endpoint is still a different channel")
	reader.policy = prior
	reader.policy.CredentialOwner = "platform"
	_, err = route.ReadPolicy(t.Context(), key)
	require.Error(t, err)
}
