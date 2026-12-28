package httpapi

import (
	"fmt"
	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/stretchr/testify/require"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestImageAnalysisReadErrors(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		code   string
	}{
		{fmt.Errorf("supply: %w", preparation.ErrForbidden), http.StatusForbidden, "FORBIDDEN"},
		{agent.ErrUnavailable, http.StatusServiceUnavailable, "PRODUCT_AGENT_UNAVAILABLE"},
		{agent.ErrConflict, http.StatusConflict, "AGENT_CONFLICT"},
	} {
		rec := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rec)
		writeImageAnalysisReadError(c, tc.err)
		require.Equal(t, tc.status, rec.Code)
		require.JSONEq(t, fmt.Sprintf(`{"code":%q}`, tc.code), rec.Body.String())
		require.Equal(t, "no-store", rec.Header().Get("Cache-Control"))
	}
}

func TestImageAnalysisAdmissionKeepsItsExactBoundaryIndependentOfGeneration(t *testing.T) {
	core := []httproute.Descriptor{}
	for _, r := range currentWorkbenchApplicationRoutes {
		core = append(core, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	analysis := imageAnalysisRoutes(nil)
	routes := append(append([]httproute.Descriptor{}, core...), analysis...)
	verify := func(rs []httproute.Descriptor, analysis, generation bool) error {
		return validateCurrentApplicationRoutesInternal(rs, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{ImageAnalysis: analysis, FullImageSet: generation})
	}
	require.NoError(t, verify(routes, true, false), "readonly analysis must not require a generation worker or Flare")
	require.Error(t, verify(routes, false, false), "absent module cannot grant analysis")
	for i := range analysis {
		for _, field := range []string{"module", "permission", "auth", "organization", "timeout", "method"} {
			t.Run(analysis[i].Path+field, func(t *testing.T) {
				altered := append([]httproute.Descriptor{}, routes...)
				r := &altered[len(core)+i]
				switch field {
				case "module":
					r.Module = "product-image-set"
				case "permission":
					r.Permission = authz.PermissionImageAgentRead
				case "auth":
					r.AuthPolicy = httproute.AuthPolicyCurrentIdentity
				case "organization":
					r.OrganizationAccessPolicy = httproute.OrganizationAccessPolicyNone
				case "timeout":
					r.RequestTimeout = 30 * time.Second
				case "method":
					r.Method = http.MethodDelete
				}
				require.Error(t, verify(altered, true, false))
			})
		}
	}
	withGeneration := append(append([]httproute.Descriptor{}, routes...), (fullImageModule{}).routes()...)
	require.Error(t, verify(withGeneration, true, false), "analysis admission cannot grant generation")
	require.NoError(t, verify(withGeneration, true, true))
}
