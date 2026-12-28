package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/stretchr/testify/require"
)

func TestTaskCockpitMetricsUsesExplicitReadOnlyPost(t *testing.T) {
	matches := 0
	for _, r := range aiWorkbenchRoutes(nil) {
		if r.Path != workbenchTaskBase+"/cockpit-metrics" {
			continue
		}
		matches++
		require.Equal(t, http.MethodPost, r.Method)
		require.Equal(t, authz.PermissionWorkbenchTaskRead, r.Permission)
		require.Equal(t, 12*time.Second, r.RequestTimeout)
	}
	require.Equal(t, 1, matches)
}
func TestTaskCockpitMetricsDecodesBodyBeforeRecheckingMembership(t *testing.T) {
	for _, tc := range []struct {
		query  string
		status int
	}{{"", http.StatusServiceUnavailable}, {"?storeId=extra", http.StatusBadRequest}} {
		rr := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(rr)
		c.Request = httptest.NewRequest(http.MethodPost, workbenchTaskBase+"/cockpit-metrics"+tc.query, strings.NewReader(`{"startDate":"2025-01-01","endDate":"2025-01-02","storeIds":["8ceec001-3e70-4811-9e05-000000000001"]}`))
		c.Request.Header.Set("Content-Type", "application/json")
		(&aiWorkbenchApplication{}).taskCockpitMetrics(c, context.Background(), aiworkbench.Scope{})
		require.Equal(t, tc.status, rr.Code)
	}
}
