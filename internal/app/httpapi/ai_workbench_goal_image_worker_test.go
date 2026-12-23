package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/assetpublication"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/objectstore"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	imagetools "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/tools"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
	sdkactivity "go.temporal.io/sdk/activity"
	sdkclient "go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
	"gorm.io/gorm"
)

type goalImageProviderFixture struct {
	t              *testing.T
	id             imageagent.ExecutionIdentity
	source, output []byte
	sends, reads   int
}

func (p *goalImageProviderFixture) AuthorizeExecution(_ context.Context, id imageagent.ExecutionIdentity) error {
	if id.ScopeProtocol != p.id.ScopeProtocol || id.TenantID != p.id.TenantID || id.MemberID != p.id.MemberID || id.UserID != p.id.UserID || id.RunID != p.id.RunID || id.BusinessTaskID != p.id.BusinessTaskID {
		return imageagent.ErrIdentityRequired
	}
	return nil
}
func (p *goalImageProviderFixture) AuthorizeImageGeneration(_ context.Context, intent imageagent.GenerationIntent) error {
	if intent.Identity.TenantID != p.id.TenantID || intent.Identity.OwnerUserID != p.id.UserID || intent.Identity.RunID != p.id.RunID || intent.MemberID != p.id.MemberID {
		return imageagent.ErrIdentityRequired
	}
	return nil
}
func (p *goalImageProviderFixture) StartProductImage(_ context.Context, prompt string, sources ...[]byte) (string, error) {
	p.sends++
	require.Equal(p.t, 1, p.sends)
	require.NotEmpty(p.t, prompt)
	require.Equal(p.t, [][]byte{p.source}, sources)
	return "fixture-main-" + p.id.RunID, nil
}
func (p *goalImageProviderFixture) LookupProductImage(_ context.Context, task string) (imageagent.ProviderUsageImageResult, error) {
	p.reads++
	require.Equal(p.t, "fixture-main-"+p.id.RunID, task)
	return imageagent.ProviderUsageImageResult{TaskID: task, Status: "succeeded", ResultURL: "https://provider.invalid/main.png", Digest: goalImageHash(p.output)}, nil
}
func (w *goalEditWorkflow) ApproveResults(ctx context.Context, command imageagent.ApproveResultsCommand) error {
	if w.approve == nil {
		return imageagent.ErrCommandBlocked
	}
	return w.approve(ctx, command)
}

