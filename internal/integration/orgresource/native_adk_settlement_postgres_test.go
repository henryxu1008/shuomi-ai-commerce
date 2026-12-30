package orgresourceadapter

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"regexp"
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
	"gorm.io/driver/postgres"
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
	// One dispatch remains pending after the crash. The next two must each
	// reserve their full bound before charging 20 micropoints and releasing the rest.
	bound, err := tariff.ReserveTextMicropoints(profile.MaximumPromptTokens, profile.MaximumCompletionTokens)
	require.NoError(t, err)
	require.Greater(t, bound, int64(20))
	const actual = int64(20)
	balance := 2*bound + actual
	limits, err := NewGormMemberLimitRepository(db, TransactionConfig{})
	require.NoError(t, err)
	_, err = limits.SetMonthlyLimit(ctx, orgresource.SetMemberLimitExecution{UnitVersion: "ai-micropoint-v1", OrganizationID: original.TenantID, MemberID: original.MemberID, ActorID: "admin", OperationID: "native-limit", ExpectedVersion: 1, Target: balance})
	require.NoError(t, err)
	require.NoError(t, db.Model(&organizationResourceBucketRow{}).Where("organization_id = ?", original.TenantID).Update("available", balance).Error)
	input := aicapability.TextInputIdentity{Profile: profile, OrganizationID: original.TenantID,
		ActorID: original.UserID, MemberID: original.MemberID, AgentRunID: original.AgentRunID, BusinessTaskID: "native-fixture-task",
		Operation: aicapability.OperationProductContentDecision}
	source := &schema.ToolInfo{Name: "inspect_product_source", Desc: "Read the bound product source",
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{Type: "object", AdditionalProperties: jsonschema.FalseSchema})}

	t.Run("abrupt process exit preserves the original claim", func(t *testing.T) {
		probe := nativeContentInterruptedProcess{
			Input: input,
			Policy: aicapability.SharedPlatformSendPolicy{
				Account: "synthetic-interrupted-content", Window: time.Hour,
				ActualLimitMicropoints: 100_000, MaxInFlight: 1,
			},
		}
		probe.Input.BusinessTaskID = "interrupted-content-task"
		probe.Input.AgentRunID = "interrupted-content-run"
		probe.Input.InvocationID = "interrupted-content-run:step:2"
		require.NoError(t, invocation.Raw("SELECT current_database()").Scan(&probe.Database).Error)
		require.NoError(t, resource.Raw("SELECT current_database()").Scan(&probe.Resource).Error)
		payload, err := json.Marshal(probe)
		require.NoError(t, err)
		binary, err := os.Executable()
		require.NoError(t, err)
		ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
		defer stop()
		child := exec.CommandContext(ctx, binary, "-test.run", "^TestNativeContentExitAtProviderHandoff$")
		child.Env = append(os.Environ(), nativeContentInterruptedEnvironment+"="+string(payload))
		output, err := child.CombinedOutput()
		var exited *exec.ExitError
		require.ErrorAs(t, err, &exited, string(output))
		require.Equal(t, nativeContentInterruptedExitCode, exited.ExitCode(), string(output))

		originals, err := recorder.ReadProductContentRunInvocations(ctx, probe.Input.OrganizationID, probe.Input.ActorID,
			probe.Input.MemberID, probe.Input.BusinessTaskID, probe.Input.AgentRunID)
		require.NoError(t, err)
		require.Len(t, originals, 1)
		require.Equal(t, probe.Input.InvocationID, originals[0].InvocationID)
		require.Equal(t, aicapability.InvocationDispatched, originals[0].Outcome)
		require.False(t, originals[0].UsageKnown)
		current := func(context.Context) (aicapability.SharedPlatformSendPolicy, error) { return probe.Policy, nil }
		claimed, err := recorder.ClaimSharedPlatformDispatch(ctx, originals[0], probe.Policy, current)
		require.NoError(t, err)
		require.False(t, claimed)
		newRound := originals[0]
		newRound.InvocationID = "interrupted-content-run:step:3"
		claimed, err = recorder.ClaimSharedPlatformDispatch(ctx, newRound, probe.Policy, current)
		require.ErrorIs(t, err, aicapability.ErrSharedPlatformSendPending)
		require.False(t, claimed)
		var bucket organizationResourceBucketRow
		require.NoError(t, resource.Take(&bucket).Error)
		require.EqualValues(t, balance-bound, bucket.Available)
		require.Zero(t, bucket.Consumed)
		require.Equal(t, bound, bucket.Reserved)
	})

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
		if bucket.Available < bound {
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
	require.Equal(t, bound-actual, bucket.Available)
	require.Equal(t, bound, bucket.Reserved)
	var reservations int64
	require.NoError(t, db.Model(&organizationResourceReservationRow{}).Count(&reservations).Error)
	require.EqualValues(t, 3, reservations)

	input.InvocationID = "native-after-balance-exhausted"
	_, err = executor.GenerateNativeProductContent(ctx, input, messages, source, admission)
	require.ErrorIs(t, err, nativeeino.ErrNotDispatched)
	require.ErrorIs(t, err, orgresource.ErrInsufficientBalance)
	require.Equal(t, 2, sends)
	_, found, err := recorder.FindInvocation(ctx, input.OrganizationID, input.MemberID, input.InvocationID, "")
	require.NoError(t, err)
	require.False(t, found)
}

