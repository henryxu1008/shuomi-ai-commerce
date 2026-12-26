package einomodel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/testing/responsewire"
	"github.com/stretchr/testify/require"
)

func TestCountedCommerceActionOnlyAfterClaim(t *testing.T) {
	for _, version := range []string{ai.CommerceDecisionSchema, ai.CommerceDecisionSchemaV2} {
		t.Run(version, func(t *testing.T) { testCountedCommerceAction(t, version) })
	}
}

func testCountedCommerceAction(t *testing.T, version string) {
	for _, name := range []string{"first", "second", "v3-clean", "v3-stale-before-count", "v3-stale-after-count", "v3-count-over-cap", "v3-read", "v3-write", "v3-missing", "adaptive-long", "adaptive-slow-count", "adaptive-expired-count", "reply-v2-long", "reply-v2-truncated", "reply-v2-oversize", "adaptive-remaining", "adaptive-small-context", "adaptive-known-overrun", "adaptive-count-exceeded", "adaptive-deadline-count", "adaptive-stream-cancel", "adaptive-stream-truncated", "adaptive-stream-wrong-id", "adaptive-stream-duplicate-usage", "adaptive-stream-zero-cache-write", "reply-v2-positive-cache-write", "adaptive-stream-missing-usage", "adaptive-stream-null-usage", "adaptive-stream-total-mismatch", "adaptive-stream-unknown-counter", "adaptive-stream-invalid-cache-details", "adaptive-stream-nonstream", "adaptive-stream-tool", "adaptive-stream-incomplete", "full-envelope", "envelope-at-limit", "oversize-envelope", "malformed-envelope", "unknown-envelope-usage", "envelope-token-overrun", "oversize-action", "profile-action-limit", "before-key", "rotated", "metadata-unavailable", "claim-denied", "revoked-after-count", "over-limit", "unknown-count", "invalid-count", "unknown-create"} {
		check := func(t *testing.T) {
			// Purely offline fixtures based on the public Responses usage schema:
			// https://developers.openai.com/api/reference/resources/responses/methods/retrieve
			rejection := map[string]string{
				"v3-read": "cache_details_invalid", "v3-write": "cache_write_unpriced", "v3-missing": "usage_missing",
				"reply-v2-positive-cache-write":         "cache_write_unpriced",
				"adaptive-stream-missing-usage":         "usage_missing",
				"adaptive-stream-null-usage":            "usage_missing",
				"adaptive-stream-total-mismatch":        "token_total_mismatch",
				"adaptive-stream-unknown-counter":       "usage_schema_invalid",
				"adaptive-stream-invalid-cache-details": "cache_details_invalid",
			}[name]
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
				p.DeadlineBound = 2 * time.Minute
				p.CommerceExecutionVersion = ai.CommerceExecutionCountedStreamV1
				in.Profile = *p
				in.Budget = ai.TextBudgetRequest{AllocationVersion: ai.CommerceCountedAllocationV1, TokensRemaining: 9000, ModelCallsRemaining: 2}
			}
			if strings.HasPrefix(name, "reply-v2-") || strings.HasPrefix(name, "v3-") {
				p.CommerceExecutionVersion = ai.CommerceExecutionLongReplyV2
				if strings.HasPrefix(name, "v3-") {
					p.CommerceExecutionVersion = ai.CommerceExecutionExplicitCacheV3
					p.OwnedCommerceAction.CacheGuideSHA = strings.Repeat("3", 64)
				}
				p.OwnedCommerceAction.Capacity.OutputTokens = 8192
				p.MaximumCompletionTokens = 8192
				p.MaximumOutputBytes = 64 << 10
				in.Profile = *p
				in.Budget = ai.TextBudgetRequest{AllocationVersion: ai.CommerceCountedAllocationV1, TokensRemaining: 32000, ModelCallsRemaining: 2}
			}
			if strings.Contains(name, "envelope") {
				in.System += strings.Repeat(" Synthetic formatting constraint.", 50)
			}
			if rejection != "" {
				in.System += " synthetic-secret-system"
				in.Prompt += " synthetic-secret-input"
			}
			quote, err := ai.QuoteText(in)
			require.NoError(t, err)
			if strings.HasPrefix(name, "adaptive-") {
				require.Equal(t, quote.EffectiveBudget.WireBytes, quote.EffectiveBudget.BillableInputTokens)
				require.Greater(t, quote.EffectiveBudget.OutputTokens, int64(512))
				if name == "adaptive-small-context" {
					window := quote.EffectiveBudget.WireBytes + 600
					p.OwnedCommerceAction.Capacity.ContextTokens = window
					p.OwnedCommerceAction.Capacity.InputTokens = window
					p.OwnedCommerceAction.Capacity.OutputTokens = window
					p.MaximumPromptTokens = window - 16
					p.MaximumInputBytes = int(p.MaximumPromptTokens)
					in.Profile = *p
					require.Greater(t, p.MaximumPromptTokens+p.MaximumCompletionTokens, window)
					quote, err = ai.QuoteText(in)
					require.NoError(t, err)
					require.Equal(t, window, quote.MaximumTokens)
					require.Equal(t, int64(600), quote.EffectiveBudget.OutputTokens)
				}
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
			if name == "v3-stale-before-count" {
				live.policy.Profile.OwnedCommerceAction.CacheGuideSHA = strings.Repeat("4", 64)
			}
			if name == "rotated" {
				live.policy.Profile.OwnedCommerceAction.CredentialRevision++
			}
			countCalls, createCalls := 0, 0
			var callDeadline time.Time
			var cancelCall context.CancelFunc
			var counted map[string]json.RawMessage
			revoked := false
			ledger := &commerceDirectLedger{test: t, scenario: name}
			// This fixture represents an unrelated, previously dispatched round.
			// No historical record is reconciled by a diagnostic for a new round.
			olderUnknown := ai.InvocationRecord{InvocationID: "older-unknown-fixture", Outcome: ai.InvocationDispatched}
			if rejection != "" {
				ledger.records = append(ledger.records, olderUnknown)
			}
			if name == "claim-denied" {
				ledger.scenario = "task-cap"
			}
			answer := `{"action":{"kind":"interrupt","reason":"need more evidence"}}`
			generationTokens := 12
			if name == "adaptive-long" {
				answer = fmt.Sprintf(`{"action":{"kind":"propose","text":%q,"sources":[]}}`, strings.Repeat("Use the current facts to compare reliable options. ", 50))
				generationTokens = 700
				require.Greater(t, len(answer), 512)
			}
			if strings.HasPrefix(name, "reply-v2-") {
				answer = fmt.Sprintf(`{"action":{"kind":"propose","text":%q,"sources":[]}}`, strings.Repeat("## Long natural reply\n\n", 850))
				generationTokens = 6000
				require.Greater(t, quote.EffectiveBudget.OutputTokens, int64(4096))
			}
			if rejection != "" {
				answer = strings.Replace(answer, "need more evidence", "synthetic-secret-provider-output", 1)
				answer = strings.Replace(answer, "## Long natural reply", "## synthetic-secret-provider-output", 1)
			}
			responseAnswer := answer
			if name == "oversize-action" || name == "profile-action-limit" {
				responseAnswer = fmt.Sprintf(`{"action":{"kind":"interrupt","reason":%q}}`, strings.Repeat("x", p.MaximumOutputBytes+1))
			}
			_, logger, logs := diagnosticContext()
			exec := Executor{Ledger: ledger, Logger: logger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve, ResolveCommerceMetadata: resolver.ResolveCommerceMetadata,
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
						case "v3-stale-after-count":
							live.policy.Profile.OwnedCommerceAction.CacheGuideSHA = strings.Repeat("5", 64)
						case "unknown-count":
							return nil, errors.New("lost count acknowledgement")
						case "invalid-count":
							body = `{"object":"response.input_tokens","input_tokens":24,"input_tokens":32}`
						case "adaptive-slow-count", "adaptive-expired-count":
							wait := 7 * time.Second
							if name == "adaptive-expired-count" {
								wait = 31 * time.Second
							}
							select {
							case <-time.After(wait):
							case <-req.Context().Done():
								return nil, req.Context().Err()
							}
						case "adaptive-deadline-count":
							d, ok := req.Context().Deadline()
							require.True(t, ok)
							require.Equal(t, callDeadline, d, "shorter caller deadline wins over the route and Count timeouts")
							<-req.Context().Done()
							return nil, req.Context().Err()
						case "adaptive-count-exceeded", "v3-count-over-cap":
							body = fmt.Sprintf(`{"object":"response.input_tokens","input_tokens":%d}`, quote.EffectiveBudget.BillableInputTokens+1)
						case "over-limit":
							body = `{"object":"response.input_tokens","input_tokens":8193}`
						}
						if body == "" {
							body = `{"object":"response.input_tokens","input_tokens":24}`
							if name == "reply-v2-positive-cache-write" {
								body = `{"object":"response.input_tokens","input_tokens":2048}`
							}
						}
					case "/v1/responses":
						createCalls++
						if strings.HasPrefix(name, "v3-") {
							require.JSONEq(t, `{"mode":"explicit"}`, string(wire["prompt_cache_options"]))
						} else {
							require.NotContains(t, wire, "prompt_cache_options")
						}
						require.Equal(t, 1, countCalls)
						require.JSONEq(t, fmt.Sprint(quote.EffectiveBudget.OutputTokens), string(wire["max_output_tokens"]))
						if in.Profile.AdaptiveCommerceExecution() {
							require.Equal(t, "true", string(wire["stream"]))
							require.Equal(t, "text/event-stream", req.Header.Get("Accept"))
						} else {
							require.NotContains(t, wire, "stream")
						}
						for k, v := range counted {
							require.JSONEq(t, string(v), string(wire[k]), k)
						}
						if name == "unknown-create" {
							return nil, errors.New("lost create acknowledgement")
						}
						body = fmt.Sprintf(`{"id":"resp_synthetic","object":"response","status":"completed","model":%q,"service_tier":"default","tools":[],"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":32,"input_tokens_details":{"cached_tokens":0},"output_tokens":%d,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":%d}}`, snapshot, responseAnswer, generationTokens, generationTokens+32)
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
					if req.URL.Path == "/v1/responses" && in.Profile.AdaptiveCommerceExecution() && name != "adaptive-stream-nonstream" {
						if strings.HasPrefix(name, "reply-v2-") {
							var env map[string]any
							require.NoError(t, json.Unmarshal([]byte(body), &env))
							echo := 90 << 10
							if name == "reply-v2-oversize" {
								echo = 1 << 20
							}
							env["instructions"] = strings.Repeat("x", echo)
							b, e := json.Marshal(env)
							require.NoError(t, e)
							body = string(b)
						}
						switch name {
						case "adaptive-stream-zero-cache-write":
							body = strings.Replace(body, `"cached_tokens":0`, `"cached_tokens":0,"cache_write_tokens":0,"cache_write_tokens_details":{"ttl_30m_tokens":0,"ttl_12h_tokens":0}`, 1)
						case "reply-v2-positive-cache-write":
							body = strings.Replace(body, `"cached_tokens":0`, `"cached_tokens":0,"cache_write_tokens":1024,"cache_write_tokens_details":{"ttl_30m_tokens":1024,"ttl_12h_tokens":0}`, 1)
							body = strings.Replace(body, `"input_tokens":32`, `"input_tokens":2048`, 1)
							body = strings.Replace(body, `"total_tokens":6032`, `"total_tokens":8048`, 1)
						case "v3-read":
							body = strings.Replace(body, `"cached_tokens":0`, `"cached_tokens":1`, 1)
						case "v3-write":
							body = strings.Replace(body, `"cached_tokens":0`, `"cached_tokens":0,"cache_write_tokens":1`, 1)
						case "v3-missing", "adaptive-stream-missing-usage", "adaptive-stream-null-usage":
							var env map[string]any
							require.NoError(t, json.Unmarshal([]byte(body), &env))
							if name == "adaptive-stream-missing-usage" || name == "v3-missing" {
								delete(env, "usage")
							} else {
								env["usage"] = nil
							}
							b, err := json.Marshal(env)
							require.NoError(t, err)
							body = string(b)
						case "adaptive-stream-total-mismatch":
							body = strings.Replace(body, `"total_tokens":44`, `"total_tokens":45`, 1)
						case "adaptive-stream-unknown-counter":
							body = strings.Replace(body, `"total_tokens":44`, `"total_tokens":44,"synthetic-secret-counter":"synthetic-secret-value"`, 1)
						case "adaptive-stream-invalid-cache-details":
							body = strings.Replace(body, `"cached_tokens":0`, `"cached_tokens":0,"cache_write_tokens":null`, 1)
						}
						var frames bytes.Buffer
						err := responsewire.WriteMiniPlainFixtureStream(&frames, []byte(body))
						require.NoError(t, err)
						stream := frames.String()
						switch name {
						case "adaptive-stream-cancel":
							cancelCall()
						case "adaptive-stream-truncated", "reply-v2-truncated":
							stream = stream[:strings.Index(stream, "event: response.completed")]
							require.Contains(t, stream, "response.output_text.done")
						case "adaptive-stream-wrong-id":
							pos := strings.Index(stream, "event: response.completed")
							stream = stream[:pos] + strings.ReplaceAll(stream[pos:], "resp_synthetic", "resp_other")
						case "adaptive-stream-duplicate-usage":
							pos := strings.Index(stream, "event: response.completed")
							stream = stream[:pos] + strings.Replace(stream[pos:], `"input_tokens":32`, `"input_tokens":32,"input_tokens":33`, 1)
						case "adaptive-stream-tool":
							stream = strings.Replace(stream, `"type":"message"`, `"type":"function_call"`, 1)
						case "adaptive-stream-incomplete":
							pos := strings.Index(stream, "event: response.completed")
							stream = stream[:pos] + strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(stream[pos:], "response.completed", "response.incomplete"), `"status":"completed"`, `"status":"incomplete"`), `"object":"response"`, `"incomplete_details":{"reason":"max_output_tokens"},"object":"response"`)
						}
						return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}}, Body: io.NopCloser(strings.NewReader(stream))}, nil
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
			if name == "metadata-unavailable" {
				exec.ResolveCommerceMetadata = nil
			}
			validations := 0
			one := func() (TextOutput, error) {
				callCtx := t.Context()
				if name == "adaptive-deadline-count" || name == "adaptive-stream-cancel" {
					callCtx, cancelCall = context.WithTimeout(t.Context(), time.Second)
					defer cancelCall()
					callDeadline, _ = callCtx.Deadline()
				}
				return exec.GenerateWithGates(callCtx, in, quote, func(s string) error {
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
			if rejection != "" {
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.False(t, out.Usage.Known)
				require.Empty(t, out.Content)
				require.Equal(t, 1, countCalls)
				require.Equal(t, 1, createCalls)
				require.Zero(t, validations)
				require.Len(t, ledger.records, 2, "only the historical and current dispatch are recorded, with no terminal fact")
				require.Equal(t, olderUnknown, ledger.records[0])
				require.Equal(t, ai.InvocationDispatched, ledger.records[1].Outcome)
				require.Contains(t, logs.String(), `"category":"usage_missing_or_invalid"`)
				require.Contains(t, logs.String(), `"usage_rejection_reason":"`+rejection+`"`)
				require.Contains(t, logs.String(), `"category":"outcome_or_usage_unknown"`)
				require.NotContains(t, logs.String(), "synthetic-secret")
				require.NotContains(t, logs.String(), in.Prompt)
				require.NotContains(t, logs.String(), responseAnswer)
				require.NotContains(t, logs.String(), "resp_synthetic")
				original := ledger.records[1]
				reads := reader.reads + reader.owned
				_, err = one()
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, olderUnknown, ledger.records[0], "historical unknown is unchanged")
				require.Equal(t, original, ledger.records[1], "current durable dispatch is unchanged")
				for _, record := range ledger.records {
					require.Equal(t, ai.InvocationDispatched, record.Outcome, "no terminal write after replay")
				}
				require.Equal(t, reads, reader.reads+reader.owned)
				require.Equal(t, 1, countCalls)
				require.Equal(t, 1, createCalls, "unknown create is never resent")
				require.Zero(t, validations)
				require.False(t, ledger.reserved)
				return
			}
			if name == "adaptive-stream-zero-cache-write" {
				require.NotContains(t, logs.String(), "usage_rejection_reason")
			}
			switch name {
			case "before-key", "rotated", "metadata-unavailable", "v3-stale-before-count":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Zero(t, reader.reads+reader.owned)
				require.False(t, ledger.claimed)
				require.Zero(t, countCalls)
			case "claim-denied":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.False(t, ledger.claimed)
				require.Zero(t, reader.reads+reader.owned)
				require.Zero(t, countCalls)
			case "revoked-after-count", "over-limit", "adaptive-count-exceeded", "v3-count-over-cap", "v3-stale-after-count":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Equal(t, 1, countCalls)
				require.Zero(t, createCalls)
				require.Len(t, ledger.records, 2)
				require.True(t, ledger.records[1].NotSent())
				require.True(t, ledger.records[1].CommerceCountWithoutGeneration())
			case "adaptive-expired-count", "adaptive-deadline-count", "adaptive-stream-cancel", "adaptive-stream-truncated", "adaptive-stream-wrong-id", "adaptive-stream-duplicate-usage", "adaptive-stream-nonstream", "adaptive-stream-tool", "unknown-count", "invalid-count", "unknown-create", "reply-v2-oversize", "reply-v2-truncated", "oversize-envelope", "malformed-envelope", "unknown-envelope-usage":
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, countCalls)
				if name == "adaptive-expired-count" || name == "adaptive-deadline-count" || name == "unknown-count" || name == "invalid-count" {
					require.Contains(t, logs.String(), `"stage":"input_count"`)
					require.NotContains(t, logs.String(), in.Prompt)
					require.NotContains(t, logs.String(), "lost count acknowledgement")
				}
				if name == "unknown-create" || strings.HasPrefix(name, "reply-v2-") || strings.Contains(name, "envelope") || strings.HasPrefix(name, "adaptive-stream-") {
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
				if name == "unknown-create" || strings.HasPrefix(name, "reply-v2-") || strings.Contains(name, "envelope") || strings.HasPrefix(name, "adaptive-stream-") {
					require.Equal(t, 1, createCalls, "unknown create is never resent")
				}
			case "oversize-action", "profile-action-limit", "envelope-token-overrun", "adaptive-known-overrun", "adaptive-stream-incomplete":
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
				require.Equal(t, generationTokens+32, out.Usage.TotalTokens, "count is not added to actual generation usage")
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
		}
		if name == "adaptive-slow-count" || name == "adaptive-expired-count" {
			t.Run(name, func(t *testing.T) { synctest.Test(t, check) })
		} else {
			t.Run(name, check)
		}
	}
}

