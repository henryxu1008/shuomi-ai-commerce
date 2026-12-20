package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/stretchr/testify/require"
)

func TestOriginalFileListRequiresLiveManagementAndBoundedPage(t *testing.T) {
	const path = "/api/v1/workbench/knowledge-bases/:knowledge_base_id/original-files"
	for _, route := range Routes(&Handler{service: new(knowledge.Service)}) {
		if route.Path != path {
			continue
		}
		require.Equal(t, http.MethodGet, route.Method)
		require.Equal(t, authz.PermissionWorkbenchKnowledgeManage, route.Permission)
		require.Equal(t, httproute.AuthPolicyCurrentIdentity, route.AuthPolicy)
		require.Equal(t, httproute.OrganizationAccessPolicyLiveWrite, route.OrganizationAccessPolicy)
		require.True(t, route.RejectUnreadRequestBody)
		router := gin.New()
		router.GET(path, route.Handler)
		for _, test := range []struct {
			query  string
			status int
		}{
			{"?organizationId=org-b", 400}, {"?sourceId=private", 400}, {"?page=1&page=1", 400}, {"?pageSize=101", 400}, {"?page=100001", 400}, {"?page=1&pageSize=20", 404},
		} {
			req := httptest.NewRequest("GET", "/api/v1/workbench/knowledge-bases/833cce8b-4430-4d0a-b6ea-6de35c69c54d/original-files"+test.query, nil)
			req = req.WithContext(authidentity.WithAuthenticatedIdentity(req.Context(), authidentity.AuthenticatedIdentity{UserID: "actor", EffectiveOrganizationID: "org-a"}))
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, req)
			require.Equal(t, test.status, recorder.Code, test.query)
		}
		return
	}
	t.Fatal("missing administrator original-file list")
}
