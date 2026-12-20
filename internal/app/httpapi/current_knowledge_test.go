package httpapi

import (
	"net/http"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	knowledgehttp "github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge/httpapi"
	"github.com/stretchr/testify/require"
)

func TestCurrentKnowledgeRouteAdmissionRequiresLiveReadAndExactSurface(t *testing.T) {
	var base []httproute.Descriptor
	for _, route := range currentWorkbenchApplicationRoutes {
		base = append(base, httproute.Descriptor{Method: route.Method, Path: route.Path})
	}
	routes := knowledgehttp.Routes(&knowledgehttp.Handler{})
	all := append(base, routes...)
	validate := func(routes []httproute.Descriptor, enabled bool) error {
		return validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{Knowledge: enabled})
	}
	require.Len(t, routes, 16)
	require.NoError(t, validate(base, false))
	require.Error(t, validate(all, false))
	require.Error(t, validate(base, true))
	require.NoError(t, validate(all, true))
	const receipt = "/api/v1/workbench/knowledge-bases/:knowledge_base_id/uploads/:lookup/:upload_id"
	foundReceipt := false
	for i, route := range routes {
		if route.Path == receipt {
			require.False(t, foundReceipt)
			foundReceipt = true
			require.Equal(t, http.MethodGet, route.Method)
			require.Equal(t, authz.PermissionWorkbenchKnowledgeManage, route.Permission)
			require.True(t, route.RejectUnreadRequestBody)
			for _, change := range []func(*httproute.Descriptor){
				func(d *httproute.Descriptor) { d.Permission = authz.PermissionWorkbenchKnowledgeRead },
				func(d *httproute.Descriptor) { d.RejectUnreadRequestBody = false },
				func(d *httproute.Descriptor) { d.Method = http.MethodPost },
				func(d *httproute.Descriptor) { d.Path = receipt + "/:actor_id" },
			} {
				changed := append([]httproute.Descriptor(nil), all...)
				change(&changed[len(base)+i])
				require.Error(t, validate(changed, true))
			}
		}
		for _, change := range []func(*httproute.Descriptor){
			func(d *httproute.Descriptor) {
				d.OrganizationAccessPolicy = httproute.OrganizationAccessPolicyCachedRead
			},
			func(d *httproute.Descriptor) { d.Permission = "" },
			func(d *httproute.Descriptor) { d.AuthPolicy = httproute.AuthPolicyVerifiedIdentity },
			func(d *httproute.Descriptor) { d.RequestTimeout = 0 },
		} {
			changed := append([]httproute.Descriptor(nil), all...)
			change(&changed[len(base)+i])
			require.Error(t, validate(changed, true))
		}
	}
	require.True(t, foundReceipt)
}
