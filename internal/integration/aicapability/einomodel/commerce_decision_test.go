package einomodel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/httpfixture"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type commerceDirectLedger struct {
	recordingLedger
	test     *testing.T
	scenario string
	checks   int
	grants   []ai.InvocationTaskBudget
}

func (l *commerceDirectLedger) CommerceGoalDirectPrepared() bool {
	return l.scenario != "no-direct-owner"
}
func (l *commerceDirectLedger) ClaimInvocation(context.Context, ai.InvocationRecord) (bool, error) {
	panic("ordinary claim cannot authorize a commerce task")
}
func (l *commerceDirectLedger) ClaimCommerceGoalInvocation(ctx context.Context, f ai.InvocationRecord, grant ai.InvocationTaskBudget) (bool, error) {
	require.True(l.test, grant.ValidForCommerceGoal(f))
	l.grants = append(l.grants, grant)
	if l.scenario == "task-cap" {
		return false, ai.NewError(ai.ErrorBudgetExceeded, "commerce_goal_task", ai.ErrTextBudgetInsufficient)
	}
	return l.recordingLedger.ClaimInvocation(ctx, f)
}
func (l *commerceDirectLedger) CheckCommerceGoalSpend(_ context.Context, f ai.InvocationRecord) error {
	require.True(l.test, l.claimed)
	require.Equal(l.test, ai.InvocationDirectSettlementV1, f.SettlementVersion)
	require.True(l.test, l.reserved)
	l.checks++
	if l.scenario == "member-limit" {
		return ai.NewError(ai.ErrorMemberPointLimit, "read_member", nil)
	}
	if l.scenario == "no-funds" {
		return ai.NewError(ai.ErrorOrganizationPointBalance, "read_account", nil)
	}
	return nil
}
func (l *commerceDirectLedger) ReserveAIInvocationUsage(ctx context.Context, org, member, id string, tokens int64, at time.Time) error {
	require.True(l.test, l.claimed)
	require.False(l.test, l.reserved)
	require.NotEmpty(l.test, l.records)
	f := l.records[len(l.records)-1]
	require.True(l.test, f.ReserveBeforeSend)
	require.Equal(l.test, f.MaximumPromptTokens+f.MaximumCompletionTokens, tokens)
	require.Equal(l.test, f.StartedAt, at)
	require.Equal(l.test, []string{f.TenantID, f.MemberID, f.InvocationID}, []string{org, member, id})
	if l.scenario == "no-reservation" {
		return ai.NewError(ai.ErrorOrganizationPointBalance, "reserve", nil)
	}
	return l.recordingLedger.ReserveAIInvocationUsage(ctx, org, member, id, tokens, at)
}

