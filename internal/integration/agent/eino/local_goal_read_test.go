package einoruntime

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/stretchr/testify/require"
)

type localIntentModel struct {
	action agent.Action
	calls  int
}

func (m *localIntentModel) Quote(context.Context, agent.ModelInput) (agent.Quote, error) {
	return agent.Quote{Known: true, UsageOnly: true, Tokens: 1}, nil
}
func (m *localIntentModel) Decide(_ context.Context, in agent.ModelInput) (agent.ModelResult, error) {
	m.calls++
	return agent.ModelResult{Action: m.action, InvocationID: in.InvocationID, Usage: agent.ObservedUsage{Known: true, UsageOnly: true, Tokens: 1}}, nil
}

func TestBoundedLocalReadContinuationNeverSchedulesAnotherModel(t *testing.T) {
	for _, tc := range []struct {
		name                      string
		steps, reads, revokeAfter int
		choose, rootOnly          bool
		stop                      agent.StopReason
	}{
		{"one", 3, 2, 0, true, false, agent.StopMessageGoalLocalOnly},
		{"ambiguous", 3, 1, 0, false, false, agent.StopMessageGoalLocalOnly},
		{"step-budget", 2, 1, 0, true, false, agent.StopMessageGoalLocalOnly},
		{"revoked-before-page", 3, 1, 1, true, false, agent.StopUnauthorized},
		{"revoked-after-page", 3, 2, 2, true, false, agent.StopUnauthorized},
		{"ordinary-discovery", 3, 1, 0, true, true, agent.StopMessageGoalLocalOnly},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, request, _, _, _ := listingDomainFixture(t)
			cfg := base.config
			root := cfg.Tools[0]
			intent := root
			intent.Ref = commercetool.ToolRef{ID: "fixture.local.samples", Version: "v1.0.0"}
			cfg.Tools = append(cfg.Tools, intent)
			cfg.Definition.AllowedTools = append(cfg.Definition.AllowedTools, intent.Ref)
			gw := &goalGatewayFixture{fakeTools: &fakeTools{output: json.RawMessage(`{"proof":"server-pin"}`)}}
			cfg.Gateway = gw
			model := &localIntentModel{action: agent.Action{Kind: "tool", Tool: intent.Ref}}
			if tc.rootOnly {
				model.action.Tool = root.Ref
			}
			cfg.Model = model
			cfg.DomainProposalKind = goalresult.Kind
			cfg.DomainValidator = goalresult.Validator{}
			cfg.GoalModelOutput = func(agent.Observation) (json.RawMessage, error) {
				t.Fatal("local evidence must not reach model formatting")
				return nil, nil
			}
			cfg.GoalAuthorizeObservations = func(_ context.Context, _ agent.Binding, h []agent.Observation) error {
				if tc.revokeAfter > 0 && len(h)-1 >= tc.revokeAfter {
					return agent.ErrUnavailable
				}
				return agent.ErrMessageGoalLocalOnly
			}
			cfg.LocalGoalRead = &LocalGoalReadPlan{IntentTool: intent.Ref, RootTool: root.Ref, Marker: json.RawMessage(`{"kind":"fixture-intent-v1"}`), Followup: func(o agent.Observation) (*agent.ObservationInput, error) {
				if tc.choose {
					return &agent.ObservationInput{CallID: o.CallID, Refs: []string{"s1"}}, nil
				}
				return nil, nil
			}}
			runtime, e := New(cfg)
			require.NoError(t, e)
			b, e := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "m", "")
			require.NoError(t, e)
			request.Binding = b
			request.Key = b.ContextID
			request.GoalSummary = "Read saved material."
			request.RuntimeVersion = agent.RuntimeADKV2
			request.Limits.Steps = tc.steps
			// Even when model budget is exhausted, a pure local continuation
			// can consume the remaining original step budget, not another model.
			// Ordinary Discover keeps its previous budget-stop behavior.
			request.Limits.ModelCalls = 1
			if tc.rootOnly {
				request.Limits.ModelCalls = 2
			}
			res, e := runtime.Start(t.Context(), request)
			require.NoError(t, e)
			require.Equal(t, tc.stop, res.State.StopReason)
			require.Equal(t, 1, model.calls)
			require.Equal(t, tc.reads, gw.calls)
			require.Equal(t, tc.reads+1, len(res.State.History))
			if tc.rootOnly {
				require.Empty(t, res.State.History[0].Output)
			} else {
				require.JSONEq(t, string(cfg.LocalGoalRead.Marker), string(res.State.History[0].Output))
			}
			if tc.reads == 2 {
				require.Equal(t, 1, gw.observed)
				require.Equal(t, res.State.History[1].CallID, res.State.History[2].ObservationInput.CallID)
			}
			replayed, e := runtime.Start(t.Context(), request)
			require.NoError(t, e)
			require.Equal(t, res.State.RunID, replayed.State.RunID)
			require.Equal(t, 1, model.calls)
			require.Equal(t, tc.reads, gw.calls)
		})
	}
}
