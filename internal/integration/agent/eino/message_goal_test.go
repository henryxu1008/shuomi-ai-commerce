package einoruntime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent/goalresult"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/stretchr/testify/require"
)

// The goal profile does not force discovery: if the admitted model simply
// replies, the exact same ADK runtime must issue no business-tool call.
func TestOrdinaryMessageGoalMayJustReply(t *testing.T) {
	raw, e := json.Marshal(goalresult.Result{Text: "You're welcome."})
	require.NoError(t, e)
	base, req, m, _, _ := listingDomainFixture(t, agent.Action{Kind: "propose", DomainProposal: &agent.DomainProposal{Kind: goalresult.Kind, Payload: raw}})
	cfg := base.config
	cfg.DomainProposalKind = goalresult.Kind
	cfg.DomainValidator = goalresult.Validator{}
	cfg.GoalAuthorizeObservations = func(context.Context, agent.Binding, []agent.Observation) error {
		t.Fatal("unexpected evidence disclosure")
		return nil
	}
	cfg.GoalModelOutput = func(agent.Observation) (json.RawMessage, error) {
		t.Fatal("unexpected source projection")
		return nil, nil
	}
	runtime, e := New(cfg)
	require.NoError(t, e)
	req.Binding, e = agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "member", "")
	require.NoError(t, e)
	req.Key = req.Binding.ContextID
	req.GoalSummary = "Thanks!"
	out, e := runtime.Start(context.Background(), req)
	require.NoError(t, e)
	a, ok := goalresult.FromRecord(out)
	require.True(t, ok)
	require.Empty(t, a.Sources)
	require.Equal(t, "You're welcome.", a.Text)
	require.Equal(t, 1, m.calls)
	require.Zero(t, cfg.Gateway.(*fakeTools).calls)
}

type goalGatewayFixture struct {
	*fakeTools
	source   string
	observed int
}

func (g *goalGatewayFixture) InvokeObserved(ctx context.Context, ref commercetool.ToolRef, meta commercetool.CallMetadata, b agent.Binding, obs agent.Observation, pick agent.ObservationInput) (commercetool.Result, error) {
	if b.ContextKind != agent.MessageGoalContextKind || pick.CallID != obs.CallID || obs.CallID != agent.StepCallID(meta.AgentRunID, obs.Step) || !strings.Contains(string(obs.Output), "server-pin") {
		return commercetool.Result{}, errors.New("wrong source")
	}
	g.observed++
	return g.Invoke(ctx, ref, meta, b)
}

type dependentModel struct {
	*fakeModel
	fakeSvc bool
}

