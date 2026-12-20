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

func TestUploadReceiptRequiresLiveManagement(t *testing.T) {
	const prefix = "/api/v1/workbench/knowledge-bases/"
	const routePath = prefix + ":knowledge_base_id/uploads/:lookup/:upload_id"
	for _, r := range Routes(&Handler{service: new(knowledge.Service)}) {
		if r.Path != routePath {
			continue
		}
		require.Equal(t, http.MethodGet, r.Method)
		require.Equal(t, authz.PermissionWorkbenchKnowledgeManage, r.Permission)
		require.Equal(t, httproute.AuthPolicyCurrentIdentity, r.AuthPolicy)
		require.Equal(t, httproute.OrganizationAccessPolicyLiveWrite, r.OrganizationAccessPolicy)
		require.True(t, r.RejectUnreadRequestBody)
		router := gin.New()
		router.GET(r.Path, r.Handler)
		const id = "833cce8b-4430-4d0a-b6ea-6de35c69c54d"
		for _, suffix := range []string{"revision/not-an-id", "source_disable/" + id, "revision/" + id + "?actor=other"} {
			req := httptest.NewRequest("GET", prefix+id+"/uploads/"+suffix, nil)
			req = req.WithContext(authidentity.WithAuthenticatedIdentity(req.Context(), authidentity.AuthenticatedIdentity{UserID: "actor", EffectiveOrganizationID: "org-a"}))
			response := httptest.NewRecorder()
			router.ServeHTTP(response, req)
			require.Equal(t, http.StatusBadRequest, response.Code)
		}
		return
	}
	t.Fatal("missing original upload receipt lookup")
}
