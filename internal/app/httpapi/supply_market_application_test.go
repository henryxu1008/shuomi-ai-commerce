package httpapi

import (
	podhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	markethttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket/httpapi"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCurrentMarketPODRouteAdmission(t *testing.T) {
	var base []httproute.Descriptor
	for _, r := range currentWorkbenchApplicationRoutes {
		base = append(base, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	feature := append(markethttp.Routes(nil, nil, nil), podhttp.Routes(nil, nil)...)
	routes := append(base, feature...)
	check := func(rs []httproute.Descriptor, f currentApplicationOptionalRoutes) error {
		return validateCurrentApplicationRoutesInternal(rs, false, false, false, false, false, false, false, f)
	}
	flags := currentApplicationOptionalRoutes{SupplyMarket: true, POD: true}
	require.NoError(t, check(routes, flags))
	require.Error(t, check(routes, currentApplicationOptionalRoutes{}))
	for i := range feature {
		mutated := append([]httproute.Descriptor{}, routes...)
		mutated[len(base)+i].AuthPolicy = httproute.AuthPolicyPublic
		require.Error(t, check(mutated, flags))
		mutated[len(base)+i] = feature[i]
		mutated[len(base)+i].Permission = "workbench.collection.read"
		require.Error(t, check(mutated, flags))
	}
	require.Error(t, check(routes[:len(routes)-1], flags))
}

func TestCurrentSupplierCatalogRouteAdmissionIndependentOfSDS(t *testing.T) {
	var base []httproute.Descriptor
	for _, r := range currentWorkbenchApplicationRoutes {
		base = append(base, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	base = append(base, collectionhttp.Routes(nil, nil)...)
	base = append(base, markethttp.Routes(nil, nil, nil)...)
	catalog := podhttp.SupplierCatalogRoutes(nil, nil)
	paths := append(append([]httproute.Descriptor{}, base...), catalog...)
	check := func(rs []httproute.Descriptor, f currentApplicationOptionalRoutes) error {
		return validateCurrentApplicationRoutesInternal(rs, false, false, false, false, false, false, false, f)
	}
	flags := currentApplicationOptionalRoutes{SupplyMarket: true, Collections: true, PODCatalog: true}
	require.NoError(t, check(paths, flags))
	require.Error(t, check(append(append([]httproute.Descriptor{}, paths...), podhttp.Routes(nil, nil)...), flags), "catalog alone cannot expose SDS writes")
	flags.POD = true
	require.NoError(t, check(append(append([]httproute.Descriptor{}, paths...), podhttp.Routes(nil, nil)...), flags))
	flags.POD = false
	flags.PODCatalog = false
	require.Error(t, check(paths, flags))
	for i := range catalog {
		mutated := append([]httproute.Descriptor{}, paths...)
		mutated[len(base)+i].Permission = "workbench.collection.read"
		flags.PODCatalog = true
		require.Error(t, check(mutated, flags))
	}
}
