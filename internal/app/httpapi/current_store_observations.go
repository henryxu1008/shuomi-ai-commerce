package httpapi

import (
	"context"
	"errors"
	observationruntime "github.com/henryxu1008/shuomi-ai-commerce/internal/app/runtime/storeobservations"
	storeapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storecenter"
	observationapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storeobservations"
	observationhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/storeobservations/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authruntime/zitadel"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	observationstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/storeobservations"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	o "github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter/observations"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"gorm.io/gorm"
	"net/http"
	"time"
)

type StoreObservationsDependencies struct {
	Starter         o.Starter
	NewWorker       func(*o.Service) (observationruntime.Worker, error)
	Lifecycle       *observationruntime.Lifecycle
	PreparationOnly bool
	HistoryOnly     bool
}

func (d *StoreObservationsDependencies) valid(apps *storeapp.OfficialApplicationRegistry) bool {
	if d == nil {
		return false
	}
	if d.HistoryOnly {
		return !d.PreparationOnly && d.Starter == nil && d.NewWorker == nil && d.Lifecycle == nil && apps.RetainedObservationHistoryConfigured()
	}
	return d.Starter != nil && d.NewWorker != nil && d.Lifecycle != nil && d.PreparationOnly == (apps == nil)
}

func WithStoreObservations(d StoreObservationsDependencies) CurrentApplicationOption {
	return func(options *currentApplicationOptions) {
		options.storeObservations++
		options.storeObservationDependencies = &d
	}
}

type storeObservationModule struct {
	application *observationapp.Application
	routes      []httproute.Descriptor
}

func (storeObservationModule) Name() string                  { return "store-observations" }
func (storeObservationModule) Enabled(c *config.Config) bool { return c != nil && c.Workbench.Enabled }
func (m storeObservationModule) Register(r *modulecontract.Registry) error {
	r.AddRoutes(m.routes...)
	return nil
}

func buildCurrentStoreObservations(ctx context.Context, db *gorm.DB, d StoreObservationsDependencies, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, applications *storeapp.OfficialApplicationRegistry, cfg *config.Config, capabilities storecenter.RuntimeCapabilities) (storeObservationModule, error) {
	var empty storeObservationModule
	resolver, ok := deps.organizationResolver.(*workbenchcontext.Resolver)
	if !ok || resolver == nil || permissions == nil || db == nil || !d.valid(applications) || cfg == nil || cfg.ListingKit.Zitadel.TenantDirectoryToken == "" {
		return empty, o.ErrUnavailable
	}
	if err := storecenter.VerifyCurrentSchemaForCapabilities(ctx, db, capabilities); err != nil {
		return empty, err
	}
	newRepository := observationstore.NewRepository
	if d.HistoryOnly {
		if capabilities != storecenter.RetainedShopifyObservationHistoryCapabilities() {
			return empty, o.ErrUnavailable
		}
		newRepository = observationstore.NewHistoryRepository
	} else {
		if !capabilities.Observations || capabilities.ObservationHistory {
			return empty, o.ErrUnavailable
		}
		if err := storecenter.VerifyRuntimePermissionsForCapabilities(ctx, db, capabilities); err != nil {
			return empty, err
		}
	}
	repo, err := newRepository(ctx, db)
	if err != nil {
		return empty, err
	}
	if d.PreparationOnly {
		if err := repo.VerifyEmpty(ctx); err != nil {
			return empty, err
		}
	}
	stores, err := storecenter.NewMemberScopedStoreRepository(db, currentStoreMemberAuthorizer{authorizer: permissions})
	if err != nil {
		return empty, err
	}
	authorization := observationapp.Authorization{Client: zitadel.NewAuthorizationClient(cfg.ListingKit.Zitadel.AuthorizationAPIURL, &http.Client{Timeout: 5 * time.Second}), ServiceToken: func(context.Context) (string, error) { return cfg.ListingKit.Zitadel.TenantDirectoryToken, nil }, ProjectID: cfg.ListingKit.Zitadel.ProjectID, Permissions: permissions, OrganizationStatus: resolver.BusinessStatusChecker()}
	var official *storeapp.OfficialObservationAccess
	if !d.PreparationOnly {
		official, err = storeapp.NewOfficialObservationAccess(stores, authorization, applications)
		if err != nil {
			return empty, err
		}
	}
	service := &o.Service{Repository: repo, Access: observationapp.Access{Authorization: authorization, Official: official}, Directory: observationapp.Directory{Stores: stores}, Starter: d.Starter}
	if d.HistoryOnly {
		// A history reader exposes no provider handle, Starter or lifecycle.
		service.Access = observationapp.Access{Authorization: authorization}
		service.HistoryBinding = official.HistoryBinding
		application := &observationapp.Application{Service: service, HistoryOnly: true}
		binder := productReviewCapabilityBinder{now: time.Now}
		return storeObservationModule{application: application, routes: observationhttp.Routes(application, binder.Bind)}, nil
	}
	if official != nil {
		service.WalmartOrders = official
		service.TikTokOrders = official
		service.TemuOrders = official
	}
	currentWorker, err := d.NewWorker(service)
	if err != nil || currentWorker == nil {
		return empty, o.ErrUnavailable
	}
	d.Lifecycle.Worker = currentWorker
	application := &observationapp.Application{Service: service, Ready: d.Lifecycle.Ready, PreparationOnly: d.PreparationOnly}
	binder := productReviewCapabilityBinder{now: time.Now}
	return storeObservationModule{application: application, routes: observationhttp.Routes(application, binder.Bind)}, nil
}

func validateCurrentObservationDescriptor(d httproute.Descriptor, historyOnly bool) error {
	for _, expected := range observationhttp.Routes(&observationapp.Application{HistoryOnly: historyOnly}, nil) {
		if d.Method == expected.Method && d.Path == expected.Path {
			if d.Module == expected.Module && d.Permission == expected.Permission && d.AuthPolicy == expected.AuthPolicy && d.OrganizationAccessPolicy == expected.OrganizationAccessPolicy && d.OrganizationTargetResolver == nil && d.RequestTimeout == expected.RequestTimeout && d.RejectUnreadRequestBody == expected.RejectUnreadRequestBody && d.Handler != nil {
				return nil
			}
			return errors.New("Store observation route loses original member, live permission or bounded read boundary")
		}
	}
	return errors.New("Store observation route not admitted")
}
