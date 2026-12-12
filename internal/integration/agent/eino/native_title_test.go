package einoruntime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/cloudwego/eino/schema"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing/tools/sourceevidenceinspect"
	"github.com/stretchr/testify/require"
)

func TestNativeTitleRunUsesOriginalGatewayAndValidationWithoutQuote(t *testing.T) {
	for _, tt := range []struct {
		name           string
		read           bool
		invalid        bool
		interrupt      bool
		diagnosticOnly bool
		postgres       bool
		unknown        bool
		oversize       bool
	}{
		{name: "canonical facts sufficient"},
		{name: "source diagnostics cannot supply a missing fact", read: true, diagnosticOnly: true},
		{name: "reject entire invalid tool batch", read: true, invalid: true},
		{name: "resume committed interruption with existing source", read: true, interrupt: true},
		{name: "resume through PostgreSQL store", read: true, interrupt: true, postgres: true},
		{name: "lost reply remains pending", unknown: true},
		{name: "required context refused before send", oversize: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			base, request, oldModel, gateway, validator := adkRuntimeFixture(t)
			request.RuntimeVersion = agent.RuntimeADKNativeTitleV1
			request.Binding.TargetPlatform = "product"
			request.GoalSummary = "Generate an English title."
			request.ManualReviewOnly = true

			request.Limits.CostMicros, request.Limits.Tokens, request.Limits.ModelCalls, request.Limits.Currency = 0, 0, 0, ""
			nativeCalls := 0
			config := base.config
			var open func() agent.Store
			if tt.postgres {
				open = postgresRuntimeStore(t)
				config.Store = open()
			}
			config.NativeContent = func(_ context.Context, in agent.ModelInput, round NativeContentRound) (*schema.Message, error) {
				nativeCalls++
				messages := round.Messages
				if len(round.Tools) != 1 || round.Tools[0] == nil || round.Tools[0].Name != adkSourceAlias ||
					in.InvocationID == "" || in.UpperBound != (agent.Quote{}) {
					return nil, errors.New("invalid native model inputs")
				}
				if tt.oversize {
					return nil, errors.Join(agent.ErrModelNotDispatched, agent.ErrContentInputLimit)
				}
				if tt.unknown {
					return nil, errors.New("lost provider response")
				}
				if nativeCalls == 1 {
					if len(in.History) != 1 || in.History[0].Tool != canonicalinspect.Definition().Ref ||
						len(messages) != 2 || messages[1].Role != schema.User {
						return nil, errors.New("missing original canonical read")
					}
					if tt.read {
						if tt.diagnosticOnly {
							gateway.output = json.RawMessage(`{"missing_facts":[{"field":"material","reason":"missing"}]}`)
						}
						calls := []schema.ToolCall{{ID: "provider-source-1", Type: "function", Function: schema.FunctionCall{Name: adkSourceAlias, Arguments: "{}"}}}
						if tt.invalid {
							calls = append(calls, schema.ToolCall{ID: "provider-source-2", Type: "function", Function: schema.FunctionCall{Name: adkSourceAlias, Arguments: "{}"}})
						}
						message := schema.AssistantMessage("", calls)
						message.ResponseMeta = &schema.ResponseMeta{Usage: &schema.TokenUsage{TotalTokens: 15}}
						return message, nil
					}
				} else {
					last := messages[len(messages)-1]
					if tt.interrupt && nativeCalls == 3 {
						if last.Role != schema.User || !strings.Contains(last.Content, "Use the recorded material.") {
							return nil, errors.New("missing exact confirmed feedback")
						}
						last = messages[len(messages)-3]
					}
					found := false
					for _, observation := range in.History {
						if observation.Tool == sourceevidenceinspect.Definition().Ref &&
							observation.ProviderToolCallID == last.ToolCallID && string(observation.Output) == last.Content {
							found = true
						}
					}
					if !found || last.Role != schema.Tool || last.ToolCallID != "provider-source-1" || !json.Valid([]byte(last.Content)) {
						t.Logf("unexpected source message on round %d: role=%s call=%s", nativeCalls, last.Role, last.ToolCallID)
						return nil, errors.New("missing authorized source evidence")
					}
				}
				if (tt.interrupt || tt.diagnosticOnly) && nativeCalls == 2 {
					message := schema.AssistantMessage(`{"Unresolved":["Confirm the material"]}`, nil)
					message.ResponseMeta = &schema.ResponseMeta{Usage: &schema.TokenUsage{TotalTokens: 15}}
					return message, nil
				}
				b, err := json.Marshal(struct{ Candidate any }{proposal("supported title").Candidate})
				if err != nil {
					return nil, err
				}
				message := schema.AssistantMessage(string(b), nil)
				message.ResponseMeta = &schema.ResponseMeta{Usage: &schema.TokenUsage{TotalTokens: 15}}
				return message, nil
			}
			runtime, err := New(config)
			require.NoError(t, err)
			got, err := runtime.Start(t.Context(), request)
			require.NoError(t, err)
			require.Zero(t, oldModel.calls)
			if tt.interrupt {
				require.Equal(t, agent.Interrupted, got.State.Phase, got.State.StopReason)
				require.NotEmpty(t, got.Checkpoint)
				require.Equal(t, 2, nativeCalls)
				require.Equal(t, 2, gateway.calls)
				if open != nil {
					config.Store = open()
				}
				resumedRuntime, err := New(config)
				require.NoError(t, err)
				got, err = resumedRuntime.Resume(t.Context(), request, got.State.Revision, "Use the recorded material.")
				require.NoError(t, err)
			}
			if tt.diagnosticOnly {
				require.Equal(t, agent.Interrupted, got.State.Phase, got.State.StopReason)
				require.Equal(t, []string{"Confirm the material"}, got.State.Unresolved)
				require.Zero(t, validator.calls)
				require.Empty(t, got.State.Candidate.Changes)
				require.Equal(t, 2, gateway.calls)
				require.Equal(t, 2, nativeCalls)
			} else if tt.oversize {
				require.Equal(t, agent.StopContentInputLimit, got.State.StopReason)
				require.Empty(t, got.State.PendingInvocationID)
				require.Zero(t, got.State.Usage.Tokens)
				require.Equal(t, 1, nativeCalls)
				require.True(t, got.State.History[len(got.State.History)-1].NotDispatched)
				require.Zero(t, validator.calls)
				return
			} else if tt.unknown {
				require.Equal(t, agent.StopModelUnknown, got.State.StopReason)
				require.NotEmpty(t, got.State.PendingInvocationID)
				require.Zero(t, got.State.Usage.Tokens)
				require.Equal(t, 1, nativeCalls)
				replayed, err := runtime.Start(t.Context(), request)
				require.NoError(t, err)
				require.Equal(t, got, replayed)
				require.Equal(t, 1, nativeCalls)
				return
			} else if tt.invalid {
				require.Equal(t, agent.StopTool, got.State.StopReason)
				require.Equal(t, 1, gateway.calls)
				require.Equal(t, 1, nativeCalls)
				require.Zero(t, validator.calls)
			} else {
				require.Equal(t, agent.HumanReviewRequired, got.State.Phase, got.State.StopReason)
				require.Equal(t, 1, validator.calls)
				require.True(t, got.State.Validation.Valid)
				require.Empty(t, got.State.Unresolved)
				expected := 1
				if tt.read {

					expected++
				}
				require.Equal(t, expected, gateway.calls)
				if tt.interrupt {
					expected++
				}
				require.Equal(t, expected, nativeCalls)
			}
			require.EqualValues(t, 15*nativeCalls, got.State.Usage.Tokens)
			require.Zero(t, got.State.Usage.CostMicros)
			previousCalls := nativeCalls
			replayed, err := runtime.Start(t.Context(), request)
			require.NoError(t, err)
			require.Equal(t, got, replayed)
			require.Equal(t, previousCalls, nativeCalls)
		})
	}
}