// The new transport flag is in the exact SDK Create digest before Count. It is
// never applied by the transport to a previously approved nonstream wire.
func TestCountedCommerceStreamFlagIsPartOfFrozenCreate(t *testing.T) {
	protocol, ok := ai.CommerceProtocolForSchema(ai.CommerceDecisionSchemaV2)
	require.True(t, ok)
	cfg := GuardConfig{operation: ai.OperationCommerceGoalDecision, commerceSchema: protocol.Schema, Adapter: AdapterOpenAIResponses,
		ModelID: "fixture-snapshot", ResponseModelID: "fixture-snapshot", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, MaximumOutputTokens: 2048, MaximumRequestBytes: 16000, countedCommerceStream: true}
	params := responsesTextRequest(ComponentConfig{commerceDecision: true, commerceSchema: protocol.Schema, Adapter: cfg.Adapter, ModelID: cfg.ModelID, AdapterPolicyVersion: cfg.AdapterPolicyVersion, MaximumOutputTokens: cfg.MaximumOutputTokens, countedCommerceStream: true}, "synthetic system", "synthetic input")
	raw, err := params.MarshalJSON()
	require.NoError(t, err)
	projected, err := projectCommerceActionCount(raw, cfg)
	require.NoError(t, err)
	require.Equal(t, wireSHA(raw), projected.CreateSHA)
	var count map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(projected.Body, &count))
	require.Len(t, count, 4)
	require.NotContains(t, count, "stream")
	require.Contains(t, string(raw), `"stream":true`)
	for _, bad := range []string{strings.Replace(string(raw), `"stream":true,`, "", 1), strings.Replace(string(raw), `"stream":true`, `"stream":false`, 1), strings.Replace(string(raw), `"stream":true`, `"stream":null`, 1), strings.Replace(string(raw), `"stream":true`, `"stream":true,"stream":true`, 1)} {
		require.NotEqual(t, string(raw), bad)
		require.False(t, validResponsesTextWire([]byte(bad), cfg))
		_, err = projectCommerceActionCount([]byte(bad), cfg)
		require.Error(t, err)
	}
	cfg.countedCommerceStream = false
	require.False(t, validResponsesTextWire(raw, cfg))
	_, err = projectCommerceActionCount(raw, cfg)
	require.Error(t, err)
}

