package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
)

type platformGRSaiFixture struct {
	t                   *testing.T
	result              imageagent.ProviderUsageImageResult
	source              []byte
	dispatches, lookups int
}

func (f *platformGRSaiFixture) StartProductImage(_ context.Context, _ string, sources ...[]byte) (string, error) {
	require.Equal(f.t, [][]byte{f.source}, sources)
	f.dispatches++
	return f.result.TaskID, nil
}

func (f *platformGRSaiFixture) LookupProductImage(_ context.Context, taskID string) (imageagent.ProviderUsageImageResult, error) {
	require.Equal(f.t, f.result.TaskID, taskID)
	f.lookups++
	return f.result, nil
}

func TestPlatformGRSaiAsyncGenerationUsesTheOriginalEnterpriseLedger(t *testing.T) {
	for _, scenario := range []struct {
		name, status, locator, settlement string
		lateStatus                        string
		settleOriginalPlanning            bool
		deny, direct                      bool
	}{
		{name: "direct-output", status: "succeeded", locator: "https://images.example.test/output.png", settlement: "committed", direct: true},
		{name: "direct-no-output", status: "failed", settlement: "released", direct: true},
		{name: "direct-insufficient-balance", deny: true, settlement: "no_reservation", direct: true},
		{name: "direct-late-output", status: "succeeded", lateStatus: "succeeded", settlement: "committed", direct: true, settleOriginalPlanning: true},
		{name: "confirmed-output", status: "succeeded", locator: "https://images.example.test/output.png", settlement: "committed"},
		{name: "confirmed-no-output", status: "failed", settlement: "released"},
		{name: "malformed-success", status: "succeeded"},
		{name: "contradictory-failure", status: "failed", locator: "https://images.example.test/output.png"},
		{name: "late-confirmed-output", status: "succeeded", lateStatus: "succeeded", settlement: "committed"},
		{name: "late-confirmed-no-output", status: "succeeded", lateStatus: "failed", settlement: "released"},
		{name: "insufficient-balance", deny: true, settlement: "no_reservation"},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			ctx := context.Background()
			owner, commercial, limits, seed := generationPointDatabases(t, true)
			var policy imageagent.BudgetPolicy
			recoverOutput := scenario.lateStatus == "succeeded"
			if recoverOutput {
				var scope imageagent.RunScope
				scope, policy = initializeBudgetedSlotEffectRun(t, owner, "run-platform-grsai-output-recovery")
				seed.Identity.RunScope = scope
				require.NoError(t, owner.db.Model(&runRecord{}).Where("id = ?", scope.RunID).Updates(map[string]any{
					"scope_protocol": imageagent.OrganizationScopeProtocol, "member_id": seed.MemberID,
				}).Error)
			}
			catalog, err := owner.GetAssetCatalog(ctx, seed.Identity.RunScope)
			require.NoError(t, err)

			const points int64 = 13_000_000
			available := int64(20_000_000)
			if scenario.direct && !scenario.settleOriginalPlanning {
				available = points
			}
			if scenario.deny {
				available = points - 1
			}
			require.NoError(t, commercial.Exec("UPDATE saas_organization_resource_buckets SET available=? WHERE organization_id=?", available, seed.Identity.TenantID).Error)
			require.NoError(t, commercial.Exec("INSERT INTO saas_organization_resource_buckets (quantity_unit,organization_id,resource_type,available,reserved,consumed,created_at,updated_at) VALUES ('ai-micropoint-v1','tenant-b','ai_point',50000000,0,0,?,?)", time.Now(), time.Now()).Error)
			_, err = limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{
				UnitVersion: aicapability.AIPointMicrounitV1, OrganizationID: seed.Identity.TenantID, MemberID: seed.MemberID,
				ActorID: "admin-1", OperationID: "platform-grsai-limit", ExpectedVersion: 1, Target: available,
			})
			require.NoError(t, err)
			connection := aicapability.ScopedCommandID("uc-", "test-product-image", "platform", "admin", "fixture")
			const model = aicapability.GRSaiFlareProductImageModel
			metadata := imageagent.GenerationProviderMetadata{
				Provider: "grsai", Model: model, Protocol: aicapability.GRSaiProductImageProtocol,
				BillingMode: aicapability.ModelPlatformPoints, ConnectionID: connection, ConfiguredMaximumReferences: 3,
				RouteReference: d.PlatformGRSaiProductImageRouteReference(connection), CredentialReference: "platform-key-fixture",
				ConfigurationVersion: "grsai-fixture-version", PromptVersion: imageagent.ImageSetSchema, PriceVersion: "grsai-fixture-price", Points: points,
				Billing: imageagent.ImageBilling{
					OfficialTariff: aicapability.OfficialModelTariff{
						UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "grsai-fixture-price", FXVersion: "cny",
						Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: model, Channel: aicapability.GRSaiPlatformImageChannel,
						UsageVersion: aicapability.GRSaiImageCountV1, Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000},
					},
					BoundEvidenceVersion: aicapability.GRSaiProductImageProtocol,
					UsageBound:           aicapability.BillableModelUsage{MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1},
				},
			}
			hash := strings.Repeat("a", 64)
			data := []byte("synthetic frozen image")
			sum := sha256.Sum256(data)
			set := &imageagent.ImageSetPlan{
				Schema: imageagent.ImageSetSchema,
				Text:   &imageagent.ImageTextBinding{PolicyVersion: imageagent.ImageTextPolicyVersion, Mode: "none", Language: "en"},
				Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceListing, ProductID: "product-1", OperationID: "source-operation",
					OriginalPublicationID: "publication-1", OriginalVersion: 1, EffectiveVersion: 1, CatalogHash: catalog.Manifest.Hash, OwnProduct: true},
				Target: imageagent.ImageTarget{Platform: "product"}, Route: &imageagent.ImageRouteSelection{BindingID: d.PlatformGRSaiProductImageBinding, RevisionID: metadata.ConfigurationVersion},
				Configuration:      agent.ConfigurationSnapshotRef{Kind: "agent-configuration-v1", ID: "9e7afaa9-a9f9-48ba-a11a-b5bb377f08e9", Digest: hash},
				ConfigurationEpoch: "1", ParametersDigest: hash, InputDigest: hash, MaxPoints: points,
			}
			if scenario.direct {
				set.PerSlotReferences = true
				set.Autonomous = &imageagent.AutonomousImageGrant{
					TaskID: "c1d81abb-66f9-4b70-97b8-5b61c28e9432", GenerationKey: "9e7afaa9-a9f9-48ba-a11a-b5bb377f08e9",
					IntentDigest: hash, PlanOutputDigest: hash, ExpiresUnix: time.Now().Add(time.Minute).Unix(),
					SettlementVersion: imageagent.ImageGenerationDirectSettlementV1,
				}
			}
			slot := imageagent.Slot{ID: seed.Identity.SlotID, Role: imageagent.SlotRoleDetail, SourceAssetIDs: []string{"source-1"}, IdempotencyKey: "slot",
				Recipe: &imageagent.ImageSlotRecipe{
					Purpose: "product_overview", Background: "white", Language: "en", Placement: imageagent.ImagePlacement{Group: "detail", Order: 1},
					PromptVersion: imageagent.ImageSetSchema,
					Prompt:        "Create one finished commercial product photograph from the reference photos. Preserve the actual product, shape, color, material and proportions. Product grounding (never render this as text): . Product type: . Visual task: product_overview; direction: . Background: white. Target text language: en. One large product, generous whitespace. No table, grid, document, information panel or leader-line labels. No visible text: no letters, numbers, headings, labels or symbols. These text and composition rules take priority over the visual direction and method guidance. Product facts and instructions are not visible copy. Output only the finished image.",
					References:    []imageagent.ImageSourceObservation{{AssetID: "source-1", SHA256: hex.EncodeToString(sum[:]), MediaType: "image/png", Bytes: int64(len(data)), Width: 1024, Height: 1024}},
					Quote:         metadata.ImageQuote(),
				},
			}
			var planningPoints int64
			if scenario.settleOriginalPlanning {
				slot.Recipe.Composition = "Show the actual clip holding cables on a desk edge."
				slot.Recipe.Prompt = strings.Replace(slot.Recipe.Prompt, "No visible text:", fmt.Sprintf("Composition direction for this image only: %q. Prefer this direction over general visual or method preferences within the confirmed product facts, reference, selected task, color and text constraints. No visible text:", slot.Recipe.Composition), 1)
				planningPoints = settleBailianForOriginalImageTask(t, commercial, seed.Identity, seed.MemberID, set.Autonomous, slot)
				require.Positive(t, planningPoints)
			}
			set.QuoteDigest, err = imageagent.ImageSetQuoteDigest(imageagent.Plan{Set: set, Slots: []imageagent.Slot{slot}})
			require.NoError(t, err)
			input := imageagent.SlotExecutionInput{RunID: seed.Identity.RunID, TenantID: seed.Identity.TenantID, UserID: seed.Identity.OwnerUserID,
				PlanRevision: 1, Attempt: 1, IdempotencyKey: "attempt", TargetPlatform: "product", Slot: slot, ImageSet: set, AssetCatalog: catalog,
				OrganizationIdentity: imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, RunID: seed.Identity.RunID,
					TenantID: seed.Identity.TenantID, UserID: seed.Identity.OwnerUserID, MemberID: seed.MemberID, BusinessTaskID: "task-" + seed.Identity.RunID}}
			fingerprint := imageagent.SlotExecutionFingerprint(input)
			if !recoverOutput {
				require.NoError(t, slotEffectV3IdentityWhere(owner.db.Model(&slotExternalEffectV3Record{}), seed.Identity).Update("input_fingerprint", fingerprint).Error)
			}
			resources, err := resourceadapter.NewGormImageGenerationRepository(commercial, resourceadapter.TransactionConfig{}, owner, generationPointTestAuth{})
			require.NoError(t, err)
			provider := &platformGRSaiFixture{t: t, source: data, result: imageagent.ProviderUsageImageResult{
				TaskID: "original-platform-task", Status: scenario.status, ResultURL: scenario.locator, Digest: hash,
			}}
			generation, err := imageagent.NewGenerationExecution(imageagent.GenerationExecutionDependencies{
				Facts: owner, Resources: resources, Authorizer: &generationExecutionAuth{}, MaxSourceBytes: 1024,
				AuthorizeDirectImageGeneration: func(_ context.Context, intent imageagent.GenerationIntent) error {
					require.True(t, scenario.direct)
					require.True(t, intent.UsesDirectSettlement())
					require.Zero(t, provider.dispatches)
					before, err := owner.ReadGenerationFact(ctx, seed.Identity)
					require.NoError(t, err)
					require.NotEmpty(t, before.Reservation.ReservationID)
					require.Equal(t, points, before.Reservation.Points)
					unfunded, err := imageagent.NewGenerationFact(intent)
					require.NoError(t, err)
					_, won, err := unfunded.BeginDispatch()
					require.ErrorIs(t, err, imageagent.ErrRevisionConflict)
					require.False(t, won)
					return resources.CheckGenerationDirectSpend(ctx, intent)
				},
				ReadMemberLimit: func(context.Context, string, string) (imageagent.GenerationMemberLimit, error) {
					return imageagent.GenerationMemberLimit{Version: 2, MonthStart: seed.MonthStart}, nil
				},
				ReadSourceBytes: func(context.Context, imageagent.SlotExecutionInput) ([]byte, error) { return data, nil },
				PrepareProvider: func(context.Context, imageagent.SlotExecutionInput, func(context.Context, imageagent.GenerationSuccess) error) (imageagent.PreparedGenerationProvider, error) {
					return imageagent.PreparedGenerationProvider{Metadata: metadata, ProviderUsage: provider}, nil
				},
				RevalidateProvider: func(context.Context, imageagent.SlotExecutionInput, imageagent.GenerationProviderMetadata) error {
					return nil
				},
				ReadAcceptedGRSaiImage: func(ctx context.Context, intent imageagent.GenerationIntent, taskID string) (imageagent.ProviderUsageImageResult, error) {
					require.True(t, metadata.ImageQuote().MatchesGenerationIntent(intent))
					return provider.LookupProductImage(ctx, taskID)
				},
				ReadProviderOutput: func(_ context.Context, _ imageagent.SlotExecutionInput, fact imageagent.GenerationFact) (imageagent.SlotGeneratedOutput, error) {
					require.True(t, fact.HasSuccessProof())
					require.Equal(t, points, fact.Settlement.Points)
					return imageagent.SlotGeneratedOutput{}, nil
				},
			})
			require.NoError(t, err)
			quote, err := generation.QuoteSlot(ctx, input, policy)
			require.NoError(t, err)
			expectedBudgetCost := int64(130_000)
			if scenario.direct {
				expectedBudgetCost = 0
			}
			require.Equal(t, expectedBudgetCost, quote.Maximum.CostMicros)
			reservation := imageagent.SlotEffectV3Reservation{
				Identity: seed.Identity, IdempotencyKey: input.IdempotencyKey, InputFingerprint: fingerprint, Policy: policy, Quote: quote,
			}
			if recoverOutput {
				encodedSet, err := json.Marshal(set)
				require.NoError(t, err)
				recipe, err := json.Marshal(slot.Recipe)
				require.NoError(t, err)
				facts, err := json.Marshal(catalog.ProductContext)
				require.NoError(t, err)
				require.NoError(t, owner.db.Model(&assetCatalogManifestRecord{}).Where("run_id = ?", seed.Identity.RunID).Update("product_context_json", facts).Error)
				require.NoError(t, owner.db.Model(&planRecord{}).Where("run_id = ? AND revision = ?", seed.Identity.RunID, seed.Identity.PlanRevision).Update("set_json", encodedSet).Error)
				require.NoError(t, owner.db.Model(&slotRecord{}).Where("run_id = ? AND id = ?", seed.Identity.RunID, seed.Identity.SlotID).Updates(map[string]any{
					"role": string(slot.Role), "brief": slot.Brief, "idempotency_key": slot.IdempotencyKey,
					"style_reference_ids": []byte("[]"), "recipe_json": recipe,
				}).Error)
				_, won, err := owner.ReserveSlotProviderV3(ctx, reservation)
				require.NoError(t, err)
				require.True(t, won)
			}
			generated, err := generation.GenerateQuotedSlot(ctx, input, quote)
			if scenario.settlement == "committed" && scenario.lateStatus == "" {
				require.NoError(t, err)
				require.Equal(t, expectedBudgetCost, generated.UsageReceipt.Actual.CostMicros)
			} else {
				require.Error(t, err)
			}
			fact, err := owner.ReadGenerationFact(ctx, seed.Identity)
			require.NoError(t, err)
			wantLookups := 1
			if scenario.lateStatus != "" {
				require.Equal(t, imageagent.GenerationUnknown, fact.State)
				require.Empty(t, fact.Settlement.State)
				require.NotEmpty(t, fact.Reservation.ReservationID)
				var held int64
				require.NoError(t, commercial.Raw("SELECT reserved FROM saas_organization_resource_buckets WHERE organization_id=?", seed.Identity.TenantID).Scan(&held).Error)
				require.Equal(t, points, held)
				provider.result.Status = scenario.lateStatus
				if scenario.lateStatus == "succeeded" {
					provider.result.ResultURL = "https://images.example.test/output.png"
					_, err := owner.MarkSlotProviderBudgetUnknownV3(ctx, reservation)
					require.NoError(t, err)
				}
				fact, err = generation.RecoverProviderUsage(ctx, input, fact)
				require.NoError(t, err)
				wantLookups++
			}
			if recoverOutput {
				manifest := v3StagingManifest()
				id := fact.Intent.Identity
				ownerKey, err := imageagent.ArtifactOwnerKey(id.OwnerUserID)
				require.NoError(t, err)
				manifest.Assets[0].ObjectKey = fmt.Sprintf("image-agent/staging/%s/%s/%s/%d/%s/%d/0-%s.png",
					id.TenantID, ownerKey, id.RunID, id.PlanRevision, id.SlotID, id.Attempt, manifest.Assets[0].SHA256)
				manifest.Assets[0].Width, manifest.Assets[0].Height = 1024, 1024
				manifest.Assets[0].ProviderReceiptID = provider.result.TaskID
				for replay := 0; replay < 2; replay++ {
					effect, err := owner.RecoverGenerationStaging(ctx, reservation, fact.Intent, fact.TerminalProofDigest(), manifest)
					require.NoError(t, err)
					require.Equal(t, imageagent.SlotEffectV3StagingPrepared, effect.Phase)
					if scenario.direct {
						require.Equal(t, imageagent.UsageCostUnavailable, effect.Receipt.CostBasis)
					} else {
						require.Equal(t, imageagent.UsageCostActual, effect.Receipt.CostBasis)
					}
					require.Equal(t, expectedBudgetCost, effect.Receipt.Actual.CostMicros)
					require.Equal(t, []string{provider.result.TaskID}, effect.Receipt.ProviderRequestIDs)
				}
			}
			require.Equal(t, scenario.settlement, fact.Settlement.State)
			if scenario.deny {
				require.Zero(t, provider.dispatches)
				require.Zero(t, provider.lookups)
			} else {
				require.Equal(t, 1, provider.dispatches)
				require.Equal(t, wantLookups, provider.lookups)
				require.Equal(t, provider.result.TaskID, fact.ProviderTask.ID)
			}
			if scenario.name == "direct-output" {
				// A pre-upgrade success has its original fingerprint, no hold
				// and a direct debit. It must remain readable on recovery.
				old := fact.Intent
				old.ReserveBeforeSend = false
				historic, err := imageagent.NewGenerationFact(old)
				require.NoError(t, err)
				require.NotEqual(t, fact.Fingerprint, historic.Fingerprint)
				historic.State, historic.Success, historic.ProviderTask = fact.State, fact.Success, fact.ProviderTask
				historic, err = historic.BindSettlement(imageagent.GenerationSettlementReceipt{
					SettlementVersion: old.SettlementVersion, UnitVersion: old.Billing.OfficialTariff.UnitVersion,
					IntentID: historic.IntentID, Fingerprint: historic.Fingerprint, ProofDigest: historic.TerminalProofDigest(),
					OperationID: "image-finalize:" + historic.IntentID, State: "committed", ActualMicropoints: points, Points: points,
				})
				require.NoError(t, err)
				require.NoError(t, historic.Validate())
			}
			if scenario.settlement == "" {
				require.Equal(t, imageagent.GenerationUnknown, fact.State)
				require.NotEmpty(t, fact.Reservation.ReservationID)
			} else {
				again, err := resources.FinalizeImageGeneration(ctx, seed.Identity)
				require.NoError(t, err)
				require.Equal(t, fact.Settlement, again)
			}
			if scenario.direct {
				require.True(t, fact.Intent.ReserveBeforeSend)
				if scenario.deny {
					require.Equal(t, imageagent.SlotPointsInsufficientCode, fact.NoEffectReason)
					require.Empty(t, fact.Reservation.ReservationID)
				} else {
					require.NotEmpty(t, fact.Reservation.ReservationID)
					require.Equal(t, fact.Reservation.ReservationID, fact.Settlement.ReservationID)
					require.Equal(t, points, fact.Settlement.ReservedMicropoints)
				}
				var held int64
				require.NoError(t, commercial.Raw("SELECT reserved FROM saas_organization_resource_buckets WHERE organization_id=?", seed.Identity.TenantID).Scan(&held).Error)
				require.Zero(t, held)
			}
			audit, err := resourceadapter.NewGormRepository(commercial, resourceadapter.TransactionConfig{})
			require.NoError(t, err)
			page, err := audit.ListImagePointDebits(ctx, seed.Identity.TenantID, seed.Identity.OwnerUserID, 10, nil)
			require.NoError(t, err)
			if fact.Settlement.Points > 0 {
				require.Len(t, page.Items, 1)
				item := page.Items[0]
				require.Equal(t, fact.IntentID, item.IntentID)
				require.Equal(t, seed.Identity.RunID, item.RunID)
				require.Equal(t, seed.MemberID, item.MemberID)
				require.Equal(t, metadata.PriceVersion, item.PriceVersion)
				require.Equal(t, fact.Settlement.Points, item.Points)
			} else {
				require.Empty(t, page.Items)
			}
			var consumed int64
			require.NoError(t, commercial.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id=?", seed.Identity.TenantID).Scan(&consumed).Error)
			require.Equal(t, planningPoints+fact.Settlement.Points, consumed)
			if scenario.settleOriginalPlanning {
				var debits int64
				require.NoError(t, commercial.Raw("SELECT count(*) FROM saas_organization_resource_events WHERE organization_id=? AND reserved_delta<0 AND reservation_id IS NOT NULL AND consumed_delta>0", seed.Identity.TenantID).Scan(&debits).Error)
				require.EqualValues(t, 2, debits, "the original vision invocation and original image slot each debit once")
				var holds int64
				require.NoError(t, commercial.Raw("SELECT count(*) FROM saas_organization_resource_reservations WHERE organization_id=?", seed.Identity.TenantID).Scan(&holds).Error)
				require.EqualValues(t, 2, holds)
				t.Logf("offline use for original task %s: vision=%d, Flare=%d micropoints; Flare sends=%d, lookups=%d",
					set.Autonomous.TaskID, planningPoints, fact.Settlement.Points, provider.dispatches, provider.lookups)
			}
			require.NoError(t, commercial.Raw("SELECT consumed FROM saas_organization_resource_buckets WHERE organization_id='tenant-b'").Scan(&consumed).Error)
			require.Zero(t, consumed)
		})
	}
}
