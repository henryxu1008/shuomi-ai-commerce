package einomodel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"github.com/stretchr/testify/require"
)

type recordingLedger struct {
	claimed     bool
	claimErr    error
	reserveErr  error
	replayClaim bool
	reserved    bool
	records     []aicapability.InvocationRecord
}

type parallelAdmissionLedger struct {
	mu      sync.Mutex
	claimed map[string]bool
}

func (l *parallelAdmissionLedger) ClaimInvocation(_ context.Context, record aicapability.InvocationRecord) (bool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.claimed[record.InvocationID] {
		return false, nil
	}
	l.claimed[record.InvocationID] = true
	return true, nil
}
func (*parallelAdmissionLedger) ReserveAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	return nil
}
func (*parallelAdmissionLedger) ReleaseAIInvocationUsage(context.Context, string, string) error {
	return nil
}
func (*parallelAdmissionLedger) RecordInvocation(context.Context, aicapability.InvocationRecord) error {
	return nil
}

func TestExecutorBoundsOverlappingSendsForOneCredential(t *testing.T) {
	var sends atomic.Int32
	release := make(chan struct{})
	server := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, _ *http.Request) {
		sends.Add(1)
		<-release
		_, _ = fmt.Fprint(w, `{"id":"chatcmpl-test","object":"chat.completion","created":1,"model":"synthetic-model","choices":[{"index":0,"message":{"role":"assistant","content":"READY"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":0}}}`)
	}))
	defer server.Close()
	profile := testTextProfile(server.URL)
	ledger := &parallelAdmissionLedger{claimed: make(map[string]bool)}
	executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
		Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
			return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
		},
		Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }}
	var calls sync.WaitGroup
	for i := range 12 {
		calls.Add(1)
		go func(index int) {
			defer calls.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
			defer cancel()
			input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1",
				Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: fmt.Sprintf("inv-%d", index),
				System: "system", Prompt: "prompt", Profile: profile}
			quote, err := aicapability.QuoteText(input)
			if err == nil {
				_, _ = executor.Generate(ctx, input, quote, nil)
			}
		}(i)
	}
	deadline := time.Now().Add(5 * time.Second)
	for sends.Load() < 10 && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	// Give the remaining contenders time to reach the same route's admission.
	time.Sleep(100 * time.Millisecond)
	observed := sends.Load()
	close(release)
	calls.Wait()
	require.EqualValues(t, 10, observed, "a credential must not have more than ten simultaneous model sends")
}

func TestExecutorAdmissionDeadlineLeavesDurableNoSendFact(t *testing.T) {
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sends.Add(1) }))
	defer server.Close()
	profile := testTextProfile(server.URL)
	input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1",
		Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "admission-expired",
		System: "system", Prompt: "prompt", Profile: profile}
	quote, err := aicapability.QuoteText(input)
	require.NoError(t, err)
	admission := NewBoundedAdmission()
	for range 15 {
		release, acquireErr := admission.Acquire(context.Background(), input)
		require.NoError(t, acquireErr)
		release()
	}
	ledger := &recordingLedger{}
	executor := Executor{Ledger: ledger, Admission: admission,
		Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
			return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
		},
		Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }}
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	_, err = executor.Generate(ctx, input, quote, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.ErrorIs(t, err, ErrNoDispatchReleased)
	require.Zero(t, sends.Load())
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationFailed, ledger.records[1].Outcome)
	require.True(t, ledger.records[1].UsageKnown)
	require.Zero(t, ledger.records[1].TotalTokens)
}