// Explicit mode without breakpoints is a different Create contract but has
// exactly the old Count body: the official Count schema has no cache option.
func TestCountedCommerceExplicitCacheCannotChangeAfterFreeze(t *testing.T) {
	protocol, _ := ai.CommerceProtocolForSchema(ai.CommerceDecisionSchemaV2)
	cfg := GuardConfig{operation: ai.OperationCommerceGoalDecision, commerceSchema: protocol.Schema, Adapter: AdapterOpenAIResponses, ModelID: "fixture-snapshot", ResponseModelID: "fixture-snapshot", AdapterPolicyVersion: ai.PlatformOpenAITextPolicy, MaximumOutputTokens: 2048, MaximumRequestBytes: 16000, countedCommerceStream: true, longCommerceReply: true, ownedText: true, UsageOnly: true, Endpoint: cred.OfficialOpenAIBaseURL}
	component := ComponentConfig{commerceDecision: true, commerceSchema: protocol.Schema, Adapter: cfg.Adapter, ModelID: cfg.ModelID, AdapterPolicyVersion: cfg.AdapterPolicyVersion, MaximumOutputTokens: 2048, countedCommerceStream: true}
	freeze := func() []byte {
		params := responsesTextRequest(component, "frozen instructions", "frozen input")
		body, err := params.MarshalJSON()
		require.NoError(t, err)
		return body
	}
	legacy := freeze()
	v2, err := projectCommerceActionCount(legacy, cfg)
	require.NoError(t, err)
	// Captured with the same SDK fixture on the original, unmodified v2 profile.
	require.Equal(t, "cedf912a101a364f948f8661375c895fb3f0bc9d8d5ac245d7de17cf44dcc799", v2.CreateSHA)
	require.Equal(t, "b9038623a15898c7469bb1e17990d60e19d824f4aaeef313c439ab0cd32f5c63", v2.CountSHA)
	cfg.explicitNoCache = true
	component.explicitNoCache = true
	body := freeze()
	v3, err := projectCommerceActionCount(body, cfg)
	require.NoError(t, err)
	require.Equal(t, v2.Body, v3.Body)
	require.Equal(t, v2.CountSHA, v3.CountSHA)
	require.NotEqual(t, v2.CreateSHA, v3.CreateSHA)
	const mode = `"prompt_cache_options":{"mode":"explicit"}`
	require.Contains(t, string(body), mode)
	for _, replacement := range []string{`"prompt_cache_options":null`, `"prompt_cache_options":{}`, `"prompt_cache_options":{"mode":"implicit"}`, `"prompt_cache_options":{"mode":"explicit","ttl":"30m"}`, `"prompt_cache_options":{"mode":"explicit","prewarm":false}`, mode + "," + mode, mode + `,"prompt_cache_breakpoint":{"mode":"explicit"}`} {
		bad := []byte(strings.Replace(string(body), mode, replacement, 1))
		require.False(t, validResponsesTextWire(bad, cfg))
		_, err := projectCommerceActionCount(bad, cfg)
		require.Error(t, err)
	}
	require.False(t, validResponsesTextWire(legacy, cfg))
	cfg.explicitNoCache = false
	require.False(t, validResponsesTextWire(body, cfg))
}
