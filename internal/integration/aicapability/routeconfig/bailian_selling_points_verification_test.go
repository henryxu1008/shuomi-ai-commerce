package routeconfiguration

import (
	"context"
	"strings"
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
		offer, err := service.BailianSellingPointsVerification(ctx, connection, mode, "", false)
		require.NoError(t, err)
		require.Equal(t, "not-started", offer.Status)
		require.NotNil(t, offer.Quote)
		value, err := service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, offer.VerificationReference, false, BailianVerificationIntent{Action: "start"}, allow, probe)
		require.NoError(t, err)
		require.Equal(t, "verified", value.Status)
		require.NotNil(t, value.Evidence)
		require.Equal(t, offer.VerificationReference, value.VerificationReference)
		replayed, err := service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, offer.VerificationReference, false, BailianVerificationIntent{Action: "start"}, allow, probe)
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
	planScope, _ := d.BailianVerificationReferenceScope(plan.VerificationReference)
	retired := repo.heads[planScope]
	original := *retired.Payload.BailianVerification
	original.ProbeVersion = "qwen4-max-responses-project-selling-points-plan-v1"
	original.SchemaSHA256 = strings.Repeat("b", 64)
	retired.Scope = d.BailianSellingPointsVerificationScope(connection, original.CredentialReference, original.ProbeVersion,
		original.SchemaSHA256, original.PriceID, original.PriceVersion)
	retired.ID, retired.Payload.BailianVerification = "retired-plan-fixture", &original
	repo.heads[retired.Scope] = retired
	row.ProjectSellingPointsVerification.PlanningRevision = retired.ID
	unqualified, ok := service.textModelEvidence(ctx, credential.BailianResponsesTemplate, connection, repo.meta.Reference, row.Model, repo.meta.BaseURL, "beijing-qwen")
	require.True(t, ok, "the retired proof does not disable ordinary text")
	require.Empty(t, unqualified.ProjectSellingPointsContract)
	history, err := service.BailianSellingPointsVerification(ctx, connection, d.BailianSellingPointsPlanVerificationMode, retired.Scope.Capability, false)
	require.NoError(t, err)
	require.Equal(t, "verified", history.Status)
	require.Nil(t, history.Quote)
	_, err = service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision,
		d.BailianSellingPointsPlanVerificationMode, retired.Scope.Capability, false, BailianVerificationIntent{Action: "start"}, allow, probe)
	require.ErrorIs(t, err, d.ErrConflict)
	require.Equal(t, 2, calls)
	row.ProjectSellingPointsVerification.PlanningRevision = plan.Evidence.Revision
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
	offer, err := service.BailianSellingPointsVerification(ctx, connection, mode, "", false)
	require.NoError(t, err)
	calls := 0
	probe := func(active context.Context, _, _ string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.NoError(t, gate(active))
		calls++
		return governed.BailianVerificationObservation{Sent: true, RequestID: "synthetic-original"}
	}
	allow := func(context.Context) bool { return true }
	pending, err := service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, offer.VerificationReference, false, BailianVerificationIntent{Action: "start"}, allow, probe)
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
	_, err = service.BailianSellingPointsVerification(ctx, connection, mode, "", false)
	require.ErrorIs(t, err, d.ErrNeedsConfiguration, "the original short-task receipt must match the new price")
	publishShortVerificationFixture(t, service, repo)
	newOffer, err := service.BailianSellingPointsVerification(ctx, connection, mode, "", false)
	require.NoError(t, err)
	require.NotEqual(t, offer.VerificationReference, newOffer.VerificationReference)
	_, err = service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, offer.VerificationReference, false, BailianVerificationIntent{Action: "start"}, allow, probe)
	require.ErrorIs(t, err, d.ErrConflict)
	original, err := service.BailianSellingPointsVerification(ctx, connection, mode, offer.VerificationReference, false)
	require.NoError(t, err)
	require.Equal(t, pending.Status, original.Status)
	require.Equal(t, pending.VerificationReference, original.VerificationReference)
	require.Nil(t, original.Quote)
	require.Equal(t, 1, calls)
	_, err = service.BailianSellingPointsVerification(ctx, connection, d.BailianSellingPointsContentVerificationMode, offer.VerificationReference, false)
	require.ErrorIs(t, err, d.ErrNotFound)
}

