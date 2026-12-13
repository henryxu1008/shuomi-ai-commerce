package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	qualified "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestLegacyTextReadinessAndResolveNeverReadProtectedPlatformCredential(t *testing.T) {
	connection := aicapability.ScopedCommandID("uc-", "protected-text-fixture", credential.PlatformOwner, "operator", "isolated")
	version := "channel-credential-v1:" + strings.Repeat("a", 64)
	legacy := protectedTextLegacyPolicy{governed.RoutePolicy{
		CredentialOwner: credential.PlatformOwner, AdmittedCredentialVersion: version,
		Profile: aicapability.ModelProfile{ClientName: "old-platform-alias", ConnectionID: connection, CredentialVersion: version},
	}}
	spy := &protectedTextLegacySecretReader{}
	scope := d.PlatformTextDefaultScope()
	rev := d.Revision{Scope: scope, ID: "fixture-publication", SchemaVersion: 1, Payload: d.Payload{
		PlatformTextDefault: &d.PlatformTextDefault{Profile: aicapability.ModelProfile{ConnectionID: connection}},
	}}
	platform := &qualified.PlatformChannels{Reader: protectedTextDefaultRevision{rev}}
	routes, err := newProductTextRouteResolver(ProductAgentDependencies{
		ChannelCredentials: spy, CurrentTextPolicies: legacy, PlatformChannels: platform,
	}, nil)
	require.NoError(t, err)
	input := aicapability.TextInputIdentity{OrganizationID: "enterprise", Operation: aicapability.OperationProductContentDecision}
	_, err = routes.Resolve(t.Context(), input)
	require.ErrorIs(t, err, governed.ErrNotDispatched)
	require.Equal(t, 1, spy.reads, "with no isolated activation the legacy path is unchanged")

	platform.IsolatedPlatformTextTitle = &qualified.IsolatedPlatformTextTitle{ConnectionID: connection}
	for _, operation := range []aicapability.Operation{aicapability.OperationProductContentDecision, aicapability.OperationAIWorkbenchChatPlan} {
		input.Operation = operation
		require.Equal(t, governed.RouteUnavailable, routes.Readiness(t.Context(), input))
		_, err = routes.Resolve(t.Context(), input)
		require.ErrorIs(t, err, governed.ErrNotDispatched)
	}
	require.Equal(t, 1, spy.reads, "legacy aliases and readiness must not read the protected connection, even after withdrawal")
}

type protectedTextLegacyPolicy struct{ policy governed.RoutePolicy }

func (p protectedTextLegacyPolicy) ReadPolicy(context.Context, governed.RouteKey) (governed.RoutePolicy, error) {
	return p.policy, nil
}

type protectedTextDefaultRevision struct{ revision d.Revision }

func (p protectedTextDefaultRevision) Current(_ context.Context, scope d.Scope) (d.Revision, error) {
	if scope != p.revision.Scope {
		return d.Revision{}, d.ErrNotFound
	}
	return p.revision, nil
}

type protectedTextLegacySecretReader struct{ reads int }

func (p *protectedTextLegacySecretReader) Resolve(context.Context, string, string, string) (credential.Secret, error) {
	p.reads++
	return credential.Secret{}, credential.ErrNotFound
}