func TestExecutorFinalGateRechecksDeadlineAfterSlowAuthorization(t *testing.T) {
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sends.Add(1) }))
	defer server.Close()
	profile := testTextProfile(server.URL)
	input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1",
		Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "slow-final-gate",
		System: "system", Prompt: "prompt", Profile: profile}
	quote, err := aicapability.QuoteText(input)
	require.NoError(t, err)
	ledger := &recordingLedger{}
	var authorizations atomic.Int32
	executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
		Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
			return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
		},
		Authorize: func(ctx context.Context, _ aicapability.TextInputIdentity) error {
			if authorizations.Add(1) == 2 {
				<-ctx.Done() // A stale dependency may still return nil after this wait.
			}
			return nil
		}}
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()
	_, err = executor.Generate(ctx, input, quote, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.ErrorIs(t, err, ErrNoDispatchReleased)
	require.Zero(t, sends.Load())
	require.EqualValues(t, 2, authorizations.Load())
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationFailed, ledger.records[1].Outcome)
}

// A deadline can have elapsed before the context cancellation callback runs.
// Keep the absolute deadline fixed while making that pending notification
// deterministic; the standard-library scheduler probe reproduces this state.
type pendingDeadlineContext struct {
	context.Context
	deadline time.Time
}

func (c pendingDeadlineContext) Deadline() (time.Time, bool) { return c.deadline, true }

func TestExecutorRejectsDeadlineBeforeCancellationCallback(t *testing.T) {
	for _, stage := range []string{"before_admission", "after_authorization", "after_consumer_gate"} {
		t.Run(stage, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				deadline := time.Now().Add(time.Second)
				pending, cancel := context.WithCancel(context.Background())
				defer cancel()
				ctx := pendingDeadlineContext{Context: pending, deadline: deadline}
				require.NotNil(t, ctx.Done(), "cancellation is deliverable but not yet notified")
				expire := func() {
					time.Sleep(time.Until(deadline))
					require.False(t, time.Now().Before(deadline))
					require.NoError(t, ctx.Err(), "the cancellation callback is still pending")
				}
				profile := testTextProfile("https://model.invalid")
				input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1",
					Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "pending-cancellation-" + stage,
					System: "system", Prompt: "prompt", Profile: profile}
				quote, err := aicapability.QuoteText(input)
				require.NoError(t, err)
				ledger := &recordingLedger{}
				var sends, authorizations int
				executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
					Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
						return QualifiedRoute{Profile: profile, Endpoint: "https://model.invalid", APIKey: "synthetic-only"}, nil
					},
					Authorize: func(context.Context, aicapability.TextInputIdentity) error {
						authorizations++
						if stage == "after_authorization" && authorizations == 2 {
							expire()
						}
						return nil
					},
					BaseTransport: diagnosticTransport(func(*http.Request) (*http.Response, error) {
						sends++
						return nil, errors.New("unexpected synthetic transport handoff")
					})}
				var beforeSend func(context.Context) (func(), error)
				cleaned := false
				if stage == "after_consumer_gate" {
					beforeSend = func(context.Context) (func(), error) {
						expire()
						return func() { cleaned = true }, nil
					}
				}
				if stage == "before_admission" {
					expire()
				}
				_, err = executor.GenerateWithGate(ctx, input, quote, nil, beforeSend)
				require.Zero(t, sends, "an elapsed absolute deadline forbids transport even before cancellation notification")
				require.ErrorIs(t, err, ErrNotDispatched)
				if stage == "before_admission" {
					require.Empty(t, ledger.records, "an expired call cannot claim or reserve")
					require.False(t, ledger.claimed)
					require.False(t, ledger.reserved)
				} else {
					require.ErrorIs(t, err, ErrNoDispatchReleased)
					require.Len(t, ledger.records, 2)
					require.Equal(t, aicapability.InvocationFailed, ledger.records[1].Outcome)
					require.True(t, ledger.records[1].UsageKnown)
					require.Zero(t, ledger.records[1].TotalTokens)
				}
				if stage == "after_consumer_gate" {
					require.True(t, cleaned, "the existing consumer permit must still be released")
				}
			})
		})
	}
}

func (l *recordingLedger) ClaimInvocation(_ context.Context, r aicapability.InvocationRecord) (bool, error) {
	l.records = append(l.records, r)
	if l.claimErr != nil {
		l.claimed = true // The durable insert may have committed before its response was lost.
		return false, l.claimErr
	}
	if l.replayClaim {
		return false, nil
	}
	if l.claimed {
		return false, nil
	}
	l.claimed = true
	return true, nil
}