func TestBailianSellingPointsFollowUpPreservesOriginalAndSupportsPinnedEvidence(t *testing.T) {
	ctx := context.Background()
	service, repo := newBailianVerificationFixture(t)
	publishShortVerificationFixture(t, service, repo)
	connection := repo.meta.ConnectionID
	const planMode, contentMode = d.BailianSellingPointsPlanVerificationMode, d.BailianSellingPointsContentVerificationMode
	allow := func(context.Context) bool { return true }
	read := func(mode, reference string, generationV2 bool) BailianVerificationView {
		t.Helper()
		view, err := service.BailianSellingPointsVerification(ctx, connection, mode, reference, generationV2)
		require.NoError(t, err)
		return view
	}
	verify := func(mode, reference string, generationV2 bool, probe bailianVerificationProbe) (BailianVerificationView, error) {
		return service.verifyBailianModeAtReference(ctx, connection, "admin", repo.meta.Revision, mode, reference, generationV2, BailianVerificationIntent{Action: "start"}, allow, probe)
	}
	planOffer := read(planMode, "", false)
	usage := governed.BailianVerificationObservation{Sent: true, Passed: true, UsageKnown: true, InputTokens: 42, OutputTokens: 15, RequestID: "synthetic"}
	plan, err := verify(planMode, planOffer.VerificationReference, false, func(active context.Context, _, _ string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.NoError(t, gate(active))
		return usage
	})
	require.NoError(t, err)
	offer := read(contentMode, "", true)
	require.Equal(t, read(contentMode, "", false), offer, "there is no follow-up on the first attempt")
	original, err := verify(contentMode, offer.VerificationReference, true, func(active context.Context, _, _ string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.NoError(t, gate(active))
		return governed.BailianVerificationObservation{Sent: true}
	})
	require.NoError(t, err)
	require.Equal(t, "unconfirmed", original.Status)
	originalScope, _ := d.BailianVerificationReferenceScope(original.VerificationReference)
	originalRecord := repo.heads[originalScope]

	followUp := read(contentMode, "", true)
	require.Equal(t, "not-started", followUp.Status)
	require.NotEqual(t, original.VerificationReference, followUp.VerificationReference)
	require.Equal(t, original.Quote.PriceVersion, followUp.Quote.PriceVersion)
	require.Equal(t, original.Quote.MaximumReferenceCostMicros, followUp.Quote.MaximumReferenceCostMicros)
	require.Equal(t, 2, followUp.Quote.VerificationVersion)
	require.Equal(t, &BailianSellingPointsPreviousAttempt{VerificationReference: original.VerificationReference, Status: "unconfirmed"}, followUp.PreviousAttempt)
	require.Equal(t, original, read(contentMode, "", false))
	require.Equal(t, original, read(contentMode, original.VerificationReference, true))
	require.Equal(t, plan, read(planMode, "", true))

	sends := 0
	probe := func(active context.Context, _, _ string, capped bool, gate func(context.Context) error) governed.BailianVerificationObservation {
		require.False(t, capped)
		require.NoError(t, gate(active))
		sends++
		inProgress, err := verify(contentMode, followUp.VerificationReference, true, nil)
		require.NoError(t, err)
		require.Equal(t, "checking", inProgress.Status)
		return usage
	}
	_, err = verify(contentMode, followUp.VerificationReference, false, probe)
	require.ErrorIs(t, err, d.ErrConflict)
	replay, err := verify(contentMode, original.VerificationReference, true, probe)
	require.NoError(t, err)
	require.Equal(t, original, replay)
	require.Zero(t, sends)
	receipt, err := verify(contentMode, followUp.VerificationReference, true, probe)
	require.NoError(t, err)
	require.Equal(t, "verified", receipt.Status)
	require.Equal(t, d.BailianSellingPointsContentFollowUpVersion, receipt.Evidence.ProbeVersion)
	require.NotNil(t, receipt.Normal)
	replay, err = verify(contentMode, followUp.VerificationReference, true, probe)
	require.NoError(t, err)
	require.Equal(t, receipt, replay)
	require.Equal(t, 1, sends)
	require.Equal(t, originalRecord, repo.heads[originalScope])
	compatible := read(contentMode, followUp.VerificationReference, false)
	require.Equal(t, receipt.Status, compatible.Status)
	require.Equal(t, receipt.Normal, compatible.Normal)
	require.Nil(t, compatible.Quote)
	require.Nil(t, compatible.Evidence)
	require.Nil(t, compatible.PreviousAttempt)

	row := BailianTextEvidence{StandardResponsesTextEvidence: StandardResponsesTextEvidence{CredentialReference: repo.meta.Reference},
		EndpointDigest: repo.meta.EndpointDigest, ShortTaskVerificationRevision: "prior-short-proof",
		ProjectSellingPointsVerification: &BailianSellingPointsVerificationRefs{PlanningRevision: plan.Evidence.Revision, ContentRevision: originalRecord.ID}}
	require.Empty(t, service.currentBailianSellingPointsProof(ctx, connection, "beijing-qwen", row))
	row.ProjectSellingPointsVerification.ContentRevision = receipt.Evidence.Revision
	require.Len(t, service.currentBailianSellingPointsProof(ctx, connection, "beijing-qwen", row), 64)
}

