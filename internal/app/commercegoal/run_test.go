package commercegoal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog/tools/canonicalinspect"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/research/goalread"
	"github.com/stretchr/testify/require"
)

func TestApprovedMenuAndHistoricalRequest(t *testing.T) {
	var refs []commercetool.ToolRef
	for _, name := range []string{"discover", "samples", "inspect", "assessment"} {
		refs = append(refs, commercetool.ToolRef{ID: "product.research.goal_" + name, Version: "v1.0.0"})
	}
	want := commercetool.AgentDefinition{ID: "commerce.chat", Version: "v1.0.0", AllowedTools: refs}
	menu := Definition()
	require.Equal(t, want, menu)
	menu.AllowedTools[0] = commercetool.ToolRef{}
	require.Equal(t, want, Definition(), "callers must not mutate the message run allowlist")
	b, err := agent.NewMessageGoalBinding("a56f45e6-ad55-4d2e-8bbc-757da810b4fa", "a56f45e6-ad55-4d2e-8bbc-757da810b4fb", "member", "")
	require.NoError(t, err)
	l := agent.Limits{Steps: 8, ModelCalls: 4, Tokens: 4000, CostMicros: 180, Currency: "USD", Runtime: time.Minute}
	require.Equal(t, agent.Request{Key: b.ContextID, Binding: b, GoalSummary: "compare the saved samples", Limits: l, RuntimeVersion: agent.RuntimeADKV2, PolicyVersion: "commerce-goal-v1", PromptVersion: "commerce-chat-v1"}, Request(b.ContextID, b, "compare the saved samples", l))
}

type testBoundMenu struct {
	agent.ObservationToolGateway
	defs []commercetool.Definition
}

func (g testBoundMenu) BoundDefinitions() []commercetool.Definition { return g.defs }

type testAuth struct{}

func (testAuth) Authorize(context.Context, agent.Binding) (agent.Scope, error) {
	return agent.Scope{OrganizationID: "org", ActorID: "actor"}, nil
}

type ambiguousClaim struct {
	agent.Store
	calls int
	err   error
}

func (s *ambiguousClaim) Claim(context.Context, agent.Record, uint64) (agent.Record, bool, error) {
	s.calls++
	return agent.Record{}, false, s.err
}

func TestOriginalClaimBoundaryAndMenu(t *testing.T) {
	b, err := agent.NewMessageGoalBinding("a56f45e6-ad55-4d2e-8bbc-757da810b4fa", "a56f45e6-ad55-4d2e-8bbc-757da810b4fb", "member", "")
	require.NoError(t, err)
	req := Request(b.ContextID, b, "compare the saved samples", agent.Limits{Steps: 4, ModelCalls: 2, Tokens: 400, CostMicros: 2, Currency: "USD", Runtime: time.Minute})
	store := &ambiguousClaim{err: errors.New("ambiguous claim")}
	d := Dependencies{BindModel: func(context.Context) (agent.GovernedModel, error) { return struct{ agent.GovernedModel }{}, nil }, Authorizer: testAuth{}, Store: store,
		Gateway: testBoundMenu{defs: goalread.Definitions()}, Revalidate: func(context.Context, agent.Binding, []agent.Observation) error { return nil }}
	_, attempted, err := Start(context.Background(), req, d)
	require.ErrorIs(t, err, store.err)
	require.True(t, attempted)
	require.Equal(t, 1, store.calls)
	changed := goalread.Definitions()
	changed[0].Ref.Version = "v2.0.0"
	d.Gateway = testBoundMenu{defs: changed}
	_, attempted, err = Start(context.Background(), req, d)
	require.ErrorIs(t, err, agent.ErrInvalid)
	require.False(t, attempted)
	require.Equal(t, 1, store.calls)
	// The Catalog tool is legitimate in its existing owner-qualified flow.
	// Adding its real registration here does not authorize it for Chat's
	// message-only scope.
	d.Gateway = testBoundMenu{defs: append(goalread.Definitions(), canonicalinspect.Definition())}
	_, attempted, err = Start(context.Background(), req, d)
	require.ErrorIs(t, err, agent.ErrInvalid)
	require.False(t, attempted)
	require.Equal(t, 1, store.calls)
	d.BindModel = func(context.Context) (agent.GovernedModel, error) { return nil, agent.ErrUnavailable }
	_, attempted, err = Start(context.Background(), req, d)
	require.ErrorIs(t, err, agent.ErrUnavailable)
	require.False(t, attempted)
	require.Equal(t, 1, store.calls)
}
