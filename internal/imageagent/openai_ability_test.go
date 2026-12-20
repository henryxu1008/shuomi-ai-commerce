package imageagent

import (
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

func TestOpenAIAbilityQualityAndPreflight(t *testing.T) {
	require.Equal(t, "low", GenerationRouteQuality("openai", "gpt-image-2", "openai-ability-image-low-v1"))
	require.Empty(t, GenerationRouteQuality("bailian", "gpt-image-2", "openai-ability-image-low-v1"))
	m := GenerationProviderMetadata{Provider: "openai", Model: "gpt-image-2", Protocol: "openai-ability-image-low-v1"}
	s := SlotExecutionInput{Slot: Slot{Recipe: &ImageSlotRecipe{Prompt: "p", References: []ImageSourceObservation{{Bytes: 105, MediaType: "image/png", Width: 100, Height: 100}}}}}
	require.NoError(t, validateGenerationRouteInput(m, s))
	s.ImageMethodText = strings.Repeat("字", 1500)
	require.Error(t, validateGenerationRouteInput(m, s))
	s.ImageMethodText = ""
	s.Slot.Recipe.References[0].Width = 8192
	s.Slot.Recipe.References[0].Height = 4000
	require.Error(t, validateGenerationRouteInput(m, s))
	s.Slot.Recipe.References[0].Width = 100
	s.Slot.Recipe.References[0].MediaType = "image/webp"
	require.Error(t, validateGenerationRouteInput(m, s))
}

func TestOpenAIAbilityFactUsesOnlyBoundTokenReceipts(t *testing.T) {
	for _, owned := range []bool{true, false} {
		for _, editing := range []bool{true, false} {
			i := generationTestIntent()
			i.Provider, i.Model, i.Protocol, i.Quality = "openai", "gpt-image-2", d.OpenAIAbilityImageProtocol, "low"
			i.ConnectionID = ai.ScopedCommandID("uc-", "fixture", "scope", "actor", "id")
			kind, owner := "editing", cred.PlatformOwner
			i.InputProtocol, i.PromptVersion, i.InputDigest = ImageSetSchema, ImageSetSchema, i.SourceDigest
			if !editing {
				kind = "generation"
				cat, err := NormalizeAssetCatalog(AssetCatalog{})
				require.NoError(t, err)
				i.CatalogHash = cat.Manifest.Hash
				i.InputProtocol, i.PromptVersion = ArtworkSchema, ArtworkSchema
			}
			if owned {
				owner = i.Identity.TenantID
			}
			i.ConfigurationVersion = ai.ScopedCommandID("media-", "fixture", owner, kind, i.ConnectionID)
			i.RouteReference = d.AbilityImageBinding(kind, owner, i.ConnectionID, i.Model)
			i.PriceVersion, i.Points, i.BillingMode = i.ConfigurationVersion, ai.OpenAIImageMaxMicropoints, ai.ModelPlatformPoints
			i.Billing = ImageBilling{BoundEvidenceVersion: ai.ScopedCommandID("ability-", "fixture", owner, kind, i.ConnectionID), UsageBound: ai.OpenAIImageEstimate(editing),
				OfficialTariff: ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: i.ConfigurationVersion, FXVersion: "fx-fixture", Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, Model: i.Model, WireModel: "gpt-image-2-2026-04-21", Channel: cred.OfficialOpenAIChannel, UsageVersion: ai.OpenAIImageTokensV1, Rates: ai.OfficialModelRates{InputText: 5000000, InputImage: 8000000, OutputImage: 30000000}}}
			if owned {
				i.BillingMode, i.LimitVersion, i.MonthStart, i.PriceVersion, i.Points = ai.ModelUsageOnly, 0, time.Time{}, "", 0
				i.Billing.OfficialTariff.FXVersion, i.Billing.OfficialTariff.CNYMicrosPerCurrencyUnit = "", 0
			}
			require.True(t, i.imageQuote().Valid())
			require.False(t, i.UsesAsyncProductImage())
			changed := i
			changed.Billing.UsageBound = ai.OpenAIImageEstimate(!editing)
			require.False(t, changed.imageQuote().Valid())
			changed = i
			changed.Identity.TenantID = "other-org"
			if owned {
				_, err := NewGenerationFact(changed)
				require.Error(t, err)
			}
			f, err := NewGenerationFact(i)
			require.NoError(t, err)
			if !owned {
				f, err = f.BindReservation(generationTestReceipt(f))
				require.NoError(t, err)
			}
			f, won, err := f.BeginDispatch()
			require.NoError(t, err)
			require.True(t, won)
			_, err = f.RecordRejection(GenerationRejection{Kind: "bailian_ability_preflight", Digest: strings.Repeat("7", 64)})
			require.Error(t, err)
			r, err := f.RecordRejection(GenerationRejection{Kind: "openai_ability_preflight", Digest: strings.Repeat("7", 64)})
			require.NoError(t, err)
			require.Equal(t, GenerationNoEffect, r.State)
			for _, output := range []int64{196, 10000} {
				u := ai.BillableModelUsage{MappingVersion: ai.OpenAIImageTokensV1, Complete: true, InputText: 100, OutputImage: output}
				if editing {
					u.InputImage = 300
				}
				p := GenerationSuccess{BillableUsage: u, ResponseID: "req", RequestID: "req", ResultDigest: strings.Repeat("a", 64), ResultLocatorKind: "artifact_bundle", UsageKnown: true, InputTokens: u.InputText + u.InputImage, OutputTokens: output, TotalTokens: u.InputText + u.InputImage + output}
				_, err = f.RecordSuccess(p.WithResultLocator("https://example.com/file.png", ""))
				require.Error(t, err)
				bad := p
				bad.BillableUsage.Complete = false
				_, err = f.RecordSuccess(bad)
				require.Error(t, err)
				bad = p
				bad.InputTokens++
				_, err = f.RecordSuccess(bad)
				require.Error(t, err)
				s, err := f.RecordSuccess(p)
				require.NoError(t, err)
				require.NoError(t, s.Validate())
				require.Equal(t, GenerationSucceeded, s.State)
				require.Equal(t, u, s.Success.BillableUsage)
				_, won, err = s.BeginDispatch()
				require.NoError(t, err)
				require.False(t, won)
				if !owned {
					actual, err := i.Billing.ActualMicropoints(i.Model, u)
					require.NoError(t, err)
					require.Equal(t, output == 10000, actual == i.Points)
					receipt := GenerationSettlementReceipt{UnitVersion: ai.AIPointMicrounitV1, IntentID: s.IntentID, Fingerprint: s.Fingerprint, OperationID: "image-finalize:" + s.IntentID, ReservationID: s.Reservation.ReservationID, State: "committed", ReservedMicropoints: i.Points, Points: actual, ProofDigest: s.TerminalProofDigest()}
					s, err = s.BindSettlement(receipt)
					require.NoError(t, err)
					charged, err := s.ProjectReferenceImageCost(SlotUsageReceipt{})
					require.NoError(t, err)
					require.Equal(t, ai.ReferenceImageCNYMicros(actual), charged.Actual.CostMicros)
				}
				closure, err := ImageGenerationClosure(s)
				require.NoError(t, err)
				require.True(t, closure.MatchesQuote(i.imageQuote()))
				require.Equal(t, owned, closure.Kind == "provider_usage")
			}
		}
	}
}
