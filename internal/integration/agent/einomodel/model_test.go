package einomodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/stretchr/testify/require"
)

type testSnapshotReader struct{ snapshot agentconfig.Snapshot }

func (r testSnapshotReader) LoadSnapshot(context.Context, agent.Scope, agent.ConfigurationSnapshotRef) (agentconfig.Snapshot, error) {
	return r.snapshot, nil
}
func (r testSnapshotReader) CheckRegisteredTextExecutionMode(context.Context, agent.ExecutionIdentity, agent.ConfigurationSnapshotRef, agent.ModeSnapshotRef) (agentconfig.ModeSnapshot, error) {
	return agentconfig.ModeSnapshot{}, nil
}

type testLedger struct {
	claimed bool
	records []aicapability.InvocationRecord
}

func (l *testLedger) ClaimInvocation(_ context.Context, r aicapability.InvocationRecord) (bool, error) {
	l.records = append(l.records, r)
	if l.claimed {
		return false, nil
	}
	l.claimed = true
	return true, nil
}
func (l *testLedger) ReserveAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	return nil
}
func (l *testLedger) ReleaseAIInvocationUsage(context.Context, string, string) error { return nil }
func (l *testLedger) RecordInvocation(_ context.Context, r aicapability.InvocationRecord) error {
	l.records = append(l.records, r)
	return nil
}

