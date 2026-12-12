//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	resourceadapter "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/orgresource"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

type mixedReviewFileFixture struct {
	asset.DeliveryRepository
	record asset.DeliveryRecord
}

func (f *mixedReviewFileFixture) ReadDelivery(_ context.Context, tenant, action string) (asset.DeliveryRecord, error) {
	if tenant != f.record.TenantID || action != f.record.ActionID {
		return asset.DeliveryRecord{}, asset.ErrDeliveryNotFound
	}
	return f.record, nil
}

func TestMixedImageReviewCompletesExactReadyFileWithoutRewritingIt(t *testing.T) {
	ctx := t.Context()
	db, _ := commercialPostgres(t, "postgres:16-alpine")
	require.NoError(t, workstore.InstallSchema(db))
	store, err := workstore.New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	source := asset.SourceSelectionRequest{ContextKind: "supply", ItemID: uuid.NewString(), OriginalPublicationID: "publication",
		OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	input := aiworkbench.ImageTaskInput{Source: source, Basis: asset.DeliveryReuseOriginals, Count: 1,
		Consent: &aiworkbench.AutonomousImageConsent{MaximumMicropoints: 1_000_000}}
	sha := strings.Repeat("a", 64)
	newTask := func() aiworkbench.BusinessTask {
		t.Helper()
		key := uuid.NewString()
		task, _, err := store.CreateImageTask(ctx, scope, key, "member", input, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
			return aiworkbench.ImageTaskIntent{Key: key, Version: aiworkbench.AutonomousImageTaskIntentVersion,
				MemberID: "member", ProductKey: "product", Input: input, Style: &imageagent.ProductImageStyle{
					Template: agentconfig.TemplateRef{TemplateID: uuid.NewString(), Revision: "1"}, TemplateDigest: sha, Background: "white"},
				Plan: asset.DeliveryReusePlan{Requested: 1, Slots: []asset.DeliverySlot{}},
				Autonomous: &aiworkbench.AutonomousImageExecution{
					GenerationKey: uuid.NewString(), ProfileDigest: sha, ModeRevision: "0", ExpiresUnix: time.Now().Add(time.Hour).Unix(),
					Goals: []imageagent.ProductImageGoal{{ID: "front", Group: "carousel", Purpose: "product_identity"}},
					Route: imageagent.ImageRouteSelection{BindingID: "qualified", RevisionID: sha}}}, nil
		})
		require.NoError(t, err)
		return task
	}
	task := newTask()
	proposed := workstore.MixedImageReview{FileActionID: uuid.NewString(),
		Selection: asset.DeliverySelection{Source: source, Spec: asset.ImageDeliveryBatchSpec,
			Slots: []asset.DeliverySlot{{Material: asset.DeliveryMaterial{SourceID: "source-1"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}}}},
		Files: []asset.DeliveryFile{{InputSHA256: sha, OutputSHA256: sha, PreviewDigest: sha, Bytes: 500}}}
	review, err := store.BindMixedImageReview(ctx, task, proposed)
	require.NoError(t, err)
	confirmation := asset.DeliveryConfirm{ActionID: review.FileActionID, Selection: review.Selection, PreviewDigests: []string{sha}}
	requestHash := func(confirmation asset.DeliveryConfirm) string {
		t.Helper()
		raw, err := json.Marshal(confirmation)
		require.NoError(t, err)
		digest := sha256.Sum256(raw)
		return hex.EncodeToString(digest[:])
	}
	files := &mixedReviewFileFixture{record: asset.DeliveryRecord{TenantID: "org", ActorID: "actor", MemberID: "member",
		ProductKey: "product", ActionID: review.FileActionID, RequestHash: requestHash(confirmation), State: asset.DeliveryReady,
		Selection: review.Selection, Manifest: asset.DeliveryManifest{Files: review.Files}}}
	r := &autonomousImageRuntime{app: &fullImageApplication{imageTasks: &aiWorkbenchApplication{store: store},
		delivery: &asset.ImageDeliveryService{Repository: files, Materials: &deliveryPlanningFixture{source: source}}}}

	type actionRow struct {
		State      aiworkbench.TaskActionState
		FinishedAt *time.Time
	}
	readAction := func() actionRow {
		var rows []actionRow
		require.NoError(t, db.Table("ai_workbench.task_action_receipts").Select("state, finished_at").Where("task_id = ? AND action = ?", task.ID, aiworkbench.TaskActionReview).Find(&rows).Error)
		require.Len(t, rows, 1)
		return rows[0]
	}
	record, _, err := r.readMixedImageFile(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, files.record, record)
	claimed := actionRow{State: aiworkbench.TaskActionClaimed}
	require.Equal(t, claimed, readAction())

	ready := files.record
	files.record.State = asset.DeliveryQuotaRejected
	record, err = r.completeMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, asset.DeliveryQuotaRejected, record.State)
	require.Equal(t, claimed, readAction())

	files.record = ready
	files.record.RequestHash = strings.Repeat("b", 64)
	_, err = r.completeMixedImageReview(ctx, task, review)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
	require.Equal(t, claimed, readAction())

	files.record = ready
	record, err = r.completeMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, files.record, record)
	finished := readAction()
	require.Equal(t, aiworkbench.TaskActionComplete, finished.State)
	require.NotNil(t, finished.FinishedAt)

	record, err = r.completeMixedImageReview(ctx, task, review)
	require.NoError(t, err)
	require.Equal(t, files.record, record)
	require.Equal(t, finished, readAction())

	// A stale file can win the original file key before a new preview is confirmed.
	// Equal image bytes alone cannot establish which version produced that file.
	olderTask := newTask()
	proposed.FileActionID = uuid.NewString()
	confirmation.ActionID = proposed.FileActionID
	files.record.ActionID = proposed.FileActionID
	files.record.RequestHash = requestHash(confirmation)
	older, err := store.BindMixedImageReview(ctx, olderTask, proposed)
	require.NoError(t, err)
	require.NoError(t, store.FinishTaskAction(ctx, scope, older.ActionKey, aiworkbench.TaskActionFailed, "REVISION_MISMATCH"))
	newerRequest := proposed
	newerRequest.ActionKey = older.ActionKey
	newerRequest.Files = append([]asset.DeliveryFile(nil), proposed.Files...)
	newerRequest.Files[0].PreviewDigest = strings.Repeat("b", 64)
	newer, err := store.BindMixedImageReview(ctx, olderTask, newerRequest)
	require.NoError(t, err)

	record, err = r.completeMixedImageReview(ctx, olderTask, newer)
	require.NoError(t, err)
	require.Equal(t, files.record, record)
	after, err := store.ReadMixedImageReview(ctx, olderTask)
	require.NoError(t, err)
	require.Equal(t, newer.ActionKey, after.ActionKey)
	require.Equal(t, aiworkbench.TaskActionClaimed, after.State)

	confirmation.PreviewDigests = []string{newer.Files[0].PreviewDigest}
	files.record.RequestHash = requestHash(confirmation)
	files.record.Manifest.Files = newer.Files
	record, err = r.completeMixedImageReview(ctx, olderTask, newer)
	require.NoError(t, err)
	require.Equal(t, files.record, record)
	after, err = store.ReadMixedImageReview(ctx, olderTask)
	require.NoError(t, err)
	require.Equal(t, aiworkbench.TaskActionComplete, after.State)

}