func TestBailianSellingPointsFollowUpRequiresDurablePendingOriginal(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		change func(*d.BailianVerification)
	}{
		{"aged checking", func(record *d.BailianVerification) { record.Status = "checking" }},
		{"known failure", func(record *d.BailianVerification) { record.Status = "not-verified" }},
		{"passed", func(record *d.BailianVerification) { record.Status = "verified" }},
		{"missing sample", func(record *d.BailianVerification) { record.Normal = nil }},
		{"not sent", func(record *d.BailianVerification) { record.Normal.Sent = false }},
		{"known usage", func(record *d.BailianVerification) { record.Normal.UsageKnown = true }},
		{"different endpoint", func(record *d.BailianVerification) { record.EndpointDigest = "old-endpoint" }},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := context.Background()
			service, repo := newBailianVerificationFixture(t)
			publishShortVerificationFixture(t, service, repo)
			connection := repo.meta.ConnectionID
			const mode = d.BailianSellingPointsContentVerificationMode
			target, err := service.bailianSellingPointsTarget(ctx, connection)
			require.NoError(t, err)
			operation, version := d.BailianSellingPointsProbe(mode)
			scope := sellerVerificationScope(target, mode)
			record := &d.BailianVerification{Status: "unconfirmed", Mode: mode, ConnectionID: connection,
				CredentialReference: target.meta.Reference, EndpointDigest: target.meta.EndpointDigest, Model: credential.BailianResponsesModel,
				PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion, ProbeVersion: version, SchemaSHA256: sellerVerificationSchemaDigest(operation),
				Normal: &d.BailianVerificationSample{Sent: true}}
			scenario.change(record)
			repo.heads[scope] = d.Revision{ID: "original", Scope: scope, PublishedAt: time.Now().Add(-time.Minute), Payload: d.Payload{BailianVerification: record}}
			view, err := service.BailianSellingPointsVerification(ctx, connection, mode, "", true)
			require.NoError(t, err)
			require.Equal(t, scope.Capability, view.VerificationReference)
			require.Nil(t, view.PreviousAttempt)
			followUp := sellerVerificationVersionScope(target, operation, d.BailianSellingPointsContentFollowUpVersion)
			_, err = service.VerifyBailianSellingPoints(ctx, connection, "admin", mode, followUp.Capability, repo.meta.Revision, true, BailianVerificationIntent{Action: "start"},
				func(context.Context) bool { return true })
			require.ErrorIs(t, err, d.ErrConflict)
			require.NotContains(t, repo.heads, followUp)
		})
	}
}

