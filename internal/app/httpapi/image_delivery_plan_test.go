package httpapi

import (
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
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

type deliveryPlanningFixture struct {
	asset.DeliveryMaterials
	source asset.SourceSelectionRequest
	reads  int
}

func (m *deliveryPlanningFixture) ReadDeliverySource(_ context.Context, input asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	if input != m.source {
		return asset.SourceSelection{}, asset.ErrSourceApprovalForbidden
	}
	return asset.SourceSelection{TenantID: "org", ActorID: "actor", MemberID: "member", ProductKey: "product"}, nil
}

func (*deliveryPlanningFixture) VerifyDeliveryControl(context.Context, asset.SourceSelection, asset.DeliverySelection) error {
	return nil
}

func (m *deliveryPlanningFixture) ReadReusableDeliveryMaterials(_ context.Context, _ asset.SourceSelection, _ asset.DeliveryReuseSource) ([]asset.DeliveryMaterial, error) {
	m.reads++
	return []asset.DeliveryMaterial{{SourceID: "first"}, {SourceID: "second"}}, nil
}

func TestDeliveryPlanHTTPUsesBoundProductAndReportsTheOriginalGoal(t *testing.T) {
	const sourceID = "d1abe8da-b381-4924-8d15-d79bdbfacf70"
	fixture := &deliveryPlanningFixture{source: asset.SourceSelectionRequest{ContextKind: "supply", ItemID: sourceID,
		OriginalPublicationID: "publication", OriginalSnapshotVersion: 2, EffectiveCatalogVersion: 2, TargetPlatform: "product"}}
	service, err := imageagent.NewService(imageSetHTTPRepository{}, imageSetHTTPWorkflow{}, closedImageSetCatalog{}, imageagent.WithOrganizationScope())
	require.NoError(t, err)
	capacity, _ := imageapp.NewConfigurationCapacity(8)
	module := fullImageModule{
		application: &fullImageApplication{service: service, capacity: capacity,
			delivery: &asset.ImageDeliveryService{Materials: fixture, BatchEnabled: true}},
		bind: (productReviewCapabilityBinder{now: time.Now}).Bind,
	}
	router := gin.New()
	for _, route := range module.routes() {
		router.Handle(route.Method, route.Path, route.Handler)
	}
	call := func(id, body string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/workbench/supply-preparations/sources/"+id+"/images/delivery/plan", strings.NewReader(body))
		request.Header.Set("Authorization", "Bearer controlled-request-token")
		request.Header.Set("Content-Type", "application/json")
		request = request.WithContext(authidentity.WithAuthenticatedIdentity(request.Context(), authidentity.AuthenticatedIdentity{
			TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member", TokenExpiresAt: time.Now().Add(time.Hour),
		}))
		out := httptest.NewRecorder()
		router.ServeHTTP(out, request)
		return out
	}
	const body = `{"source":{"publicationId":"publication","originalVersion":"2","effectiveVersion":"2"},"basis":"originals","count":5}`
	got := call(sourceID, body)
	require.Equal(t, http.StatusOK, got.Code, got.Body.String())
	require.JSONEq(t, `{"contextId":"d1abe8da-b381-4924-8d15-d79bdbfacf70","requested":5,"slots":[{"material":{"sourceId":"first"},"edit":{"operation":"pad"}},{"material":{"sourceId":"second"},"edit":{"operation":"pad"}}]}`, got.Body.String())
	require.Equal(t, http.StatusForbidden, call("d1abe8da-b381-4924-8d15-d79bdbfacf71", body).Code)
	require.Equal(t, http.StatusBadRequest, call(sourceID, strings.Replace(body, `"count":5`, `"count":5,"slots":[]`, 1)).Code)
	require.Equal(t, 1, fixture.reads)
}

type imageTaskRecoveryFixture struct {
	imageTaskFileDelivery
	imageTaskReviewStore
	status    asset.DeliveryRecord
	review    workstore.ImageTaskReview
	confirmed []asset.DeliveryConfirm
}

func (f *imageTaskRecoveryFixture) Status(context.Context, asset.SourceSelectionRequest, string) (asset.DeliveryRecord, error) {
	return f.status, nil
}

func (f *imageTaskRecoveryFixture) Confirm(_ context.Context, input asset.DeliveryConfirm) (asset.DeliveryRecord, error) {
	f.confirmed = append(f.confirmed, input)
	ready := f.status
	ready.State = asset.DeliveryReady
	return ready, nil
}

func (f *imageTaskRecoveryFixture) FinishTaskAction(context.Context, aiworkbench.Scope, string, aiworkbench.TaskActionState, ...string) error {
	return aiworkbench.ErrIdempotencyConflict
}

func (f *imageTaskRecoveryFixture) ConfirmImageTaskSelection(context.Context, aiworkbench.Scope, string, string, []string) (workstore.ImageTaskReview, error) {
	return f.review, nil
}

func TestDeliveryTaskRecoversExactPendingFileAfterConcurrentReviewFailure(t *testing.T) {
	const taskID = "11111111-1111-4111-8111-111111111111"
	selection := asset.DeliverySelection{Spec: asset.ImageDeliveryBatchSpec}
	failed := workstore.ImageTaskReview{Action: aiworkbench.TaskActionReceipt{State: aiworkbench.TaskActionFailed, Key: "review"},
		FileActionID: "22222222-2222-4222-8222-222222222222", PreviewDigests: []string{strings.Repeat("a", 64)}}
	input := asset.DeliveryConfirm{Selection: selection, ActionID: failed.FileActionID, PreviewDigests: failed.PreviewDigests}
	raw, err := json.Marshal(input)
	require.NoError(t, err)
	hash := sha256.Sum256(raw)
	f := &imageTaskRecoveryFixture{status: asset.DeliveryRecord{ActionID: failed.FileActionID,
		RequestHash: hex.EncodeToString(hash[:]), State: asset.DeliveryPending}, review: failed}
	scope := aiworkbench.Scope{OrganizationID: "org", ActorID: "actor"}

	// Recovery observes the failed review and the same file was already reserved.
	out, err := confirmOriginalImageDeliveryTask(t.Context(), f, f, scope, taskID, "member", selection, failed, nil)
	require.NoError(t, err)
	require.Equal(t, asset.DeliveryReady, out.State)
	require.Equal(t, []asset.DeliveryConfirm{input}, f.confirmed)

	// The first confirmer may still have a copy of the formerly claimed review.
	claimed := failed
	claimed.Action.State = aiworkbench.TaskActionClaimed
	out, err = confirmOriginalImageDeliveryTask(t.Context(), f, f, scope, taskID, "member", selection, claimed, nil)
	require.NoError(t, err)
	require.Equal(t, asset.DeliveryReady, out.State)

	f.status.ActionID = taskID
	_, err = confirmOriginalImageDeliveryTask(t.Context(), f, f, scope, taskID, "member", selection, failed, nil)
	require.ErrorIs(t, err, asset.ErrApprovalConflict)
	require.Len(t, f.confirmed, 2, "a file unrelated to the persisted review must not be resumed")
}
