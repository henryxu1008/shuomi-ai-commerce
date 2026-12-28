package einomodel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/responsewire"
	"github.com/stretchr/testify/require"
)

func TestPlatformCommerceCountAndCreate(t *testing.T) {
	for _, name := range []string{"success", "revoke", "missing-funds", "unknown-count", "count-too-large", "wrong-owner", "overrun", "invalid-output", "unavailable-key", "payer-denied", "payer-revoked", "large-input"} {
		t.Run(name, func(t *testing.T) {
			resolver, live, reader := paidOpenAIFixture(t)
			resolver = resolver.WithPlainReplyMetadata(&ownedTextReader{channelReaderFixture: reader})
			p := &live.policy.Profile
			protocol, ok := ai.CommerceProtocolForSchema(ai.CommerceDecisionSchemaV2)
			require.True(t, ok)
			p.PromptVersion, p.OutputSchemaVersion = protocol.Prompt, protocol.Schema
			p.MaximumPromptTokens, p.MaximumCompletionTokens, p.MaximumInputBytes, p.MaximumOutputBytes = 32768, 8192, 32768, 65536
			p.CommerceExecutionVersion = ai.CommerceExecutionLongReplyV2
			p.OwnedCommerceAction = ai.OwnedCommerceActionEvidence{SchemaVersion: protocol.Schema,
				Capacity:     ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: p.ModelID, Snapshot: p.OfficialTariff.Model, ContextTokens: 65536, InputTokens: 32768, OutputTokens: 8192, PriceDocumentSHA: strings.Repeat("a", 64), ModelCardSHA: strings.Repeat("b", 64), SourceSHA: strings.Repeat("c", 64), ObservedAt: time.Now().Unix(), ValidUntil: time.Now().Add(time.Hour).Unix()},
				ReceiptProof: ai.ScopedCommandID("ability-", "action", "platform", p.ConnectionID, p.ModelID), RegisteredModel: p.ModelID, ModelVersion: "v1", CredentialRevision: 1, RegistrationRevision: 1, PriceMaxInput: 32768, InputMicros: p.InputMicrosPerMillion, CachedMicros: p.OfficialTariff.Rates.CachedInputText, OutputMicros: p.OutputMicrosPerMillion}
			require.True(t, p.CountedCommerceAction())
			require.NoError(t, p.Validate())
			in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", AgentRunID: "run", InvocationID: "run:step:1",
				Operation: ai.OperationCommerceGoalDecision, System: "strict action", Prompt: "synthetic user request", Profile: *p,
				CommerceTaskBudget: &ai.InvocationTaskBudget{Qualification: strings.Repeat("b", 64), MaxMicropoints: 10000000, MaxCostMicros: 61440},
				Budget:             ai.TextBudgetRequest{AllocationVersion: ai.CommerceCountedAllocationV1, TokensRemaining: 32000, ModelCallsRemaining: 2, CostMicrosRemaining: 10800, PointsRemaining: 10000000}}
			if name == "large-input" {
				p.MaximumPromptTokens, p.MaximumCompletionTokens, p.MaximumInputBytes, p.MaximumOutputBytes = 16384, 4096, 65536, 16384
				p.DeadlineBound = 45 * time.Second
				p.InputMicrosPerMillion, p.OutputMicrosPerMillion = 2_000_000, 10_000_000
				p.OwnedCommerceAction.InputMicros, p.OwnedCommerceAction.OutputMicros = p.InputMicrosPerMillion, p.OutputMicrosPerMillion
				p.OfficialTariff.Rates.InputText, p.OfficialTariff.Rates.OutputText = p.InputMicrosPerMillion, p.OutputMicrosPerMillion
				p.CommerceExecutionVersion = ai.CommerceExecutionExplicitCacheV3
				p.OwnedCommerceAction.CacheGuideSHA = strings.Repeat("3", 64)
				in.Profile = *p
				in.Prompt = strings.Repeat("bounded synthetic text. ", 1125)
				in.Budget.CostMicrosRemaining = 61440
			}
			quote, err := ai.QuoteText(in)
			require.NoError(t, err)
			require.LessOrEqual(t, quote.MaximumCostMicros, in.Budget.CostMicrosRemaining)
			if name == "large-input" {
				require.Greater(t, quote.EffectiveBudget.WireBytes, p.MaximumPromptTokens)
				require.Equal(t, p.MaximumPromptTokens, quote.EffectiveBudget.BillableInputTokens)
				require.Equal(t, int64(2867), quote.EffectiveBudget.OutputTokens)
			} else {
				require.Greater(t, quote.EffectiveBudget.OutputTokens, int64(4096))
			}
			require.Less(t, quote.EffectiveBudget.OutputTokens, p.MaximumCompletionTokens)
			ledger := &commerceDirectLedger{test: t}
			if name == "missing-funds" {
				ledger.scenario = "no-funds"
			}
			if name == "wrong-owner" {
				live.policy.CredentialOwner = ""
			}
			if name == "unavailable-key" {
				reader.unavailable = true
			}
			var counts, creates, permits int
			const reply = `{"action":{"kind":"interrupt","reason":"need information"}}`
			exec := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: func(ctx context.Context, i ai.TextInputIdentity) (QualifiedRoute, error) {
				require.True(t, ledger.claimed)
				return resolver.Resolve(ctx, i)
			}, ResolveCommerceMetadata: resolver.ResolveCommerceMetadata, Authorize: func(context.Context, ai.TextInputIdentity) error { return nil }, AuthorizeInvocation: func(context.Context, ai.InvocationRecord) error { return nil },
				BaseTransport: openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
					require.True(t, ledger.claimed)
					var body map[string]json.RawMessage
					require.NoError(t, json.NewDecoder(req.Body).Decode(&body))
					require.Equal(t, fmt.Sprintf("%q", paidOpenAISnapshot), string(body["model"]))
					require.JSONEq(t, protocol.Format, string(body["text"]))
					switch req.URL.Path {
					case "/v1/responses/input_tokens":
						counts++
						require.Equal(t, 1, permits)
						require.GreaterOrEqual(t, ledger.checks, 1)
						if name == "unknown-count" {
							return nil, io.ErrUnexpectedEOF
						}
						if name == "revoke" {
							live.policy.CredentialOwner = ""
						}
						tokens := 32
						if name == "count-too-large" {
							tokens = 50000
						}
						return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"object":"response.input_tokens","input_tokens":%d}`, tokens)))}, nil
					case "/v1/responses":
						creates++
						require.Equal(t, 2, permits)
						require.GreaterOrEqual(t, ledger.checks, 2)
						require.Equal(t, 1, counts)
						require.Equal(t, fmt.Sprint(quote.EffectiveBudget.OutputTokens), string(body["max_output_tokens"]))
						n := int64(16)
						if name == "overrun" {
							n = quote.EffectiveBudget.OutputTokens + 1
						}
						raw := fmt.Sprintf(`{"id":"resp_offline","object":"response","status":"completed","model":%q,"service_tier":"default","tools":[],"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":32,"input_tokens_details":{"cached_tokens":8},"output_tokens":%d,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":%d}}`, paidOpenAISnapshot, reply, n, n+32)
						var frames bytes.Buffer
						if name == "large-input" {
							require.JSONEq(t, `{"mode":"explicit"}`, string(body["prompt_cache_options"]))
							raw = strings.Replace(raw, `"cached_tokens":8`, `"cached_tokens":0`, 1)
						}
						require.NoError(t, responsewire.WriteMiniPlainFixtureStream(&frames, []byte(raw)))
						return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(&frames)}, nil
					default:
						t.Fatalf("unexpected path %s", req.URL.Path)
						return nil, ErrInvalid
					}
				})}
			out, err := exec.GenerateWithGates(t.Context(), in, quote, func(s string) error {
				if name == "invalid-output" {
					return ErrInvalid
				}
				return nil
			}, func(context.Context) error { return nil }, func(context.Context) (func(), error) {
				require.True(t, ledger.claimed)
				permits++
				if name == "payer-denied" || name == "payer-revoked" && counts > 0 {
					return nil, ai.ErrSharedPlatformSendStopped
				}
				return nil, nil
			})
			switch name {
			case "wrong-owner":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, reader.reads)
				require.False(t, ledger.claimed)
			case "missing-funds", "unavailable-key", "revoke", "count-too-large", "payer-denied", "payer-revoked":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, creates)
				require.Len(t, ledger.records, 2)
				require.True(t, ledger.records[1].NotSent())
				require.True(t, ledger.records[1].UsageKnown)
				if name == "revoke" || name == "count-too-large" || name == "payer-revoked" {
					require.Equal(t, 1, counts)
					require.True(t, ledger.records[1].CommerceCountWithoutGeneration())
				} else {
					require.Zero(t, counts)
				}
			case "unknown-count":
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, counts)
				require.Zero(t, creates)
				require.Len(t, ledger.records, 1)
			default:
				if name == "success" || name == "large-input" {
					require.NoError(t, err)
					require.Equal(t, reply, out.Content)
				} else {
					require.ErrorIs(t, err, ErrObservedInvalidSettled)
				}
				require.Equal(t, 1, creates)
				require.Len(t, ledger.records, 2)
				actual := ledger.records[1]
				require.Equal(t, ai.ModelPlatformPoints, actual.BillingMode)
				require.Equal(t, ai.InvocationDirectSettlementV1, actual.SettlementVersion)
				require.Equal(t, in.OrganizationID, actual.TenantID)
				require.Equal(t, paidOpenAIModel, actual.ModelID)
				require.NotNil(t, actual.BillableUsage)
				if name == "large-input" {
					require.Zero(t, actual.BillableUsage.CachedInputText)
				} else {
					require.EqualValues(t, 8, actual.BillableUsage.CachedInputText)
				}
			}
		})
	}
}
