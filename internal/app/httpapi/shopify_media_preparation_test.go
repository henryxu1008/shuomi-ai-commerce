package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
)

func TestShopifyMediaPreparationRoutesEnforceScopeAndExcludeSending(t *testing.T) {
	scope := collection.Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"}
	route := httproute.Descriptor{Method: http.MethodGet, Path: "/api/v1/workbench/context",
		Handler: func(c *gin.Context) { c.Status(http.StatusNoContent) }}
	routes := shopifyMediaPreparationRoutes(scope, []httproute.Descriptor{route}, collectionhttp.Routes(nil, nil), listinghttp.ListingRoutes(nil, nil))
	paths := make([]string, 0, len(routes))
	for _, desc := range routes {
		paths = append(paths, desc.Method+" "+desc.Path)
	}
	require.Contains(t, paths, "POST "+collectionhttp.BasePath+"/commands")
	require.Contains(t, paths, "POST "+listinghttp.ListingBasePath+"/transfer")
	require.Contains(t, paths, "POST "+listinghttp.ListingBasePath+"/images/approve")
	require.NotContains(t, paths, "POST "+collectionhttp.BasePath+"/media")
	require.NotContains(t, paths, "POST "+listinghttp.ListingBasePath+"/shopify-draft-media-confirm")
	for _, member := range []string{"member", "unrelated-member", ""} {
		reply := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(reply)
		request := httptest.NewRequest(http.MethodGet, route.Path, nil)
		c.Request = request.WithContext(authidentity.WithAuthenticatedIdentity(request.Context(), authidentity.AuthenticatedIdentity{
			UserID: "actor", TenantID: "org", EffectiveOrganizationID: "org", EffectiveMemberID: member,
		}))
		routes[0].Handler(c)
		c.Writer.WriteHeaderNow()
		want := http.StatusForbidden
		if member == "member" {
			want = http.StatusNoContent
		}
		require.Equal(t, want, reply.Code)
	}
}

type mediaTrialCollectionReceiptStub struct {
	collectionhttp.Service
}

func (mediaTrialCollectionReceiptStub) Mutate(context.Context, string, collection.Mutation) (collection.Receipt, error) {
	return collection.Receipt{OperationID: "saved"}, nil
}

func TestShopifyMediaPreparationOnlyAdmitsOneProductAtFixedSaveKey(t *testing.T) {
	writer := mediaTrialCollection{Service: mediaTrialCollectionReceiptStub{}, saveKey: "one-key"}
	body := collection.Mutation{Action: "import_products", Products: []collection.OwnProduct{{}}}
	receipt, err := writer.Mutate(context.Background(), "one-key", body)
	require.NoError(t, err)
	require.Equal(t, "saved", receipt.OperationID)
	_, err = writer.Mutate(context.Background(), "other-key", body)
	require.ErrorIs(t, err, collection.ErrForbidden)
	body.Products = append(body.Products, collection.OwnProduct{})
	_, err = writer.Mutate(context.Background(), "one-key", body)
	require.ErrorIs(t, err, collection.ErrForbidden)
	_, err = writer.Mutate(context.Background(), "one-key", collection.Mutation{Action: "archive_item"})
	require.ErrorIs(t, err, collection.ErrForbidden)
}
