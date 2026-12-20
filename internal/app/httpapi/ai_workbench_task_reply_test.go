package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
)

func TestCompletedTaskActionReply(t *testing.T) {
	for _, replay := range []bool{false, true} {
		for _, test := range []struct {
			name   string
			view   workbenchTaskView
			err    error
			status int
			code   string
		}{
			{"ok", workbenchTaskView{ID: "task"}, nil, 200, ""},
			{"hidden", workbenchTaskView{ID: "private", ScopeUnavailable: true}, nil, 404, "NOT_FOUND"},
			{"readFailed", workbenchTaskView{}, aiworkbench.ErrUnavailable, 503, "TASK_OUTCOME_UNKNOWN"},
			{"large", workbenchTaskView{GoalSummary: strings.Repeat("x", workbenchResponseMaxBytes)}, nil, 503, "TASK_OUTCOME_UNKNOWN"},
			{"unencodable", workbenchTaskView{CreatedAt: time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)}, nil, 503, "TASK_OUTCOME_UNKNOWN"},
		} {
			t.Run("replay="+strconv.FormatBool(replay)+"/"+test.name, func(t *testing.T) {
				w := httptest.NewRecorder()
				c, _ := gin.CreateTestContext(w)
				replyCompletedTaskAction(c, test.view, test.err, replay)
				require.Equal(t, test.status, w.Code)
				require.Equal(t, "private, no-store", w.Header().Get("Cache-Control"))
				if test.code != "" {
					require.JSONEq(t, `{"code":"`+test.code+`"}`, w.Body.String())
					return
				}
				require.Contains(t, w.Body.String(), `"id":"task"`)
				require.Contains(t, w.Body.String(), `"replay":`+strconv.FormatBool(replay))
			})
		}
	}
}

func TestOrdinaryWorkbenchReplyKeepsDependencyError(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	workbenchReply(c, http.StatusOK, strings.Repeat("x", workbenchResponseMaxBytes))
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.JSONEq(t, `{"code":"DEPENDENCY_UNAVAILABLE"}`, w.Body.String())
}
