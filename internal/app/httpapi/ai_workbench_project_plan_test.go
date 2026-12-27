package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestProjectPlanHTTPServerUsesBoundedModelWriteDeadline(t *testing.T) {
	const chat = workbenchChatBase + "/11111111-1111-4111-8111-111111111111"
	const base = chat + "/project-plans"
	for _, tc := range []struct {
		method, path string
		extended     bool
	}{
		{http.MethodPost, chat + "/messages", true},
		{http.MethodGet, chat + "/messages", false},
		{http.MethodPost, chat + "/messages/check", false},
		{http.MethodPost, chat + "/messages/", false},
		{http.MethodPost, workbenchChatBase + "/invalid/messages", false},
		{http.MethodPost, workbenchChatBase + "/11111111-1111-4111-1111-111111111111/messages", false},
		{http.MethodPost, base, true},
		{http.MethodGet, base, false},
		{http.MethodGet, base + "/22222222-2222-4222-8222-222222222222", false},
		{http.MethodPost, base + "/extra", false},
		{http.MethodPost, workbenchChatBase + "/invalid/project-plans", false},
	} {
		t.Run(tc.method+tc.path, func(t *testing.T) {
			server := buildCurrentApplicationHTTPServer(nil, routeAuthDependencies{})
			require.Equal(t, 32*time.Second, server.WriteTimeout)
			writer := &materialsDeadlineRecorder{ResponseRecorder: httptest.NewRecorder()}
			before := time.Now()
			server.Handler.ServeHTTP(writer, httptest.NewRequest(tc.method, tc.path, nil))
			if tc.extended {
				require.WithinDuration(t, before.Add(125*time.Second), writer.deadline, time.Second)
				return
			}
			require.True(t, writer.deadline.IsZero())
		})
	}
}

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
