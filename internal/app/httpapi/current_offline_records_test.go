package httpapi

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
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
	cap, _, err := collectionAcquisitionOptions([]bool{true, false, false, false, false, false, false, true})
	require.NoError(t, err)
	require.True(t, cap.OfflineRecords)
	require.True(t, cap.Collections)
	require.False(t, cap.SupplyChain)
	_, _, err = collectionAcquisitionOptions([]bool{false, false, false, false, false, false, false, true})
	require.Error(t, err)
	require.False(t, cap.AdoptedSheinDrafts)
	// The 11th/12th slots are explicit Walmart and POD catalog opt-ins.
	// Even a false unknown trailing slot must fail.
	for _, unknown := range [][]bool{{false, false}, {true, false}, {false, false, false}} {
		options := append([]bool{true, true, false, false, false, false, false, true, false, false, true}, unknown...)
		_, _, err = collectionAcquisitionOptions(options)
		require.Error(t, err, "reject unrecognized trailing capabilities")
	}
}

func TestWalmartReuseDraftCapabilityIsExplicitAndRequiresFullSupply(t *testing.T) {
	options := []bool{true, true, false, false, false, false, false, true, false, true}
	legacy, _, err := collectionAcquisitionOptions(options)
	require.NoError(t, err)
	require.True(t, legacy.OfflineRecords)
	require.True(t, legacy.AdoptedSheinDrafts)
	require.False(t, legacy.WalmartReuseDrafts, "omission cannot enable a new capability")
	off, _, err := collectionAcquisitionOptions(append(options, false))
	require.NoError(t, err)
	require.Equal(t, legacy, off, "explicit off preserves every existing slot")
	on, _, err := collectionAcquisitionOptions(append(options, true))
	require.NoError(t, err)
	legacy.WalmartReuseDrafts = true
	require.Equal(t, legacy, on, "explicit on changes only the declared Walmart slot")
	options = []bool{true, true, false, false, false, false, false, false, false, false, true}
	options[1] = false
	_, _, err = collectionAcquisitionOptions(options)
	require.Error(t, err, "Walmart draft storage requires Supply")
	options[0], options[1] = false, true
	_, _, err = collectionAcquisitionOptions(options)
	require.Error(t, err, "Walmart draft storage does not bypass Collection admission")
}

func TestSupplyMarketPreservesCollectionCapabilityPositions(t *testing.T) {
	// The Market composition inserts Market/POD without changing the
	// pre-existing Supply, Image, Plans, Drafts, Offline, Shopify or SHEIN slots.
	legacy := []bool{true, false, true, false, true, false, true}
	positions, err := supplyMarketCollectionFeatures(legacy, true)
	require.NoError(t, err)
	require.Equal(t, []bool{true, true, true, false, true, false, true, false, true}, positions)
	legacyCaps, _, err := collectionAcquisitionOptions(append([]bool{true}, positions...))
	require.NoError(t, err)
	require.False(t, legacyCaps.WalmartReuseDrafts)
	for _, enabled := range []bool{false, true} {
		extended, err := supplyMarketCollectionFeatures(append(legacy, enabled), true)
		require.NoError(t, err)
		require.Equal(t, append(positions, enabled), extended)
		got, _, err := collectionAcquisitionOptions(append([]bool{true}, extended...))
		require.NoError(t, err)
		want := legacyCaps
		want.WalmartReuseDrafts = enabled
		require.Equal(t, want, got)
	}
	withCatalog, err := supplyMarketCollectionFeatures(append(legacy, false, true), true)
	require.NoError(t, err)
	got, _, err := collectionAcquisitionOptions(append([]bool{true}, withCatalog...))
	require.NoError(t, err)
	want := legacyCaps
	want.PODCatalog = true
	require.Equal(t, want, got)
	_, err = supplyMarketCollectionFeatures(append(legacy, false, false, false), true)
	require.Error(t, err, "unknown trailing position is not forwarded")
}

func TestAdoptedSheinDraftCapabilityRequiresCollectionAndPreservesOfflineRecords(t *testing.T) {
	options := []bool{true, false, false, false, false, false, false, true, false, true}
	capability, _, err := collectionAcquisitionOptions(options)
	require.NoError(t, err)
	require.True(t, capability.AdoptedSheinDrafts)
	require.True(t, capability.OfflineRecords)
	require.False(t, capability.SupplyChain)
	options[0] = false
	options[7] = false
	_, _, err = collectionAcquisitionOptions(options)
	require.Error(t, err)
}
