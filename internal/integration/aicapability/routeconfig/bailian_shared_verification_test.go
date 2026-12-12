package routeconfiguration

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	d "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/routeconfig"
	"github.com/stretchr/testify/require"
)

type sharedBailianTestLedger struct {
	t          *testing.T
	facts      map[string]aicapability.InvocationRecord
	claims     []aicapability.InvocationRecord
	busySlot   int
	loseClaim  bool
	busyFence  func(context.Context) (aicapability.SharedPlatformSendPolicy, error)
	beforeBusy func(aicapability.InvocationRecord)
}

func (l *sharedBailianTestLedger) ClaimSharedPlatformDispatch(ctx context.Context, fact aicapability.InvocationRecord,
	policy aicapability.SharedPlatformSendPolicy, current func(context.Context) (aicapability.SharedPlatformSendPolicy, error),
) (bool, error) {
	live, err := current(ctx)
	require.NoError(l.t, err)
	require.Equal(l.t, policy, live)
	l.claims = append(l.claims, fact)
	if fact.Attempt == l.busySlot {
		l.busyFence = current
		if l.beforeBusy != nil {
			l.beforeBusy(fact)
		}
		return false, aicapability.ErrPlatformVerificationPayerBusy
	}
	if l.loseClaim {
		return false, d.ErrOutcomeUnknown
	}
	if _, exists := l.facts[fact.InvocationID]; exists {
		return false, nil
	}
	l.facts[fact.InvocationID] = fact
	return true, nil
}

func (l *sharedBailianTestLedger) RecordInvocation(_ context.Context, fact aicapability.InvocationRecord) error {
	require.Contains(l.t, l.facts, fact.InvocationID)
	l.facts[fact.InvocationID] = fact
	return nil
}

func (l *sharedBailianTestLedger) FindPlatformVerificationInvocation(_ context.Context, org, member, id, wire string) (aicapability.InvocationRecord, bool, error) {
	fact, ok := l.facts[id]
	if ok {
		require.Equal(l.t, fact.TenantID, org)
		require.Equal(l.t, fact.MemberID, member)
		require.Equal(l.t, fact.InputHash, wire)
	}
	return fact, ok, nil
}

type sharedBailianTransport func(*http.Request) (*http.Response, error)

func (fn sharedBailianTransport) RoundTrip(req *http.Request) (*http.Response, error) { return fn(req) }

func sharedBailianTestResponse(t *testing.T, req *http.Request, text string) (*http.Response, error) {
	t.Helper()
	var wire struct {
		Cap int `json:"max_output_tokens"`
	}
	require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
	status, completion := `"status":"completed"`, 4
	output := fmt.Sprintf(`[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}]`, text)
	if wire.Cap == 32 {
		status, completion, output = `"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}`, 32, "[]"
	}
	body := fmt.Sprintf(`{"id":"resp_fixture","model":"qwen4-max","store":false,"background":false,"service_tier":"default",%s,"output":%s,"usage":{"input_tokens":77,"output_tokens":%d,"total_tokens":%d}}`,
		status, output, completion, 77+completion)
	return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}

func attachSharedBailianTestLedger(t *testing.T, service *PlatformChannels, transport http.RoundTripper) *sharedBailianTestLedger {
	t.Helper()
	ledger := &sharedBailianTestLedger{t: t, facts: make(map[string]aicapability.InvocationRecord)}
	service.SharedBailianVerification = &SharedBailianVerification{
		Ledger: ledger, Transport: transport,
		ResolvePolicy: func(context.Context, string, string) (aicapability.SharedPlatformSendPolicy, error) {
			return aicapability.SharedPlatformSendPolicy{Account: "payer", Window: time.Minute, ActualLimitMicropoints: 100_000, MaxInFlight: 1}, nil
		},
	}
	return ledger
}

func TestSharedBailianBusyReopensOnlyTheOriginalUnclaimedSlot(t *testing.T) {
	for _, slot := range []int{1, 2} {
		t.Run(sharedBailianContinuation(slot), func(t *testing.T) {
			service, repo := newBailianVerificationFixture(t)
			sends := 0
			ledger := attachSharedBailianTestLedger(t, service, sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
				sends++
				return sharedBailianTestResponse(t, req, "SHUOMI-OK")
			}))
			ledger.busySlot = slot
			ctx := WithBailianVerificationMember(t.Context(), "platform", "original-member")
			auth := func(context.Context) bool { return true }
			view, err := service.VerifyBailian(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, false, auth)
			require.NoError(t, err)
			require.Equal(t, sharedBailianContinuation(slot), view.Continuation)
			require.Equal(t, slot-1, sends)
			start := ledger.claims[0].ConfigurationVersion
			blocked := ledger.claims[len(ledger.claims)-1]
			require.NotContains(t, ledger.facts, blocked.InvocationID)
			_, err = ledger.busyFence(ctx)
			require.ErrorIs(t, err, d.ErrConflict, "a delayed holder cannot use the expired RouteConfig claim after reopening")
			view, err = service.BailianVerification(ctx, repo.meta.ConnectionID, false)
			require.NoError(t, err)
			require.Equal(t, sharedBailianContinuation(slot), view.Continuation)
			require.Len(t, ledger.claims, slot)

			ledger.busySlot = 0
			view, err = service.VerifyBailian(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, false, auth)
			require.NoError(t, err)
			require.Equal(t, "verified", view.Status)
			require.Equal(t, 2, sends)
			retry := ledger.claims[slot]
			require.Equal(t, start, retry.ConfigurationVersion)
			require.Equal(t, blocked.InvocationID, retry.InvocationID)
			require.NotEqual(t, blocked.PlatformVerification.ClaimRevision, retry.PlatformVerification.ClaimRevision)
			require.Len(t, ledger.facts, 2)
		})
	}
}

