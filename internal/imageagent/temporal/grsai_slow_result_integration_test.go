//go:build integration

package temporal

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/testsuite"
	sdkworker "go.temporal.io/sdk/worker"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestGRSaiFourImageSetResumesSlowOriginalAfterWorkerRestart(t *testing.T) {
	if os.Getenv("GRSAI_SLOW_TEMPORAL_TEST") != "1" {
		t.Skip("requires an isolated Temporal dev server")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	server, err := testsuite.StartDevServer(ctx, testsuite.DevServerOptions{CachedDownload: testsuite.CachedDownload{Version: "default"}, LogLevel: "error"})
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, server.Stop()) })

	var photo bytes.Buffer
	require.NoError(t, png.Encode(&photo, image.NewNRGBA(image.Rect(0, 0, 1024, 1024))))
	metadata := ownedImageMetadata()
	db, err := gorm.Open(sqlite.Open(filepath.Join(t.TempDir(), "image.db")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, err)
	pool, err := db.DB()
	require.NoError(t, err)
	// The two worker queues share SQLite in this fixture. Serialize database
	// connections to avoid SQLite upgrade locks during concurrent activities.
	pool.SetMaxOpenConns(1)
	a, repo, input := prepareImageSetPersistenceFixture(t, db, photo.Bytes(), true, metadata, func(plan *imageagent.Plan) {
		for i := 2; i < 4; i++ {
			detail := plan.Slots[1]
			detail.ID = fmt.Sprintf("detail-%d", i)
			detail.IdempotencyKey = detail.ID
			detail.Recipe = imageagent.CloneImageSlotRecipe(detail.Recipe)
			detail.Recipe.Placement.Order = i
			plan.Slots = append(plan.Slots, detail)
		}
	})
	scope := imageagent.ScopeForRun(imageagent.Run{ID: input.RunID, TenantID: input.Identity.TenantID, UserID: input.Identity.UserID})
	prepared, err := repo.GetProjection(ctx, scope)
	require.NoError(t, err)
	policy, err := prepared.Run.Budget.Policy()
	require.NoError(t, err)
	facts := repo.(imageagent.GenerationFactRepository)
	var countsMu sync.Mutex
	dispatches, lookups := map[string]int{}, map[string]int{}
	generation, err := imageagent.NewGenerationExecution(imageagent.GenerationExecutionDependencies{
		Facts: facts, Resources: struct{ imageagent.GenerationResources }{}, Authorizer: allowGenerationExecution{},
		ReadMemberLimit: func(context.Context, string, string) (imageagent.GenerationMemberLimit, error) {
			return imageagent.GenerationMemberLimit{}, fmt.Errorf("unexpected platform billing")
		},
		ReadSourceBytes: func(_ context.Context, in imageagent.SlotExecutionInput) ([]byte, error) {
			if in.Slot.SourceAssetIDs[0] == "source-2" {
				return ownedDetailReference(t), nil
			}
			return photo.Bytes(), nil
		},
		PrepareProvider: func(_ context.Context, in imageagent.SlotExecutionInput, _ func(context.Context, imageagent.GenerationSuccess) error) (imageagent.PreparedGenerationProvider, error) {
			task := "14-" + in.Slot.ID
			return imageagent.PreparedGenerationProvider{Metadata: metadata, ProviderUsage: isolatedOwnedImageTasks{
				start: func(string, []byte) (string, error) {
					countsMu.Lock()
					defer countsMu.Unlock()
					dispatches[task]++
					return task, nil
				},
				lookup: func(id string) (imageagent.ProviderUsageImageResult, error) {
					countsMu.Lock()
					defer countsMu.Unlock()
					if task != id {
						return imageagent.ProviderUsageImageResult{}, fmt.Errorf("unexpected task %s", id)
					}
					lookups[id]++
					if in.Slot.ID == input.Slot.ID && lookups[id] == 1 {
						return imageagent.ProviderUsageImageResult{}, context.DeadlineExceeded
					}
					if in.Slot.ID == input.Slot.ID && lookups[id] == 2 {
						return imageagent.ProviderUsageImageResult{TaskID: id, Status: "running"}, nil
					}
					return imageagent.ProviderUsageImageResult{TaskID: id, Status: "succeeded", ResultURL: "https://images.example.org/candidate.png", Digest: strings.Repeat("d", 64)}, nil
				},
			}}, nil
		},
		RevalidateProvider: func(context.Context, imageagent.SlotExecutionInput, imageagent.GenerationProviderMetadata) error {
			return nil
		},
		MaxSourceBytes: 3 << 20,
		ReadProviderOutput: func(_ context.Context, in imageagent.SlotExecutionInput, fact imageagent.GenerationFact) (imageagent.SlotGeneratedOutput, error) {
			return imageagent.SlotGeneratedOutput{SlotID: in.Slot.ID, Attempt: in.Attempt, SourceAssetID: in.Slot.SourceAssetIDs[0],
				Assets: []imageagent.GeneratedAsset{{Bytes: photo.Bytes(), ContentType: "image/png", Width: 1024, Height: 1024,
					Operations: []string{"render_source_edit"}, ProviderReceiptID: fact.ProviderTask.ID}}}, nil
		},
	})
	require.NoError(t, err)
	recovery, err := imageagent.NewGenerationRecovery(repo.(imageagent.GenerationRecoveryFacts), struct {
		imageagent.GenerationFinalizationResource
	}{})
	require.NoError(t, err)
	a.generationRecovery = recovery
	a.generationOutputRecovery = generation.ReadGenerationOutput
	a.stagedSlotExecutor = isolatedOwnedImageExecutor{generation, &recordingStagedExecutor{mutateResult: func(result *imageagent.SlotExecutionResult) {
		for i := range result.Candidates {
			result.Candidates[i].AssetID = result.SlotID + "-candidate"
			result.Candidates[i].Width, result.Candidates[i].Height = 1024, 1024
			result.Candidates[i].Operations = []string{"render_source_edit"}
		}
	}}}

	startWorker := func(identity string) func() {
		w := sdkworker.New(server.Client(), OrganizationTaskQueue, sdkworker.Options{Identity: identity, MaxConcurrentActivityExecutionSize: 1})
		require.NoError(t, RegisterWorkerForMode(w, a, WorkerWireModeOrganization))
		require.NoError(t, w.Start())
		short := sdkworker.New(server.Client(), imageCancellationTaskQueue, sdkworker.Options{Identity: identity + "-projection"})
		registerCancellationActivities(short, a)
		require.NoError(t, short.Start())
		var once sync.Once
		stop := func() { once.Do(func() { w.Stop(); short.Stop() }) }
		t.Cleanup(stop)
		return stop
	}
	stop := startWorker("original-image-workers")
	id := scopedWorkflowID(input.Identity, input.RunID)
	_, err = server.Client().ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: id, TaskQueue: OrganizationTaskQueue}, organizationWorkflowName, WorkflowInput{
		RunID: input.RunID, Identity: input.Identity, Plan: prepared.Plan, AssetCatalog: input.AssetCatalog, Mode: imageagent.RunModeManual,
		TargetPlatform: "product", WaitForCommands: true, ImageAdmission: prepared.Run.ImageAdmission, MaxConcurrentSlots: 4,
		StartedAt: prepared.Run.StartedAt, DeadlineAt: prepared.Run.ImageAdmission.Deadline, BudgetPolicy: policy,
	})
	require.NoError(t, err)
	childID := childWorkflowID(slotChildIdentity{RunID: input.RunID, Identity: input.Identity, PlanRevision: 1, Slot: input.Slot, Attempt: 1, AssetCatalog: input.AssetCatalog})
	require.Eventually(t, func() bool {
		history := server.Client().GetWorkflowHistory(ctx, childID, "", false, enums.HISTORY_EVENT_FILTER_TYPE_ALL_EVENT)
		for history.HasNext() {
			event, err := history.Next()
			if err != nil {
				return false
			}
			if event.EventType == enums.EVENT_TYPE_TIMER_STARTED {
				return true
			}
		}
		return false
	}, 10*time.Second, 200*time.Millisecond, "the original child recorded its durable lookup timer")
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		current, err := repo.GetProjection(ctx, scope)
		if !assert.NoError(collect, err) {
			return
		}
		for _, slot := range current.Slots {
			if slot.Slot.ID != input.Slot.ID {
				assert.Equal(collect, imageagent.SlotStatusAccepted, slot.Slot.Status, "slot %s", slot.Slot.ID)
			}
		}
	}, 5*time.Second, 100*time.Millisecond, "the three fast candidates were ready before replacing the workers")
	stop()
	before, err := repo.GetProjection(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, imageagent.RunStatusExecuting, before.Run.Status)
	startWorker("restarted-image-workers")
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		latest, err := repo.GetProjection(ctx, scope)
		if assert.NoError(collect, err) {
			assert.Equal(collect, imageagent.RunStatusAwaitingFinalApproval, latest.Run.Status, "block: %+v; slots: %+v", latest.Run.Block, latest.Slots)
		}
	}, 35*time.Second, 200*time.Millisecond)
	latest, err := repo.GetProjection(ctx, scope)
	require.NoError(t, err)
	require.Len(t, latest.Slots, 4)
	for i, slot := range latest.Slots {
		require.Equal(t, imageagent.SlotStatusAccepted, slot.Slot.Status)
		require.Len(t, slot.Candidates, 1)
		require.Equal(t, 1, slot.Attempt)
		if slot.Slot.ID != input.Slot.ID {
			require.Equal(t, before.Slots[i].Candidates, slot.Candidates)
		}
		fact, err := facts.ReadGenerationFact(ctx, imageagent.SlotExternalEffectIdentity{
			RunScope: scope, PlanRevision: 1, SlotID: slot.Slot.ID, Attempt: slot.Attempt,
		})
		require.NoError(t, err)
		require.Equal(t, "14-"+slot.Slot.ID, fact.ProviderTask.ID)
		require.EqualValues(t, 1, fact.Success.ProviderImageCount)
		require.Empty(t, fact.Reservation)
		require.Empty(t, fact.Settlement)
	}
	countsMu.Lock()
	defer countsMu.Unlock()
	require.Len(t, dispatches, 4)
	for task, count := range dispatches {
		require.Equal(t, 1, count)
		if task == "14-"+input.Slot.ID {
			require.Equal(t, 3, lookups[task])
		} else {
			require.Equal(t, 1, lookups[task])
		}
	}
}
