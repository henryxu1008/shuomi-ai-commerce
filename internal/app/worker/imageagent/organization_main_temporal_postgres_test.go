package imageagentworker

import (
	"context"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	imagestore "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/store"
	imagetemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent/temporal"
	platformtemporal "github.com/henryxu1008/shuomi-ai-commerce/internal/runtimeinfra/temporal"

	"github.com/google/uuid"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	commercialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/commercialbilling"
	"github.com/sirupsen/logrus"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestOrganizationWorkerRealTemporalUnpricedGenerationDoesNotReserveOrDispatch(t *testing.T) {
	address := os.Getenv("ISSUE487_TEMPORAL_ADDRESS")
	if address == "" {
		t.Skip("requires isolated Temporal ISSUE487_TEMPORAL_ADDRESS")
	}
	db := admissionPostgres(t)
	require.NoError(t, imagestore.AutoMigrateOrganizationScope(db))
	// admissionPostgres already created the ledger in this isolated schema.
	// The worker verifies the commercial owner's public schema even when
	// storage billing is disabled. The application schema is not that owner.
	pg, err := tcpostgres.Run(t.Context(), "postgres:16-alpine", tcpostgres.WithDatabase("worker_funds"), tcpostgres.WithUsername("fixture"), tcpostgres.WithPassword("isolated-worker-fixture"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pg.Terminate(context.Background())) })
	dsn, err := pg.ConnectionString(t.Context(), "sslmode=disable")
	require.NoError(t, err)
	funds, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	pool, err := funds.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, commercialstore.AutoMigrate(funds))
	require.NoError(t, resourceadapter.AutoMigrate(funds))
	var providerCalls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { providerCalls.Add(1) }))
	defer provider.Close()
	// No model-bound/member credential table exists in the new image owner.

	cfg := &config.Config{Database: &config.DatabaseConfig{}, CommercialOwnerDatabase: &config.DatabaseConfig{Host: "isolated-fixture", Port: 5432, Database: "commercial", User: "commercial_owner_runtime"}}
	cfg.ImageAgent.ArtifactStore = durableArtifactStoreConfig("aws", true)
	resolver := imageAgentWorkerDependencyResolver{
		LoadConfig: func(string) (*config.Config, error) { return cfg, nil },
		// This unpriced-generation fixture injects pools; runtime-role SQL is
		// covered separately and is not claimed by this Temporal test.
		VerifyResourceRuntime: func(context.Context, *gorm.DB) error { return nil },
		OpenDB: func(c *config.DatabaseConfig) (*gorm.DB, error) {
			if c == cfg.CommercialOwnerDatabase {
				return funds, nil
			}
			require.Same(t, cfg.Database, c)
			return db, nil
		},
		CloseDB: func(*config.DatabaseConfig, *gorm.DB) error { return nil },
		BuildOrganizationAuthorizer: func(*config.Config) (imageagent.ExecutionAuthorizer, error) {
			return admissionExactAuthorizer{}, nil
		},
		BuildArtifactStore: func(*config.Config, imageAgentArtifactTiming) (imagetemporal.DurableArtifactStore, error) {
			return stubWorkerArtifactStore{}, nil
		},
	}
	dependencies, closeDependencies, err := resolveImageAgentTemporalDependenciesForMode("controlled", logrus.New(), imagetemporal.WorkerWireModeOrganization, resolver)
	require.NoError(t, err)
	defer closeDependencies()
	require.IsType(t, SourceMainExecutor{}, dependencies.StagedSlotExecutor)
	repository := dependencies.Repository
	runID := "run487-" + uuid.NewString()[:8]
	policyContext := imageagent.ImagePolicyContext{Country: "zz", Family: "default", SceneCategory: "general"}
	budget := imageagent.Budget{MaxImages: 1, EnabledLimits: imageagent.BudgetLimitImages}
	run := imageagent.Run{ID: runID, ScopeProtocol: imageagent.OrganizationScopeProtocol, BusinessTaskID: "catalog-receipt-1", TenantID: "org-1", UserID: "actor-1", MemberID: "member-1", Mode: imageagent.RunModeManual, TargetPlatform: "product", ImagePolicyContext: policyContext, IdempotencyKey: "start-" + runID, Status: imageagent.RunStatusExecuting, ActivePlanRevision: 1, Version: 1, Budget: budget, MaxConcurrentSlots: 1, StartedAt: time.Now().UTC()}
	plan := imageagent.Plan{Revision: 1, IdempotencyKey: "plan-" + runID, SourceAssetIDs: []string{"catalog-image-1"}, CreatedBy: run.UserID, Slots: []imageagent.Slot{{ID: "main-1", Role: imageagent.SlotRoleMain, Status: imageagent.SlotStatusPending, SourceAssetIDs: []string{"catalog-image-1"}, IdempotencyKey: "slot-" + runID}}}
	catalog, err := imageagent.NormalizeAssetCatalog(imageagent.AssetCatalog{ProductContext: imageagent.ProductContextRef{ProductID: "product-1", Title: "Controlled product", SourceSnapshotVersion: 1}, Assets: []imageagent.AuthorizedAsset{{ID: "catalog-image-1", Type: imageagent.AuthorizedAssetSource, URL: "https://source.example/product.png", Width: 1200, Height: 1200}}})
	require.NoError(t, err)
	scope := imageagent.ScopeForRun(run)
	_, err = repository.InitializeRun(context.Background(), imageagent.ProjectionInitialization{Scope: scope, Run: run, Plan: plan, Catalog: catalog, Snapshot: imageagent.RunProjection{Run: run, Plan: plan}, CommitID: "start:" + run.IdempotencyKey, EventType: "run.initialized", EventPayload: []byte(`{}`)})
	require.NoError(t, err)
	activities, err := imagetemporal.NewActivities(imagetemporal.ActivityDependencies{Repository: repository, PublisherV3: dependencies.PublisherV3, StagedSlotExecutor: dependencies.StagedSlotExecutor, ArtifactStore: dependencies.ArtifactStore, ExecutionAuthorizer: dependencies.ExecutionAuthorizer})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	client, closeClient, err := platformtemporal.Dial(ctx, platformtemporal.Config{Address: address, Namespace: "default"})
	require.NoError(t, err)
	defer closeClient()
	worker, err := imagetemporal.NewWorker(imagetemporal.WorkerConfig{Client: client, Activities: activities, WireMode: imagetemporal.WorkerWireModeOrganization})
	require.NoError(t, err)
	require.NoError(t, worker.Start())
	defer worker.Stop()
	identity := imageagent.ExecutionIdentity{ScopeProtocol: run.ScopeProtocol, RunID: run.ID, TenantID: run.TenantID, UserID: run.UserID, MemberID: run.MemberID, BusinessTaskID: run.BusinessTaskID}
	workflowID := "organization-v1:" + base64.RawURLEncoding.EncodeToString([]byte(run.TenantID)) + ":" + base64.RawURLEncoding.EncodeToString([]byte(run.UserID)) + ":" + base64.RawURLEncoding.EncodeToString([]byte(run.ID))
	err = imagetemporal.NewOrganizationClient(client).StartManual(ctx, imageagent.WorkflowStart{Run: run, Identity: identity, Plan: plan, AssetCatalog: catalog})
	require.NoError(t, err)
	defer func() {
		_ = client.TerminateWorkflow(context.Background(), workflowID, "", "controlled isolated test cleanup")
	}()
	effectIdentity := imageagent.SlotExternalEffectIdentity{RunScope: scope, PlanRevision: 1, SlotID: "main-1", Attempt: 1}
	for {
		projection, getErr := repository.GetProjection(ctx, scope)
		require.NoError(t, getErr)
		if projection.Run.Status == imageagent.RunStatusBlocked || projection.Run.Status == imageagent.RunStatusFailed {
			require.Equal(t, imageagent.RunStatusBlocked, projection.Run.Status)
			require.NotNil(t, projection.Run.Block)
			require.Equal(t, imageagent.BudgetQuoteUnavailableCode, projection.Run.Block.Code)
			// A missing quote must stop the worker before any effect is claimed.
			_, effectErr := repository.(imageagent.SlotExternalEffectV3Repository).GetSlotExternalEffectV3(ctx, effectIdentity)
			require.ErrorIs(t, effectErr, imageagent.ErrRunNotFound)
			var count int64
			for _, table := range []string{"image_agent_v3_slot_external_effects", "ai_invocations"} {
				require.NoError(t, db.Table(table).Count(&count).Error)
				require.Zero(t, count, table)
			}
			break
		}
		select {
		case <-ctx.Done():
			t.Fatalf("missing quote refusal was not persisted, state=%v", projection.Run.Status)
		case <-time.After(100 * time.Millisecond):
		}
	}
	require.Zero(t, providerCalls.Load(), "no generation or retired Review dispatch without generation admission")
	var reservations int64
	require.NoError(t, funds.Table("saas_organization_resource_reservations").Count(&reservations).Error)
	require.Zero(t, reservations)
}

type admissionExactAuthorizer struct{}

func (admissionExactAuthorizer) AuthorizeExecution(_ context.Context, identity imageagent.ExecutionIdentity) error {
	if identity.TenantID != "org-1" || identity.UserID != "actor-1" || identity.MemberID != "member-1" {
		return fmt.Errorf("controlled exact member mismatch")
	}
	return nil
}
