package imageagent

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestPlatformGRSaiRequiresOriginalBillableOutputAndSettlesOnce(t *testing.T) {
	intent := usageOnlyImageIntent()
	intent.Model = aicapability.GRSaiFlareProductImageModel
	intent.ConnectionID = "uc-00000000-0000-8000-8000-000000000001"
	intent.RouteReference = fmt.Sprintf("platform-product-image-grsai:%x", sha256.Sum256([]byte(intent.ConnectionID)))
	intent.ConfiguredMaximumReferences = 3
	intent.BillingMode = aicapability.ModelPlatformPoints
	intent.PriceVersion = "fixture-grsai-price"
	intent.Points = 13_000_000
	intent.LimitVersion = 1
	intent.MonthStart = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	usage := aicapability.BillableModelUsage{MappingVersion: "grsai-images-count-v1", Complete: true, OutputImageItems: 1}
	intent.Billing = ImageBilling{
		OfficialTariff: aicapability.OfficialModelTariff{
			UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: intent.PriceVersion, FXVersion: "cny",
			Model: intent.Model, Channel: "grsai-platform-product-image", UsageVersion: usage.MappingVersion,
			Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000,
			Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000},
		},
		UsageBound: usage, BoundEvidenceVersion: "one-image-output-v1",
	}
	provider := PreparedGenerationProvider{ProviderUsage: struct{ ProviderUsageImageTasks }{}, Metadata: GenerationProviderMetadata{
		Provider: intent.Provider, Model: intent.Model, Protocol: intent.Protocol, PriceVersion: intent.PriceVersion,
		Billing: intent.Billing, Points: intent.Points, RouteReference: intent.RouteReference, CredentialReference: intent.CredentialReference,
		ConfigurationVersion: intent.ConfigurationVersion, BillingMode: intent.BillingMode, ConnectionID: intent.ConnectionID,
		ConfiguredMaximumReferences: intent.ConfiguredMaximumReferences,
	}}
	input := SlotExecutionInput{TargetPlatform: "product", ImageSet: &ImageSetPlan{
		Source: ImageSourceBinding{OwnProduct: true, ContextKind: ImageSourceOwnProduct}, Target: ImageTarget{Platform: "product"},
		MaxPoints: intent.Points, Route: &ImageRouteSelection{}, Autonomous: &AutonomousImageGrant{},
	}, Slot: Slot{SourceAssetIDs: []string{"original"}, Recipe: &ImageSlotRecipe{Quote: provider.Metadata.ImageQuote(),
		References: []ImageSourceObservation{{AssetID: "original", MediaType: "image/png", Bytes: 512}},
	}}}
	_, _, err := quoteProviderUsageImage(provider, input)
	require.NoError(t, err)
	input.ImageSet.Autonomous = nil
	_, _, err = quoteProviderUsageImage(provider, input)
	require.ErrorIs(t, err, ErrBudgetQuoteUnavailable)

	prepared, err := NewGenerationFact(intent)
	require.NoError(t, err)
	require.False(t, prepared.Intent.UsesProviderUsage())
	wrongRoute := intent
	wrongRoute.PromptVersion = galleryMarksPromptV1
	_, err = NewGenerationFact(wrongRoute)
	require.ErrorIs(t, err, ErrValidation)
	_, won, err := prepared.BeginDispatch()
	require.Error(t, err)
	require.False(t, won)
	reserved, err := prepared.BindReservation(generationTestReceipt(prepared))
	require.NoError(t, err)
	started, won, err := reserved.BeginDispatch()
	require.NoError(t, err)
	require.True(t, won)
	accepted, err := started.RecordProviderTask("original-task", intent.MonthStart)
	require.NoError(t, err)
	unknown, err := accepted.MarkUnknown()
	require.NoError(t, err)

	observation := GenerationSuccess{ResponseID: "original-task", ResultDigest: strings.Repeat("b", 64), BillableUsage: usage}
	for _, invalid := range []string{"", "http://images.example.test/result.png", "https://127.0.0.1/result"} {
		_, err := unknown.RecordSuccess(observation.WithResultLocator(invalid, ""))
		require.ErrorIs(t, err, ErrValidation)
	}
	valid := observation.WithResultLocator("https://images.example.test/result.png", "")
	wrong := valid
	wrong.ResponseID = "unrelated-task"
	_, err = unknown.RecordSuccess(wrong)
	require.ErrorIs(t, err, ErrValidation)
	success, err := unknown.RecordSuccess(valid)
	require.NoError(t, err)
	require.False(t, success.HasSuccessProof(), "the supplier result alone cannot publish a paid candidate")
	receipt := GenerationSettlementReceipt{
		UnitVersion: aicapability.AIPointMicrounitV1, ReservedMicropoints: intent.Points, IntentID: success.IntentID,
		Fingerprint: success.Fingerprint, OperationID: "image-finalize:" + success.IntentID,
		ReservationID: reserved.Reservation.ReservationID, State: "committed", ProofDigest: success.TerminalProofDigest(), Points: intent.Points,
	}
	settled, err := success.BindSettlement(receipt)
	require.NoError(t, err)
	require.True(t, settled.HasSuccessProof())
	replay, err := settled.RecordSuccess(valid)
	require.NoError(t, err)
	require.Equal(t, settled, replay)
	_, err = settled.RecordProviderFailure("original-task", "failed", observation.ResultDigest)
	require.Error(t, err)

	failed, err := unknown.RecordProviderFailure("original-task", "failed", observation.ResultDigest)
	require.NoError(t, err)
	require.Equal(t, GenerationSupplierFailed, failed.State)
	require.NotEqual(t, receipt.ProofDigest, failed.TerminalProofDigest())
	receipt.State, receipt.ProofDigest, receipt.Points = "released", failed.TerminalProofDigest(), 0
	released, err := failed.BindSettlement(receipt)
	require.NoError(t, err)
	require.False(t, released.HasSuccessProof())
	_, err = released.RecordSuccess(valid)
	require.Error(t, err)
}
