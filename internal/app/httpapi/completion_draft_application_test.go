package httpapi

import (
	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
	"testing"
)

func TestCompletionDraftProductCapabilityIsExplicitAndIndependentOfStoreAndCollector(t *testing.T) {
	var o currentApplicationOptions
	WithListingCompletionDrafts()(&o)
	require.ErrorIs(t, o.acquisitionCapabilities().Validate(), sourcing.ErrAcquisitionUnavailable)
	WithProductCollections()(&o)
	c := o.acquisitionCapabilities()
	require.NoError(t, c.Validate())
	require.Equal(t, acquisitionstore.RuntimeCapabilities{Collections: true, CompletionDrafts: true}, c)
	c.OfflineRecords, c.ShopifyChannelTrial = true, true
	require.ErrorIs(t, c.Validate(), sourcing.ErrAcquisitionUnavailable)
}

func TestCompletionDraftRoutesAdmitOnlyNativeReadsAndSaveWithOriginalPreparationRoutes(t *testing.T) {
	for _, combination := range []struct{ plans, full bool }{{false, false}, {true, false}, {false, true}, {true, true}} {
		var routes []httproute.Descriptor
		for _, r := range currentWorkbenchApplicationRoutes {
			routes = append(routes, httproute.Descriptor{Method: r.Method, Path: r.Path})
		}
		routes = append(routes, collectionhttp.Routes(nil, nil)...)
		if combination.full {
			routes = append(routes, listinghttp.ListingRoutes(nil, nil)...)
		} else {
			routes = append(routes, listinghttp.PreparationRoutes(nil, nil)...)
		}
		if combination.plans {
			routes = append(routes, acquisitionPlanRoutes(nil, nil)...)
		}
		drafts := listinghttp.CompletionDraftRoutes(nil, nil)
		routes = append(routes, drafts...)
		features := currentApplicationOptionalRoutes{Collections: true, CompletionDrafts: true, AcquisitionPlans: combination.plans, SupplyChain: combination.full}
		require.NoError(t, validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, features))
		features.CompletionDrafts = false
		require.Error(t, validateCurrentApplicationRoutesInternal(routes, false, false, false, false, false, false, false, features))
		for _, r := range drafts {
			r.Permission = "workbench.collection.read"
			require.Error(t, listinghttp.ValidateCompletionDraftDescriptor(r))
		}
	}
}
