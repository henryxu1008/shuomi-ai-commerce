package imageagent

import (
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/providerpreset"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestAbilityImageIntentBoundToOperationAndPayer(t *testing.T) {
	for _, owned := range []bool{true, false} {
		for _, kind := range []string{"generation", "editing"} {
			i := generationTestIntent()
			i.Provider, i.Model, i.Protocol = "bailian", "new-model", d.AbilityImageProtocol
			i.ConnectionID = ai.ScopedCommandID("uc-", "fixture", "scope", "actor", "id")
			i.InputProtocol, i.PromptVersion, i.InputDigest = ImageSetSchema, ImageSetSchema, i.SourceDigest
			if kind == "generation" {
				cat, err := NormalizeAssetCatalog(AssetCatalog{})
				require.NoError(t, err)
				i.CatalogHash = cat.Manifest.Hash
				i.InputProtocol, i.PromptVersion = ArtworkSchema, ArtworkSchema
			}
			owner := cred.PlatformOwner
			usage := ai.BillableModelUsage{MappingVersion: ai.QwenImageCountV1, Complete: true, OutputImageItems: 1}
			i.BillingMode = ai.ModelPlatformPoints
			i.ConfigurationVersion = ai.ScopedCommandID("media-", "fixture", owner, kind, i.ConnectionID)
			i.PriceVersion = i.ConfigurationVersion
			i.Billing = ImageBilling{BoundEvidenceVersion: "single", UsageBound: usage,
				OfficialTariff: ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: i.PriceVersion, FXVersion: "cny-native-v1", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1000000, Model: i.Model, Channel: providerpreset.PlatformBailianTextSetup, UsageVersion: ai.QwenImageCountV1, Rates: ai.OfficialModelRates{OutputImagePerItem: 220000}}}
			i.Points = 22000000
			if owned {
				owner = i.Identity.TenantID
				i.BillingMode, i.LimitVersion, i.MonthStart, i.PriceVersion, i.Points, i.Billing = ai.ModelUsageOnly, 0, time.Time{}, "", 0, ImageBilling{}
			}
			i.RouteReference = d.AbilityImageBinding(kind, owner, i.ConnectionID, i.Model)
			require.True(t, i.imageQuote().Valid())
			old := i.imageQuote()
			old.ConfigurationVersion = "other"
			require.False(t, old.Valid())
			require.False(t, i.UsesAsyncProductImage())
			f, err := NewGenerationFact(i)
			require.NoError(t, err)
			if !owned {
				_, won, _ := f.BeginDispatch()
				require.False(t, won)
				f, err = f.BindReservation(generationTestReceipt(f))
				require.NoError(t, err)
			}
			f, won, err := f.BeginDispatch()
			require.NoError(t, err)
			require.True(t, won)
			rejected, err := f.RecordRejection(GenerationRejection{Kind: "bailian_ability_preflight", Digest: strings.Repeat("7", 64)})
			require.NoError(t, err)
			require.Equal(t, GenerationNoEffect, rejected.State)
			require.NoError(t, rejected.Validate())
			result := GenerationSuccess{ResponseID: "request", RequestID: "request", ResultDigest: strings.Repeat("a", 64), BillableUsage: usage, ResultUnavailable: "invalid_result"}
			bad := result
			bad.BillableUsage.OutputImageItems = 2
			_, err = f.RecordSuccess(bad)
			require.Error(t, err)
			f, err = f.RecordSuccess(result)
			require.NoError(t, err)
			require.NoError(t, f.Validate())
			if owned {
				require.True(t, f.HasSuccessProof())
				_, err = f.BindSettlement(GenerationSettlementReceipt{})
				require.Error(t, err)
			} else {
				actual, err := i.Billing.ActualMicropoints(i.Model, usage)
				require.NoError(t, err)
				require.Equal(t, i.Points, actual)
				receipt := GenerationSettlementReceipt{State: "committed", UnitVersion: ai.AIPointMicrounitV1,
					IntentID: f.IntentID, Fingerprint: f.Fingerprint, OperationID: "image-finalize:" + f.IntentID, ReservationID: f.Reservation.ReservationID,
					Points: actual + 1, ReservedMicropoints: i.Points, ProofDigest: f.TerminalProofDigest()}
				_, err = f.BindSettlement(receipt)
				require.Error(t, err)
				receipt.Points = actual
				f, err = f.BindSettlement(receipt)
				require.NoError(t, err)
			}
			closure, err := ImageGenerationClosure(f)
			require.NoError(t, err)
			require.True(t, closure.Valid(1))
			require.True(t, closure.MatchesQuote(i.imageQuote()))
			require.Equal(t, i.Points, closure.Points)
			require.Equal(t, owned, closure.Kind == "provider_usage")
			_, won, _ = f.BeginDispatch()
			require.False(t, won)
			i.RouteReference = d.AbilityImageBinding(kind, "different", i.ConnectionID, i.Model)
			_, err = NewGenerationFact(i)
			require.Error(t, err)
			i.RouteReference = d.AbilityImageBinding(map[string]string{"generation": "editing", "editing": "generation"}[kind], owner, i.ConnectionID, i.Model)
			_, err = NewGenerationFact(i)
			require.Error(t, err)
		}
	}
}
