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
	quotes int
}

func (m *localIntentModel) Quote(context.Context, agent.ModelInput) (agent.Quote, error) {
	m.quotes++
	return agent.Quote{Known: true, UsageOnly: true, Tokens: 1}, nil
}
func (m *localIntentModel) Decide(_ context.Context, in agent.ModelInput) (agent.ModelResult, error) {
	m.calls++
	return agent.ModelResult{Action: m.action, InvocationID: in.InvocationID, Usage: agent.ObservedUsage{Known: true, UsageOnly: true, Tokens: 1}}, nil
}

type localAuditGateway struct {
	*goalGatewayFixture
	failAt int
}

func (g *localAuditGateway) auditResult(r commercetool.Result, err error) (commercetool.Result, error) {
	if g.calls == g.failAt {
		r.AuditStatus = commercetool.AuditStatusRecordFailed
	}
	return r, err
}
func (g *localAuditGateway) Invoke(ctx context.Context, t commercetool.ToolRef, m commercetool.CallMetadata, b agent.Binding) (commercetool.Result, error) {
	return g.auditResult(g.goalGatewayFixture.Invoke(ctx, t, m, b))
}
func (g *localAuditGateway) InvokeObserved(ctx context.Context, t commercetool.ToolRef, m commercetool.CallMetadata, b agent.Binding, o agent.Observation, in agent.ObservationInput) (commercetool.Result, error) {
	return g.auditResult(g.goalGatewayFixture.InvokeObserved(ctx, t, m, b, o, in))
}

