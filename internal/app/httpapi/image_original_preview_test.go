package httpapi

import (
	"net/http"
	"testing"

	"github.com/gin-gonic/gin"
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/stretchr/testify/require"
)

func TestStandaloneOriginalPreviewAdmitsOnlyProtectedOwnItemGET(t *testing.T) {
	flags := currentApplicationOptionalRoutes{AIWorkbench: true, Collections: true, SupplyChain: true, OriginalPreview: true}
	var base []httproute.Descriptor
	for _, r := range currentWorkbenchApplicationRoutes {
		base = append(base, httproute.Descriptor{Method: r.Method, Path: r.Path, AuthPolicy: httproute.AuthPolicyPublic, Handler: func(*gin.Context) {}})
	}
	base = append(base, collectionhttp.Routes(nil, nil)...)
	base = append(base, listinghttp.ListingRoutes(nil, nil)...)
	base = append(base, aiWorkbenchRoutes(&aiWorkbenchApplication{})...)
	validate := func(r httproute.Descriptor, flags currentApplicationOptionalRoutes) error {
		return validateCurrentApplicationRoutesInternal(append(append([]httproute.Descriptor(nil), base...), r), false, false, false, false, false, false, false, flags)
	}
	r := (protectedOriginalModule{}).ownRoute()
	require.Equal(t, ownProductImageSetBase+"/originals/:asset_id", r.Path)
	require.NoError(t, validate(r, flags))
	for _, tamper := range []func(*httproute.Descriptor){
		func(r *httproute.Descriptor) { r.Method = http.MethodPost },
		func(r *httproute.Descriptor) { r.AuthPolicy = httproute.AuthPolicyPublic },
		func(r *httproute.Descriptor) { r.Permission = authz.PermissionImageAgentWrite },
		func(r *httproute.Descriptor) { r.Path = listingImageSetBase + "/originals/:asset_id" },
		func(r *httproute.Descriptor) { r.Path = ownProductImageSetBase + "/requirements" },
	} {
		bad := r
		tamper(&bad)
		require.Error(t, validate(bad, flags))
	}
	flags.OriginalPreview = false
	require.Error(t, validate(r, flags))
}
