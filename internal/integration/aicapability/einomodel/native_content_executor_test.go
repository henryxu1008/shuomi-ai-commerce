package einomodel

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	credential "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

type nativeContentTestLedger struct {
	recordingLedger
}

func (l *nativeContentTestLedger) ClaimInvocation(context.Context, aicapability.InvocationRecord) (bool, error) {
	return false, errors.New("native content must not use the legacy invocation claim")
}

func (l *nativeContentTestLedger) ClaimSharedPlatformDispatch(ctx context.Context, fact aicapability.InvocationRecord,
	policy aicapability.SharedPlatformSendPolicy, current func(context.Context) (aicapability.SharedPlatformSendPolicy, error),
) (bool, error) {
	if l.claimed {
		return false, nil
	}
	live, err := current(ctx)
	if err != nil {
		return false, err
	}
	if live != policy {
		return false, aicapability.ErrSharedPlatformSendStopped
	}
	return l.recordingLedger.ClaimInvocation(ctx, fact)
}

func TestNativeContentExecutorClaimsActualWireWithoutReserving(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		funds                  bool
		unknown                bool
		revokeAfterClaim       bool
		loseClaimReply         bool
		purposeLimit           bool
		purposeLimitAfterClaim bool
		payerChangesAfterClaim bool
		oversize               bool
	}{
		{name: "actual_usage", funds: true},
		{name: "no_spend_authority"},
		{name: "lost_response", funds: true, unknown: true},
		{name: "late_revocation_after_claim", funds: true, revokeAfterClaim: true},
		{name: "lost_claim_reply", funds: true, loseClaimReply: true},
		{name: "unsupported explicit purpose ceiling", funds: true, purposeLimit: true},
		{name: "explicit purpose ceiling added before dispatch", funds: true, purposeLimitAfterClaim: true},
		{name: "payer changes after claim", funds: true, payerChangesAfterClaim: true},
		{name: "necessary context over the request boundary", funds: true, oversize: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testTextProfile(TitlePilotOpenAIEndpoint)
			p.ProviderID, p.ModelID, p.BillingMode = "openai", aicapability.SingleImageMiniModel, aicapability.ModelPlatformPoints
			p.AdapterPolicyVersion, p.UsageMappingVersion = OpenAIMiniTextAdapterPolicy, "openai-text-v1"
			p.OfficialTariff.Model, p.OfficialTariff.Channel = p.ModelID, "openai-direct"
			p.Currency = "CNY"
			in := aicapability.TextInputIdentity{OrganizationID: "org", ActorID: "actor", MemberID: "member",
				AgentRunID: "run", InvocationID: "run:step:1", Operation: aicapability.OperationProductContentDecision, Profile: p}
			source, err := (nativeCallingFixtureTool{}).Info(t.Context())
			require.NoError(t, err)
			ledger := &nativeContentTestLedger{}
			if tc.loseClaimReply {
				ledger.claimErr = errors.New("synthetic claim acknowledgement lost")
			}
			sends := 0
			executor := Executor{
				Ledger: ledger, Admission: NewBoundedAdmission(),
				Resolve: func(context.Context, aicapability.TextInputIdentity) (QualifiedRoute, error) {
					route := QualifiedRoute{Profile: p, Endpoint: TitlePilotOpenAIEndpoint, APIKey: "synthetic-only", CredentialOwner: credential.PlatformOwner}
					if tc.purposeLimit || tc.purposeLimitAfterClaim && ledger.claimed {
						route.TextPurposeSpendLimits = aicapability.TextPurposeSpendLimits{MaximumMicropoints: 100}
					}
					return route, nil
				},
				Authorize: func(context.Context, aicapability.TextInputIdentity) error { return nil },
				AuthorizeInvocation: func(context.Context, aicapability.InvocationRecord) error {
					if tc.revokeAfterClaim && ledger.claimed {
						return errors.New("synthetic late revocation")
					}
					return nil
				},
				BaseTransport: nativeCallingFixtureTransport(func(r *http.Request) (*http.Response, error) {
					sends++
					body, err := io.ReadAll(r.Body)
					if err != nil {
						return nil, err
					}
					if len(ledger.records) != 1 || ledger.records[0].InputHash != responseWireDigest(body) {
						return nil, errors.New("missing original invocation bound to the provider body")
					}
					if tc.unknown {
						return nil, errors.New("synthetic missing transport response")
					}
					resp := singleImageResponse()
					resp.Request = r
					return resp, nil
				}),
			}
			messages := []*schema.Message{schema.SystemMessage("Use saved facts."), schema.UserMessage("Draft an English title.")}
			admit := func(context.Context) error {
				if !tc.funds {
					return errors.New("synthetic account has insufficient funds")
				}
				return nil
			}
			admission := NativeProductContentAdmission{
				Policy: func(context.Context, aicapability.TextInputIdentity) (aicapability.SharedPlatformSendPolicy, error) {
					policy := aicapability.SharedPlatformSendPolicy{Account: "synthetic-payer", Window: time.Hour, ActualLimitMicropoints: 100, MaxInFlight: 1}
					if tc.payerChangesAfterClaim && ledger.claimed {
						policy.Account = "other-synthetic-payer"
					}
					return policy, nil
				},
				AdmitSpend: admit,
				BeforeSend: func(context.Context) error { return nil },
			}
			if tc.oversize {
				messages[1].Content = strings.Repeat("SKU-required ", p.MaximumInputBytes)
			}
			message, err := executor.GenerateNativeProductContent(t.Context(), in, messages, source, admission)
			if tc.oversize {
				require.ErrorIs(t, err, aicapability.ErrTextInputLimit)
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				require.Empty(t, ledger.records)
				return
			}
			require.False(t, ledger.reserved)
			if !tc.funds || tc.purposeLimit {
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				require.Empty(t, ledger.records)
				return
			}
			if tc.revokeAfterClaim || tc.purposeLimitAfterClaim || tc.payerChangesAfterClaim {
				require.ErrorIs(t, err, ErrNotDispatched)
				require.NotErrorIs(t, err, ErrOutcomeUnknown)
				require.Zero(t, sends)
				require.Len(t, ledger.records, 2)
				require.True(t, ledger.records[1].NotSent())
				require.True(t, ledger.records[1].UsageKnown)
				require.Zero(t, ledger.records[1].TotalTokens)
				return
			}
			if tc.loseClaimReply {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.NotErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, sends)
				require.Len(t, ledger.records, 1)
				return
			}
			require.Equal(t, 1, sends)
			require.Equal(t, aicapability.InvocationDirectSettlementV1, ledger.records[0].SettlementVersion)
			if tc.unknown {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Len(t, ledger.records, 1)
			} else {
				require.NoError(t, err)
				require.NotNil(t, message)
				require.Len(t, ledger.records, 2)
				require.Equal(t, aicapability.InvocationSucceeded, ledger.records[1].Outcome)
				require.Equal(t, 35, ledger.records[1].TotalTokens)
				require.NotNil(t, ledger.records[1].BillableUsage)
			}
			_, err = executor.GenerateNativeProductContent(t.Context(), in, messages, source, admission)
			require.ErrorIs(t, err, ErrOutcomeUnknown)
			require.NotErrorIs(t, err, ErrNotDispatched)
			require.Equal(t, 1, sends)
		})
	}
}
