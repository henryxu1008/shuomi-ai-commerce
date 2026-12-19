package httpapi

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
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
	require.Equal(t, "own-product-intake-proposal-v2-sources-5", profile.OutputSchemaVersion)
	require.Equal(t, connection, profile.ConnectionID)
	t.Run("gallery envelope before claim", func(t *testing.T) {
		var c proposalContext
		c.Card.Scope.OrganizationID = strings.Repeat("a", 36)
		c.Card.Scope.ActorID = strings.Repeat("b", 36)
		c.Card.Member = strings.Repeat("c", 36)
		c.Request = "0e8d6342-8723-4c72-9317-d97eaa0265b8"
		var group [][]byte
		for i := 0; i < 4; i++ {
			var data bytes.Buffer
			require.NoError(t, png.Encode(&data, image.NewNRGBA(image.Rect(0, 0, 256+i, 256))))
			group = append(group, data.Bytes())
			c.Materials.Photos = append(c.Materials.Photos, intakeDigest(data.Bytes()))
		}
		c.Materials.Notes = strings.Repeat("red ", 1023) + "blue"
		c.Materials.Answers = strings.Repeat("abc ", 1023) + "test"
		require.NoError(t, preflightGallery(profile, c, group, 40960))

		// A failed invocation is looked up by the complete frozen quote, not
		// the latest policy or the currently displayed gallery explanation.
		in, err := proposalTransient(c, group)
		require.NoError(t, err)
		var s agentconfig.Snapshot
		s.Digest = strings.Repeat("0", 64)
		s.Scope.OrganizationID, s.Scope.ActorID, s.MemberID = c.Card.Scope.OrganizationID, c.Card.Scope.ActorID, c.Card.Member
		s.Request.Binding, s.Request.PromptVersion, s.Request.Limits.Tokens = in.binding, profile.PromptVersion, 40960
		s.ExecutionModelProfile = profile
		fresh, now, err := ownIntakeQuote(s, in, c.Request)
		require.NoError(t, err)
		require.NotEqual(t, structuredProposalSystem+galleryDetailAdvice, fresh.System)
		s.ExecutionModelProfile.OutputSchemaVersion = aicapability.IntakeProposalOutputGallery
		s.ExecutionModelProfile.RoutingPolicyVersion = galleryEvidencePolicy + strings.Repeat("f", 64)
		prev, _, err := ownIntakeQuote(s, in, c.Request)
		require.NoError(t, err)
		require.Equal(t, structuredProposalSystem+galleryEvidenceAdvice, prev.System)
		s.ExecutionModelProfile.RoutingPolicyVersion = galleryDetailPolicy + strings.Repeat("f", 64)
		detail, prior, err := ownIntakeQuote(s, in, c.Request)
		require.NoError(t, err)
		require.NotEqual(t, prior.InputHash, now.InputHash)
		require.Equal(t, structuredProposalSystem+galleryDetailAdvice, detail.System)
		require.Equal(t, fresh.Images, detail.Images)
		s.ExecutionModelProfile.RoutingPolicyVersion = strings.Repeat("f", 64)
		frozen, old, err := ownIntakeQuote(s, in, c.Request)
		require.NoError(t, err)
		require.NotEqual(t, frozen.System, fresh.System)
		require.NotEqual(t, old.InputHash, now.InputHash)
		require.Equal(t, frozen.Prompt, fresh.Prompt)
		require.Equal(t, frozen.Images, fresh.Images)
		_, replay, err := ownIntakeQuote(s, in, c.Request)
		require.NoError(t, err)
		require.Equal(t, old.InputHash, replay.InputHash)
		for _, invalid := range []string{"unexpected-" + strings.Repeat("f", 64), profile.RoutingPolicyVersion + "0", strings.ToUpper(profile.RoutingPolicyVersion)} {
			s.ExecutionModelProfile.RoutingPolicyVersion = invalid
			_, _, err = ownIntakeQuote(s, in, c.Request)
			require.Error(t, err)
		}
		c.Materials.Notes = strings.Repeat("&", 4096)
		require.ErrorIs(t, preflightGallery(profile, c, group, 40960), errOwnIntakeInputRejected)
	})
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
