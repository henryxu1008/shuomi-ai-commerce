package imageagent_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/require"
)

type autonomousImageContextFixture struct {
	*setContextFixture
	deny bool
}

func (f *autonomousImageContextFixture) AuthorizeAutonomousImageRun(context.Context, imageagent.ExecutionIdentity, imageagent.RunProjection) error {
	if f.deny {
		return imageagent.ErrCommandBlocked
	}
	return nil
}

func TestAutonomousImageServiceSharesBudgetAndRejectsManualConfirmation(t *testing.T) {
	t.Run("retained listing source with a template", func(t *testing.T) { exerciseAutonomousOneImageGap(t, false, false) })
	t.Run("direct product source without a template", func(t *testing.T) { exerciseAutonomousOneImageGap(t, true, false) })
}

func TestAutonomousImageServiceStartsOneDirectGapForTheOriginalTask(t *testing.T) {
	exerciseAutonomousOneImageGap(t, true, true)
}

func exerciseAutonomousOneImageGap(t *testing.T, flexible, direct bool) {
	_, repository, workflow, config, contexts, quotes, ctx, input := imageSetServiceFixture(t)
	input.ContextKind = imageagent.ImageSourceListing
	input.Template = &agentconfig.TemplateRef{TemplateID: "0aa2f89e-1261-4db0-9221-c522a4893dc0", Revision: "1"}
	input.Route = &imageagent.ImageRouteSelection{BindingID: d.PlatformGRSaiProductImageBinding, RevisionID: strings.Repeat("c", 64)}
	if flexible {
		input.ContextKind = imageagent.ImageSourceOwnProduct
		input.Template = nil
	}
	contexts.preparation.Source.ContextKind, contexts.preparation.OwnProduct = input.ContextKind, true
	binding := aicapability.ScopedCommandID("uc-", "platform-image-fixture", "platform", "admin", "grsai")
	metadata := imageagent.GenerationProviderMetadata{
		Provider: "grsai", Model: aicapability.GRSaiFlareProductImageModel, Protocol: aicapability.GRSaiProductImageProtocol,
		BillingMode: aicapability.ModelPlatformPoints, ConfigurationVersion: input.Route.RevisionID,
		Points: 13_000_000, PriceVersion: "platform-grsai-price", CredentialReference: "grsai-key", ConnectionID: binding,
		RouteReference: d.PlatformGRSaiProductImageRouteReference(binding), ConfiguredMaximumReferences: 3,
	}
	metadata.Billing = imageagent.ImageBilling{
		OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: metadata.PriceVersion,
			FXVersion: "cny", Currency: "CNY", CNYMicrosPerCurrencyUnit: 1_000_000, Model: metadata.Model, Channel: aicapability.GRSaiPlatformImageChannel,
			UsageVersion: aicapability.GRSaiImageCountV1, Rates: aicapability.OfficialModelRates{OutputImagePerItem: 130_000}},
		BoundEvidenceVersion: aicapability.GRSaiProductImageProtocol,
		UsageBound:           aicapability.BillableModelUsage{MappingVersion: aicapability.GRSaiImageCountV1, Complete: true, OutputImageItems: 1},
	}
	quotes.quote = metadata.ImageQuote()
	authority := &autonomousImageContextFixture{setContextFixture: contexts}
	service, err := imageagent.NewService(repository, workflow, staticCatalogResolver{catalog: contexts.preparation.Catalog},
		imageagent.WithOrganizationScope(), imageagent.WithTenantStartGate(imageagent.TenantAllowlistStartGate{Enabled: true}),
		imageagent.WithImageSetDependencies(imageagent.ImageSetDependencies{PlatformDefaultEnabled: true, Configuration: config,
			Contexts: authority, Quotes: quotes, HardLimits: agentconfig.ImageRunLimits{UnitVersion: aicapability.AIPointMicrounitV1,
				Images: 32, Points: 25_000_000, ElapsedSeconds: 3600}}))
	require.NoError(t, err)

	basis := imageagent.ProductImagePlanningBasis{
		Goals:     []imageagent.ProductImageGoal{{ID: "identity", Group: "carousel", Purpose: "product_identity"}, {ID: "overview", Group: "detail", Purpose: "product_overview"}},
		Originals: []imageagent.PlanningOriginal{{ID: "source-1"}},
	}
	plan := imageagent.ProductImagePlan{Version: aicapability.ProductImagePlanningSchemaVersion,
		Slots: []imageagent.PlannedImageSlot{{GoalID: "identity", Action: "reuse", SourceID: "source-1"},
			{GoalID: "overview", Action: "generate", References: []string{"source-1"}, Composition: "Show the original product in a neutral setting.",
				Coverage: []imageagent.PlanningCoverage{{SourceID: "source-1", Fit: "unsuitable"}}}}}
	if flexible {
		basis.Goals = imageagent.FlexibleImageGoals(2)
		plan.Slots[0].GoalID, plan.Slots[0].Group, plan.Slots[0].Purpose = basis.Goals[0].ID, "carousel", "product_identity"
		plan.Slots[1].GoalID, plan.Slots[1].Group, plan.Slots[1].Purpose = basis.Goals[1].ID, "detail", "product_overview"
	}
	raw, err := json.Marshal(plan)
	require.NoError(t, err)
	outputHash := sha256.Sum256(raw)
	grant := imageagent.AutonomousImageGrant{TaskID: "11111111-1111-4111-8111-111111111111", GenerationKey: "99999999-9999-4999-8999-999999999999", IntentDigest: strings.Repeat("e", 64),
		PlanOutputDigest: hex.EncodeToString(outputHash[:]), RemainingMicropoints: 9_000_000, ExpiresUnix: time.Now().Add(time.Minute).Unix()}
	_, err = service.PrepareAutonomousImageSet(ctx, input, grant, raw, basis, aicapability.ProductImagePlanningSchemaVersion)
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	require.Empty(t, workflow.starts)
	require.Zero(t, config.admissions)

	// Start a new original task whose remaining budget covers the one gap.
	grant.TaskID = "77777777-7777-4777-8777-777777777777"
	grant.GenerationKey = "88888888-8888-4888-8888-888888888888"
	grant.RemainingMicropoints = 13_000_000
	if direct {
		grant.RemainingMicropoints = 0
		grant.SettlementVersion = imageagent.ImageGenerationDirectSettlementV1
	}
	prepared, err := service.PrepareAutonomousImageSet(ctx, input, grant, raw, basis, aicapability.ProductImagePlanningSchemaVersion)
	require.NoError(t, err)
	require.Len(t, prepared.Projection.Plan.Slots, 1)
	require.Equal(t, grant, *prepared.Projection.Plan.Set.Autonomous)
	require.Equal(t, basis.Goals[1].ID, prepared.Projection.Plan.Slots[0].ID)
	if flexible {
		require.Empty(t, config.snapshot.Template)
		require.NotNil(t, config.snapshot.Derived)
		require.Equal(t, grant.PlanOutputDigest, config.snapshot.Derived.PlanDigest)
		require.Equal(t, "product_overview", prepared.Projection.Plan.Slots[0].Recipe.Purpose)
	}
	require.Equal(t, "Show the original product in a neutral setting.", prepared.Projection.Plan.Slots[0].Recipe.Composition)
	manual := confirmSetInput(prepared)
	manual.ActionID = grant.ConfirmActionID()
	_, err = service.ConfirmImagePlan(ctx, manual)
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	authority.deny = true
	_, err = service.ConfirmAutonomousImagePlan(ctx, prepared)
	require.ErrorIs(t, err, imageagent.ErrCommandBlocked)
	require.Zero(t, config.admissions)
	authority.deny = false
	confirmed, err := service.ConfirmAutonomousImagePlan(ctx, prepared)
	require.NoError(t, err)
	require.EqualValues(t, 13_000_000, confirmed.Run.ImageAdmission.Command.Limits.Points)
	require.Equal(t, 1, confirmed.Run.Budget.MaxModelCalls)
	require.Len(t, workflow.starts, 1)

	execution, err := imageagent.ImageSetSlotExecutionInput(confirmed, basis.Goals[1].ID, 1)
	require.NoError(t, err)
	require.NoError(t, imageagent.ValidateImageSetExecution(execution))
	_, err = imageagent.ImageSlotGenerationInputDigest(execution)
	require.NoError(t, err)
	if direct {
		require.True(t, execution.ImageSet.Autonomous.UsesDirectSettlement())
		require.Zero(t, execution.ImageSet.Autonomous.RemainingMicropoints)
		changed := *execution.ImageSet.Autonomous
		changed.SettlementVersion = ""
		require.ErrorIs(t, changed.CheckQuote(13_000_000), imageagent.ErrCommandBlocked,
			"losing the bound direct settlement version must fail rather than use a legacy limit")
	} else {
		execution.ImageSet.Autonomous.RemainingMicropoints--
		require.ErrorIs(t, imageagent.ValidateImageSetExecution(execution), imageagent.ErrAutonomousImagePointsInsufficient)
	}

	resumed, err := service.ConfirmAutonomousImagePlan(ctx, prepared)
	require.NoError(t, err)
	require.Equal(t, confirmed.Run.ID, resumed.Run.ID)
	require.Equal(t, 1, config.admissions)
	require.Len(t, workflow.starts, 2, "the workflow start itself is retryable")
	require.Equal(t, workflow.starts[0].Run.ID, workflow.starts[1].Run.ID,
		"the workflow start is retried with the original workflow identity")
}
