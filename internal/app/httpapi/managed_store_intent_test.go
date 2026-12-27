package httpapi

import (
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	ai "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	cred "github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability/channelcredential"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	governed "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/einomodel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aicapability/routeconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/aiworkbench/einorouter"
	"github.com/stretchr/testify/require"
)

func TestManagedStoreIntentWiring(t *testing.T) {
	const org = "org"
	p := managedAcquisitionProfile()
	p.PromptVersion, p.OutputSchemaVersion = "ai-workbench-chat-plan-v4", "ai-workbench-plan-decision-v1"
	m := (cred.Metadata{OrganizationID: org, ConnectionID: p.ConnectionID, Provider: "openai", Channel: cred.OfficialOpenAIChannel,
		Account: "default", Region: "global", BaseURL: cred.OfficialOpenAIBaseURL, Revision: 1, Enabled: true, KeyPresent: true}).WithIdentity()
	p.CredentialVersion = m.Reference
	chat := governed.RouteKey{OrganizationID: org, Operation: ai.OperationAIWorkbenchChatPlan, ChatPlainReply: true}
	live := &selectionCurrentTextPolicies{policies: map[governed.RouteKey]governed.RoutePolicy{
		chat: {Profile: p, AdmittedEndpointIdentityDigest: m.EndpointDigest, AdmittedCredentialVersion: m.Reference},
	}}
	a := &productAgentApplication{config: ProductAgentDependencies{Enabled: true, ContentOnly: true, ContentImageConfigurationOnly: true, OwnedTitleOptimization: true,
		CurrentTextPolicies: live, AllowedOrganizationIDs: []string{org}, ChannelCredentials: selectionChannelSecrets{secret: cred.Secret{Metadata: m, APIKey: "fixture"}},
		Limits: agent.Limits{Steps: 8, Runtime: time.Minute, Tokens: 40960, ModelCalls: 3, CostMicros: 61440, Currency: "USD"}}}
	routes, err := newProductTextRouteResolver(a.config, nil)
	require.NoError(t, err)
	routes = routes.WithPlainReplyMetadata(managedProbeHTTPMetadata{meta: m})
	cfg := AIWorkbenchDependencies{ContentTasks: true, PlainReplyOrganizationID: org, AllowedOrganizationIDs: []string{org}}
	build := func(c AIWorkbenchDependencies) *workbenchStoreRouter {
		app := &aiWorkbenchApplication{agent: a, plainReplyOrganizationID: c.PlainReplyOrganizationID, allowedOrganizationIDs: c.AllowedOrganizationIDs,
			plan: &workbenchPlanner{routes: routes, text: &governed.Executor{Resolve: routes.Resolve}}}
		router := &workbenchStoreRouter{app: app, routes: routes, executor: app.plan.text, allowed: map[string]bool{}}
		require.NoError(t, router.configureStoreRoute(c))
		app.storeRoute = &aiworkbench.StoreRouteService{Gateway: router}
		return router
	}
	router := build(cfg)
	mod := aiWorkbenchModule{application: router.app}
	require.Equal(t, "AVAILABLE", mod.StoreRouteReadiness(t.Context(), org))
	require.Equal(t, "UNAVAILABLE", mod.StoreRouteReadiness(t.Context(), "other"))
	require.False(t, router.choiceSelected(org))
	question := ai.TextInputIdentity{OrganizationID: org, Operation: ai.OperationAIWorkbenchStoreRoute}
	route, err := router.executor.Resolve(t.Context(), question)
	require.NoError(t, err)
	require.True(t, route.Profile.StoreIntentContract())
	require.Equal(t, p.ConnectionID, route.Profile.ConnectionID)
	require.Equal(t, p.ModelID, route.Profile.ModelID)
	snapshot, err := router.storeBudget(t.Context(), aiworkbench.Scope{OrganizationID: org, ActorID: "actor"}, "member", route)
	require.NoError(t, err)
	require.Equal(t, 1, snapshot.TaskBudget.ModelCalls)
	require.Zero(t, snapshot.Budget.PointsRemaining)
	prepared, err := einorouter.Prepare(aiworkbench.Scope{OrganizationID: org, ActorID: "actor"}, "member", "request", "how many stores?", snapshot)
	require.NoError(t, err)
	require.True(t, snapshot.TaskBudget.Covers(prepared.Quote))
	wire, err := snapshot.Encode()
	require.NoError(t, err)
	frozen, err := ai.DecodeTextProfileSnapshot(wire)
	require.NoError(t, err)
	require.Equal(t, route.Profile, frozen.Profile)
	require.True(t, router.ReadOnlyStoreRouteReplay(aiworkbench.StoreRouteCommand{Scope: aiworkbench.Scope{OrganizationID: org}, ModelProfile: wire}))
	plain, err := router.executor.Resolve(t.Context(), plainReplyRoute(org))
	require.NoError(t, err)
	require.Equal(t, ai.PlainReplyOutput, plain.Profile.OutputSchemaVersion)
	require.Equal(t, plain.Profile.ConnectionID, frozen.Profile.ConnectionID)
	for _, key := range live.keys {
		require.Equal(t, chat, key)
	}
	t.Run("unrelated dedicated route keeps its own sender and replay policy", func(t *testing.T) {
		a.config.AllowedOrganizationIDs = []string{"other", org}
		defer func() { a.config.AllowedOrganizationIDs = []string{org} }()
		multi := cfg
		multi.AllowedOrganizationIDs = []string{org, "other"}
		multi.StoreRouteTextPolicies = map[string]governed.RoutePolicy{"other": {}}
		mixed := build(multi)
		require.True(t, mixed.allowed[org])
		require.True(t, mixed.ReadOnlyStoreRouteReplay(aiworkbench.StoreRouteCommand{Scope: aiworkbench.Scope{OrganizationID: org}}))
		require.False(t, mixed.ReadOnlyStoreRouteReplay(aiworkbench.StoreRouteCommand{Scope: aiworkbench.Scope{OrganizationID: "other"}}))
		own, err := mixed.executor.Resolve(t.Context(), question)
		require.NoError(t, err)
		require.Equal(t, p.ConnectionID, own.Profile.ConnectionID)
		other := question
		other.OrganizationID = "other"
		_, err = mixed.executor.Resolve(t.Context(), other)
		require.Error(t, err)
		require.Equal(t, governed.RouteKey{OrganizationID: "other", Operation: ai.OperationAIWorkbenchStoreRoute}, live.keys[len(live.keys)-1])
		multi.StoreRouteTextPolicies[org] = governed.RoutePolicy{}
		require.False(t, build(multi).allowed[org])
		multi.StoreRouteTextPolicies = nil
		multi.StoreRouteChoice = &routeconfiguration.StoreRouteChoiceBinding{
			Organizations: []string{"other"}, ConnectionID: "uc-aaaaaaaa-aaaa-8aaa-aaaa-aaaaaaaaaaaa",
			CredentialVersion: "test-v1", Model: "fixture", PriceID: "choice", Qualification: "fixture-choice", ValidUntil: time.Now().Add(time.Hour),
			MaximumTokens: 4096, MaximumBytes: 16384, ResponseBytes: 8192, DeadlineSeconds: 10,
			Policy: ai.SharedPlatformSendPolicy{Account: "fixture-payer", Window: time.Hour, ActualLimitMicropoints: 1_000_000, MaxInFlight: 1},
		}
		mixed = build(multi)
		require.True(t, mixed.allowed[org])
		for _, invalid := range [][]string{{"outside"}, {"other", "other"}, {""}} {
			bad := multi
			choice := *multi.StoreRouteChoice
			choice.Organizations = invalid
			bad.StoreRouteChoice = &choice
			probe := &workbenchStoreRouter{app: mixed.app, routes: routes, executor: &governed.Executor{}, allowed: map[string]bool{}}
			require.Error(t, probe.configureStoreRoute(bad), "%v", invalid)
		}
		require.True(t, mixed.choiceSelected("other"))
		require.False(t, mixed.choiceSelected(org))
		multi.StoreRouteChoice.Organizations = []string{org, "other"}
		mixed = build(multi)
		require.False(t, mixed.allowed[org])
		require.False(t, mixed.choiceSelected(org))
		require.True(t, mixed.choiceSelected("other"))
		require.True(t, mixed.ReadOnlyStoreRouteReplay(aiworkbench.StoreRouteCommand{Scope: aiworkbench.Scope{OrganizationID: org}}))
	})
	live.err = governed.ErrNotDispatched
	_, err = router.executor.Resolve(t.Context(), question)
	require.Error(t, err)
	for _, change := range []func(*AIWorkbenchDependencies){
		func(c *AIWorkbenchDependencies) { c.PlainReplyOrganizationID = "other" },
		func(c *AIWorkbenchDependencies) { c.ContentTasks = false },
		func(c *AIWorkbenchDependencies) { c.AllowedOrganizationIDs = []string{org, "other"} },
		func(c *AIWorkbenchDependencies) { c.StoreRouteTextPolicies = map[string]governed.RoutePolicy{org: {}} },
	} {
		bad := cfg
		change(&bad)
		require.False(t, build(bad).allowed[org])
	}
}
