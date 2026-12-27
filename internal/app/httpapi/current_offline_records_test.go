package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	reporthttp "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter/httpapi"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"testing"
)

func TestOfflineRecordNativeAdmissionAndPrivateOwners(t *testing.T) {
	source, products, assets, stores, reports := &gorm.DB{}, &gorm.DB{}, &gorm.DB{}, &gorm.DB{}, &gorm.DB{}
	var o currentApplicationOptions
	WithReportCenter(reports)(&o)
	WithSheinOfflineRecords(assets)(&o)
	require.Error(t, validateReportCenterPool(o, source))
	o.productAcquisitionDB = products
	o.productCollections = 1
	o.storeCenterDB = stores
	o.storeCenters = 1
	require.NoError(t, validateReportCenterPool(o, source))
	saved := o
	o.offlineRecordAssets = products
	require.Error(t, validateReportCenterPool(o, source))
	o = saved
	o.localTrials = 1
	require.Error(t, validateReportCenterPool(o, source))
	o = saved
	WithSheinOfflineRecords(assets)(&o)
	require.Error(t, validateReportCenterPool(o, source))
	var routes []httproute.Descriptor
	for _, r := range currentWorkbenchApplicationRoutes {
		routes = append(routes, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	routes = append(routes, reporthttp.Routes(nil)...)
	normal := offlineRecordRoutes(nil)
	routes = append(routes, normal...)
	validate := func(value []httproute.Descriptor, on bool) error {
		return validateCurrentApplicationRoutesInternal(value, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{ReportCenter: true, OfflineRecords: on})
	}
	require.NoError(t, validate(routes, true))
	require.Error(t, validate(routes, false))
	for _, r := range normal {
		for _, mutate := range []func(*httproute.Descriptor){func(d *httproute.Descriptor) { d.AuthPolicy = httproute.AuthPolicyPublic }, func(d *httproute.Descriptor) { d.Permission = "workbench.report.read" }, func(d *httproute.Descriptor) {
			d.OrganizationAccessPolicy = httproute.OrganizationAccessPolicyCachedRead
		}, func(d *httproute.Descriptor) { d.RequestTimeout++ }} {
			changed := r
			mutate(&changed)
			require.Error(t, validateOfflineRecordDescriptor(changed))
		}
	}
}

func TestOfflineWireVersionIsExactAndCanonical(t *testing.T) {
	dto := offlineInputDTO{ProductKey: "p", SnapshotVersion: "9223372036854775807", StoreID: "11111111-1111-4111-8111-111111111111", Country: "US", Language: "en", Action: "save_draft"}
	input, err := dto.domain()
	require.NoError(t, err)
	require.Equal(t, dto, offlineInput(input))
	for _, value := range []string{"0", "01", "-1", "9223372036854775808", "not-a-version"} {
		dto.SnapshotVersion = value
		_, err := dto.domain()
		require.Error(t, err)
	}
}

func TestOfflineRecordCapabilityIsExplicitForEveryProductConsumer(t *testing.T) {
	var o currentApplicationOptions
	WithSheinOfflineRecords(&gorm.DB{})(&o)
	require.Error(t, o.acquisitionCapabilities().Validate())
	WithProductCollections()(&o)
	got := o.acquisitionCapabilities()
	require.NoError(t, got.Validate())
	require.Equal(t, acquisitionstore.RuntimeCapabilities{Collections: true, OfflineRecords: true}, got)
}

func TestWalmartReuseDraftCapabilityIsExplicitAndRequiresFullSupply(t *testing.T) {
	o := currentApplicationOptions{productCollections: 1, listings: 1, offlineRecords: 1, adoptedSheinDrafts: true}
	before := o.acquisitionCapabilities()
	require.NoError(t, before.Validate())
	require.False(t, before.WalmartReuseDrafts)
	WithWalmartReuseDrafts()(&o)
	enabled := o.acquisitionCapabilities()
	require.NoError(t, enabled.Validate())
	before.WalmartReuseDrafts = true
	require.Equal(t, before, enabled)
	require.Error(t, (acquisitionstore.RuntimeCapabilities{Collections: true, WalmartReuseDrafts: true}).Validate())
	require.Error(t, (acquisitionstore.RuntimeCapabilities{SupplyChain: true, WalmartReuseDrafts: true}).Validate())
}

func TestSupplyMarketPreservesIndependentProductCapabilities(t *testing.T) {
	o := currentApplicationOptions{productCollections: 1, listings: 1, supplyMarkets: 1, pods: 1,
		acquisitionPlans: 1, offlineRecords: 1, adoptedSheinDrafts: true}
	got := o.acquisitionCapabilities()
	require.NoError(t, got.Validate())
	require.Equal(t, acquisitionstore.RuntimeCapabilities{
		Collections: true, SupplyChain: true, SupplyMarket: true, POD: true,
		AcquisitionPlans: true, OfflineRecords: true, AdoptedSheinDrafts: true,
	}, got)
	require.Len(t, collectionPublicationOptions(got), 1)
	require.Error(t, (acquisitionstore.RuntimeCapabilities{Collections: true, PODCatalog: true}).Validate())
}

func TestDraftModesNeedTheSupplyPoolWithoutEnablingFullListingRoutes(t *testing.T) {
	for _, o := range []currentApplicationOptions{
		{productCollections: 1, privateDraftTrials: 1},
		{productCollections: 1, controlledLocalDrafts: 1},
	} {
		require.Equal(t, acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true}, o.acquisitionCapabilities())
		full, _ := o.listingRouteFeatures()
		require.False(t, full)
	}
}

func TestAdoptedSheinDraftCapabilityRequiresCollectionAndPreservesOfflineRecords(t *testing.T) {
	var o currentApplicationOptions
	WithAdoptedSheinDrafts()(&o)
	require.Error(t, o.acquisitionCapabilities().Validate())
	WithProductCollections()(&o)
	WithSheinOfflineRecords(&gorm.DB{})(&o)
	got := o.acquisitionCapabilities()
	require.NoError(t, got.Validate())
	require.Equal(t, acquisitionstore.RuntimeCapabilities{Collections: true, AdoptedSheinDrafts: true, OfflineRecords: true}, got)
}
