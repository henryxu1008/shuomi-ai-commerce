package routeconfiguration

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestBailianContentVerificationProfileCannotEnterSharedCatalog(t *testing.T) {
	service, fixture := newBailianVerificationFixture(t)
	target, err := service.bailianVerificationQuoteTarget(context.Background(), fixture.meta.ConnectionID)
	require.NoError(t, err)
	profile := aicapability.ModelProfile{
		PromptVersion: agentconfig.BailianScopedContentPromptVersion, OutputSchemaVersion: agentconfig.ContentActionVersion,
		MaximumPromptTokens: 8192, MaximumCompletionTokens: governed.ResponsesTextMaximumOutputTokens,
		MaximumInputBytes: 32 << 10, MaximumOutputBytes: 16 << 10, DeadlineBound: 45 * time.Second,
	}
	operation := aicapability.OperationProductContentDecision
	policy, err := bailianPilotPolicy(profile, target, operation, "fixture-content-verification",
		governed.BailianContentVerificationPolicy, "fixture-review", 10_000_000, 1_000_000_000)
	require.NoError(t, err)
	require.True(t, governed.ValidRouteProfile(policy.Profile, operation))
	require.False(t, governed.ValidRouteProfile(policy.Profile, aicapability.OperationAIWorkbenchChatPlan))

	unscoped := policy.Profile
	unscoped.PromptVersion = agentconfig.BailianContentPromptVersion
	require.False(t, governed.ValidRouteProfile(unscoped, operation))
	overTransport := policy.Profile
	overTransport.MaximumCompletionTokens++
	require.False(t, governed.ValidRouteProfile(overTransport, operation))

	_, err = NewCatalog([]Definition{{
		Scope: d.Scope{OrganizationID: "org-trial", Capability: string(operation)},
		Text:  &policy, MaximumCostMicros: 10_000_000, MaximumMicropoints: 1_000_000_000,
	}})
	require.ErrorIs(t, err, d.ErrInvalid, "the verification profile is private to the scoped reader")
}