func TestExecutorPreservesUnknownClaimInsteadOfInventingNoDispatch(t *testing.T) {
	for _, tc := range []struct {
		name     string
		claimErr error
		replay   bool
	}{
		{name: "lost claim response", claimErr: errors.New("claim response lost")},
		{name: "existing claim", replay: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sends := 0
			server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sends++ }))
			defer server.Close()
			profile := testTextProfile(server.URL)
			input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1", Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "inv-claim",
				System: "system", Prompt: "prompt", Profile: profile}
			quote, err := aicapability.QuoteText(input)
			require.NoError(t, err)
			ledger := &recordingLedger{claimErr: tc.claimErr, replayClaim: tc.replay}
			executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
				},
				Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
			}
			_, err = executor.Generate(context.Background(), input, quote, nil)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.NotErrorIs(t, err, ErrNotDispatched)
			require.NotErrorIs(t, err, ErrNoDispatchReleased)
			require.Zero(t, sends)
			require.False(t, ledger.reserved)
			require.Len(t, ledger.records, 1, "no terminal no-dispatch fact may be invented")
		})
	}
}
func (l *recordingLedger) ReserveAIInvocationUsage(context.Context, string, string, string, int64, time.Time) error {
	l.reserved = l.reserveErr == nil
	return l.reserveErr
}
func (l *recordingLedger) ReleaseAIInvocationUsage(context.Context, string, string) error { return nil }
func (l *recordingLedger) RecordInvocation(_ context.Context, r aicapability.InvocationRecord) error {
	l.records = append(l.records, r)
	return nil
}

func testTextProfile(endpoint string) aicapability.ModelProfile {
	return aicapability.ModelProfile{
		ClientName: "org-planning", ConnectionID: "fixture-connection", ProviderID: "synthetic", AdapterKind: string(AdapterOpenAICompatible),
		ModelID: "synthetic-model", EndpointIdentityDigest: endpointDigest(endpoint), CredentialVersion: "v1",
		RoutingPolicyVersion: "routing-v1", AdapterPolicyVersion: "adapter-v1", PromptVersion: "prompt-v1",
		OutputSchemaVersion: "schema-v1", UsageMappingVersion: "usage-v1", CostPricingVersion: "price-v1", OfficialTariff: aicapability.OfficialModelTariff{UnitVersion: aicapability.AIPointMicrounitV1, PriceVersion: "points-v1", FXVersion: "fixture-fx-identity", Currency: "USD", CNYMicrosPerCurrencyUnit: 1000000, Model: "synthetic-model", Channel: "fixture-channel", UsageVersion: "openai-text-v1", Rates: aicapability.OfficialModelRates{InputText: 10000, OutputText: 10000}}, Currency: "USD", InputMicrosPerMillion: 1000000, OutputMicrosPerMillion: 1000000,
		MaximumPromptTokens: 8192, MaximumCompletionTokens: 64, MaximumInputBytes: 16 << 10,
		MaximumOutputBytes: 16 << 10, DeadlineBound: 5 * time.Second,
	}
}