// Tests the production generation, slot effect, settlement and candidate owners
// with real persisted facts but an in-process worker transport and synthetic provider.
func finishGoalEditWorker(t *testing.T, ctx context.Context, w *goalEditWorkflow, repo imageagent.Repository, db *gorm.DB, objects *chain1ObjectStore, original []byte, selections *asset.ImageSetService) []byte {
	t.Helper()
	start := w.start
	id := start.Identity
	scope := imageagent.ScopeForRun(start.Run)
	current, err := repo.GetProjection(ctx, scope)
	require.NoError(t, err)
	require.Len(t, current.Plan.Slots, 1)
	slot := current.Plan.Slots[0]
	provider := &goalImageProviderFixture{t: t, id: id, source: original, output: goalImagePhoto(t, 99)}
	require.NotEqual(t, goalImageHash(original), goalImageHash(provider.output))
	require.NoError(t, resourceadapter.AutoMigrate(db))
	// Separate synthetic accounting credit, only in the isolated fixture DB.
	require.NoError(t, db.Exec("INSERT INTO saas_organization_resource_buckets (quantity_unit,organization_id,resource_type,available,reserved,consumed,created_at,updated_at) VALUES ('ai-micropoint-v1',?,'ai_point',?,0,0,now(),now()) ON CONFLICT DO NOTHING", id.TenantID, int64(100_000_000)).Error)
	limits, err := resourceadapter.NewGormMemberLimitRepository(db, resourceadapter.TransactionConfig{})
	require.NoError(t, err)
	limit, limErr := limits.ReadMonthlyLimit(ctx, id.TenantID, id.MemberID)
	if limErr != nil || limit.Version == 0 {
		_, err := limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{OrganizationID: id.TenantID, MemberID: id.MemberID, ActorID: id.UserID, OperationID: "goal-main-fixture-member-limit", UnitVersion: aicapability.AIPointMicrounitV1, Target: 100_000_000})
		require.NoError(t, err)
	}
	facts := repo.(imageagent.GenerationFactRepository)
	resources, err := resourceadapter.NewGormImageGenerationRepository(db, resourceadapter.TransactionConfig{}, facts, provider)
	require.NoError(t, err)
	q := slot.Recipe.Quote
	type pointBalance struct{ Available, Reserved, Consumed int64 }
	readBalance := func() pointBalance {
		var b pointBalance
		require.NoError(t, db.Raw("SELECT available,reserved,consumed FROM saas_organization_resource_buckets WHERE organization_id=? AND resource_type='ai_point'", id.TenantID).Scan(&b).Error)
		return b
	}
	initialBalance := readBalance()
	require.GreaterOrEqual(t, initialBalance.Available, q.Points)
	metadata := imageagent.GenerationProviderMetadata{Billing: q.Billing, Provider: q.Provider, Model: q.Model, Protocol: q.Protocol, RouteReference: q.RouteReference, CredentialReference: q.CredentialReference, ConfigurationVersion: q.ConfigurationVersion, PromptVersion: slot.Recipe.PromptVersion, PriceVersion: q.PriceVersion, Points: q.Points, BillingMode: q.BillingMode, ConnectionID: q.ConnectionID, ConfiguredMaximumReferences: q.ConfiguredMaximumReferences}
	engine, err := imageagent.NewGenerationExecution(imageagent.GenerationExecutionDependencies{
		Facts: facts, Resources: resources, Authorizer: provider, MaxSourceBytes: 4 << 20,
		ReadMemberLimit: func(ctx context.Context, org, member string) (imageagent.GenerationMemberLimit, error) {
			v, e := limits.ReadMonthlyLimit(ctx, org, member)
			return imageagent.GenerationMemberLimit{Version: v.Version, MonthStart: v.MonthStart}, e
		},
		ReadSourceBytes: func(_ context.Context, in imageagent.SlotExecutionInput) ([]byte, error) {
			if len(in.Slot.SourceAssetIDs) != 1 || in.Slot.SourceAssetIDs[0] != slot.SourceAssetIDs[0] {
				return nil, imageagent.ErrIdentityRequired
			}
			return original, nil
		},
		PrepareProvider: func(context.Context, imageagent.SlotExecutionInput, func(context.Context, imageagent.GenerationSuccess) error) (imageagent.PreparedGenerationProvider, error) {
			return imageagent.PreparedGenerationProvider{Metadata: metadata, ProviderUsage: provider}, nil
		},
		RevalidateProvider: func(_ context.Context, _ imageagent.SlotExecutionInput, m imageagent.GenerationProviderMetadata) error {
			if m.ImageQuote() != q {
				return imageagent.ErrRevisionConflict
			}
			return nil
		},
		ReadAcceptedGRSaiImage: func(ctx context.Context, intent imageagent.GenerationIntent, task string) (imageagent.ProviderUsageImageResult, error) {
			if !q.MatchesGenerationIntent(intent) {
				return imageagent.ProviderUsageImageResult{}, imageagent.ErrRevisionConflict
			}
			return provider.LookupProductImage(ctx, task)
		},
		ReadProviderOutput: func(_ context.Context, in imageagent.SlotExecutionInput, f imageagent.GenerationFact) (imageagent.SlotGeneratedOutput, error) {
			require.Equal(t, imageagent.GenerationSucceeded, f.State)
			require.Equal(t, "fixture-main-"+id.RunID, f.ProviderTask.ID)
			return imageagent.SlotGeneratedOutput{SlotID: in.Slot.ID, Attempt: in.Attempt, SourceAssetID: in.Slot.SourceAssetIDs[0], Assets: []imageagent.GeneratedAsset{{Bytes: provider.output, ContentType: "image/png", Width: 1024, Height: 1024, Operations: []string{"render_source_edit"}, ProviderReceiptID: f.ProviderTask.ID}}}, nil
		},
	})
	require.NoError(t, err)
	recovery, err := imageagent.NewGenerationRecovery(repo.(imageagent.GenerationRecoveryFacts), resources)
	require.NoError(t, err)
	artifacts, err := objectstore.NewDurableArtifactStore(objects, objectstore.DurableArtifactStoreConfig{MaxArtifactBytes: 4 << 20, OperationTimeout: time.Second})
	require.NoError(t, err)
	assetRepo, err := assetstore.NewRepository(db)
	require.NoError(t, err)
	publisher, err := assetpublication.NewImageSetPublisher(repo, selections)
	require.NoError(t, err)
	capacity, _ := imageapp.NewConfigurationCapacity(8)
	activity, err := imagetemporal.NewActivities(imagetemporal.ActivityDependencies{ConfigurationCapacity: capacity, Repository: repo, ExecutionAuthorizer: provider, StagedSlotExecutor: goalImageExecutor{engine, imagetools.NewImageSetResultBuilder()}, ArtifactStore: artifacts, ImageSetPublisher: publisher, ImageSetApprovals: assetRepo.(asset.ApprovalCommitReader), GenerationRecovery: recovery, GenerationOutputRecovery: engine.ReadGenerationOutput})
	require.NoError(t, err)
	policy, err := current.Run.Budget.Policy()
	require.NoError(t, err)
	var suite testsuite.WorkflowTestSuite
	env := suite.NewTestWorkflowEnvironment()
	env.SetTestTimeout(30 * time.Second)
	env.SetStartWorkflowOptions(sdkclient.StartWorkflowOptions{TaskQueue: imagetemporal.OrganizationTaskQueue})
	env.RegisterActivityWithOptions(activity.ExecuteSlotV3, sdkactivity.RegisterOptions{Name: "fixture-goal-execute"})
	deadline := current.Run.ImageAdmission.Deadline
	env.ExecuteWorkflow(imagetemporal.ImageSlotWorkflowV3, imagetemporal.SlotWorkflowV3Input{ImageSet: current.Plan.Set, RunID: id.RunID, TargetPlatform: current.Run.TargetPlatform, Identity: id, PlanRevision: current.Plan.Revision, Slot: slot, Attempt: 1, AssetCatalog: current.AssetCatalog, ExecuteActivityName: "fixture-goal-execute", ExternalEffectFinalization: true, BudgetAuthorization: true, BudgetPolicy: policy, DeadlineAt: deadline, LifecycleDeadlineAt: deadline})
	require.NoError(t, env.GetWorkflowError())
	var result imagetemporal.SlotWorkflowV3Result
	require.NoError(t, env.GetWorkflowResult(&result))
	require.Equal(t, imageagent.SlotStatusAccepted, result.Status, "%+v", result)
	stored, err := activity.PersistImageSetSlotResult(ctx, imagetemporal.PersistSlotResultV3ActivityInput{RunID: id.RunID, Identity: id, PlanRevision: current.Plan.Revision, AttemptKey: imageagent.SlotAttemptKey(current.Plan.Revision, slot, 1), Result: result})
	require.NoError(t, err)
	require.Equal(t, imageagent.SlotStatusAccepted, stored.Slot.Status)
	require.Len(t, stored.Candidates, 1)
	effectID := imageagent.SlotExternalEffectIdentity{RunScope: scope, PlanRevision: current.Plan.Revision, SlotID: slot.ID, Attempt: 1}
	generation, err := facts.ReadGenerationFact(ctx, effectID)
	require.NoError(t, err)
	require.Equal(t, imageagent.GenerationSucceeded, generation.State)
	require.Equal(t, q.Points, generation.Settlement.Points)
	require.NotEmpty(t, generation.Settlement.ProofDigest)
	require.NotNil(t, stored.Closure)
	require.Equal(t, generation.Settlement.ProofDigest, stored.Closure.SettlementProofDigest)
	require.Equal(t, q.Points, stored.Closure.Points)
	finalBalance := readBalance()
	require.Equal(t, initialBalance.Available-q.Points, finalBalance.Available)
	require.Equal(t, initialBalance.Reserved, finalBalance.Reserved)
	require.Equal(t, initialBalance.Consumed+q.Points, finalBalance.Consumed)
	published := stored.Candidates[0].DurableAsset
	require.Equal(t, goalImageHash(provider.output), published.SHA256)
	material, _, err := objects.ReadObject(ctx, published.ObjectKey, 4<<20)
	require.NoError(t, err)
	require.Equal(t, provider.output, material)
	current, err = repo.GetProjection(ctx, scope)
	require.NoError(t, err)
	digest, err := imageagent.ImageSetResultDigest(current.Plan, current.Slots, current.RecoverableEffects)
	require.NoError(t, err)
	runResult := imagetemporal.WorkflowResult{Status: imageagent.RunStatusAwaitingFinalApproval, Plan: current.Plan, Slots: current.Slots, ResultDigest: digest, CommandIngress: current.CommandIngress}
	require.NoError(t, activity.PersistRunState(ctx, imagetemporal.PersistRunStateActivityInput{RunID: id.RunID, Identity: id, PlanRevision: current.Plan.Revision, Projection: runResult, CurrentNode: "approve_results", CommitID: "fixture-await-human"}))
	require.Equal(t, 1, provider.sends)
	require.Equal(t, 1, provider.reads)
	w.approve = func(ctx context.Context, c imageagent.ApproveResultsCommand) error {
		if c.Selection == nil || c.RunID != id.RunID || c.ResultDigest != digest {
			return imageagent.ErrRevisionConflict
		}
		p, err := repo.GetProjection(ctx, scope)
		if err != nil {
			return err
		}
		if p.Run.Status == imageagent.RunStatusCompleted {
			commit, err := assetRepo.(asset.ApprovalCommitReader).ReadApprovalCommit(ctx, id.TenantID, c.ActionID)
			if err != nil {
				return err
			}
			if commit.ImageSet == nil || commit.ImageSet.Digest != c.Selection.SelectionDigest || commit.ImageSet.RequestDigest != asset.ImageSetRequestDigest(*c.Selection) {
				return imageagent.ErrRevisionConflict
			}
			return nil
		}
		if p.Run.Status != imageagent.RunStatusAwaitingFinalApproval {
			return imageagent.ErrCommandBlocked
		}
		receipt := &imageagent.PendingCommandReceipt{ActionID: c.ActionID, Kind: "approve_results", Phase: "approval.publish", Status: "pending", PlanRevision: c.PlanRevision, Attempt: 1, SelectionDigest: c.Selection.SelectionDigest, ResultDigest: c.ResultDigest}
		pending := imagetemporal.PersistPendingCommandActivityInput{RunID: id.RunID, Identity: c.Identity, Receipt: receipt, CommitID: "fixture-approval:" + c.ActionID, CommandIngress: p.CommandIngress}
		if err = activity.PersistPendingCommand(ctx, pending); err != nil {
			return fmt.Errorf("pending approval: %w", err)
		}
		receipt.Phase = imageagent.ImageSetApprovalPublicationStarted
		pending.CommitID += ":started"
		if err = activity.PersistPendingCommand(ctx, pending); err != nil {
			return fmt.Errorf("pending publication: %w", err)
		}
		if err = activity.PublishApprovedImageSet(ctx, imagetemporal.PublishImageSetActivityInput{RunID: id.RunID, Identity: c.Identity, PlanRevision: c.PlanRevision, ResultDigest: c.ResultDigest, Selection: *c.Selection}); err != nil {
			return fmt.Errorf("publish selection: %w", err)
		}
		completed := runResult
		completed.Status = imageagent.RunStatusCompleted
		return activity.PersistRunState(ctx, imagetemporal.PersistRunStateActivityInput{RunID: id.RunID, Identity: c.Identity, PlanRevision: c.PlanRevision, Projection: completed, CurrentNode: "complete", CommitID: "fixture-complete:" + c.ActionID})
	}
	return provider.output
}

type goalImageExecutor struct {
	*imageagent.GenerationExecution
	*imagetools.ImageResultBuilder
}

func (goalImageExecutor) GenerateSlot(context.Context, imageagent.SlotExecutionInput) (imageagent.SlotGeneratedOutput, error) {
	return imageagent.SlotGeneratedOutput{}, imageagent.ErrCommandBlocked
}
func goalImageHash(b []byte) string { hash := sha256.Sum256(b); return hex.EncodeToString(hash[:]) }
func goalImagePhoto(t *testing.T, value uint8) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 1024, 1024))
	img.SetNRGBA(512, 512, color.NRGBA{R: value, A: 255})
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, img))
	return b.Bytes()
}
