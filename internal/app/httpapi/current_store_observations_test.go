package httpapi

import (
	obsapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storeobservations"
	obshttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storeobservations/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCurrentObservationRouteAdmissionRejectsDrift(t *testing.T) {
	var base []httproute.Descriptor
	for _, route := range currentWorkbenchApplicationRoutes {
		base = append(base, httproute.Descriptor{Method: route.Method, Path: route.Path})
	}
	stores := currentStoreTestRoutes(t)
	observations := obshttp.Routes(nil, nil)
	all := append(append(append([]httproute.Descriptor{}, base...), stores...), observations...)
	validate := func(routes []httproute.Descriptor, enabled bool) error {
		return validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{StoreCenter: true, StoreObservations: enabled})
	}
	require.Error(t, validate(all, false))
	require.Error(t, validate(append(base, stores...), true))
	require.NoError(t, validate(all, true))
	for i := range observations {
		for _, mutate := range []func(*httproute.Descriptor){
			func(d *httproute.Descriptor) { d.Permission = "workbench.supply.read" },
			func(d *httproute.Descriptor) { d.AuthPolicy = httproute.AuthPolicyVerifiedIdentity },
			func(d *httproute.Descriptor) {
				d.OrganizationAccessPolicy = httproute.OrganizationAccessPolicyCachedRead
			},
			func(d *httproute.Descriptor) { d.RequestTimeout = 0 },
			func(d *httproute.Descriptor) { d.Handler = nil },
			func(d *httproute.Descriptor) { d.RejectUnreadRequestBody = !d.RejectUnreadRequestBody },
		} {
			changed := append([]httproute.Descriptor{}, all...)
			mutate(&changed[len(base)+len(stores)+i])
			require.Error(t, validate(changed, true))
		}
	}
}

func TestCurrentObservationHistoryAdmissionHasOnlyLocalReads(t *testing.T) {
	var base []httproute.Descriptor
	for _, r := range currentWorkbenchApplicationRoutes {
		base = append(base, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	base = append(base, currentStoreTestRoutes(t)...)
	history := obshttp.Routes(&obsapp.Application{HistoryOnly: true}, nil)
	all := append(append([]httproute.Descriptor{}, base...), history...)
	validate := func(routes []httproute.Descriptor) error {
		return validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{StoreCenter: true, StoreObservations: true, ObservationHistory: true})
	}
	require.Len(t, history, 5)
	require.NoError(t, validate(all))
	require.Error(t, validate(append(append([]httproute.Descriptor{}, base...), obshttp.Routes(nil, nil)...)))
	history[0].OrganizationAccessPolicy = httproute.OrganizationAccessPolicyCachedRead
	require.Error(t, validate(append(append([]httproute.Descriptor{}, base...), history...)))
}