func (m *dependentModel) Decide(_ context.Context, in agent.ModelInput) (agent.ModelResult, error) {
	m.calls++
	var ref commercetool.ToolRef
	for _, offered := range in.GoalTools {
		if offered.Ref == canonicalinspect.Definition().Ref && offered.Description != "" {
			ref = offered.Ref
			break
		}
	}
	if ref == (commercetool.ToolRef{}) {
		return agent.ModelResult{}, errors.New("expected authorized tool in the actual decision menu")
	}
	next := agent.Action{Kind: "tool", Tool: ref}
	var prev []agent.Observation
	for _, o := range in.History {
		if o.Tool == ref {
			prev = append(prev, o)
			if strings.Contains(string(o.Output), "server-pin") {
				return agent.ModelResult{}, errors.New("private proof reached decision")
			}
		}
	}
	if len(prev) != 0 {
		var page struct {
			Items []string `json:"items"`
		}
		if err := json.Unmarshal(prev[0].Output, &page); err != nil {
			return agent.ModelResult{}, err
		}
		if len(prev) == 1 && len(page.Items) > 0 {
			next.ObservationInput = &agent.ObservationInput{CallID: prev[0].CallID, Refs: []string{"s1"}}
			if m.fakeSvc {
				next.ObservationInput.CallID = "other:step:2"
			}
		} else {
			src := agent.ObservationInput{CallID: prev[len(prev)-1].CallID}
			if len(page.Items) > 0 {
				src.Refs = []string{"s1"}
			}
			raw, _ := json.Marshal(goalresult.Result{Text: "Read only the saved scope.", Sources: []agent.ObservationInput{src}})
			next = agent.Action{Kind: "propose", DomainProposal: &agent.DomainProposal{Kind: goalresult.Kind, Payload: raw}}
		}
	}
	return agent.ModelResult{Action: next, InvocationID: in.InvocationID, Usage: agent.ObservedUsage{Tokens: 1, CostMicros: 1, Currency: "USD", Known: true}}, nil
}
func (m *dependentModel) Quote(c context.Context, in agent.ModelInput) (agent.Quote, error) {
	for _, o := range in.History {
		if strings.Contains(string(o.Output), "server-pin") {
			return agent.Quote{}, errors.New("private proof reached quote")
		}
	}
	return m.fakeModel.Quote(c, in)
}
func TestOrdinaryMessageGoalFollowsActualObservationNotAnInputScenario(t *testing.T) {
	for _, tc := range []struct {
		name, items           string
		wrongID, revoked      bool
		toolCalls, modelCalls int
		stop                  agent.StopReason
	}{
		{"available", `["s1"]`, false, false, 2, 3, ""},
		{"empty", `[]`, false, false, 1, 2, ""},
		{"cross-run", `["s1"]`, true, false, 1, 2, agent.StopTool},
		{"rights-removed-before-next-decision", `["s1"]`, false, true, 1, 1, agent.StopUnauthorized},
		{"local-evidence-authorized-only", `["s1"]`, false, false, 1, 1, agent.StopMessageGoalLocalOnly},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base, request, fake, _, _ := listingDomainFixture(t)
			gw := &goalGatewayFixture{fakeTools: &fakeTools{output: json.RawMessage(`{"proof":"server-pin","items":` + tc.items + `}`)}}
			model := &dependentModel{fake, tc.wrongID}
			cfg := base.config
			cfg.Model = model
			cfg.Gateway = gw
			cfg.DomainProposalKind = goalresult.Kind
			cfg.DomainValidator = goalresult.Validator{LocalRefs: func(o agent.Observation) ([]string, error) {
				var x struct{ Items []string }
				err := json.Unmarshal(o.Output, &x)
				return x.Items, err
			}}
			cfg.GoalModelOutput = func(o agent.Observation) (json.RawMessage, error) {
				var x struct{ Items []string }
				if e := json.Unmarshal(o.Output, &x); e != nil {
					return nil, e
				}
				return json.Marshal(x)
			}
			cfg.GoalAuthorizeObservations = func(_ context.Context, _ agent.Binding, h []agent.Observation) error {
				if tc.stop == agent.StopMessageGoalLocalOnly {
					return agent.ErrMessageGoalLocalOnly
				}
				if tc.revoked {
					return agent.ErrUnavailable
				}
				return nil
			}
			runtime, e := New(cfg)
			require.NoError(t, e)
			b, e := agent.NewMessageGoalBinding("11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "m", "")
			require.NoError(t, e)
			request.Binding = b
			request.Key = b.ContextID
			request.GoalSummary = "Review the evidence already in this project."
			request.RuntimeVersion = agent.RuntimeADKV2
			res, e := runtime.Start(context.Background(), request)
			require.NoError(t, e)
			require.Equal(t, tc.stop, res.State.StopReason)
			require.Equal(t, tc.modelCalls, model.calls)
			require.Equal(t, tc.toolCalls, gw.calls)
			if tc.toolCalls == 2 {
				require.Equal(t, 1, gw.observed)
				require.Equal(t, res.State.History[1].CallID, res.State.History[3].ObservationInput.CallID)
			}
			if tc.stop == "" {
				_, ok := goalresult.FromRecord(res)
				require.True(t, ok)
				_, e = runtime.Start(context.Background(), request)
				require.NoError(t, e)
				require.Equal(t, tc.modelCalls, model.calls)
				require.Equal(t, tc.toolCalls, gw.calls)
			}
		})
	}
}
