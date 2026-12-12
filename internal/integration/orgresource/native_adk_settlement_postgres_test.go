package orgresourceadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/adk"
	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/schema"
	"github.com/eino-contrib/jsonschema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	aistore "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/store"
	nativeeino "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/orgresource"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type nativeADKRoundTrip func(*http.Request) (*http.Response, error)

func (f nativeADKRoundTrip) RoundTrip(request *http.Request) (*http.Response, error) {
	return f(request)
}

type nativeADKFixtureModel struct {
	model.BaseChatModel
	executor  *nativeeino.Executor
	input     aicapability.TextInputIdentity
	admission nativeeino.NativeProductContentAdmission
	source    *schema.ToolInfo
	calls     *int
}

func (m nativeADKFixtureModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	if len(tools) != 1 {
		return nil, errors.New("expected one bound source tool")
	}
	m.source = tools[0]
	return m, nil
}

func (m nativeADKFixtureModel) Generate(ctx context.Context, messages []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	if tools := model.GetCommonOptions(nil, opts...).Tools; len(tools) == 1 {
		m.source = tools[0]
	}
	if m.source == nil {
		return nil, errors.New("ADK did not bind the fixture source tool")
	}
	*m.calls++
	input := m.input
	input.InvocationID = fmt.Sprintf("native-round-%d", *m.calls)
	return m.executor.GenerateNativeProductContent(ctx, input, messages, m.source, m.admission)
}

const nativeADKFixtureSource = "material paper, SKU M-42"

type nativeADKSourceTool struct {
	definition *schema.ToolInfo
	reads      *int
}

func (s nativeADKSourceTool) Info(context.Context) (*schema.ToolInfo, error) {
	return s.definition, nil
}

func (s nativeADKSourceTool) InvokableRun(_ context.Context, arguments string, _ ...tool.Option) (string, error) {
	if arguments != "{}" {
		return "", errors.New("unexpected fixture tool arguments")
	}
	*s.reads++
	return nativeADKFixtureSource, nil
}