func TestSharedBailianClaimAckUnknownAndMissingInvocationNeverReopen(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	ledger := attachSharedBailianTestLedger(t, service, sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
		t.Fatal("unknown claim cannot send")
		return nil, nil
	}))
	ledger.loseClaim = true
	ctx := WithBailianVerificationMember(t.Context(), "platform", "original-member")
	start := func() (BailianVerificationView, error) {
		return service.VerifyBailian(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, false, func(context.Context) bool { return true })
	}
	_, err := start()
	require.ErrorIs(t, err, d.ErrOutcomeUnknown)
	require.Empty(t, ledger.facts)
	ledger.loseClaim = false
	view, err := start()
	require.NoError(t, err)
	require.True(t, view.RecoveryAvailable)
	require.Empty(t, view.Continuation)
	require.Len(t, ledger.claims, 1)
}

type sharedBailianLostFinish struct {
	d.Repository
	key string
}

func (s sharedBailianLostFinish) Publish(ctx context.Context, cmd d.Command, build func(d.CredentialReader, string) (d.Payload, error)) (d.Revision, error) {
	if cmd.Key == s.key {
		return d.Revision{}, d.ErrOutcomeUnknown
	}
	return s.Repository.Publish(ctx, cmd, build)
}

func TestSharedBailianRecoversFrozenSamplesInAllFiveModes(t *testing.T) {
	for _, tt := range []struct{ mode, reply string }{
		{"", "SHUOMI-OK"},
		{d.BailianShortTaskVerificationMode, "SHUOMI-OK"},
		{d.BailianProductPlanningVerificationMode, `{"mode":"READY","text":"SHUOMI-OK"}`},
		{d.BailianSellingPointsPlanVerificationMode, `{"decision":{"mode":"READY","count":"ONE"}}`},
		{d.BailianSellingPointsContentVerificationMode, `{"mode":"PROPOSE","selling_points":["600 mL capacity","Stainless steel"],"evidence_ids":["S1"],"unresolved":[]}`},
	} {
		t.Run(tt.mode, func(t *testing.T) {
			service, repo := newBailianVerificationFixture(t)
			sends := 0
			ledger := attachSharedBailianTestLedger(t, service, sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
				sends++
				return sharedBailianTestResponse(t, req, tt.reply)
			}))
			ctx := WithBailianVerificationMember(t.Context(), "platform", "original-member")
			auth := func(context.Context) bool { return true }
			meta := repo.meta
			if tt.mode != "" && tt.mode != d.BailianShortTaskVerificationMode {
				target, err := service.bailianVerificationQuoteTarget(ctx, meta.ConnectionID)
				require.NoError(t, err)
				scope := d.BailianShortTaskVerificationScope(meta.ConnectionID, meta.Reference)
				sample := &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true, InputTokens: 77, OutputTokens: 4}
				repo.heads[scope] = d.Revision{ID: "verified-short", Scope: scope, Payload: d.Payload{BailianVerification: &d.BailianVerification{
					Mode: d.BailianShortTaskVerificationMode, ConnectionID: meta.ConnectionID, CredentialReference: meta.Reference,
					EndpointDigest: meta.EndpointDigest, Model: "qwen4-max", PriceID: target.priceID, PriceVersion: target.tariff.PriceVersion,
					Status: "verified", Normal: sample, Capped: sample,
				}}}
				repo.heads[scope].Payload.BailianVerification.Capped = &d.BailianVerificationSample{Sent: true, Passed: true, UsageKnown: true, InputTokens: 77, OutputTokens: 32}
			}
			reference := ""
			if op, _ := d.BailianSellingPointsProbe(tt.mode); op != "" {
				view, err := service.BailianSellingPointsVerification(ctx, meta.ConnectionID, tt.mode, "", false)
				require.NoError(t, err)
				reference = view.VerificationReference
			}
			service.Writer = sharedBailianLostFinish{Repository: repo, key: "finish"}
			_, err := service.verifyBailianModeAtReference(ctx, meta.ConnectionID, "admin", meta.Revision, tt.mode, reference, false, auth, nil)
			require.ErrorIs(t, err, d.ErrOutcomeUnknown)
			expectedSends := 1
			if tt.mode == "" || tt.mode == d.BailianShortTaskVerificationMode {
				expectedSends = 2
			}
			require.Equal(t, expectedSends, sends)
			require.Len(t, ledger.facts, expectedSends)
			service.Writer = repo
			delete(repo.heads, d.PlatformPricesScope())
			recovery := WithBailianVerificationMember(t.Context(), "platform", "second-admin-member")
			view, err := service.verifyBailianModeAtReference(recovery, meta.ConnectionID, "second-admin", meta.Revision, tt.mode, reference, false, auth, nil)
			require.NoError(t, err)
			require.Equal(t, "verified", view.Status)
			require.Equal(t, 890, int(view.Normal.ReferenceCostMicros))
			require.Equal(t, expectedSends, sends)
			require.Len(t, ledger.claims, expectedSends)
		})
	}
}

