package imageagent

import (
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func usageOnlyImageIntent() GenerationIntent {
	digest := strings.Repeat("a", 64)
	return GenerationIntent{
		Identity: SlotExternalEffectIdentity{RunScope: RunScope{TenantID: "org-1", OwnerUserID: "user-1", RunID: "run-1"}, SlotID: "source-main", Attempt: 1, PlanRevision: 1},
		MemberID: "member-1", CatalogHash: "catalog-v1:" + digest, SourceDigest: digest,
		PromptVersion: ImageSetSchema, RouteReference: "route-1", CredentialReference: "credential-1", ConfigurationVersion: "config-1",
		Provider: "grsai", Model: aicapability.GRSaiProductImageModel, Protocol: aicapability.GRSaiProductImageProtocol,
		Resolution: "1024x1024", Quality: "auto", InputProtocol: ImageSetSchema, InputDigest: digest, BillingMode: aicapability.ModelUsageOnly,
		ConnectionID: "connection-1",
	}
}

func TestUsageOnlyImageFactUsesSupplierProofWithoutPointReceipts(t *testing.T) {
	intent := usageOnlyImageIntent()
	fact, err := NewGenerationFact(intent)
	require.NoError(t, err)
	fact, won, err := fact.BeginDispatch()
	require.NoError(t, err)
	require.True(t, won)
	require.Empty(t, fact.TerminalProofDigest())
	acceptedAt := time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC)
	accepted, err := fact.RecordProviderTask("14-task-1", acceptedAt)
	require.NoError(t, err)
	_, err = accepted.RecordProviderTask("14-other", acceptedAt)
	require.ErrorIs(t, err, ErrRevisionConflict)
	unknown, err := accepted.MarkUnknown()
	require.NoError(t, err)
	usage := GenerationSuccess{ResponseID: "14-task-1", ResultDigest: strings.Repeat("b", 64), ResultURL: "https://images.example.test/result.png", ProviderImageCount: 1}
	success, err := unknown.RecordSuccess(usage)
	require.NoError(t, err)
	require.NoError(t, success.Validate())
	require.Equal(t, GenerationSucceeded, success.State)
	require.Len(t, success.TerminalProofDigest(), 64)
	require.Equal(t, GenerationReservationReceipt{}, success.Reservation)
	require.Equal(t, GenerationSettlementReceipt{}, success.Settlement)
	_, err = success.BindSettlement(GenerationSettlementReceipt{})
	require.ErrorIs(t, err, ErrRevisionConflict)
	_, err = unknown.RecordSuccess(GenerationSuccess{ResponseID: "14-other", ResultDigest: usage.ResultDigest, ResultURL: usage.ResultURL, ProviderImageCount: 1})
	require.Error(t, err)
}

