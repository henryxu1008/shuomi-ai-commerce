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
	for _, name := range []string{"first", "second", "before-key", "rotated", "metadata-unavailable", "claim-denied", "revoked-after-count", "over-limit", "unknown-count", "invalid-count", "unknown-create"} {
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
			p.OwnedCommerceAction = ai.OwnedCommerceActionEvidence{
				Capacity: ai.CommerceModelCapacity{Version: ai.CommerceModelCapacityVersion, PublicModel: model, Snapshot: snapshot, ContextTokens: 65536, InputTokens: 32768, OutputTokens: 2048,
					PriceDocumentSHA: strings.Repeat("a", 64), ModelCardSHA: strings.Repeat("b", 64), SourceSHA: strings.Repeat("c", 64), ObservedAt: now.Unix(), ValidUntil: now.Add(time.Hour).Unix()},
				ReceiptProof: ai.ScopedCommandID("ability-", "action", "tenant", p.ConnectionID, model), RegisteredModel: model,
				ModelVersion: "v1", CredentialRevision: 1, RegistrationRevision: 1, PriceMaxInput: 8192, InputMicros: 100, CachedMicros: 10, OutputMicros: 200,
			}
			if version == ai.CommerceDecisionSchemaV2 {
				require.False(t, p.CountedCommerceAction(), "v1 proof cannot authorize v2")
				p.OwnedCommerceAction.SchemaVersion = version
			}
			require.True(t, p.CountedCommerceAction())
			require.NoError(t, p.Validate())
			in := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", AgentRunID: "run", InvocationID: "run:step:1",
				Operation: ai.OperationCommerceGoalDecision, System: "strict action specification", Prompt: "current user approved synthetic text", Profile: *p, CommerceTaskBudget: &ai.InvocationTaskBudget{Qualification: strings.Repeat("b", 64)}}
			quote, err := ai.QuoteText(in)
			require.NoError(t, err)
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
						case "over-limit":
							body = `{"object":"response.input_tokens","input_tokens":8193}`
						}
						if body == "" {
							body = `{"object":"response.input_tokens","input_tokens":24}`
						}
					case "/v1/responses":
						createCalls++
						require.Equal(t, 1, countCalls)
						for k, v := range counted {
							require.JSONEq(t, string(v), string(wire[k]), k)
						}
						if name == "unknown-create" {
							return nil, errors.New("lost create acknowledgement")
						}
						body = fmt.Sprintf(`{"id":"resp_synthetic","object":"response","status":"completed","model":%q,"service_tier":"default","tools":[],"output":[{"type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}],"usage":{"input_tokens":32,"input_tokens_details":{"cached_tokens":0},"output_tokens":12,"output_tokens_details":{"reasoning_tokens":0},"total_tokens":44}}`, snapshot, answer)
					default:
						t.Fatalf("unexpected endpoint %s", req.URL.Path)
					}
					return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
				})}
			if name == "metadata-unavailable" {
				exec.ResolveCommerceMetadata = nil
			}
			one := func() (TextOutput, error) {
				return exec.GenerateWithGates(t.Context(), in, quote, func(string) error { return nil }, func(context.Context) error {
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
			case "revoked-after-count", "over-limit":
				require.ErrorIs(t, err, ErrNotDispatched)
				require.Equal(t, 1, countCalls)
				require.Zero(t, createCalls)
				require.Len(t, ledger.records, 2)
				require.True(t, ledger.records[1].NotSent())
				require.True(t, ledger.records[1].CommerceCountWithoutGeneration())
			case "unknown-count", "invalid-count", "unknown-create":
				require.ErrorIs(t, err, ErrOutcomeUnknown)
				require.Equal(t, 1, countCalls)
				if name == "unknown-create" {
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
			default:
				require.NoError(t, err)
				require.Equal(t, 1, countCalls)
				require.Equal(t, 1, createCalls)
				require.Len(t, ledger.records, 2)
				require.Equal(t, 44, out.Usage.TotalTokens, "count is not added to actual generation usage")
				require.Equal(t, ai.ModelUsageOnly, ledger.records[1].BillingMode)
				require.Empty(t, ledger.records[1].SettlementVersion)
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