func TestSharedBailianNormalReceiptRecoveryDoesNotSendCapped(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	sends := 0
	ledger := attachSharedBailianTestLedger(t, service, sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
		sends++
		return sharedBailianTestResponse(t, req, "SHUOMI-OK")
	}))
	ctx := WithBailianVerificationMember(t.Context(), "platform", "member")
	auth := func(context.Context) bool { return true }
	start := func() (BailianVerificationView, error) {
		return service.VerifyBailian(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, false, auth)
	}
	service.Writer = sharedBailianLostFinish{Repository: repo, key: "normal"}
	_, err := start()
	require.ErrorIs(t, err, d.ErrOutcomeUnknown)
	require.Equal(t, 1, sends)
	require.Len(t, ledger.claims, 1)

	service.Writer = repo
	got, err := start()
	require.NoError(t, err)
	require.Equal(t, "capped", got.Continuation)
	require.Equal(t, 1, sends, "receipt recovery cannot claim the second slot")
	require.Len(t, ledger.claims, 1)

	got, err = start()
	require.NoError(t, err)
	require.Equal(t, "verified", got.Status)
	require.Equal(t, 2, sends)
}

func TestSharedBailianRetainsTrustedZeroOutputWithoutSafeRequestDigest(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	ledger := attachSharedBailianTestLedger(t, service, sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
		body := `{"id":"` + strings.Repeat("x", 129) + `","model":"qwen4-max","store":false,"background":false,"service_tier":"default","status":"completed","output":[],"usage":{"input_tokens":77,"output_tokens":0,"total_tokens":77}}`
		return &http.Response{StatusCode: http.StatusOK, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	ctx := WithBailianVerificationMember(t.Context(), "platform", "member")
	got, err := service.VerifyBailian(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, false, func(context.Context) bool { return true })
	require.NoError(t, err)
	require.Equal(t, "not-verified", got.Status)
	require.EqualValues(t, 0, got.Normal.OutputTokens)
	require.EqualValues(t, 770, got.Normal.ReferenceCostMicros)
	require.Len(t, ledger.facts, 1)
	for _, fact := range ledger.facts {
		require.True(t, fact.UsageKnown)
		require.Empty(t, fact.ProviderRequestID)
		require.Equal(t, aicapability.InvocationUsageObservedFailed, fact.Outcome)
	}
}

func TestSharedBailianBusyReopenAcknowledgementLossDoesNotRetryInTheSameRequest(t *testing.T) {
	service, repo := newBailianVerificationFixture(t)
	sends := 0
	ledger := attachSharedBailianTestLedger(t, service, sharedBailianTransport(func(req *http.Request) (*http.Response, error) {
		sends++
		return sharedBailianTestResponse(t, req, "SHUOMI-OK")
	}))
	ledger.busySlot = 1
	ledger.beforeBusy = func(fact aicapability.InvocationRecord) {
		repo.lostAcknowledgement = "busy-" + fact.PlatformVerification.ClaimRevision
	}
	ctx := WithBailianVerificationMember(t.Context(), "platform", "member")
	auth := func(context.Context) bool { return true }
	start := func() (BailianVerificationView, error) {
		return service.VerifyBailian(ctx, repo.meta.ConnectionID, "admin", repo.meta.Revision, false, auth)
	}
	_, err := start()
	require.ErrorIs(t, err, d.ErrOutcomeUnknown)
	require.Zero(t, sends)
	require.Len(t, ledger.claims, 1)
	view, err := service.BailianVerification(ctx, repo.meta.ConnectionID, false)
	require.NoError(t, err)
	require.Equal(t, "normal", view.Continuation)
	require.Len(t, ledger.claims, 1)

	ledger.busySlot = 0
	repo.lostAcknowledgement = ""
	view, err = start()
	require.NoError(t, err)
	require.Equal(t, "verified", view.Status)
	require.Equal(t, 2, sends)
}