func TestBoundedLocalReadContinuationNeverSchedulesAnotherModel(t *testing.T) {
	for _, tc := range []struct {
		name                                                string
		steps, reads, revokeAfter, auditAt                  int
		choose, rootOnly, compare, chooseFinal, wrongParent bool
		stop                                                agent.StopReason
	}{
		{name: "one", steps: 3, reads: 2, choose: true, chooseFinal: true, stop: agent.StopMessageGoalLocalOnly},
		{name: "ambiguous", steps: 3, reads: 1, stop: agent.StopMessageGoalLocalOnly},
		{name: "step-budget", steps: 2, reads: 1, choose: true, stop: agent.StopMessageGoalLocalOnly},
		{name: "revoked-before-page", steps: 3, reads: 1, revokeAfter: 1, choose: true, stop: agent.StopUnauthorized},
		{name: "revoked-after-page", steps: 3, reads: 2, revokeAfter: 2, choose: true, stop: agent.StopUnauthorized},
		{name: "ordinary-discovery", steps: 3, reads: 1, choose: true, rootOnly: true, stop: agent.StopMessageGoalLocalOnly},
		{name: "compare-full", steps: 4, reads: 3, choose: true, compare: true, chooseFinal: true, stop: agent.StopMessageGoalLocalOnly},
		{name: "compare-ambiguous-project", steps: 4, reads: 1, compare: true, chooseFinal: true, stop: agent.StopMessageGoalLocalOnly},
		{name: "compare-ineligible-page", steps: 4, reads: 2, choose: true, compare: true, stop: agent.StopMessageGoalLocalOnly},
		{name: "compare-budget-two", steps: 2, reads: 1, choose: true, compare: true, chooseFinal: true, stop: agent.StopMessageGoalLocalOnly},
		{name: "compare-budget-three", steps: 3, reads: 2, choose: true, compare: true, chooseFinal: true, stop: agent.StopMessageGoalLocalOnly},
		{name: "compare-revoked-first", steps: 4, reads: 1, revokeAfter: 1, choose: true, compare: true, chooseFinal: true, stop: agent.StopUnauthorized},
		{name: "compare-revoked-second", steps: 4, reads: 2, revokeAfter: 2, choose: true, compare: true, chooseFinal: true, stop: agent.StopUnauthorized},
		{name: "compare-revoked-third", steps: 4, reads: 3, revokeAfter: 3, choose: true, compare: true, chooseFinal: true, stop: agent.StopUnauthorized},
		{name: "compare-audit-first", steps: 4, reads: 1, auditAt: 1, choose: true, compare: true, chooseFinal: true, stop: agent.StopAudit},
		{name: "compare-audit-second", steps: 4, reads: 2, auditAt: 2, choose: true, compare: true, chooseFinal: true, stop: agent.StopAudit},
		{name: "compare-audit-third", steps: 4, reads: 3, auditAt: 3, choose: true, compare: true, chooseFinal: true, stop: agent.StopAudit},
		{name: "compare-cross-run-parent", steps: 4, reads: 2, choose: true, compare: true, chooseFinal: true, wrongParent: true, stop: agent.StopTool},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, request, _, _, _ := listingDomainFixture(t)
			cfg := base.config
			root := cfg.Tools[0]
			intent, final := root, root
			intent.Ref = commercetool.ToolRef{ID: "fixture.local.samples", Version: "v1.0.0"}
			final.Ref = commercetool.ToolRef{ID: "fixture.local.inspect", Version: "v1.0.0"}
			cfg.Tools = append(cfg.Tools, intent, final)
			cfg.Definition.AllowedTools = append(cfg.Definition.AllowedTools, intent.Ref, final.Ref)
			gw := &localAuditGateway{goalGatewayFixture: &goalGatewayFixture{fakeTools: &fakeTools{output: json.RawMessage(`{"proof":"server-pin"}`)}}, failAt: tc.auditAt}
			cfg.Gateway = gw
			model := &localIntentModel{action: agent.Action{Kind: "tool", Tool: intent.Ref}}
			if tc.rootOnly {
				model.action.Tool = root.Ref
			}
			if tc.compare {
				model.action.Tool = final.Ref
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
			cfg.LocalGoalRead = &LocalGoalReadPlan{
				IntentTool: intent.Ref, RootTool: root.Ref, Marker: json.RawMessage(`{"kind":"fixture-intent-v1"}`),
				Followup: func(o agent.Observation) (*agent.ObservationInput, error) {
					if tc.choose {
						return &agent.ObservationInput{CallID: o.CallID, Refs: []string{"s1"}}, nil
					}
					return nil, nil
				},
				FinalIntentTool: final.Ref, FinalMarker: json.RawMessage(`{"kind":"fixture-final-v1"}`),
				FinalFollowup: func(o agent.Observation) (*agent.ObservationInput, error) {
					if !tc.chooseFinal {
						return nil, nil
					}
					call := o.CallID
					if tc.wrongParent {
						call = "foreign:step:3"
					}
					return &agent.ObservationInput{CallID: call, Refs: []string{"s1", "s2"}}, nil
				},
			}
			runtime, e := New(cfg)
			require.NoError(t, e)
			b, e := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "m", "")
			require.NoError(t, e)
			request.Binding = b
			request.Key = b.ContextID
			request.GoalSummary = "Read saved material."
			request.RuntimeVersion = agent.RuntimeADKV2
			request.Limits.Steps = tc.steps
			// Exact remaining local step budget remains usable even when the
			// model-call limit has already been reached.
			request.Limits.ModelCalls = 1
			if tc.rootOnly {
				request.Limits.ModelCalls = 2
			}
			res, e := runtime.Start(t.Context(), request)
			require.NoError(t, e)
			require.Equal(t, tc.stop, res.State.StopReason)
			require.Equal(t, 1, model.calls)
			require.Equal(t, 1, model.quotes)
			require.Equal(t, tc.reads, gw.calls)
			require.Equal(t, tc.reads+1, len(res.State.History))
			switch {
			case tc.rootOnly:
				require.Empty(t, res.State.History[0].Output)
			case tc.compare:
				require.JSONEq(t, string(cfg.LocalGoalRead.FinalMarker), string(res.State.History[0].Output))
			default:
				require.JSONEq(t, string(cfg.LocalGoalRead.Marker), string(res.State.History[0].Output))
			}
			require.Equal(t, tc.reads-1, gw.observed)
			for i := 2; i < len(res.State.History); i++ {
				require.Equal(t, res.State.History[i-1].CallID, res.State.History[i].ObservationInput.CallID)
			}
			replayed, e := runtime.Start(t.Context(), request)
			require.NoError(t, e)
			require.Equal(t, res.State.RunID, replayed.State.RunID)
			require.Equal(t, 1, model.calls)
			require.Equal(t, 1, model.quotes)
			require.Equal(t, tc.reads, gw.calls)
		})
	}
}
