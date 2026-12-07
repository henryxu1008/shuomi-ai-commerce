package routeconfiguration

import (
	"context"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/stretchr/testify/require"
)

func TestBailianSellingPointsRequireTwoCurrentReceipts(t *testing.T) {
	ctx := context.Background()
	service, repo := newBailianVerificationFixture(t)
	publishShortVerificationFixture(t, service, repo)
	connection := repo.meta.ConnectionID
	calls := 0
	allow := func(context.Context) bool { return true }
	probe := func(active context.Context, _, _ string, capped bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.False(t, capped)
		require.NoError(t, gate(active))
		calls++
		return governed.BailianVerificationObservation{Sent: true, Passed: true, UsageKnown: true, InputTokens: 42, OutputTokens: 15, RequestID: "synthetic"}
	}
	run := func(mode string) BailianVerificationView {
		offer, err := service.BailianSellingPointsVerification(ctx, connection, mode, "")
		require.NoError(t, err)
		require.Equal(t, "not-started", offer.Status)
		require.NotNil(t, offer.Quote)
		value, err := service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, offer.VerificationReference, allow, probe)
		require.NoError(t, err)
		require.Equal(t, "verified", value.Status)
		require.NotNil(t, value.Evidence)
		require.Equal(t, offer.VerificationReference, value.VerificationReference)
		replayed, err := service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, offer.VerificationReference, allow, probe)
		require.NoError(t, err)
		require.Equal(t, value, replayed)
		return value
	}
	plan := run(d.BailianSellingPointsPlanVerificationMode)
	row := BailianTextEvidence{StandardResponsesTextEvidence: StandardResponsesTextEvidence{
		ConnectionID: connection, CredentialReference: repo.meta.Reference, Model: credential.BailianResponsesModel, ServiceTier: "default",
		ProjectSellingPointsContract: aicapability.ProjectSellingPointsContractVersion, Version: "fixture",
		Purposes:            []aicapability.Operation{aicapability.OperationAIWorkbenchChatPlan, aicapability.OperationProductContentDecision, aicapability.OperationAIWorkbenchSkillAuthoring},
		MaximumPromptTokens: 8000, MaximumCompletionTokens: 500}, EndpointDigest: repo.meta.EndpointDigest, ShortTaskVerificationRevision: "prior-short-proof",
		PurposeLimits: []BailianTextPurposeLimit{
			{Operation: aicapability.OperationAIWorkbenchChatPlan, MaximumPromptTokens: 2400, MaximumCompletionTokens: 400},
			{Operation: aicapability.OperationProductContentDecision, MaximumPromptTokens: 8000, MaximumCompletionTokens: 500},
			{Operation: aicapability.OperationAIWorkbenchSkillAuthoring, MaximumPromptTokens: 2400, MaximumCompletionTokens: 400},
		},
		ProjectSellingPointsVerification: &BailianSellingPointsVerificationRefs{PlanningRevision: plan.Evidence.Revision, ContentRevision: "missing"}}
	service.BailianTextEvidence = []BailianTextEvidence{row}
	evidence, ok := service.textModelEvidence(ctx, credential.BailianResponsesTemplate, connection, repo.meta.Reference, row.Model, repo.meta.BaseURL, "beijing-qwen")
	require.True(t, ok, "the other uses stay qualified")
	require.Empty(t, evidence.ProjectSellingPointsContract)
	content := run(d.BailianSellingPointsContentVerificationMode)
	require.NotEqual(t, plan.VerificationReference, content.VerificationReference)
	require.NotEqual(t, plan.Evidence.SchemaSHA256, content.Evidence.SchemaSHA256)
	require.Equal(t, 2, calls)
	row.ProjectSellingPointsVerification.ContentRevision = content.Evidence.Revision
	evidence, ok = service.textModelEvidence(ctx, credential.BailianResponsesTemplate, connection, repo.meta.Reference, row.Model, repo.meta.BaseURL, "beijing-qwen")
	require.True(t, ok)
	require.Equal(t, aicapability.ProjectSellingPointsContractVersion, evidence.ProjectSellingPointsContract)
	require.Len(t, evidence.projectSellingPointsProofVersion, 64)
	contentScope, _ := d.BailianVerificationReferenceScope(content.VerificationReference)
	delete(repo.heads, contentScope)
	after, ok := service.textModelEvidence(ctx, credential.BailianResponsesTemplate, connection, repo.meta.Reference, row.Model, repo.meta.BaseURL, "beijing-qwen")
	require.True(t, ok)
	require.Empty(t, after.ProjectSellingPointsContract)
	require.Equal(t, evidence.Version, after.Version, "the seller-proof change must not alter the other uses")
}

func TestBailianSellingPointsStaleConfirmationNeverRedispatches(t *testing.T) {
	ctx := context.Background()
	service, repo := newBailianVerificationFixture(t)
	publishShortVerificationFixture(t, service, repo)
	connection, mode := repo.meta.ConnectionID, d.BailianSellingPointsPlanVerificationMode
	offer, err := service.BailianSellingPointsVerification(ctx, connection, mode, "")
	require.NoError(t, err)
	calls := 0
	probe := func(active context.Context, _, _ string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.NoError(t, gate(active))
		calls++
		return governed.BailianVerificationObservation{Sent: true, RequestID: "synthetic-original"}
	}
	allow := func(context.Context) bool { return true }
	pending, err := service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, offer.VerificationReference, allow, probe)
	require.NoError(t, err)
	require.Equal(t, "unconfirmed", pending.Status)
	prices := repo.heads[d.PlatformPricesScope()]
	price := prices.Payload.PlatformPrices.Prices[0]
	price.Version = ""
	price.Rates.InputText++
	fresh, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price}}, "bailian-repriced", nil, time.Now())
	require.NoError(t, err)
	prices.Payload.PlatformPrices = &fresh
	repo.heads[d.PlatformPricesScope()] = prices
	_, err = service.BailianSellingPointsVerification(ctx, connection, mode, "")
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "the original short-task receipt must match the new price")
	publishShortVerificationFixture(t, service, repo)
	newOffer, err := service.BailianSellingPointsVerification(ctx, connection, mode, "")
	require.NoError(t, err)
	require.NotEqual(t, offer.VerificationReference, newOffer.VerificationReference)
	_, err = service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, offer.VerificationReference, allow, probe)
	require.ErrorIs(t, err, d.ErrConflict)
	original, err := service.BailianSellingPointsVerification(ctx, connection, mode, offer.VerificationReference)
	require.NoError(t, err)
	require.Equal(t, pending.Status, original.Status)
	require.Equal(t, pending.VerificationReference, original.VerificationReference)
	require.Nil(t, original.Quote)
	require.Equal(t, 1, calls)
	_, err = service.BailianSellingPointsVerification(ctx, connection, d.BailianSellingPointsContentVerificationMode, offer.VerificationReference)
	require.ErrorIs(t, err, d.ErrNotFound)
}