func TestExecutorRequiresSettleableTextUsage(t *testing.T) {
	for _, tc := range []struct {
		name, details    string
		cachePrice       int64
		invalid, unknown bool
	}{
		{"missing cache count", "", 5000, false, true},
		{"missing count invalid answer", "", 5000, true, true},
		{"cached without price", `,"prompt_tokens_details":{"cached_tokens":2}`, 0, false, true},
		{"unpriced invalid answer", `,"prompt_tokens_details":{"cached_tokens":2}`, 0, true, true},
		{"zero cache", `,"prompt_tokens_details":{"cached_tokens":0}`, 0, false, false},
		{"priced cache", `,"prompt_tokens_details":{"cached_tokens":2}`, 5000, false, false},
		{"priced invalid answer", `,"prompt_tokens_details":{"cached_tokens":2}`, 5000, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sends atomic.Int32
			server := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, _ *http.Request) {
				sends.Add(1)
				_, _ = fmt.Fprintf(w, `{"id":"chatcmpl-test","object":"chat.completion","model":"synthetic-model","choices":[{"index":0,"message":{"role":"assistant","content":"READY"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15%s}}`, tc.details)
			}))
			defer server.Close()
			p := testTextProfile(server.URL)
			p.OfficialTariff.Rates.CachedInputText = tc.cachePrice
			input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "actor", MemberID: "member", InvocationID: "inv", Operation: aicapability.OperationAIWorkbenchChatPlan, System: "system", Prompt: "prompt", Profile: p}
			quote, err := aicapability.QuoteText(input)
			require.NoError(t, err)
			ledger := &recordingLedger{}
			executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					return QualifiedRoute{Profile: p, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
				},
				Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }}
			validated := false
			out, err := executor.Generate(t.Context(), input, quote, func(string) error {
				validated = true
				if tc.invalid {
					return ErrInvalid
				}
				return nil
			})
			require.True(t, ledger.reserved)
			if tc.unknown {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Empty(t, out.Content)
				require.False(t, validated)
				require.Len(t, ledger.records, 1)
				require.Equal(t, aicapability.InvocationDispatched, ledger.records[0].Outcome)
			} else {
				require.True(t, validated)
				require.Len(t, ledger.records, 2)
				fact := ledger.records[1]
				if tc.invalid {
					require.ErrorIs(t, err, ErrObservedInvalidSettled)
					require.Equal(t, aicapability.InvocationUsageObservedFailed, fact.Outcome)
				} else {
					require.NoError(t, err)
					require.Equal(t, aicapability.InvocationSucceeded, fact.Outcome)
				}
				require.NotNil(t, fact.BillableUsage)
				_, err = fact.OfficialTariff.SettlementMicropoints(*fact.BillableUsage)
				require.NoError(t, err)
			}
			_, err = executor.Generate(t.Context(), input, quote, nil)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.EqualValues(t, 1, sends.Load())
		})
	}
}

func TestExecutorSettlesOneObservedPlannerInvocation(t *testing.T) {
	testExecutorSettlesOneObservedInvocation(t, aicapability.OperationAIWorkbenchChatPlan)
}

func TestExecutorSettlesOneSkillAuthoringInvocation(t *testing.T) {
	testExecutorSettlesOneObservedInvocation(t, aicapability.OperationAIWorkbenchSkillAuthoring)
}

func TestExecutorSettlesOneChatIntentInvocation(t *testing.T) {
	testExecutorSettlesOneObservedInvocation(t, aicapability.OperationAIWorkbenchChatIntent)
}

func TestExecutorSettlesOneProjectPlanInvocation(t *testing.T) {
	testExecutorSettlesOneObservedInvocation(t, aicapability.OperationAIWorkbenchProjectPlan)
}

