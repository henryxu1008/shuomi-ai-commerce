package einomodel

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

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/stretchr/testify/require"
)

func TestCountedCommerceActionOnlyAfterClaim(t *testing.T) {
	for _, version := range []string{ai.CommerceDecisionSchema, ai.CommerceDecisionSchemaV2} {
		t.Run(version, func(t *testing.T) { testCountedCommerceAction(t, version) })
	}
}

func testCountedCommerceAction(t *testing.T, version string) {
	for _, name := range []string{"first", "second", "adaptive-long", "adaptive-remaining", "adaptive-known-overrun", "adaptive-count-exceeded", "full-envelope", "envelope-at-limit", "oversize-envelope", "malformed-envelope", "unknown-envelope-usage", "envelope-token-overrun", "oversize-action", "profile-action-limit", "before-key", "rotated", "metadata-unavailable", "claim-denied", "revoked-after-count", "over-limit", "unknown-count", "invalid-count", "unknown-create"} {
		t.Run(name, func(t *testing.T) {
			resolver, live, reader := ownedTextFixture(t, "openai")
			p := &live.policy.Profile
			model := "test-future-one"
			if name == "second" {
				model = "unrelated-future-two"
			}
			now := time.Now().UTC()
			snapshot := model + "-2026-01-01"
			p.ClientName = ai.ScopedCommandID("um-commerce-", "purpose", "tenant", p.ConnectionID, model)
			p.ModelID = snapshot
			p.OwnedTextEvidence, p.OwnedTextSnapshot, p.OwnedInferenceDigest = "", "", ""
			protocol, ok := ai.CommerceProtocolForSchema(version)
			require.True(t, ok)
			p.PromptVersion, p.OutputSchemaVersion = protocol.Prompt, protocol.Schema
			p.MaximumPromptTokens, p.MaximumCompletionTokens, p.MaximumInputBytes = 8192, 64, 8192
			if strings.Contains(name, "envelope") {
				p.MaximumCompletionTokens = 512 // Current counted route's actual token limit.
			}
			p.OwnedCommerceAction = ai.OwnedCommerceActionEvidence{
				Capacity: ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: model, Snapshot: snapshot, ContextTokens: 65536, InputTokens: 32768, OutputTokens: 2048,
					PriceDocumentSHA: strings.Repeat("a", 64), ModelCardSHA: strings.Repeat("b", 64), SourceSHA: strings.Repeat("c", 64), ObservedAt: now.Unix(), ValidUntil: now.Add(time.Hour).Unix()},
				ReceiptProof: ai.ScopedCommandID("ability-", "action", "tenant", p.ConnectionID, model), RegisteredModel: model,
				ModelVersion: "v1", CredentialRevision: 1, RegistrationRevision: 1, PriceMaxInput: 8192, InputMicros: 100, CachedMicros: 10, OutputMicros: 200,
			}
			if name == "profile-action-limit" {
				p.MaximumOutputBytes = 1024
			}
			if version == ai.CommerceDecisionSchemaV2 {
				require.False(t, p.CountedCommerceAction(), "v1 proof cannot authorize v2")
				p.OwnedCommerceAction.SchemaVersion = version
			}
			require.True(t, p.CountedCommerceAction())
			require.NoError(t, p.Validate())
			in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", AgentRunID: "run", InvocationID: "run:step:1",
				Operation: ai.OperationCommerceGoalDecision, System: "strict action specification", Prompt: "current user approved synthetic text", Profile: *p, CommerceTaskBudget: &ai.InvocationTaskBudget{Qualification: strings.Repeat("b", 64)}}
			if strings.HasPrefix(name, "adaptive-") {
				p.MaximumCompletionTokens = 2048
				p.CommerceExecutionVersion = ai.CommerceExecutionCountedStreamV1
				in.Profile = *p
				in.Budget = ai.TextBudgetRequest{AllocationVersion: ai.CommerceCountedAllocationV1, TokensRemaining: 9000, ModelCallsRemaining: 2}
			}
			if strings.Contains(name, "envelope") {
				in.System += strings.Repeat(" Synthetic formatting constraint.", 50)
			}
			quote, err := ai.QuoteText(in)
			require.NoError(t, err)
			if strings.HasPrefix(name, "adaptive-") {
				require.Equal(t, quote.EffectiveBudget.WireBytes, quote.EffectiveBudget.BillableInputTokens)
				require.Greater(t, quote.EffectiveBudget.OutputTokens, int64(512))
				if name == "adaptive-remaining" || name == "adaptive-known-overrun" {
					in.Budget.TokensRemaining = quote.EffectiveBudget.WireBytes + 256
					quote, err = ai.QuoteText(in)
					require.NoError(t, err)
					// The changed remaining budget may alter the serialized quote by a few bytes.
					require.LessOrEqual(t, quote.EffectiveBudget.OutputTokens, int64(260))
					require.GreaterOrEqual(t, quote.EffectiveBudget.OutputTokens, int64(16))
					require.Equal(t, in.Budget.TokensRemaining, quote.MaximumTokens)
				}
			}
			require.Zero(t, reader.reads+reader.owned, "quoting is entirely local")
			if name == "rotated" {
				live.policy.Profile.OwnedCommerceAction.CredentialRevision++
			}
			countCalls, createCalls := 0, 0
			var counted map[string]json.RawMessage
			revoked := false
			ledger := &commerceDirectLedger{test: t, scenario: name}
			if name == "claim-denied" {
				ledger.scenario = "task-cap"
			}
			const answer = `{"action":{"kind":"interrupt","reason":"need more evidence"}}`
			responseAnswer := answer
			if name == "oversize-action" || name == "profile-action-limit" {
				responseAnswer = fmt.Sprintf(`{"action":{"kind":"interrupt","reason":%q}}`, strings.Repeat("x", p.MaximumOutputBytes+1))
			}
			exec := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve, ResolveCommerceMetadata: resolver.ResolveCommerceMetadata,
				AuthorizeInvocation: func(context.Context, ai.InvocationRecord) error { return nil },
				Authorize:           func(context.Context, ai.TextInputIdentity) error { return nil },
				BaseTransport: openAIProbeTransport(func(req *http.Request) (*http.Response, error) {
					require.True(t, ledger.claimed, "count AND create require the durable single claim")
					require.Equal(t, cred.OfficialOpenAIBaseURL, req.URL.Scheme+"://"+req.URL.Host+"/v1")
					var wire map[string]json.RawMessage
					require.NoError(t, json.NewDecoder(req.Body).Decode(&wire))
					require.Equal(t, fmt.Sprintf("%q", snapshot), string(wire["model"]))
					require.JSONEq(t, protocol.Format, string(wire["text"]))
					require.Equal(t, fmt.Sprintf("%q", in.System), string(wire["instructions"]))
					require.Equal(t, fmt.Sprintf("%q", in.Prompt), string(wire["input"]))
					body := ""
					switch req.URL.Path {
					case "/v1/responses/input_tokens":
						countCalls++
						require.Len(t, wire, 4)
						counted = wire
						switch name {
						case "revoked-after-count":
							revoked = true
						case "unknown-count":
							return nil, errors.New("lost count acknowledgement")
						case "invalid-count":
							body = `{"object":"response.input_tokens","input_tokens":24,"input_tokens":32}`
						case "adaptive-count-exceeded":
							body = fmt.Sprintf(`{"object":"response.input_tokens","input_tokens":%d}`, quote.EffectiveBudget.BillableInputTokens+1)
						case "over-limit":
							body = `{"object":"response.input_tokens","input_tokens":8193}`
						}
						if body == "" {
							body = `{"object":"response.input_tokens","input_tokens":24}`
						}
					case "/v1/responses":
						createCalls++
						require.Equal(t, 1, countCalls)
						require.JSONEq(t, fmt.Sprint(quote.EffectiveBudget.OutputTokens), string(wire["max_output_tokens"]))
						for k, v := range counted {
							require.JSONEq(t, string(v), string(wire[k]), k)
						}
						if name == "unknown-create" {
							return nil, errors.New("lost create acknowledgement")
						}
						body = fmt.Sprintf(`{"id":"resp_synthetic","object":"response","status":"completed","model":%q,"service_tier":"default","tools":[],"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":32,"input_tokens_details":{"cached_tokens":0},"output_tokens":12,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":44}}`, snapshot, responseAnswer)
						if name == "adaptive-known-overrun" {
							body = strings.Replace(body, `"output_tokens":12,`, fmt.Sprintf(`"output_tokens":%d,`, quote.EffectiveBudget.OutputTokens+1), 1)
							body = strings.Replace(body, `"total_tokens":44`, fmt.Sprintf(`"total_tokens":%d`, quote.EffectiveBudget.OutputTokens+33), 1)
						}
						if strings.Contains(name, "envelope") {
							// Synthetic complete Responses envelope, not larger model output:
							// echo the actual request's schema/instructions and include
							// bounded response metadata. No historical provider body is used.
							var envelope map[string]any
							require.NoError(t, json.Unmarshal([]byte(body), &envelope))
							metadata := map[string]string{}
							for i := range 16 {
								metadata[fmt.Sprintf("fixture-%d", i)] = strings.Repeat("m", 512)
							}
							envelope["metadata"] = metadata
							envelope["instructions"] = in.System
							envelope["text"] = wire["text"]
							envelope["max_output_tokens"] = p.MaximumCompletionTokens
							envelope["store"] = false
							envelope["background"] = false
							raw, err := json.MarshalIndent(envelope, "", "    ")
							require.NoError(t, err)
							require.Greater(t, len(raw), p.MaximumOutputBytes)
							require.LessOrEqual(t, len(raw), 64<<10)
							body = string(raw)
							switch name {
							case "envelope-at-limit", "oversize-envelope":
								// JSON whitespace preserves a complete valid response while
								// exercising the exact finite byte boundary.
								body += strings.Repeat(" ", (64<<10)-len(body))
								if name == "oversize-envelope" {
									body += " "
								}
							case "malformed-envelope":
								body = body[:len(body)-1]
							case "unknown-envelope-usage":
								body = strings.Replace(body, `"input_tokens": 32,`, `"input_tokens": 32, "input_tokens": 33,`, 1)
								require.Contains(t, body, `"input_tokens": 32, "input_tokens": 33,`)
							case "envelope-token-overrun":
								body = strings.Replace(body, `"output_tokens": 12,`, `"output_tokens": 513,`, 1)
								body = strings.Replace(body, `"total_tokens": 44`, `"total_tokens": 545`, 1)
								require.Contains(t, body, `"output_tokens": 513,`)
							}
						}
					default:
						t.Fatalf("unexpected endpoint %s", req.URL.Path)
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
			if name == "metadata-unavailable" {
				exec.ResolveCommerceMetadata = nil
			}
			validations := 0
			one := func() (TextOutput, error) {
				return exec.GenerateWithGates(t.Context(), in, quote, func(s string) error {
					validations++
					require.Equal(t, answer, s)
					return nil
				}, func(context.Context) error {
					if revoked || name == "before-key" {
						return ErrNotDispatched
					}
					return nil
				}, func(context.Context) (func(), error) { return nil, nil })
			}
			out, err := one()
			switch name {
			case "before-key", "rotated", "metadata-unavailable":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, reader.reads+reader.owned)
				require.False(t, ledger.claimed)
				require.Zero(t, countCalls)
			case "claim-denied":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.False(t, ledger.claimed)
				require.Zero(t, reader.reads+reader.owned)
				require.Zero(t, countCalls)
			case "revoked-after-count", "over-limit", "adaptive-count-exceeded":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Equal(t, 1, countCalls)
				require.Zero(t, createCalls)
				require.Len(t, ledger.records, 2)
				require.True(t, ledger.records[1].NotSent())
				require.True(t, ledger.records[1].CommerceCountWithoutGeneration())
			case "unknown-count", "invalid-count", "unknown-create", "oversize-envelope", "malformed-envelope", "unknown-envelope-usage":
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, countCalls)
				if name == "unknown-create" || strings.Contains(name, "envelope") {
					require.Equal(t, 1, createCalls)
				} else {
					require.Zero(t, createCalls)
				}
				require.Len(t, ledger.records, 1)
				reads := reader.reads + reader.owned
				_, err = one()
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, reads, reader.reads+reader.owned, "replay cannot open credential")
				require.Equal(t, 1, countCalls)
				require.Zero(t, validations, "unknown wrapper never reaches action validation")
				if name == "unknown-create" || strings.Contains(name, "envelope") {
					require.Equal(t, 1, createCalls, "unknown create is never resent")
				}
			case "oversize-action", "profile-action-limit", "envelope-token-overrun", "adaptive-known-overrun":
				require.ErrorIs(t, err, ErrObservedInvalidSettled)
				require.Equal(t, 1, countCalls)
				require.Equal(t, 1, createCalls)
				require.Zero(t, validations, "oversize output never reaches the action validator")
				require.Len(t, ledger.records, 2)
				require.Equal(t, ai.InvocationUsageObservedFailed, ledger.records[1].Outcome)
				if name == "adaptive-known-overrun" {
					require.ErrorIs(t, err, ErrCommerceUsageExceeded)
					require.Equal(t, int(quote.EffectiveBudget.OutputTokens)+33, out.Usage.TotalTokens)
				} else if name == "envelope-token-overrun" {
					require.ErrorIs(t, err, ErrCommerceUsageExceeded)
					require.Equal(t, 545, out.Usage.TotalTokens)
				} else {
					require.Equal(t, 44, out.Usage.TotalTokens)
				}
				reads := reader.reads + reader.owned
				_, err = one()
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, reads, reader.reads+reader.owned)
				require.Equal(t, 1, countCalls)
				require.Equal(t, 1, createCalls)
			default:
				require.NoError(t, err)
				require.Equal(t, answer, out.Content)
				require.Equal(t, 1, validations)
				require.Equal(t, 1, countCalls)
				require.Equal(t, 1, createCalls)
				require.Len(t, ledger.records, 2)
				require.Equal(t, 44, out.Usage.TotalTokens, "count is not added to actual generation usage")
				require.Equal(t, ai.ModelUsageOnly, ledger.records[1].BillingMode)
				require.Empty(t, ledger.records[1].SettlementVersion)
				require.Equal(t, quote.EffectiveBudget.BillableInputTokens, ledger.records[0].MaximumPromptTokens)
				require.Equal(t, quote.EffectiveBudget.OutputTokens, ledger.records[0].MaximumCompletionTokens)
				reads := reader.reads + reader.owned
				_, err = one()
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, reads, reader.reads+reader.owned)
				require.Equal(t, 1, countCalls)
				require.Equal(t, 1, createCalls)
			}
			require.False(t, ledger.reserved)
		})
	}
}