const nativeContentInterruptedEnvironment = "SHUOMI_TEST_NATIVE_CONTENT_INTERRUPT"
const nativeContentInterruptedExitCode = 91

type nativeContentInterruptedProcess struct {
	Database string
	Resource string
	Input    aicapability.TextInputIdentity
	Policy   aicapability.SharedPlatformSendPolicy
}

func TestNativeContentExitAtProviderHandoff(t *testing.T) {
	payload := os.Getenv(nativeContentInterruptedEnvironment)
	if payload == "" {
		t.Skip("subprocess of the isolated native content test")
	}
	var probe nativeContentInterruptedProcess
	require.NoError(t, json.Unmarshal([]byte(payload), &probe))
	require.Regexp(t, regexp.MustCompile("^unbilled_[a-f0-9]{32}$"), probe.Database)
	dsn := os.Getenv("ISSUE398_TEST_DSN")
	require.Contains(t, dsn, "host=127.0.0.1")
	require.Contains(t, dsn, "user=issue398_owner")
	db, err := gorm.Open(postgres.Open(dsn+" dbname="+probe.Database), &gorm.Config{})
	require.NoError(t, err)
	recorder, err := aistore.NewStartupInvocationRecorder(t.Context(), db)
	require.NoError(t, err)
	require.Regexp(t, regexp.MustCompile("^unbilled_[a-f0-9]{32}$"), probe.Resource)
	resource, err := gorm.Open(postgres.Open(dsn+" dbname="+probe.Resource), &gorm.Config{})
	require.NoError(t, err)
	repo, err := NewGormModelInvocationRepository(resource, TransactionConfig{}, recorder, &modelTestAuthorizer{})
	require.NoError(t, err)
	recorder.SetUsageSettler(repo)
	executor := &nativeeino.Executor{
		Ledger: recorder, Admission: nativeeino.NewBoundedAdmission(),
		Resolve: func(context.Context, aicapability.TextInputIdentity) (nativeeino.QualifiedRoute, error) {
			return nativeeino.QualifiedRoute{Profile: probe.Input.Profile, Endpoint: nativeeino.TitlePilotOpenAIEndpoint,
				APIKey: "synthetic-only", CredentialOwner: credential.PlatformOwner}, nil
		},
		Authorize:           func(context.Context, aicapability.TextInputIdentity) error { return nil },
		AuthorizeInvocation: func(context.Context, aicapability.InvocationRecord) error { return nil },
		BaseTransport: nativeADKRoundTrip(func(*http.Request) (*http.Response, error) {
			// Exit immediately at the substitute handoff, before any SDK
			// return or deferred finalization can run.
			os.Exit(nativeContentInterruptedExitCode)
			return nil, errors.New("exit returned unexpectedly")
		}),
	}
	source := &schema.ToolInfo{Name: "inspect_product_source", Desc: "Read the bound product source",
		ParamsOneOf: schema.NewParamsOneOfByJSONSchema(&jsonschema.Schema{Type: "object", AdditionalProperties: jsonschema.FalseSchema})}
	_, err = executor.GenerateNativeProductContent(t.Context(), probe.Input,
		[]*schema.Message{schema.SystemMessage("Use the bound facts."), schema.UserMessage("Draft a title.")}, source,
		nativeeino.NativeProductContentAdmission{
			Policy: func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
				return probe.Policy, nil
			},
			AdmitSpend: func(context.Context) error { return nil },
			BeforeSend: func(context.Context) error { return nil },
		})
	t.Fatalf("SDK handoff not reached: %v", err)
}
