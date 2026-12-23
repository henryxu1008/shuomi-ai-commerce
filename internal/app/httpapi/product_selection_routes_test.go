package httpapi

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aicapability"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"time"
)

func TestOwnProductImageRoutesAreAdmittedWithCollectionsAndKeepTheirOwnPermissions(t *testing.T) {
	var all []httproute.Descriptor
	for _, r := range currentWorkbenchApplicationRoutes {
		all = append(all, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	all = append(all, collectionhttp.Routes(nil, nil)...)
	all = append(all, (fullImageModule{ownProduct: true}).routes()...)
	validate := func(routes []httproute.Descriptor) error {
		return validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false,
			currentApplicationOptionalRoutes{Collections: true, FullImageSet: true})
	}
	require.NoError(t, validate(all))
	for i, route := range all {
		if strings.HasPrefix(route.Path, ownProductImageSetBase+"/") {
			mutated := append([]httproute.Descriptor(nil), all...)
			mutated[i].OrganizationAccessPolicy = httproute.OrganizationAccessPolicyCachedRead
			require.Error(t, validate(mutated), route.Path)
		}
	}
}

func TestSelectionRoutesAlwaysPreserveLiveBoundaryWithoutStoreModule(t *testing.T) {
	routes := productSelectionRoutes(nil, nil)
	require.Len(t, routes, 7)
	var base []httproute.Descriptor
	for _, r := range currentWorkbenchApplicationRoutes {
		base = append(base, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	base = append(base, collectionhttp.Routes(nil, nil)...)
	all := append(append([]httproute.Descriptor(nil), base...), routes...)
	require.NoError(t, validateCurrentApplicationRoutesInternal(all, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{Collections: true, ProductSelection: true}))
	for n, route := range routes {
		require.NoError(t, validateProductSelectionDescriptor(route))
		weakened := route
		weakened.OrganizationAccessPolicy = httproute.OrganizationAccessPolicyNone
		mutated := append([]httproute.Descriptor(nil), all...)
		mutated[len(base)+n] = weakened
		require.Error(t, validateCurrentApplicationRoutesInternal(mutated, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{Collections: true, ProductSelection: true}))
		require.Error(t, validateCurrentApplicationRoutesInternal(all, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{}))
	}
}

func TestDecisionUsageDistinguishesNoSendZeroAndUnknown(t *testing.T) {
	frozen := agentconfig.Snapshot{ExecutionModelProfile: aicapability.ModelProfile{BillingMode: aicapability.ModelUsageOnly}}
	s := agent.State{Phase: agent.Stopped, History: []agent.Observation{{InvocationID: "first", NotDispatched: true}}}
	u := decisionUsage(context.Background(), nil, s, frozen)
	require.Equal(t, "not_sent", u.UsageStatus)
	require.Nil(t, u.Tokens)
	s.History[0].NotDispatched = false
	u = decisionUsage(context.Background(), nil, s, frozen)
	require.Equal(t, "pending", u.UsageStatus)
	require.Nil(t, u.Tokens)
	s.History[0].ObservedUsage = &agent.ObservedUsage{Known: true, UsageOnly: true}
	u = decisionUsage(context.Background(), nil, s, frozen)
	require.Equal(t, "observed", u.UsageStatus)
	require.Zero(t, *u.Tokens)
	require.Nil(t, u.CostMicros)
	require.Empty(t, u.Currency)
}

func TestDecisionResumeUsesFrozenRun(t *testing.T) {
	r := agent.Record{State: agent.State{Phase: agent.Interrupted, Deadline: time.Now().Add(time.Minute),
		Request: agent.Request{RuntimeVersion: agent.RuntimeADKV1, Limits: agent.Limits{ModelCalls: 2, Steps: 6, Tokens: 200, CostMicros: 100}},
		Usage:   agent.Usage{ModelCalls: 1, Steps: 1, Tokens: 90}}, Checkpoint: []byte("saved")}
	var frozen agentconfig.Snapshot
	require.True(t, canResumeDecision(r, frozen))
	spent := r
	spent.State.Usage.CostMicros = 100
	require.False(t, canResumeDecision(spent, frozen))
	frozen.ExecutionModelProfile.BillingMode = aicapability.ModelUsageOnly
	require.True(t, canResumeDecision(spent, frozen))
	frozen.ExecutionModelProfile.BillingMode = aicapability.ModelPlatformPoints
	require.False(t, canResumeDecision(spent, frozen))
	for _, change := range []func(*agent.Record){
		func(x *agent.Record) { x.State.Usage.ModelCalls = 2 },
		func(x *agent.Record) { x.State.Usage.Steps = 6 },
		func(x *agent.Record) { x.State.Usage.Tokens = 200 },
		func(x *agent.Record) { x.State.Deadline = time.Now().Add(-time.Minute) },
		func(x *agent.Record) { x.State.PendingInvocationID = "unknown" },
		func(x *agent.Record) { x.State.Phase = agent.Stopped },
		func(x *agent.Record) { x.Checkpoint = nil },
		func(x *agent.Record) { x.State.Request.RuntimeVersion = "" },
	} {
		x := r
		change(&x)
		require.False(t, canResumeDecision(x, frozen))
	}
	frozen.ExecutionModelProfile.AdapterPolicyVersion = aicapability.OwnedDecisionPolicy
	require.False(t, canResumeDecision(r, frozen), "one call cannot both request the inspection and generate a proposal")
	r.State.Request.Binding.ContextKind = agent.SelectionContextKind
	r.State.History = []agent.Observation{{Tool: agentconfig.ResearchInspectToolRef()}}
	require.False(t, canResumeDecision(r, frozen), "an unrelated tool cannot unlock a proposal")
}
