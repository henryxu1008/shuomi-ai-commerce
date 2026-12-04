package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProjectPlanRequirementAcceptsEscapedByteLimit(t *testing.T) {
	for _, tc := range []struct {
		name, value string
		wantError   bool
	}{
		{"maximum escaped value", strings.Repeat("<", 8192), false},
		{"maximum browser value with quotes", strings.Repeat(`"`, 8192), false},
		{"one byte too long", strings.Repeat("<", 8193), true},
		{"unsupported character", "项目\v计划", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			wire, err := json.Marshal(map[string]string{"requirement": tc.value})
			require.NoError(t, err)
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(string(wire)))
			ctx.Request.Header.Set("Content-Type", "application/json")
			requirement, err := readProjectPlanRequirement(ctx)
			if tc.wantError {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.value, requirement)
		})
	}
}
