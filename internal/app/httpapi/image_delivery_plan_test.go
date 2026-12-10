package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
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