func TestBailianSellingPointsFollowUpRechecksBeforeDispatchAndReadsLostAcknowledgements(t *testing.T) {
	for _, scenario := range []string{"revoked", "credential changed", "price changed", "original changed", "lost claim", "lost finish", "timeout"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			service, repo := newBailianVerificationFixture(t)
			publishShortVerificationFixture(t, service, repo)
			connection := repo.meta.ConnectionID
			const mode = d.BailianSellingPointsContentVerificationMode
			allowed := true
			authorize := func(context.Context) bool { return allowed }
			run := func(reference string, probe bailianVerificationProbe) (BailianVerificationView, error) {
				return service.verifyBailianModeAtReference(ctx, connection, "admin", 1, mode, reference, true, BailianVerificationIntent{Action: "start"}, authorize, probe)
			}
			first, err := service.BailianSellingPointsVerification(ctx, connection, mode, "", false)
			require.NoError(t, err)
			original, err := run(first.VerificationReference, func(active context.Context, _, _ string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
				require.NoError(t, gate(active))
				return governed.BailianVerificationObservation{Sent: true}
			})
			require.NoError(t, err)
			require.Equal(t, "unconfirmed", original.Status)
			offer, err := service.BailianSellingPointsVerification(ctx, connection, mode, "", true)
			require.NoError(t, err)
			require.Equal(t, 2, offer.Quote.VerificationVersion)
			if scenario == "lost claim" {
				repo.lostAcknowledgement = "start"
			}
			if scenario == "lost finish" {
				repo.lostAcknowledgement = "finish"
			}
			originalScope, _ := d.BailianVerificationReferenceScope(original.VerificationReference)
			sends := 0
			probe := func(active context.Context, _, _ string, _ bool, gate func(context.Context) error) governed.BailianVerificationObservation {
				switch scenario {
				case "revoked":
					allowed = false
				case "credential changed":
					repo.meta.Revision++
					repo.meta = repo.meta.WithIdentity()
				case "price changed":
					prices := repo.heads[d.PlatformPricesScope()]
					price := prices.Payload.PlatformPrices.Prices[0]
					price.Version = ""
					price.Rates.InputText++
					fresh, err := d.FreezePlatformPrices(d.PlatformPricesInput{Prices: []d.PublishedModelPrice{price}}, "bailian-repriced", nil, time.Now())
					require.NoError(t, err)
					prices.Payload.PlatformPrices = &fresh
					repo.heads[d.PlatformPricesScope()] = prices
					publishShortVerificationFixture(t, service, repo)
				case "original changed":
					delete(repo.heads, originalScope)
				}
				if err := gate(active); err != nil {
					return governed.BailianVerificationObservation{}
				}
				sends++
				return governed.BailianVerificationObservation{Sent: true}
			}
			_, err = run(offer.VerificationReference, probe)
			switch scenario {
			case "lost claim", "lost finish":
				require.ErrorIs(t, err, d.ErrOutcomeUnknown)
			case "revoked":
				require.ErrorIs(t, err, ErrModelQueryForbidden)
			case "credential changed":
				require.ErrorIs(t, err, d.ErrConflict)
			default:
				require.NoError(t, err)
			}
			history, err := service.BailianSellingPointsVerification(ctx, connection, mode, offer.VerificationReference, true)
			require.NoError(t, err)
			switch scenario {
			case "lost claim":
				require.Equal(t, "checking", history.Status)
				require.Zero(t, sends)
			case "lost finish", "timeout":
				require.Equal(t, "unconfirmed", history.Status)
				require.Equal(t, 1, sends)
			default:
				require.Equal(t, "not-verified", history.Status)
				require.Zero(t, sends)
			}
			_, _ = run(offer.VerificationReference, func(context.Context, string, string, bool, func(context.Context) error) governed.BailianVerificationObservation {
				t.Fatal("replaying the claimed reference must never call the probe")
				return governed.BailianVerificationObservation{}
			})
		})
	}
}