func testExecutorSettlesOneObservedInvocation(t *testing.T, operation aicapability.Operation) {
	t.Helper()
	sends := 0
	server := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, _ *http.Request) {
		sends++
		_, _ = fmt.Fprint(w, `{"id":"chatcmpl-test","object":"chat.completion","created":1,"model":"synthetic-model","choices":[{"index":0,"message":{"role":"assistant","content":"READY"},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":0}}}`)
	}))
	defer server.Close()
	profile := testTextProfile(server.URL)
	input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1", Operation: operation, InvocationID: "inv-1", System: "system", Prompt: "prompt", Profile: profile}
	quote, err := aicapability.QuoteText(input)
	require.NoError(t, err)
	ledger := &recordingLedger{}
	require.Zero(t, sends)
	require.False(t, ledger.reserved)
	authCalls := 0
	executor := Executor{
		Ledger: ledger, Admission: NewBoundedAdmission(),
		Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
			return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
		},
		Authorize: func(context.Context, aicapability.TextInputIdentity) error { authCalls++; return nil },
	}
	result, err := executor.Generate(context.Background(), input, quote, func(s string) error {
		if s != "READY" {
			return ErrInvalid
		}
		return nil
	})
	require.NoError(t, err)
	require.Equal(t, "READY", result.Content)
	require.Equal(t, 1, sends)
	require.GreaterOrEqual(t, authCalls, 2)
	require.True(t, ledger.reserved)
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationDispatched, ledger.records[0].Outcome)
	require.Equal(t, aicapability.InvocationSucceeded, ledger.records[1].Outcome)
	require.Equal(t, operation, ledger.records[1].Operation)
	require.Equal(t, aicapability.CapabilityAIWorkbenchChatPlanning, ledger.records[1].Capability)
	require.Empty(t, ledger.records[1].AgentRunID)
	require.Empty(t, ledger.records[1].BusinessTaskID)
	require.Equal(t, 15, ledger.records[1].TotalTokens)
	require.Equal(t, quote.InputHash, ledger.records[1].InputHash)

	_, err = executor.Generate(context.Background(), input, quote, nil)
	require.Error(t, err)
	require.Equal(t, 1, sends)

	invalidInput := input
	invalidInput.InvocationID = "inv-invalid"
	ledger.claimed = false // The fake tracks one claim at a time; this is a new invocation ID.
	invalidQuote, err := aicapability.QuoteText(invalidInput)
	require.NoError(t, err)
	invalid, err := executor.Generate(context.Background(), invalidInput, invalidQuote, func(string) error { return ErrInvalid })
	require.ErrorIs(t, err, ErrInvalid)
	require.True(t, invalid.Usage.Known, "terminal invalid output must retain observed usage")
	require.Equal(t, 15, invalid.Usage.TotalTokens)
	require.Equal(t, 2, sends)
	require.Equal(t, aicapability.InvocationUsageObservedFailed, ledger.records[len(ledger.records)-1].Outcome)
}

type unavailableTerminalLedger struct {
	recordingLedger
	permitHeld, attempted, heldAtWrite bool
}

func (l *unavailableTerminalLedger) ReserveInvocationTerminal(context.Context, string, string) (context.Context, func(), error) {
	l.attempted = l.permitHeld
	return nil, nil, context.DeadlineExceeded
}

func (l *unavailableTerminalLedger) RecordInvocation(ctx context.Context, r aicapability.InvocationRecord) error {
	l.heldAtWrite = l.permitHeld
	return l.recordingLedger.RecordInvocation(ctx, r)
}

func TestSkillFenceWithoutTerminalCapacityRefusesBeforeSend(t *testing.T) {
	var sends atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sends.Add(1) }))
	defer server.Close()
	profile := testTextProfile(server.URL)
	input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1",
		Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "no-writer", System: "system", Prompt: "prompt", Profile: profile}
	quote, err := aicapability.QuoteText(input)
	require.NoError(t, err)
	ledger := &unavailableTerminalLedger{}
	executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
		Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
			return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
		},
		Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }}
	_, err = executor.GenerateWithGate(WithSkillFence(context.Background()), input, quote, nil, func(context.Context) (func(), error) {
		ledger.permitHeld = true
		return func() { ledger.permitHeld = false }, nil
	})
	require.ErrorIs(t, err, ErrNoDispatchReleased)
	require.True(t, ledger.attempted)
	require.False(t, ledger.heldAtWrite)
	require.Zero(t, sends.Load())
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationFailed, ledger.records[1].Outcome)
}

func TestExecutorFinalGateDenialHasNoNetworkSend(t *testing.T) {
	sends := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { sends++ }))
	defer server.Close()
	profile := testTextProfile(server.URL)
	input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1", Operation: aicapability.OperationAIWorkbenchChatPlan, InvocationID: "inv-2", System: "system", Prompt: "prompt", Profile: profile}
	quote, err := aicapability.QuoteText(input)
	require.NoError(t, err)
	ledger := &recordingLedger{}
	checks := 0
	executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
		Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
			return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "synthetic-only"}, nil
		},
		Authorize: func(context.Context, aicapability.TextInputIdentity) error {
			checks++
			if checks > 1 {
				return errors.New("permission revoked")
			}
			return nil
		},
	}
	_, err = executor.Generate(context.Background(), input, quote, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.Zero(t, sends)
	require.Len(t, ledger.records, 2)
	require.Equal(t, aicapability.InvocationFailed, ledger.records[1].Outcome)
}