// The provider and source tool are substitutes. The Eino loop, governed
// transport, original Invocation and both Resource transactions are real.
func TestNativeADKContentLoopSettlesEveryRoundPostgres(t *testing.T) {
	resource, invocation := rejectionPostgresDatabases(t)
	ctx := t.Context()
	start := time.Now().UTC().Truncate(time.Microsecond)
	db, _, _, auth, original := modelPointFixtureWithDatabases(t, resource, invocation, start)
	require.NoError(t, db.Model(&organizationResourceBucketRow{}).
		Where("organization_id = ?", original.TenantID).Update("available", 40).Error)
	require.NoError(t, invocation.Exec("ALTER TABLE ai_invocations ADD COLUMN settlement_due_at timestamptz, ADD COLUMN shared_dispatch_account text, ADD COLUMN shared_usage_observed_at timestamptz").Error)
	require.NoError(t, invocation.Exec("CREATE INDEX idx_ai_invocations_settlement_due ON ai_invocations (settlement_due_at, invocation_id) WHERE settlement_due_at IS NOT NULL").Error)

	require.NoError(t, invocation.Exec("CREATE INDEX idx_ai_invocations_shared_dispatch_account ON ai_invocations (shared_dispatch_account, shared_usage_observed_at) WHERE shared_dispatch_account IS NOT NULL").Error)

	// Reopen prepared statements after changing the isolated Invocation schema.
	prepared, err := gorm.Open(invocation.Dialector, &gorm.Config{Logger: invocation.Logger})
	require.NoError(t, err)
	pool, err := prepared.DB()
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	recorder, err := aistore.NewDirectSettlementInvocationRecorder(prepared)
	require.NoError(t, err)
	repo, err := NewGormModelInvocationRepository(db, TransactionConfig{}, recorder, auth)
	require.NoError(t, err)
	recorder.SetUsageSettler(repo)

	tariff := original.OfficialTariff
	tariff.Currency, tariff.Model, tariff.Channel = "USD", aicapability.SingleImageMiniModel, "openai-direct"
	profile := aicapability.ModelProfile{
		ClientName: "content-bound", ConnectionID: "fixture-connection", ProviderID: "openai", ModelID: tariff.Model,
		EndpointIdentityDigest: nativeeino.EndpointIdentityDigest(nativeeino.TitlePilotOpenAIEndpoint),
		AdapterKind:            string(nativeeino.AdapterOpenAICompatible), AdapterPolicyVersion: nativeeino.OpenAIMiniTextAdapterPolicy,
		CredentialVersion: "fixture", RoutingPolicyVersion: "fixture", PromptVersion: "fixture", OutputSchemaVersion: "fixture",
		BillingMode: aicapability.ModelPlatformPoints, UsageMappingVersion: "openai-text-v1", CostPricingVersion: tariff.PriceVersion,
		OfficialTariff: tariff, Currency: "CNY", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000,
		MaximumPromptTokens: 4096, MaximumCompletionTokens: 128, MaximumInputBytes: 16384,
		MaximumOutputBytes: 16384, DeadlineBound: 5 * time.Second,
	}
	input := aicapability.TextInputIdentity{Profile: profile, OrganizationID: original.TenantID,
		ActorID: original.UserID, MemberID: original.MemberID, AgentRunID: original.AgentRunID,
		Operation: aicapability.OperationProductContentDecision}
	source := &schema.ToolInfo{Name: "inspect_product_source", Desc: "Read the bound product source",
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{Type: "object", AdditionalProperties: jsonschema.FalseSchema})}

	var sends int
	executor := &nativeeino.Executor{
		Ledger: recorder, Admission: nativeeino.NewBoundedAdmission(),
		Resolve: func(context.Context, aicapability.TextInputIdentity) (nativeeino.QualifiedRoute, error) {
			return nativeeino.QualifiedRoute{Profile: profile, Endpoint: nativeeino.TitlePilotOpenAIEndpoint,
				APIKey: "synthetic-only", CredentialOwner: credential.PlatformOwner}, nil
		},
		Authorize:           func(context.Context, aicapability.TextInputIdentity) error { return nil },
		AuthorizeInvocation: auth.AuthorizeModelInvocation,
		BaseTransport: nativeADKRoundTrip(func(r *http.Request) (*http.Response, error) {
			sends++
			message := `{"role":"assistant","content":null,"tool_calls":[{"id":"source-call","type":"function","function":{"name":"inspect_product_source","arguments":"{}"}}]}`
			reason := "tool_calls"
			if sends == 2 {
				var request struct {
					Messages []struct {
						Role    string `json:"role"`
						Content string `json:"content"`
						CallID  string `json:"tool_call_id"`
					} `json:"messages"`
				}
				if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
					return nil, err
				}
				if len(request.Messages) == 0 {
					return nil, errors.New("native second round has no messages")
				}
				last := request.Messages[len(request.Messages)-1]
				if last.Role != "tool" || last.CallID != "source-call" || last.Content != nativeADKFixtureSource {
					return nil, errors.New("native second round missing the associated source result")
				}
				message, reason = `{"role":"assistant","content":"Paper Product M-42"}`, "stop"
			}
			reply := fmt.Sprintf(`{"id":"synthetic-round-%d","object":"chat.completion","created":1,"model":%q,"choices":[{"index":0,"message":%s,"finish_reason":%q}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":0},"completion_tokens_details":{"reasoning_tokens":0}}}`, sends, profile.ModelID, message, reason)
			return &http.Response{StatusCode: http.StatusOK,
				Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(reply)), Request: r}, nil
		}),
	}
	admit := func(ctx context.Context) error {
		var bucket organizationResourceBucketRow
		if err := db.WithContext(ctx).Where("organization_id = ? AND resource_type = ?", input.OrganizationID, orgresource.ResourceAIPoint).
			Take(&bucket).Error; err != nil {
			return err
		}
		if bucket.Available <= 0 {
			return orgresource.ErrInsufficientBalance
		}
		return nil
	}

	admission := nativeeino.NativeProductContentAdmission{
		Policy: func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
			return aicapability.SharedPlatformSendPolicy{Account: "fixture-adk-payer", Window: time.Hour, ActualLimitMicropoints: 100, MaxInFlight: 1}, nil
		},
		AdmitSpend: admit,
		BeforeSend: func(context.Context) error { return nil },
	}

	var reads, calls int
	var config adk.ToolsConfig
	config.ToolsNodeConfig.Tools = []tool.BaseTool{nativeADKSourceTool{definition: source, reads: &reads}}
	child, err := adk.NewChatModelAgent(ctx, &adk.ChatModelAgentConfig{
		Name: "isolated_product_content", Description: "Read from the bound source only when needed", MaxIterations: 2,
		ToolsConfig: config, Model: nativeADKFixtureModel{executor: executor, input: input, admission: admission, calls: &calls},
	})
	require.NoError(t, err)
	messages := []*schema.Message{schema.SystemMessage("Use saved product facts."), schema.UserMessage("Draft an English title.")}
	runner := adk.NewRunner(ctx, adk.RunnerConfig{Agent: child})
	events := runner.Run(ctx, messages)
	for event, ok := events.Next(); ok; event, ok = events.Next() {
		require.NoError(t, event.Err)
	}
	require.Equal(t, 2, sends)
	require.Equal(t, 1, reads)
	for _, id := range []string{"native-round-1", "native-round-2"} {
		fact, found, err := recorder.FindInvocation(ctx, input.OrganizationID, input.MemberID, id, "")
		require.NoError(t, err)
		require.True(t, found)
		require.True(t, fact.UsageKnown)
		require.EqualValues(t, 15, fact.TotalTokens)
		require.NoError(t, repo.ConfirmModelInvocationSettlement(ctx, input.OrganizationID, id, input.AgentRunID))
	}
	var bucket organizationResourceBucketRow
	require.NoError(t, db.Take(&bucket).Error)
	require.EqualValues(t, 40, bucket.Consumed)
	require.Zero(t, bucket.Available)
	require.Zero(t, bucket.Reserved)
	var reservations int64
	require.NoError(t, db.Model(&organizationResourceReservationRow{}).Count(&reservations).Error)
	require.Zero(t, reservations)

	input.InvocationID = "native-after-balance-exhausted"
	_, err = executor.GenerateNativeProductContent(ctx, input, messages, source, admission)
	require.ErrorIs(t, err, nativeeino.ErrNotDispatched)
	require.ErrorIs(t, err, orgresource.ErrInsufficientBalance)
	require.Equal(t, 2, sends)
	_, found, err := recorder.FindInvocation(ctx, input.OrganizationID, input.MemberID, input.InvocationID, "")
	require.NoError(t, err)
	require.False(t, found)
}