func TestTitleAdapterUsesFrozenProfileAndSharedEinoExecutor(t *testing.T) {
	sends := 0
	server := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, _ *http.Request) {
		sends++
		content := `{"Kind":"interrupt","Tool":{"ID":"","Version":""},"Candidate":{"Changes":null},"Unresolved":["need evidence"],"Confidence":[]}`
		if sends == 2 {
			content = "invalid title JSON"
		}
		_, _ = fmt.Fprintf(w, `{"id":"chatcmpl-test","object":"chat.completion","created":1,"model":"synthetic-title","choices":[{"index":0,"message":{"role":"assistant","content":%q},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":0}}}`, content)
	}))
	defer server.Close()
	endpointHash := sha256.Sum256([]byte(server.URL))
	profile := aicapability.ModelProfile{ConnectionID: "fixture-connection", ClientName: "title", ProviderID: "synthetic", AdapterKind: "openai-compatible",
		ModelID: "synthetic-title", EndpointIdentityDigest: hex.EncodeToString(endpointHash[:]), CredentialVersion: "v1",
		RoutingPolicyVersion: "route-v1", AdapterPolicyVersion: "adapter-v1", PromptVersion: "prompt-v1",
		OutputSchemaVersion: "schema-v1", UsageMappingVersion: "usage-v1", CostPricingVersion: "cost-v1", OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "points-v1", FXVersion: "fixture-fx-identity", Currency: "USD", CNYMicrosPerCurrencyUnit: 1000000, Model: "synthetic-title", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000}}, Currency: "USD", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000,
		MaximumPromptTokens: 8192, MaximumCompletionTokens: 64, MaximumInputBytes: 16 << 10,
		MaximumOutputBytes: 16 << 10, DeadlineBound: 5 * time.Second}
	identity := authidentity.AuthenticatedIdentity{TenantID: "org-1", EffectiveOrganizationID: "org-1",
		UserID: "actor-1", EffectiveMemberID: "member-1", TokenExpiresAt: time.Now().Add(time.Hour)}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), identity)
	ref := agent.ConfigurationSnapshotRef{Kind: agentconfig.SnapshotKind, ID: uuid.NewString(), Digest: fmt.Sprintf("%064x", 1)}
	binding := agent.Binding{ContextKind: "acquisition", ContextID: "op-1", ProductKey: "product-1", CatalogVersion: "1", PublicationID: "publication-1", TargetPlatform: "shein"}
	modeRef := agent.ModeSnapshotRef{Kind: agent.ExecutionModeSnapshotKind, ID: uuid.NewString(), Digest: fmt.Sprintf("%064x", 2)}
	snapshot := agentconfig.Snapshot{MemberID: identity.EffectiveMemberID, AgentID: agentconfig.TitleAgentID, AgentVersion: agentconfig.TitleAgentVersion, ExecutionModelProfile: profile,
		Request: agent.Request{ModeSnapshotRef: modeRef, Binding: binding, PolicyVersion: agentconfig.TitlePolicyVersion, PromptVersion: agentconfig.TitlePromptVersion,
			Limits: agent.Limits{Steps: 12, ModelCalls: 6, Tokens: 10000, CostMicros: 10000, Currency: "USD", Runtime: time.Minute}}}
	ledger := &testLedger{}
	executor := &governed.Executor{Ledger: ledger, Admission: governed.NewBoundedAdmission(),
		Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
		Resolve: func(context.Context, aicapability.TextInputIdentity) (governed.QualifiedRoute, error) {
			return governed.QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
		}}
	model, err := NewAgentTextModel(executor, testSnapshotReader{snapshot},
		func(context.Context, string) (aicapability.ModelProfile, error) { return profile, nil },
		func(context.Context, string) TextRouteReadiness { return TextRouteAvailable },
		[]commercetool.ToolRef{{ID: "product.snapshot.read", Version: "v1"}},
		func(context.Context) (authidentity.AuthenticatedIdentity, error) { return identity, nil })
	require.NoError(t, err)
	input := agent.ModelInput{ModeSnapshotRef: modeRef, ConfigurationSnapshotRef: ref, Binding: binding, PolicyVersion: "title-review-v1",
		PromptVersion: agentconfig.TitlePromptVersion, AgentRunID: uuid.NewString(), AgentID: agentconfig.TitleAgentID, AgentVersion: agentconfig.TitleAgentVersion}
	t.Run("live execution identity without manufacturing a JWT identity", func(t *testing.T) {
		bounded, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		calls := 0
		execution, err := model.WithExecutionResolver(func(ctx context.Context) (agent.ExecutionIdentity, error) {
			_, authenticated := authidentity.AuthenticatedIdentityFromContext(ctx)
			require.False(t, authenticated)
			calls++
			return agent.ExecutionIdentity{OrganizationID: "org-1", ActorID: "actor-1", MemberID: "member-1"}, nil
		})
		require.NoError(t, err)
		quote, err := execution.Quote(bounded, input)
		require.NoError(t, err)
		require.True(t, quote.Known)
		require.Equal(t, 1, calls)
		_, err = model.Quote(bounded, input)
		require.Error(t, err, "request-only assembly must stay closed to workers")
		_, err = execution.Quote(context.Background(), input)
		require.Error(t, err, "execution needs a real activity deadline")
	})
	quote, err := model.Quote(ctx, input)
	require.NoError(t, err)
	require.True(t, quote.Known)
	input.UpperBound, input.InvocationID = quote, uuid.NewString()
	result, err := model.Decide(ctx, input)
	require.NoError(t, err)
	require.Equal(t, "interrupt", result.Action.Kind)
	require.Equal(t, int64(15), result.Usage.Tokens)
	require.Equal(t, 1, sends)
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationSucceeded, ledger.records[1].Outcome)
	for _, record := range ledger.records {
		require.Empty(t, record.BusinessTaskID, "acquisition operation ID is not a BusinessTask ID")
		require.Equal(t, input.AgentRunID, record.AgentRunID)
	}

	ledger.claimed = false // A new invocation ID can be claimed by the fake ledger.
	input.InvocationID = uuid.NewString()
	result, err = model.Decide(ctx, input)
	require.ErrorIs(t, err, agent.ErrModelInvalidOutput)
	require.Equal(t, input.InvocationID, result.InvocationID)
	require.True(t, result.Usage.Known)
	require.Equal(t, int64(15), result.Usage.Tokens)
	require.Equal(t, int64(15), result.Usage.CostMicros)
	require.Empty(t, result.Action.Kind)
	require.Equal(t, 2, sends)
	require.Equal(t, aicapability.InvocationUsageObservedFailed, ledger.records[len(ledger.records)-1].Outcome)
}