func TestExecutorPreReservationGateStopsLateClaim(t *testing.T) {
	sends := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { sends++ }))
	defer server.Close()
	profile := testTextProfile(server.URL)
	input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1", Operation: aicapability.OperationAIWorkbenchStoreRoute, InvocationID: "route-inv", System: "system", Prompt: "question", Profile: profile}
	quote, err := aicapability.QuoteText(input)
	require.NoError(t, err)
	ledger := &recordingLedger{}
	executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
		return QualifiedRoute{Profile: profile, Endpoint: server.URL, APIKey: "fixture"}, nil
	}, Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil }}
	_, err = executor.GenerateWithGates(context.Background(), input, quote, nil, func(context.Context) error { return errors.New("expired command") }, nil)
	require.ErrorIs(t, err, ErrNotDispatched)
	require.True(t, ledger.claimed)
	require.False(t, ledger.reserved)
	require.Zero(t, sends)
}

func TestOwnedTextNeverReservesAndKeepsObservedUsage(t *testing.T) {
	const model = "gpt-5.4-mini-2026-03-17"
	const endpoint = "https://api.openai.com/v1"
	const validChoice = `[{"index":0,"message":{"role":"assistant","content":"READY"},"finish_reason":"stop"}]`
	const usage = `"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15,"prompt_tokens_details":{"cached_tokens":2}}`
	const zero = `"usage":{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"prompt_tokens_details":{"cached_tokens":0}}`
	for _, tc := range []struct {
		name, choices, usage          string
		switchAfterAuth, dropResponse bool
		chatTextSkill, plainReply     bool
		wantError                     error
		outcome                       aicapability.InvocationOutcome
		tokens                        int
	}{
		{name: "observed", choices: validChoice, usage: usage, outcome: aicapability.InvocationSucceeded, tokens: 15},
		{name: "plain reply", choices: validChoice, usage: usage, plainReply: true, outcome: aicapability.InvocationSucceeded, tokens: 15},
		{name: "text skill reply", choices: `[{"index":0,"message":{"role":"assistant","content":"| Task | Owner |\n| --- | --- |\n| Check notes | TBD |"},"finish_reason":"stop"}]`,
			usage: usage, chatTextSkill: true, outcome: aicapability.InvocationSucceeded, tokens: 15},
		{name: "actual zero", choices: validChoice, usage: zero, outcome: aicapability.InvocationSucceeded},
		{name: "bad output", choices: `{"wrong":"shape"}`, usage: usage, wantError: ErrInvalid, outcome: aicapability.InvocationUsageObservedFailed, tokens: 15},
		{name: "missing usage", choices: validChoice, usage: `"usage":null`, wantError: ErrOutcomeUnknown, outcome: aicapability.InvocationDispatched},
		{name: "lost response", dropResponse: true, wantError: ErrOutcomeUnknown, outcome: aicapability.InvocationDispatched},
		{name: "changed after live authorization", switchAfterAuth: true, wantError: ErrNotDispatched, outcome: aicapability.InvocationFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := testTextProfile(endpoint)
			profile.BillingMode = aicapability.ModelUsageOnly
			profile.ClientName = aicapability.ScopedCommandID("um-", "fixture", "org-1", "user-1", "owned")
			profile.ConnectionID = aicapability.ScopedCommandID("uc-", "fixture", "org-1", "user-1", "owned")
			profile.ProviderID, profile.ModelID = "openai", model
			profile.AdapterPolicyVersion, profile.UsageMappingVersion = OpenAIMiniTextAdapterPolicy, "openai-text-v1"
			profile.Currency, profile.CostPricingVersion = "", ""
			profile.InputMicrosPerMillion, profile.OutputMicrosPerMillion = 0, 0
			profile.OfficialTariff = aicapability.OfficialModelTariff{}
			input := aicapability.TextInputIdentity{OrganizationID: "org-1", ActorID: "user-1", MemberID: "member-1", Operation: aicapability.OperationAIWorkbenchChatPlan,
				InvocationID: "owned-test", System: "system", Prompt: "prompt", Profile: profile, ChatTextSkill: tc.chatTextSkill}
			if tc.plainReply {
				input.ChatPlainReply = true
				input.PlainHistory = []aicapability.PlainReplyTurn{{User: "original", Assistant: "prior reply"}}
				input.Profile.PromptVersion = aicapability.PlainReplyPrompt
				input.Profile.OutputSchemaVersion = aicapability.PlainReplyOutput
				profile = input.Profile
				input.TaskBudget = aicapability.TextTaskBudget{Tokens: 8192, ModelCalls: 1}
				input.Budget = aicapability.MiniTextBudget(profile, 8192, 0, 1, 0)
				bad := input
				bad.ChatTextSkill = true
				_, e := aicapability.QuoteText(bad)
				require.Error(t, e)
				bad = input
				bad.ChatPlainReply = false
				_, e = aicapability.QuoteText(bad)
				require.Error(t, e)
			}
			quote, err := aicapability.QuoteText(input)
			require.NoError(t, err)
			ledger := &recordingLedger{}
			sends, authCalls := 0, 0
			current := profile
			executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(),
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					return QualifiedRoute{Profile: current, Endpoint: endpoint, APIKey: "fake-key"}, nil
				},
				Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
				AuthorizeInvocation: func(_ context.Context, fact aicapability.InvocationRecord) error {
					authCalls++
					require.Equal(t, "member-1", fact.MemberID)
					if tc.switchAfterAuth {
						current.CredentialVersion = "rotated"
					}
					return nil
				},
				BaseTransport: managedFixtureTransport(func(req *http.Request) (*http.Response, error) {
					sends++
					require.Equal(t, "api.openai.com", req.URL.Host)
					if tc.dropResponse {
						return nil, errors.New("synthetic response lost")
					}
					r := httptest.NewRecorder()
					r.Header().Set("Content-Type", "application/json")
					_, _ = fmt.Fprintf(r, `{"id":"fake","model":"%s","choices":%s,%s}`, model, tc.choices, tc.usage)
					return r.Result(), nil
				}),
			}
			if tc.plainReply {
				changed := input
				changed.PlainHistory = []aicapability.PlainReplyTurn{{User: "other", Assistant: "prior reply"}}
				other, err := aicapability.QuoteText(changed)
				require.NoError(t, err)
				require.NotEqual(t, quote.InputHash, other.InputHash)
				require.NotEqual(t, textRecord(input, quote, time.Time{}).PromptHash, textRecord(changed, other, time.Time{}).PromptHash)
				_, err = executor.Generate(context.Background(), changed, quote, nil)
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
			}
			_, err = executor.Generate(context.Background(), input, quote, nil)
			if tc.wantError == nil {
				require.NoError(t, err)
			} else {
				require.ErrorIs(t, err, tc.wantError)
			}
			require.Equal(t, 1, authCalls)
			require.False(t, ledger.reserved)
			record := ledger.records[len(ledger.records)-1]
			require.Equal(t, tc.outcome, record.Outcome)
			require.Equal(t, tc.tokens, record.TotalTokens)
			require.False(t, record.EstimatedCostKnown)
			require.Equal(t, aicapability.ModelUsageOnly, record.BillingMode)
			if tc.switchAfterAuth {
				require.Zero(t, sends)
				require.True(t, record.NotSent())
				require.False(t, record.UsageKnown)
			} else {
				require.Equal(t, 1, sends)
				if tc.outcome != aicapability.InvocationDispatched {
					require.True(t, record.UsageKnown)
				}
				_, err = executor.Generate(context.Background(), input, quote, nil)
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, sends)
			}
		})
	}
}
