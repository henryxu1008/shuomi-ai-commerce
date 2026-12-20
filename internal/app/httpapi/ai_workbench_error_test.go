package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/knowledge"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
)

func TestWorkbenchRevisionConflictDiffersFromStaleProposal(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		err        error
	}{
		{"metadata or task CAS", "REVISION_MISMATCH", aiworkbench.ErrRevisionMismatch},
		{"proposal confirmation", "PROPOSAL_STALE", aiworkbench.ErrProposalStale},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			writeAIWorkbenchError(ctx, tc.err)
			require.Equal(t, http.StatusConflict, w.Code)
			require.JSONEq(t, `{"code":"`+tc.want+`"}`, w.Body.String())
		})
	}
}
func TestWorkbenchMessageRejectionProjectsOnlyExplicitUnacceptedProof(t *testing.T) {
	for _, cause := range []error{aiworkbench.ErrInvalid, aiworkbench.ErrProposalStale, agentconfig.ErrChanged} {
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		writeAIWorkbenchError(ctx, &aiworkbench.MessageNotAcceptedError{Cause: cause})
		require.Contains(t, w.Body.String(), `"messageAccepted":false`)
		if cause == agentconfig.ErrChanged {
			require.Equal(t, http.StatusConflict, w.Code)
			require.Contains(t, w.Body.String(), "PROPOSAL_STALE")
		}
		w = httptest.NewRecorder()
		ctx, _ = gin.CreateTestContext(w)
		writeAIWorkbenchError(ctx, cause)
		require.NotContains(t, w.Body.String(), "messageAccepted")
	}
}

func TestWorkbenchSelectionConflictRequiresMessageRejection(t *testing.T) {
	for _, cause := range []error{agentconfig.ErrNotEnabled, knowledge.ErrInactive, knowledge.ErrNotReadable, knowledge.ErrNotFound, knowledge.ErrForbidden} {
		t.Run(cause.Error(), func(t *testing.T) {
			w := httptest.NewRecorder()
			ctx, _ := gin.CreateTestContext(w)
			writeAIWorkbenchError(ctx, &aiworkbench.MessageNotAcceptedError{Cause: cause})
			require.Equal(t, http.StatusConflict, w.Code)
			require.JSONEq(t, `{"code":"PROPOSAL_STALE","messageAccepted":false}`, w.Body.String())

			w = httptest.NewRecorder()
			ctx, _ = gin.CreateTestContext(w)
			writeAIWorkbenchError(ctx, cause)
			require.Equal(t, http.StatusServiceUnavailable, w.Code)
			require.JSONEq(t, `{"code":"DEPENDENCY_UNAVAILABLE"}`, w.Body.String())
		})
	}
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	writeAIWorkbenchError(ctx, &aiworkbench.MessageNotAcceptedError{Cause: knowledge.ErrUnavailable})
	require.Equal(t, http.StatusServiceUnavailable, w.Code)
	require.JSONEq(t, `{"code":"DEPENDENCY_UNAVAILABLE","messageAccepted":false}`, w.Body.String())
}

func TestWorkbenchTextSkillInputLimitProvesMessageWasNotAccepted(t *testing.T) {
	w := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(w)
	writeAIWorkbenchError(ctx, &aiworkbench.MessageNotAcceptedError{Cause: aiworkbench.ErrTextSkillInputLimit})
	require.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	require.JSONEq(t, `{"code":"TEXT_SKILL_INPUT_LIMIT","messageAccepted":false}`, w.Body.String())
}

func TestWorkbenchPlanningInputLimitOnlyReleasesProvenRejection(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{
		{&aiworkbench.MessageNotAcceptedError{Cause: aicapability.ErrTextInputLimit},
			http.StatusRequestEntityTooLarge, `{"code":"INPUT_TOO_LARGE","messageAccepted":false}`},
		{aicapability.ErrTextInputLimit, http.StatusServiceUnavailable, `{"code":"DEPENDENCY_UNAVAILABLE"}`},
	} {
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		writeAIWorkbenchError(ctx, tc.err)
		require.Equal(t, tc.status, w.Code)
		require.JSONEq(t, tc.body, w.Body.String())
	}
}

func TestWorkbenchProductContentLimitIsADefiniteRejection(t *testing.T) {
	for _, tc := range []struct {
		err    error
		status int
		body   string
	}{
		{&aiworkbench.MessageNotAcceptedError{Cause: knowledge.ErrContextTooLarge},
			http.StatusConflict, `{"code":"KNOWLEDGE_CONTEXT_TOO_LARGE","messageAccepted":false}`},
		{knowledge.ErrContextTooLarge, http.StatusServiceUnavailable, `{"code":"DEPENDENCY_UNAVAILABLE"}`},
		{&aiworkbench.MessageNotAcceptedError{Cause: agent.ErrContentInputLimit},
			http.StatusRequestEntityTooLarge, `{"code":"CONTENT_INPUT_TOO_LARGE","messageAccepted":false}`},
		{agent.ErrContentInputLimit, http.StatusRequestEntityTooLarge, `{"code":"CONTENT_INPUT_TOO_LARGE"}`},
		{&aiworkbench.MessageNotAcceptedError{Cause: canonicalinspect.ErrProjectionTooLarge},
			http.StatusRequestEntityTooLarge, `{"code":"CONTENT_EVIDENCE_TOO_LARGE","messageAccepted":false}`},
		{canonicalinspect.ErrProjectionTooLarge, http.StatusRequestEntityTooLarge, `{"code":"CONTENT_EVIDENCE_TOO_LARGE"}`},
		{agent.ErrContentQuoteLimit, http.StatusConflict, `{"code":"CONTENT_QUOTE_LIMIT"}`},
	} {
		w := httptest.NewRecorder()
		ctx, _ := gin.CreateTestContext(w)
		writeAIWorkbenchError(ctx, tc.err)
		require.Equal(t, tc.status, w.Code)
		require.JSONEq(t, tc.body, w.Body.String())
	}
}

func TestWorkbenchKnowledgeTooLargeAfterPlanning(t *testing.T) {
	reply := contentPreflightClarification(knowledge.ErrContextTooLarge)
	require.Contains(t, reply, "移除或更换知识库")
	require.Contains(t, reply, "规划")
	require.Contains(t, reply, "用量明细")
}
