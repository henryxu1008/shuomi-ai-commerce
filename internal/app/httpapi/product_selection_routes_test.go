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
	require.Len(t, routes, 6)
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