// Exercise the same Responses SDK + guard + single claim for two unrelated
// model IDs. The injected final transport can dial only this loopback server.
func TestCommerceDecisionResponsesRound(t *testing.T) {
	for _, tc := range []struct{ name, model string }{{"first", "future-model"}, {"second", "other-model"}, {"owned", "future-model"}, {"before-key", "future-model"}, {"missing-grant-claim", "future-model"}, {"owned-missing-grant-claim", "future-model"}, {"tampered-grant", "future-model"}, {"copy-grant", "future-model"}, {"changed-proof", "future-model"}, {"overrun", "future-model"}, {"owned-overrun", "future-model"}, {"no-direct-owner", "future-model"}, {"no-reservation", "future-model"}, {"no-funds", "future-model"}, {"member-limit", "future-model"}, {"task-cap", "future-model"}, {"invalid", "future-model"}, {"extra-native-call", "future-model"}, {"unknown", "future-model"}, {"revoked", "future-model"}, {"unqualified", "third-model"}} {
		t.Run(tc.name, func(t *testing.T) {
			resolver, live, reader := paidOpenAIFixture(t)
			p := &live.policy.Profile
			p.ModelID = tc.model
			p.ClientName = ai.PlatformTextBindingID(p.ConnectionID, tc.model)
			p.OfficialTariff.Model = tc.model + "-2026-12-18"
			p.OfficialTariff.WireModel = tc.model
			p.PromptVersion, p.OutputSchemaVersion, p.CommerceDecisionEvidence = ai.CommerceDecisionPrompt, ai.CommerceDecisionSchema, strings.Repeat("1", 64)
			p.PlatformTextLimits.MaximumMicropoints = 1 << 50
			live.policy.TextPurposeSpendLimits = p.PlatformTextLimits
			in := ai.TextInputIdentity{OrganizationID: "tenant", MemberID: "member", ActorID: "actor", AgentRunID: "run", InvocationID: "run:step:1", Operation: ai.OperationCommerceGoalDecision, System: "test", Prompt: "sanitized request", Profile: *p, CommerceTaskBudget: &ai.InvocationTaskBudget{Qualification: strings.Repeat("2", 64), MaxMicropoints: 1 << 50}}
			snapshot := p.OfficialTariff.Model
			if strings.HasPrefix(tc.name, "owned") {
				var own *ownedTextReader
				resolver, live, own = ownedTextFixture(t, "openai")
				reader = own.channelReaderFixture
				p = &live.policy.Profile
				p.PromptVersion, p.OutputSchemaVersion, p.CommerceDecisionEvidence = ai.CommerceDecisionPrompt, ai.CommerceDecisionSchema, strings.Repeat("1", 64)
				in.Profile = *p
				in.CommerceTaskBudget.MaxMicropoints = 0
				snapshot = p.OwnedTextSnapshot
			}
			if tc.name == "unqualified" {
				in.Profile.CommerceDecisionEvidence = ""
				_, e := ai.QuoteText(in)
				require.Error(t, e)
				// Resolve takes its model facts from the live policy, not the caller.
				live.policy.Profile.CommerceDecisionEvidence = ""
				_, e = resolver.Resolve(t.Context(), in)
				require.Error(t, e)
				require.Zero(t, reader.reads)
				return
			}
			frozenGrant := *in.CommerceTaskBudget
			quote, e := ai.QuoteText(in)
			require.NoError(t, e)
			if tc.name == "changed-proof" {
				live.policy.Profile.CommerceDecisionEvidence = strings.Repeat("8", 64)
				_, err := resolver.Resolve(t.Context(), in)
				require.Error(t, err)
				require.Zero(t, reader.reads)
				return
			}
			const valid = `{"action":{"kind":"interrupt","reason":"need more evidence"}}`
			var sends atomic.Int32
			server := httptest.NewServer(httpfixture.AfterUpload(func(w http.ResponseWriter, r *http.Request) {
				sends.Add(1)
				if r.Method != "POST" || r.URL.Path != "/v1/responses" {
					t.Error("unexpected route")
					http.Error(w, "bad", 400)
					return
				}
				var body map[string]json.RawMessage
				if json.NewDecoder(r.Body).Decode(&body) != nil {
					t.Error("bad body")
					http.Error(w, "bad", 400)
					return
				}
				if len(body) != 8 || string(body["model"]) != fmt.Sprintf("%q", tc.model) || string(body["store"]) != "false" || string(body["background"]) != "false" || string(body["service_tier"]) != "\"default\"" || string(body["max_output_tokens"]) != "64" {
					t.Errorf("model/framing mismatch")
				}
				if string(body["instructions"]) != "\"test\"" || string(body["input"]) != "\"sanitized request\"" {
					t.Error("wrong projection")
				}
				if !assert.JSONEq(t, ai.CommerceDecisionFormat, string(body["text"])) {
					http.Error(w, "wrong response format", 400)
					return
				}
				if tc.name == "unknown" {
					h, ok := w.(http.Hijacker)
					if ok {
						c, _, _ := h.Hijack()
						_ = c.Close()
					}
					return
				}
				text := valid
				if tc.name == "invalid" {
					text = `{"action":{"kind":"propose","newPrice":10}}`
				}
				raw, _ := json.Marshal(text)
				extra := ""
				if tc.name == "extra-native-call" {
					extra = `,{"id":"fc_test","type":"function_call","status":"completed","call_id":"synthetic","name":"unapproved","arguments":"{}"}`
				}
				outputTokens := 12
				if strings.HasSuffix(tc.name, "overrun") {
					outputTokens = 67
				}
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprintf(w, `{"id":"resp_synthetic","object":"response","status":"completed","model":%q,"service_tier":"default","tools":[],"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%s}]}%s],"usage":{"input_tokens":32,"input_tokens_details":{"cached_tokens":8},"output_tokens":%d,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":%d}}`, snapshot, raw, extra, outputTokens, 32+outputTokens)
			}))
			defer server.Close()
			target, _ := url.Parse(server.URL)
			ledger := &commerceDirectLedger{test: t, scenario: tc.name}
			tr := &http.Transport{Proxy: nil}
			defer tr.CloseIdleConnections()
			exec := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve, AuthorizeInvocation: func(context.Context, ai.InvocationRecord) error { return nil }, Authorize: func(_ context.Context, x ai.TextInputIdentity) error {
				if x.Prompt != "" || x.System != "" {
					return errors.New("private metadata")
				}
				return nil
			}, BaseTransport: openAIProbeTransport(func(r *http.Request) (*http.Response, error) {
				if r.URL.String() != cred.OfficialOpenAIBaseURL+"/responses" || target.Hostname() != "127.0.0.1" {
					return nil, errors.New("not the controlled loopback")
				}
				c := r.Clone(r.Context())
				c.URL.Scheme = target.Scheme
				c.URL.Host = target.Host
				c.Host = target.Host
				return tr.RoundTrip(c)
			})}
			if strings.HasSuffix(tc.name, "missing-grant-claim") {
				exec.Ledger = struct {
					InvocationLedger
					commerceDirectOwner
				}{ledger, ledger}
			}
			if tc.name == "tampered-grant" {
				in.CommerceTaskBudget.Qualification = strings.Repeat("3", 64)
			}
			stages := 0
			one := func() (TextOutput, error) {
				return exec.GenerateWithGates(t.Context(), in, quote, func(s string) error {
					if s != valid {
						return ErrInvalid
					}
					return nil
				}, func(context.Context) error {
					stages++
					if tc.name == "copy-grant" && stages == 1 {
						in.CommerceTaskBudget.MaxMicropoints = 1
						in.CommerceTaskBudget.Qualification = strings.Repeat("3", 64)
					}
					if tc.name == "before-key" {
						return errors.New("denied")
					}
					return nil
				}, func(context.Context) (func(), error) {
					if tc.name == "revoked" {
						return nil, errors.New("revoked")
					}
					return nil, nil
				})
			}
			out, e := one()
			switch tc.name {
			case "before-key", "missing-grant-claim", "owned-missing-grant-claim", "tampered-grant":
				require.Empty(t, ledger.grants)
				require.ErrorIs(t, e, ErrNotDispatched)
				require.Zero(t, sends.Load())
				require.Zero(t, reader.reads)
				require.False(t, ledger.claimed)
				return
			case "no-direct-owner", "task-cap":
				require.ErrorIs(t, e, ErrNotDispatched)
				require.Zero(t, sends.Load())
				require.False(t, ledger.claimed)
				if tc.name == "no-direct-owner" {
					require.Zero(t, reader.reads)
				} else {
					require.Equal(t, ai.ErrorBudgetExceeded, ai.CategoryOf(e))
				}
				return
			case "no-reservation":
				require.ErrorIs(t, e, ErrNotDispatched)
				require.Equal(t, ai.ErrorOrganizationPointBalance, ai.CategoryOf(e))
				require.Zero(t, sends.Load())
				require.Zero(t, ledger.checks)
				require.Len(t, ledger.records, 2)
				require.True(t, ledger.records[1].NotSent())
				require.Equal(t, "reservation_failed_before_dispatch", ledger.records[1].ErrorCode)
				return
			case "no-funds", "member-limit":
				require.ErrorIs(t, e, ErrNotDispatched)
				require.True(t, ledger.claimed)
				require.Equal(t, 1, ledger.checks)
				require.Zero(t, sends.Load())
				want := ai.ErrorOrganizationPointBalance
				if tc.name == "member-limit" {
					want = ai.ErrorMemberPointLimit
				}
				require.Equal(t, want, ai.CategoryOf(e))
				require.Equal(t, want, ledger.records[1].ErrorCategory)
				require.True(t, ledger.records[1].NotSent())
				return
			case "revoked":
				require.ErrorIs(t, e, ErrNotDispatched)
				require.NotErrorIs(t, e, ErrNoDispatchReleased)
				require.Zero(t, sends.Load())
			case "unknown":
				require.ErrorIs(t, e, ErrOutcomeUnknown)
				_, again := one()
				require.ErrorIs(t, again, ErrOutcomeUnknown)
				require.EqualValues(t, 1, sends.Load())
				require.True(t, ledger.reserved)
				require.Equal(t, 1, ledger.checks)
			default:
				if strings.HasSuffix(tc.name, "overrun") {
					require.ErrorIs(t, e, ErrCommerceUsageExceeded)
					require.ErrorIs(t, e, ErrObservedInvalidSettled)
				} else if tc.name == "invalid" || tc.name == "extra-native-call" {
					require.ErrorIs(t, e, ErrObservedInvalidSettled)
				} else {
					require.NoError(t, e)
				}
				require.EqualValues(t, 1, sends.Load())
				want := 44
				if strings.HasSuffix(tc.name, "overrun") {
					want = 99
				}
				require.Equal(t, want, out.Usage.TotalTokens)
				require.EqualValues(t, 8, out.Usage.BillableUsage.CachedInputText)
				require.Len(t, ledger.records, 2)
				record := ledger.records[1]
				require.Equal(t, []ai.InvocationTaskBudget{frozenGrant}, ledger.grants)
				require.Equal(t, p.ClientName, record.RoutingKey)
				require.True(t, record.UsageKnown)
				require.Equal(t, 32, record.PromptTokens)
				if strings.HasPrefix(tc.name, "owned") {
					require.Zero(t, ledger.checks)
					require.Empty(t, record.SettlementVersion)
					require.False(t, ledger.reserved)
					require.Equal(t, ai.ModelUsageOnly, record.BillingMode)
					require.Zero(t, quote.MaximumCostMicros)
					require.Zero(t, quote.EffectiveBudget.MaximumMicropoints)
					return
				}
				require.Equal(t, ai.InvocationDirectSettlementV1, record.SettlementVersion)
				require.Equal(t, 1, ledger.checks)
				points, err := record.OfficialTariff.SettlementMicropoints(*record.BillableUsage)
				require.NoError(t, err)
				require.Positive(t, points)
				require.Less(t, points, quote.EffectiveBudget.MaximumMicropoints)
				if tc.name == "invalid" || tc.name == "extra-native-call" || strings.HasSuffix(tc.name, "overrun") {
					require.Equal(t, ai.InvocationUsageObservedFailed, record.Outcome)
				} else {
					require.Equal(t, ai.InvocationSucceeded, record.Outcome)
				}
			}
			require.GreaterOrEqual(t, stages, 2)
		})
	}
}
