package routeconfiguration

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	pc "github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench/projectcenter"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestBailianProjectPlanPilotFreezesPurposeAndPrice(t *testing.T) {
	service, fixture := newBailianVerificationFixture(t)
	ctx := context.Background()
	now := time.Now().UTC()
	scope := BailianProjectPlanPilotScope{OrganizationID: "org-trial", ActorID: "actor-trial", MemberID: "member-trial",
		ConversationID: uuid.NewString(), CommandKey: projectPlanPilotPrefix + uuid.NewString()}
	const revisionID = "approved-short-task-verification"
	target, err := service.bailianVerificationTarget(ctx, fixture.meta.ConnectionID, governed.BailianVerificationNormalCap)
	require.NoError(t, err)
	grant := &BailianProjectPlanPilot{Scope: scope, RequirementDigest: strings.Repeat("a", 64),
		ConnectionID: target.meta.ConnectionID, CredentialReference: target.meta.Reference, EndpointDigest: target.meta.EndpointDigest,
		VerificationRevision: revisionID, PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion,
		MaximumMicropoints: 7_168_000, StartsAt: now.Add(-time.Minute), ExpiresAt: now.Add(time.Minute)}
	service.ProjectPlanPilot, service.ProjectPlanPilotMaximumCostMicros = grant, 300_000
	qualify := func() (governed.RoutePolicy, error) {
		return service.QualifyProjectPlanPilot(ctx, scope, grant.RequirementDigest)
	}
	_, err = qualify()
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "an enabled channel and published price do not authorize a send")
	verificationScope := d.BailianVerificationScope(grant.ConnectionID, grant.CredentialReference)
	sample := &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true}
	receipt := &d.BailianVerification{ConnectionID: grant.ConnectionID, CredentialReference: grant.CredentialReference,
		EndpointDigest: grant.EndpointDigest, Model: credential.BailianResponsesModel, PriceID: grant.PriceID,
		PriceVersion: grant.PriceVersion, Status: "verified", Normal: sample, Capped: sample}
	fixture.heads[verificationScope] = d.Revision{ID: "standard-verification", Scope: verificationScope, Payload: d.Payload{BailianVerification: receipt}}
	grant.VerificationRevision = "standard-verification"
	_, err = qualify()
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "a standard receipt cannot authorize non-thinking business use")
	verificationScope = d.BailianShortTaskVerificationScope(grant.ConnectionID, grant.CredentialReference)
	shortReceipt := *receipt
	receipt = &shortReceipt
	receipt.Mode = d.BailianShortTaskVerificationMode
	fixture.heads[verificationScope] = d.Revision{ID: revisionID, Scope: verificationScope, Payload: d.Payload{BailianVerification: receipt}}
	_, err = qualify()
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "an old authorization cannot be redirected to the short-task receipt")
	grant.VerificationRevision = revisionID
	policy, err := qualify()
	require.NoError(t, err)
	require.Equal(t, pc.PlanPilotPromptVersion, policy.Profile.PromptVersion)
	require.Equal(t, governed.BailianProjectPlanPilotPolicy, policy.Profile.AdapterPolicyVersion)
	require.True(t, governed.ValidRouteProfile(policy.Profile, aicapability.OperationAIWorkbenchProjectPlan))
	require.False(t, governed.ValidRouteProfile(policy.Profile, aicapability.OperationAIWorkbenchChatPlan))
	require.False(t, governed.ValidRouteProfile(policy.Profile, aicapability.OperationProductContentDecision))
	_, err = NewCatalog([]Definition{{
		Scope: d.Scope{OrganizationID: scope.OrganizationID, Capability: string(aicapability.OperationAIWorkbenchProjectPlan)},
		Text:  &policy, MaximumCostMicros: 300_000, MaximumMicropoints: grant.MaximumMicropoints,
	}})
	require.ErrorIs(t, err, d.ErrInvalid, "the project trial policy is private to the trial reader")
	require.EqualValues(t, 4096, policy.Profile.MaximumPromptTokens)
	require.EqualValues(t, 1024, policy.Profile.MaximumCompletionTokens)
	require.Equal(t, pc.PlanSchemaVersion, policy.Profile.OutputSchemaVersion)
	require.Equal(t, target.tariff, policy.Profile.OfficialTariff)
	require.Equal(t, aicapability.ModelPlatformPoints, policy.Profile.BillingMode)
	points, err := policy.Profile.OfficialTariff.ReserveTextMicropoints(policy.Profile.MaximumPromptTokens, policy.Profile.MaximumCompletionTokens)
	require.NoError(t, err)
	require.EqualValues(t, grant.MaximumMicropoints, points)

	for _, change := range []func(*BailianProjectPlanPilotScope){
		func(s *BailianProjectPlanPilotScope) { s.OrganizationID = "another" },
		func(s *BailianProjectPlanPilotScope) { s.ActorID = "another" },
		func(s *BailianProjectPlanPilotScope) { s.MemberID = "another" },
		func(s *BailianProjectPlanPilotScope) { s.ConversationID = uuid.NewString() },
		func(s *BailianProjectPlanPilotScope) { s.CommandKey = projectPlanPilotPrefix + uuid.NewString() },
	} {
		other := scope
		change(&other)
		_, err := service.QualifyProjectPlanPilot(ctx, other, grant.RequirementDigest)
		require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	}
	_, err = service.QualifyProjectPlanPilot(ctx, scope, strings.Repeat("b", 64))
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)

	grant.MaximumMicropoints--
	_, err = qualify()
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	grant.MaximumMicropoints++
	receipt.Mode = ""
	_, err = qualify()
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	receipt.Mode = d.BailianShortTaskVerificationMode
	grant.ExpiresAt = now.Add(-time.Second)
	_, err = qualify()
	require.ErrorIs(t, err, d.ErrNeedsConfiguration)
	grant.ExpiresAt = now.Add(time.Minute)

	current := fixture.heads[d.PlatformPricesScope()].Payload.PlatformPrices
	price := current.Prices[0]
	price.Rates.InputText++
	price.Version = ""
	updated, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price}}, "updated-price", nil, now)
	require.NoError(t, err)
	fixture.heads[d.PlatformPricesScope()] = d.Revision{ID: "updated-price", Scope: d.PlatformPricesScope(), Payload: d.Payload{PlatformPrices: &updated}}
	newTariff, err := updated.Resolve(grant.PriceID, credential.BailianResponsesModel, target.meta.Channel, now)
	require.NoError(t, err)
	require.NotEqual(t, grant.PriceVersion, newTariff.PriceVersion)
	receipt.PriceVersion = newTariff.PriceVersion
	fixture.heads[verificationScope] = d.Revision{ID: "new-verification", Scope: verificationScope, Payload: d.Payload{BailianVerification: receipt}}
	_, err = qualify()
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "a newly verified price cannot reuse the prior authorization")
}
