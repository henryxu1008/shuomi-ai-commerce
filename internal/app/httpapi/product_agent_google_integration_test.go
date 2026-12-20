package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/googleinteractions"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type googleTitleFixtureTransport func(*http.Request) (*http.Response, error)

func (f googleTitleFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func isolatedGoogleTitleTransport(t *testing.T, endpoint string) http.RoundTripper {
	t.Helper()
	target, err := url.Parse(endpoint)
	require.NoError(t, err)
	base := http.DefaultTransport.(*http.Transport).Clone()
	base.DisableKeepAlives = true
	t.Cleanup(base.CloseIdleConnections)
	return googleTitleFixtureTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, googleinteractions.Origin, r.URL.Scheme+"://"+r.URL.Host)
		require.Equal(t, "/v1beta/interactions", r.URL.Path)
		forward := r.Clone(r.Context())
		forward.URL.Scheme, forward.URL.Host, forward.Host = target.Scheme, target.Host, target.Host
		return base.RoundTrip(forward)
	})
}

func googleTitleFixtureReply(t *testing.T, w http.ResponseWriter, content string) {
	t.Helper()
	w.Header().Set("Content-Type", "application/json")
	require.NoError(t, json.NewEncoder(w).Encode(map[string]any{
		"id": "interaction-fixture", "model": googleinteractions.Model, "status": "completed",
		"steps": []any{map[string]any{"type": "thought", "content": []any{}}, map[string]any{"type": "model_output", "content": []any{map[string]any{"type": "text", "text": content}}}},
		"usage": map[string]int{"total_input_tokens": 20, "total_output_tokens": 10, "total_thought_tokens": 4, "total_tokens": 34, "total_tool_use_tokens": 0},
	}))
}

func assertGoogleTitleUsage(t *testing.T, db *gorm.DB, ledger *aistore.GormInvocationRecorder) {
	t.Helper()
	var ids []string
	require.NoError(t, db.Table("ai_invocations").Where("tenant_id = ? AND operation = ?", "B", aicapability.OperationProductAgentDecision).Pluck("invocation_id", &ids).Error)
	require.Len(t, ids, 4)
	for _, id := range ids {
		fact, err := ledger.ReadModelInvocation(context.Background(), "B", id)
		require.NoError(t, err)
		require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
		require.Equal(t, &aicapability.BillableModelUsage{MappingVersion: "openai-text-v1", Complete: true, InputText: 20, OutputText: 14}, fact.BillableUsage)
		points, err := fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
		require.NoError(t, err)
		require.EqualValues(t, 48, points)
	}
}

func TestProductAgentGoogleUsesSharedExecutorWithKnowledge(t *testing.T) {
	testProductAgentOwners(t, "google knowledge")
}
