package store

import (
	"context"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
)

func TestOpenAIAbilityOverageStopsAccountBeforeSettlementAndChargesOnce(t *testing.T) {
	for _, owned := range []bool{false, true} {
		for _, over := range []bool{false, true} {
			repo, commercial, limits, i := generationPointDatabases(t, true)
			ctx := context.Background()
			owner := cred.PlatformOwner
			if owned {
				owner = i.Identity.TenantID
			}
			i.Provider, i.Model, i.Protocol, i.Quality = "openai", "gpt-image-2", d.OpenAIAbilityImageProtocol, "low"
			i.ConnectionID = ai.ScopedCommandID("uc-", "fixture", "org", "actor", "id")
			i.ConfigurationVersion = ai.ScopedCommandID("media-", "fixture", owner, "editing", i.ConnectionID)
			i.RouteReference = d.AbilityImageBinding("editing", owner, i.ConnectionID, i.Model)
			i.InputProtocol, i.PromptVersion, i.InputDigest = imageagent.ImageSetSchema, imageagent.ImageSetSchema, imageagent.ImageGenerationInputDigestFromFingerprint(v3Reservation("points").InputFingerprint)
			i.PriceVersion, i.Points, i.BillingMode = i.ConfigurationVersion, ai.OpenAIImageMaxMicropoints, ai.ModelPlatformPoints
			i.Billing = imageagent.ImageBilling{BoundEvidenceVersion: ai.ScopedCommandID("ability-", "fixture", owner, "editing", i.ConnectionID), UsageBound: ai.OpenAIImageEstimate(true), OfficialTariff: ai.OfficialModelTariff{UnitVersion: ai.AIPointMicrounitV1, PriceVersion: i.ConfigurationVersion, FXVersion: "fx-fixture", Currency: "USD", CNYMicrosPerCurrencyUnit: 7000000, Model: i.Model, WireModel: "gpt-image-2-2026-04-21", Channel: cred.OfficialOpenAIChannel, UsageVersion: ai.OpenAIImageTokensV1, Rates: ai.OfficialModelRates{InputText: 5000000, InputImage: 8000000, OutputImage: 30000000}}}
			if owned {
				i.BillingMode, i.LimitVersion, i.MonthStart, i.PriceVersion, i.Points = ai.ModelUsageOnly, 0, time.Time{}, "", 0
				i.Billing.OfficialTariff.FXVersion, i.Billing.OfficialTariff.CNYMicrosPerCurrencyUnit = "", 0
			} else {
				require.NoError(t, commercial.Exec("UPDATE saas_organization_resource_buckets SET available = ?", i.Points).Error)
				limit, err := limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{UnitVersion: ai.AIPointMicrounitV1, OrganizationID: i.Identity.TenantID, MemberID: i.MemberID, ActorID: "admin-1", OperationID: "limit-2", ExpectedVersion: 1, Target: i.Points})
				require.NoError(t, err)
				i.LimitVersion = limit.Version
			}
			_, err := repo.PrepareGenerationIntent(ctx, i)
			require.NoError(t, err)
			resources, err := resourceadapter.NewGormImageGenerationRepository(commercial, resourceadapter.TransactionConfig{}, repo, generationPointTestAuth{})
			require.NoError(t, err)
			if !owned {
				receipt, err := resources.ReserveImageGeneration(ctx, i.Identity)
				require.NoError(t, err)
				require.Equal(t, i.Points, receipt.Points)
				_, err = repo.BindGenerationReservation(ctx, i, receipt)
				require.NoError(t, err)
			}
			_, won, err := repo.BeginGenerationDispatch(ctx, i)
			require.NoError(t, err)
			require.True(t, won)
			output := int64(196)
			if over {
				output = 10000
			}
			proof := imageagent.GenerationSuccess{UsageKnown: true, InputTokens: 400, OutputTokens: output, TotalTokens: 400 + output, ResponseID: "request", RequestID: "request", ResultDigest: strings.Repeat("b", 64), ResultUnavailable: "invalid_result", BillableUsage: ai.BillableModelUsage{MappingVersion: ai.OpenAIImageTokensV1, Complete: true, InputText: 100, InputImage: 300, OutputImage: output}}
			fact, err := repo.RecordGenerationSuccess(ctx, i, proof)
			require.NoError(t, err)
			require.Equal(t, imageagent.GenerationSucceeded, fact.State)
			require.Equal(t, proof, fact.Success)
			stopped, err := OpenAIImageBusinessStopped(ctx, repo.db, owner, i.ConnectionID)
			require.NoError(t, err)
			require.Equal(t, over, stopped)
			for _, pair := range [][2]string{{"unrelated", i.ConnectionID}, {owner, ai.ScopedCommandID("uc-", "fixture", "org", "actor", "other")}} {
				stopped, err = OpenAIImageBusinessStopped(ctx, repo.db, pair[0], pair[1])
				require.NoError(t, err)
				require.False(t, stopped)
			}
			tampered := fact
			tampered.OpenAIImageOverage = !over
			require.Error(t, tampered.Validate())
			next := v3Reservation("next")
			if !owned {
				next.Identity.TenantID = "other-org"
			}
			initializeTenantSlotEffectRun(t, repo, next.Identity.RunID, next.Identity.TenantID)
			require.NoError(t, repo.db.Model(&runRecord{}).Where("id = ?", next.Identity.RunID).Updates(map[string]any{"scope_protocol": imageagent.OrganizationScopeProtocol, "member_id": i.MemberID}).Error)
			_, won, err = repo.ReserveSlotProviderV3(ctx, next)
			require.NoError(t, err)
			require.True(t, won)
			cat, err := repo.GetAssetCatalog(ctx, next.Identity.RunScope)
			require.NoError(t, err)
			other := i
			other.Identity, other.CatalogHash = next.Identity, cat.Manifest.Hash
			other.InputDigest = imageagent.ImageGenerationInputDigestFromFingerprint(next.InputFingerprint)
			other.ConfigurationVersion = ai.ScopedCommandID("media-", "fixture", owner, "replacement", i.ConnectionID)
			other.Billing.OfficialTariff.PriceVersion = other.ConfigurationVersion
			if !owned {
				other.PriceVersion = other.ConfigurationVersion
			}
			f, err := repo.PrepareGenerationIntent(ctx, other)
			require.NoError(t, err)
			if !owned {
				_, err = repo.BindGenerationReservation(ctx, other, imageagent.GenerationReservationReceipt{UnitVersion: ai.AIPointMicrounitV1, IntentID: f.IntentID, Fingerprint: f.Fingerprint, OrganizationID: other.Identity.TenantID, MemberID: other.MemberID, OperationID: "image-reserve:" + f.IntentID, ReservationID: "new-reservation", ResourceType: "ai_point", Points: other.Points, PriceVersion: other.PriceVersion, LimitVersion: other.LimitVersion, MonthStart: other.MonthStart})
				require.NoError(t, err)
			}
			_, won, err = repo.BeginGenerationDispatch(ctx, other)
			if over {
				require.ErrorIs(t, err, imageagent.ErrReferenceImageBindingStopped)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, !over, won)
			var charged int64
			if !owned {
				charged, err = i.Billing.ActualMicropoints(i.Model, proof.BillableUsage)
				require.NoError(t, err)
				for n := 0; n < 2; n++ {
					settlement, err := resources.FinalizeImageGeneration(ctx, i.Identity)
					require.NoError(t, err)
					require.Equal(t, charged, settlement.Points)
					_, err = repo.BindGenerationSettlement(ctx, i, settlement)
					require.NoError(t, err)
				}
			}
			monthly, err := limits.ReadMonthlyLimit(ctx, i.Identity.TenantID, i.MemberID)
			require.NoError(t, err)
			require.Equal(t, charged, monthly.Consumed)
			require.Zero(t, monthly.Reserved)
		}
	}
}