func TestUsageOnlyImageFactAcceptsTheNewCompositionPrompt(t *testing.T) {
	intent := usageOnlyImageIntent()
	original, err := NewGenerationFact(intent)
	require.NoError(t, err)
	intent.PromptVersion = "product-image-set-prompt-v2"
	intent.InputDigest = strings.Repeat("b", 64)
	fact, err := NewGenerationFact(intent)
	require.NoError(t, err)
	require.NotEqual(t, original.Fingerprint, fact.Fingerprint)

	fact, won, err := fact.BeginDispatch()
	require.NoError(t, err)
	require.True(t, won)
	fact, err = fact.RecordProviderTask("14-task-1", time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	fact, err = fact.MarkUnknown()
	require.NoError(t, err)
	require.Equal(t, "14-task-1", fact.ProviderTask.ID)
	_, won, err = fact.BeginDispatch()
	require.NoError(t, err)
	require.False(t, won, "the new prompt revision must retain the original dispatch fence")

	intent.PromptVersion = "unknown-prompt-version"
	_, err = NewGenerationFact(intent)
	require.ErrorIs(t, err, ErrValidation)
}

func TestToAPIsUsageOnlyFactBindsHighQualityAndKeepsUnknownDispatch(t *testing.T) {
	intent := usageOnlyImageIntent()
	intent.Provider = aicapability.ToAPIsProductImageProvider
	intent.Model = aicapability.ToAPIsProductImageModel
	intent.Protocol = aicapability.ToAPIsProductImageProtocol
	_, err := NewGenerationFact(intent)
	require.Error(t, err, "GRSai quality must not carry over")
	intent.Quality = "high"
	fact, err := NewGenerationFact(intent)
	require.NoError(t, err)
	fact, won, err := fact.BeginDispatch()
	require.NoError(t, err)
	require.True(t, won)
	fact, err = fact.MarkUnknown()
	require.NoError(t, err)
	_, won, err = fact.BeginDispatch()
	require.NoError(t, err)
	require.False(t, won)
	require.Zero(t, fact.Reservation)
	require.Zero(t, fact.Settlement)
}

func TestUsageOnlyImageFactDistinguishesSupplierFailureFromNeverSent(t *testing.T) {
	intent := usageOnlyImageIntent()
	prepared, err := NewGenerationFact(intent)
	require.NoError(t, err)
	neverSent, err := prepared.RecordNoGeneration("")
	require.NoError(t, err)
	active, won, err := prepared.BeginDispatch()
	require.NoError(t, err)
	require.True(t, won)
	active, err = active.RecordProviderTask("14-task-1", time.Date(2026, 11, 24, 14, 0, 0, 0, time.UTC))
	require.NoError(t, err)
	failed, err := active.RecordProviderFailure("14-task-1", "violation", strings.Repeat("c", 64))
	require.NoError(t, err)
	require.NoError(t, failed.Validate())
	require.Equal(t, GenerationSupplierFailed, failed.State)
	require.NotEqual(t, neverSent.TerminalProofDigest(), failed.TerminalProofDigest())
	require.Zero(t, failed.Success.ProviderImageCount)
	intent.Points = 1
	_, err = NewGenerationFact(intent)
	require.Error(t, err)
}

func TestOwnedFlareRequiresSynchronousEvidenceWithoutSettlement(t *testing.T) {
	intent := usageOnlyImageIntent()
	intent.Provider, intent.Model, intent.Protocol = "openai", aicapability.FlareImageModel, aicapability.FlareImageProtocol
	intent.ConnectionID = aicapability.ScopedCommandID("uc-", "create-channel-v1", intent.Identity.TenantID, "editor", "key")
	intent.RouteReference, intent.ConfigurationVersion = strings.Repeat("b", 64), strings.Repeat("c", 64)
	intent.ConfiguredMaximumReferences = 3
	fact, err := NewGenerationFact(intent)
	require.NoError(t, err)
	require.False(t, intent.UsesAsyncProductImage())
	started, won, err := fact.BeginDispatch()
	require.NoError(t, err)
	require.True(t, won)
	_, err = started.RecordProviderTask("14-task-1", time.Now())
	require.Error(t, err)
	unknown, err := started.MarkUnknown()
	require.NoError(t, err)
	require.Empty(t, unknown.TerminalProofDigest())
	_, won, _ = unknown.BeginDispatch()
	require.False(t, won)
	proof := GenerationSuccess{ResponseID: "result", RequestID: "request-1", ResultDigest: strings.Repeat("d", 64), ResultLocatorKind: "artifact_bundle", UsageKnown: true, InputTokens: 12, OutputTokens: 5, TotalTokens: 17, ProviderImageCount: 1,
		BillableUsage: aicapability.BillableModelUsage{MappingVersion: aicapability.ReferenceImagesTotalsV1, Complete: true, OutputImage: 5, ReferenceImageTotals: aicapability.ReferenceImageTotals{Known: true, Input: 12, Output: 5, Total: 17}}}
	success, err := unknown.RecordSuccess(proof)
	require.NoError(t, err)
	require.True(t, success.HasSuccessProof())
	require.Len(t, success.TerminalProofDigest(), 64)
	require.Zero(t, success.Reservation)
	require.Zero(t, success.Settlement)
	invalid := proof
	invalid.TotalTokens++
	_, err = unknown.RecordSuccess(invalid)
	require.Error(t, err)
	invalid = proof
	invalid.ProviderImageCount = 0
	_, err = unknown.RecordSuccess(invalid)
	require.Error(t, err)
	invalid.ResultLocatorKind = ""
	invalid.ResultUnavailable = "invalid_result"
	badImage, err := unknown.RecordSuccess(invalid)
	require.NoError(t, err)
	require.True(t, badImage.HasSuccessProof())
	require.Zero(t, badImage.Success.ProviderImageCount)
	invalid.ProviderImageCount = 1
	_, err = unknown.RecordSuccess(invalid)
	require.Error(t, err)
	invalid = proof
	invalid.ResultLocatorKind = ""
	invalid.ResultURL = "https://example.org/image"
	_, err = unknown.RecordSuccess(invalid)
	require.Error(t, err)
	success.Settlement.State = "committed"
	require.Error(t, success.Validate())
	for _, change := range []func(*GenerationIntent){
		func(i *GenerationIntent) { i.ConfiguredMaximumReferences = 0 },
		func(i *GenerationIntent) { i.ConnectionID = "other" },
		func(i *GenerationIntent) { i.Points = 1 },
		func(i *GenerationIntent) { i.PlatformTrial = true },
		func(i *GenerationIntent) { i.Protocol = "other" },
	} {
		bad := intent
		change(&bad)
		_, err := NewGenerationFact(bad)
		require.Error(t, err)
	}
}
