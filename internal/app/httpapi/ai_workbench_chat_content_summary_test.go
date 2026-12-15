package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestChatProgressReason(t *testing.T) {
	for _, stage := range []string{"EXECUTION_OUTCOME_UNKNOWN", "START_NOT_CLAIMED"} {
		require.Equal(t, stage, chatProgressReason(aiworkbench.TaskProjection{State: aiworkbench.TaskError, Reason: stage}, workbenchTaskView{Reason: "EXECUTION_MODE_CHANGED"}))
	}
	require.Equal(t, "CONTENT_EVIDENCE_MISSING", chatProgressReason(aiworkbench.TaskProjection{State: aiworkbench.TaskPaused, Reason: "AGENT_INTERRUPTED"}, workbenchTaskView{Reason: "CONTENT_EVIDENCE_MISSING"}))
}

func TestChatContentExcerpt(t *testing.T) {
	exact := strings.Repeat("壶💧", 48)
	require.Equal(t, exact, chatContentExcerpt(exact))
	require.Equal(t, exact+"…", chatContentExcerpt(exact+"long"))
	require.Equal(t, "第一句 第二句", chatContentExcerpt(" 第一句\n\t第二句\r"))
}