type mixedReviewApprovalFixture struct{ commit asset.ApprovalCommit }

func (f mixedReviewApprovalFixture) ReadApprovalCommit(_ context.Context, org, action string) (asset.ApprovalCommit, error) {
	if org != f.commit.TenantID || action != f.commit.ActionID {
		return asset.ApprovalCommit{}, asset.ErrApprovalConflict
	}
	return f.commit, nil
}

func TestProductImageHTTPRepeatsOneMixedReviewForTheBoundDirectTask(t *testing.T) {
	ctx := t.Context()
	db, _ := commercialPostgres(t, "postgres:16-alpine")
	require.NoError(t, workstore.InstallSchema(db))
	store, err := workstore.New(db)
	require.NoError(t, err)
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}
	source := asset.SourceSelectionRequest{ContextKind: asset.ImageDeliveryCollectionSource, ItemID: uuid.NewString(),
		OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
	input := aiworkbench.ImageTaskInput{Source: source, Basis: asset.DeliveryReuseOriginals, Count: 4,
		Consent: &aiworkbench.AutonomousImageConsent{UseAvailablePoints: true}}
	sha := strings.Repeat("a", 64)
	key := uuid.NewString()
	task, replay, err := store.CreateImageTask(ctx, scope, key, "member", input, func(context.Context) (aiworkbench.ImageTaskIntent, error) {
		return aiworkbench.ImageTaskIntent{Key: key, MemberID: "member", ProductKey: "product", Input: input, Version: aiworkbench.AutonomousImageTaskIntentVersion,
			Plan: asset.DeliveryReusePlan{Requested: 4, Slots: []asset.DeliverySlot{}},
			Autonomous: &aiworkbench.AutonomousImageExecution{PlatformPlanningDefault: true, SettlementVersion: imageagent.ImageGenerationDirectSettlementV1,
				PlanningAdapterPolicy: aicapability.BailianProductVisionPolicy, PlanningOutputVersion: aicapability.ProductImageEvidenceSchemaVersion,
				GenerationKey: uuid.NewString(), ProfileDigest: sha, ModeRevision: "0", ExpiresUnix: time.Now().Add(time.Hour).Unix(),
				Goals: imageagent.FlexibleImageGoals(4), Route: imageagent.ImageRouteSelection{BindingID: d.PlatformGRSaiProductImageBinding, RevisionID: sha}}}, nil
	})
	require.NoError(t, err)
	require.False(t, replay)

	choice := asset.ImageSetChoice{Kind: "generated", AssetID: "desk-edge-candidate", RunID: uuid.NewString(), SlotID: "image-4", PlanRevision: 1, Attempt: 1, ResultDigest: sha}
	proposed := workstore.MixedImageReview{
		FileActionID: uuid.NewString(),
		Selection: asset.DeliverySelection{Source: source, Spec: asset.ImageDeliveryBatchSpec,
			Slots: []asset.DeliverySlot{
				{Material: asset.DeliveryMaterial{SourceID: "front"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}},
				{Material: asset.DeliveryMaterial{SourceID: "adhesive"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}},
				{Material: asset.DeliveryMaterial{SourceID: "size"}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryPad}},
				{Material: asset.DeliveryMaterial{Candidate: &choice}, Edit: asset.DeliveryEdit{Operation: asset.DeliveryDirect}},
			}},
		Approval: &asset.ImageSetCommand{Source: source, ActionID: uuid.NewString(), SelectionDigest: sha, Choices: []asset.ImageSetChoice{choice}},
	}
	for range proposed.Selection.Slots {
		proposed.Files = append(proposed.Files, asset.DeliveryFile{InputSHA256: sha, OutputSHA256: sha, PreviewDigest: sha, Bytes: 500})
	}
	review, err := store.BindMixedImageReview(ctx, task, proposed)
	require.NoError(t, err)
	commit := asset.ApprovalCommit{TenantID: scope.OrganizationID, ProductKey: task.ProductKey, ActionID: review.Approval.ActionID,
		ImageSet: &asset.ImageSetSelection{Digest: review.Approval.SelectionDigest, RequestDigest: asset.ImageSetRequestDigest(*review.Approval)},
		Assets: []asset.ApprovedAsset{{ID: "saved-desk-edge", RunID: choice.RunID, SlotID: choice.SlotID, PlanRevision: choice.PlanRevision,
			Attempt: choice.Attempt, GenerationEvidence: &asset.GenerationEvidence{}}}}
	deliverySelection := review.Selection
	deliverySelection.Slots = append([]asset.DeliverySlot(nil), review.Selection.Slots...)
	deliverySelection.Slots[3].Material = asset.DeliveryMaterial{ApprovalActionID: commit.ActionID, AssetID: commit.Assets[0].ID}
	previews := []string{sha, sha, sha, sha}
	data, err := json.Marshal(asset.DeliveryConfirm{ActionID: review.FileActionID, Selection: deliverySelection, PreviewDigests: previews})
	require.NoError(t, err)
	digest := sha256.Sum256(data)
	files := &mixedReviewFileFixture{record: asset.DeliveryRecord{TenantID: "org", ActorID: "actor", MemberID: "member", ProductKey: "product",
		ActionID: review.FileActionID, RequestHash: hex.EncodeToString(digest[:]), State: asset.DeliveryReady, Selection: deliverySelection,
		Manifest: asset.DeliveryManifest{Files: review.Files}}}
	identity := authidentity.AuthenticatedIdentity{UserID: "actor", TenantID: "org", EffectiveOrganizationID: "org", EffectiveMemberID: "member",
		HomeOrganizationID: "org", Roles: []string{"listingkit_admin"}, TokenExpiresAt: time.Now().Add(time.Hour)}
	authorizer, err := authz.NewListingKitAuthorizer(nil, nil)
	require.NoError(t, err)
	service, err := imageagent.NewService(imageSetHTTPRepository{}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
	require.NoError(t, err)
	capacity, _ := imageapp.NewConfigurationCapacity(4)
	app := &fullImageApplication{service: service, capacity: capacity,
		imageTasks: &aiWorkbenchApplication{store: store, plan: &workbenchPlanner{},
			agent: &productAgentApplication{resolver: offlineFixedResolver{value: identity}, authorizer: authorizer, points: &resourceadapter.GormModelInvocationRepository{}}},
		delivery:  &asset.ImageDeliveryService{Repository: files, Materials: &deliveryPlanningFixture{source: source}},
		approvals: mixedReviewApprovalFixture{commit: commit}}
	app.autonomous = &autonomousImageRuntime{app: app}
	module := fullImageModule{ownProduct: true, application: app, bind: (productReviewCapabilityBinder{now: time.Now}).Bind}
	router := gin.New()
	for _, route := range module.deliveryRoutes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	path := "/api/v1/workbench/collections/items/" + source.ItemID + "/images/delivery"
	call := func(suffix string, body deliveryRequestBody) *httptest.ResponseRecorder {
		t.Helper()
		body.Source = deliverySourceBody{PublicationID: "publication", OriginalVersion: "1", EffectiveVersion: "1"}
		raw, err := json.Marshal(body)
		require.NoError(t, err)
		req := httptest.NewRequest(http.MethodPost, path+suffix, bytes.NewReader(raw))
		req.Header.Set("Authorization", "Bearer offline-fixture")
		req.Header.Set("Content-Type", "application/json")
		res := httptest.NewRecorder()
		router.ServeHTTP(res, req.WithContext(authidentity.WithAuthenticatedIdentity(ctx, identity)))
		return res
	}
	replayed := call("/start", deliveryRequestBody{TaskKey: key, Basis: &input.Basis, Count: &input.Count, Consent: input.Consent})
	require.Equal(t, http.StatusOK, replayed.Code, replayed.Body.String())
	var replayedView imageDeliveryTaskView
	require.NoError(t, json.Unmarshal(replayed.Body.Bytes(), &replayedView))
	require.Equal(t, task.ID, replayedView.TaskID)
	var tasks int64
	require.NoError(t, db.Table("ai_workbench.business_tasks").Where("organization_id = ? AND operation_id = ?", scope.OrganizationID, source.ItemID).Count(&tasks).Error)
	require.EqualValues(t, 1, tasks)

	confirm := func(previews []string) *httptest.ResponseRecorder {
		t.Helper()
		return call("/tasks/"+task.ID+"/review", deliveryRequestBody{PreviewDigests: previews})
	}
	for range 2 {
		res := confirm(previews)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var view imageDeliveryTaskView
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &view))
		require.Equal(t, task.ID, view.TaskID)
		require.True(t, view.ReviewRecorded)
		require.Equal(t, "reviewed", view.Progress)
		require.Equal(t, review.Selection.Slots, view.Plan.Slots)
		require.NotNil(t, view.Delivery)
		require.Equal(t, review.FileActionID, view.Delivery.ActionID)
	}
	require.Equal(t, http.StatusConflict, confirm([]string{strings.Repeat("b", 64), sha, sha, sha}).Code)
	var actions []string
	require.NoError(t, db.Table("ai_workbench.task_action_receipts").Where("task_id = ? AND action = ?", task.ID, aiworkbench.TaskActionReview).Pluck("state", &actions).Error)
	require.Equal(t, []string{string(aiworkbench.TaskActionComplete)}, actions)
}
