package httpapi

import (
	"context"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	target "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	rc "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter"
	reporthttp "github.com/henryxu1008/shuomi-ai-commerce/internal/reportcenter/httpapi"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"testing"
	"time"
)

func TestReportCenterNativeAdmissionRequiresExactBoundaryAndAllRoutes(t *testing.T) {
	var base []httproute.Descriptor
	for _, r := range currentWorkbenchApplicationRoutes {
		base = append(base, httproute.Descriptor{Method: r.Method, Path: r.Path})
	}
	routes := reporthttp.Routes(nil)
	all := append(append([]httproute.Descriptor{}, base...), routes...)
	validate := func(r []httproute.Descriptor, on bool) error {
		return validateCurrentApplicationRoutesInternal(r, false, false, false, false, false, false, false, currentApplicationOptionalRoutes{ReportCenter: on})
	}
	require.NoError(t, validate(all, true))
	require.Error(t, validate(all, false))
	require.Error(t, validate(base, true))
	for i := range routes {
		for _, mutate := range []func(*httproute.Descriptor){
			func(r *httproute.Descriptor) { r.AuthPolicy = httproute.AuthPolicyPublic },
			func(r *httproute.Descriptor) {
				r.OrganizationAccessPolicy = httproute.OrganizationAccessPolicyContextRead
			},
			func(r *httproute.Descriptor) { r.Permission = "workbench.chat.read" },
			func(r *httproute.Descriptor) { r.Module = "ai-workbench" },
			func(r *httproute.Descriptor) { r.RequestTimeout = 11 * time.Second },
			func(r *httproute.Descriptor) { r.RejectUnreadRequestBody = !r.RejectUnreadRequestBody },
		} {
			changed := append([]httproute.Descriptor{}, all...)
			mutate(&changed[len(base)+i])
			require.Error(t, validate(changed, true))
		}
	}
}
func TestReportCenterOptionRequiresOneIndependentPool(t *testing.T) {
	source, reports := &gorm.DB{}, &gorm.DB{}
	for _, options := range [][]CurrentApplicationOption{{WithReportCenter(nil)}, {WithReportCenter(source)}, {WithReportCenter(reports), WithReportCenter(reports)}, {WithReportCenter(reports), WithProjectCenter(reports)}, {WithReportCenter(reports), WithPOD(PODDependencies{AssetDB: reports})}} {
		var o currentApplicationOptions
		for _, opt := range options {
			opt(&o)
		}
		require.Error(t, validateReportCenterPool(o, source))
	}
	var o currentApplicationOptions
	WithReportCenter(reports)(&o)
	require.NoError(t, validateReportCenterPool(o, source))
	for _, options := range [][]CurrentApplicationOption{
		{WithSheinTargetReportSources()},
		{WithReportCenter(reports), WithSheinTargetReportSources()},
		{WithReportCenter(reports), WithListing(ListingDependencies{}), WithSheinTargetReportSources(), WithSheinTargetReportSources()},
		{WithReportCenter(reports), WithShopifyDraftPreview(&gorm.DB{}, nil), WithSheinTargetReportSources()},
	} {
		var missing currentApplicationOptions
		for _, opt := range options {
			opt(&missing)
		}
		require.Error(t, validateReportCenterPool(missing, source))
	}
	WithListing(ListingDependencies{})(&o)
	WithSheinTargetReportSources()(&o)
	require.NoError(t, validateReportCenterPool(o, source))
	o.privateDraftTrial = &PrivateDraftTrialDependencies{}
	require.Error(t, validateReportCenterPool(o, source))
}

// Non-nil owner ports, never invoked: nil Report dependencies must fail at
// the original Report owner check, not reject the normal Supply read guard.
type reportTargetFixtureAuthorizer struct{ preparation.Authorizer }
type reportTargetFixtureRecords struct{ target.TargetRepository }

func TestReportCenterNormalFormalReaderReachesOwnerCheck(t *testing.T) {
	app := &listingapp.Application{
		Authorization:     reportTargetFixtureAuthorizer{},
		Sources:           &preparation.SourceSelector{},
		Records:           reportTargetFixtureRecords{},
		ValidateDraftRead: formalDraftRead,
	}
	_, err := buildReportCenter(context.Background(), nil, routeAuthDependencies{}, nil, nil, &listingModule{app: app, formalTargetReports: true})
	require.ErrorIs(t, err, rc.ErrUnavailable)
	// Neither a different composition nor an incomplete formal reader is
	// eligible. In particular a private or preview guard is not provenance.
	for _, tc := range []struct {
		name   string
		module *listingModule
		mutate func(*listingapp.Application)
	}{
		{name: "private-or-controlled-only-or-preview", module: &listingModule{app: app}},
		{name: "missing-application", module: &listingModule{formalTargetReports: true}},
		{name: "source-materials-only", mutate: func(a *listingapp.Application) { a.SourceMaterialsOnly = true }},
		{name: "missing-authorization", mutate: func(a *listingapp.Application) { a.Authorization = nil }},
		{name: "missing-sources", mutate: func(a *listingapp.Application) { a.Sources = nil }},
		{name: "missing-records", mutate: func(a *listingapp.Application) { a.Records = nil }},
		{name: "missing-formal-read-guard", mutate: func(a *listingapp.Application) { a.ValidateDraftRead = nil }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			module := tc.module
			if tc.mutate != nil {
				copy := *app
				tc.mutate(&copy)
				module = &listingModule{app: &copy, formalTargetReports: true}
			}
			_, err := buildReportCenter(context.Background(), nil, routeAuthDependencies{}, nil, nil, module)
			require.EqualError(t, err, "report capture requires the normal full Supply reader")
		})
	}
	// No nominated source remains ordinary history-only; no phantom reader.
	_, err = buildReportCenter(context.Background(), nil, routeAuthDependencies{}, nil, nil, nil)
	require.ErrorIs(t, err, rc.ErrUnavailable)
}
