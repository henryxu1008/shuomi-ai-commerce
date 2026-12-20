package einomodel

import (
	"context"
	"net/http"
	"testing"

	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/stretchr/testify/require"
)

func TestManagedStoreIntentBudget(t *testing.T) {
	_, live, _ := paidOpenAIFixture(t)
	p := live.policy.Profile
	p.PromptVersion, p.OutputSchemaVersion = "ai-workbench-store-route-v1", "ai-workbench-store-route-decision-v1"
	input := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: ai.OperationAIWorkbenchStoreRoute, System: "Classify", Prompt: "question", Profile: p}
	_, err := ai.QuoteText(input)
	require.Error(t, err, "store classification needs a task bound")
	input.TaskBudget = ai.TextTaskBudget{Tokens: 20000, ModelCalls: 1, CostMicros: 61440, Currency: "USD"}
	input.Budget = ai.MiniTextBudget(p, 20000, 61440, 1, 10000000)
	quote, err := ai.QuoteText(input)
	require.NoError(t, err)
	require.True(t, input.TaskBudget.Covers(quote))
	input.Profile.OutputSchemaVersion = "ai-workbench-plan-decision-v1"
	_, err = ai.QuoteText(input)
	require.Error(t, err)
}

type storeIntentReader struct {
	expect RouteKey
	policy RoutePolicy
	reads  int
}

func (r *storeIntentReader) ReadPolicy(_ context.Context, key RouteKey) (RoutePolicy, error) {
	r.reads++
	if key != r.expect {
		return RoutePolicy{}, ErrNotDispatched
	}
	return r.policy, nil
}

func TestManagedStoreIntentFollowsSelectedChatOnly(t *testing.T) {
	resolver, live, creds := ownedTextFixture(t, "openai")
	current := &storeIntentReader{expect: RouteKey{OrganizationID: "tenant", Operation: ai.OperationAIWorkbenchChatPlan, ChatPlainReply: true}, policy: live.policy}
	resolver.current = current
	in := ai.TextInputIdentity{OrganizationID: "tenant", Operation: ai.OperationAIWorkbenchStoreRoute}
	_, err := resolver.Resolve(t.Context(), in)
	require.Error(t, err)
	resolver = resolver.WithChatStoreIntent("tenant")
	require.Equal(t, RouteAvailable, resolver.Readiness(t.Context(), in))
	quoteRoute, err := resolver.StoreIntentAdmission(t.Context(), "tenant")
	require.NoError(t, err)
	require.Empty(t, quoteRoute.APIKey)
	require.Zero(t, creds.owned)
	route, err := resolver.Resolve(t.Context(), in)
	require.NoError(t, err)
	require.Equal(t, quoteRoute.Profile, route.Profile)
	require.Equal(t, live.policy.Profile.ModelID, route.Profile.ModelID)
	require.Equal(t, live.policy.Profile.ConnectionID, route.Profile.ConnectionID)
	require.Equal(t, "ai-workbench-store-route-v1", route.Profile.PromptVersion)
	require.Equal(t, "ai-workbench-store-route-decision-v1", route.Profile.OutputSchemaVersion)
	require.Equal(t, 1, creds.owned)
	for _, mutate := range []func(*RoutePolicy){
		func(p *RoutePolicy) {
			p.Profile.PromptVersion = ai.RegisteredPlainChatPrompt
			p.Profile.OutputSchemaVersion = ai.RegisteredPlainChatOutput
		},
		func(p *RoutePolicy) { p.PlatformTextOrganization = "other" },
		func(p *RoutePolicy) { p.Profile.OwnedTextEvidence = "" },
		func(p *RoutePolicy) { p.Profile.OutputSchemaVersion = "product-title-action-v1" },
	} {
		current.policy = live.policy
		mutate(&current.policy)
		reads := current.reads
		_, err = resolver.Resolve(t.Context(), in)
		require.Error(t, err)
		require.Equal(t, reads+1, current.reads, "no fallback when selected Chat model is not qualified")
	}
	current.policy = live.policy
	in.OrganizationID = "other"
	_, err = resolver.Resolve(t.Context(), in)
	require.Error(t, err)
	require.Equal(t, 1, creds.owned)
}

func TestManagedStoreIntentHandoff(t *testing.T) {
	for _, variant := range []string{"grant", "selection", "budget"} {
		t.Run(variant, func(t *testing.T) {
			resolver, live, _ := paidOpenAIFixture(t)
			resolver = resolver.WithChatStoreIntent("tenant")
			input := ai.TextInputIdentity{OrganizationID: "tenant", ActorID: "actor", MemberID: "member", InvocationID: "invoke", Operation: ai.OperationAIWorkbenchStoreRoute, System: "Classify", Prompt: "question"}
			route, err := resolver.Resolve(t.Context(), input)
			require.NoError(t, err)
			input.Profile = route.Profile
			input.TaskBudget = ai.TextTaskBudget{Tokens: 20000, ModelCalls: 1, CostMicros: 61440, Currency: "USD"}
			input.Budget = ai.MiniTextBudget(input.Profile, 20000, 61440, 1, 10000000)
			quote, err := ai.QuoteText(input)
			require.NoError(t, err)
			ledger := &recordingLedger{}
			executor := Executor{Ledger: ledger, Admission: NewBoundedAdmission(), Resolve: resolver.Resolve,
				Authorize: func(context.Context, ai.TextInputIdentity) error { return nil },
				BaseTransport: openAIProbeTransport(func(*http.Request) (*http.Response, error) {
					t.Fatal("changed Chat selection or limits reached the wire")
					return nil, nil
				})}
			_, err = executor.GenerateWithGate(t.Context(), input, quote, func(string) error { return nil }, func(context.Context) (func(), error) {
				require.True(t, ledger.reserved)
				switch variant {
				case "grant":
					live.missing = true
				case "selection":
					live.policy.Profile.RoutingPolicyVersion = "replaced"
				case "budget":
					live.policy.TextPurposeSpendLimits.MaximumMicropoints = quote.EffectiveBudget.MaximumMicropoints - 1
				}
				return nil, nil
			})
			require.ErrorIs(t, err, ErrNoDispatchReleased)
			require.Len(t, ledger.records, 2)
			require.Equal(t, ai.OperationAIWorkbenchStoreRoute, ledger.records[1].Operation)
			require.Equal(t, "rejected_before_dispatch", ledger.records[1].ErrorCode)
		})
	}
}
