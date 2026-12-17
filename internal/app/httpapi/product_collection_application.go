package httpapi

import (
	"context"
	"errors"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/core/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	collectionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/collection"
	kernelmodule "github.com/henryxu1008/shuomi-ai-commerce/internal/kernel/module"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"gorm.io/gorm"
)

func buildProductCollectionService(ctx context.Context, db *gorm.DB, dependencies routeAuthDependencies, permissions *authz.ListingKitAuthorizer, supply ...bool) (*collection.Service, error) {
	if dependencies.organizationResolver == nil || permissions == nil {
		return nil, collection.ErrUnavailable
	}
	// This adapter supplies the Collection position itself.
	if len(supply) >= collectionAcquisitionCapabilityCount {
		return nil, collection.ErrUnavailable
	}
	capability, _, err := collectionAcquisitionOptions(append([]bool{true}, supply...))
	if err != nil {
		return nil, err
	}
	if err := acquisitionstore.VerifyRuntimePermissions(ctx, db, capability); err != nil {
		return nil, err
	}
	return composeProductCollectionService(ctx, db, dependencies, permissions)
}

// Consumes an already admitted owner pool or its caller-owned transaction.
// All read ports below use that same handle; this performs no new pool open,
// runtime grant/repair, migration or commit outside the caller's UoW.
func composeProductCollectionService(ctx context.Context, db *gorm.DB, dependencies routeAuthDependencies, permissions *authz.ListingKitAuthorizer) (*collection.Service, error) {
	live := &productReviewLiveOrganizationAccess{resolver: dependencies.organizationResolver, now: time.Now}
	authority, err := collection.NewContextAuthorizer(live, permissions)
	if err != nil {
		return nil, err
	}
	repository, err := collectionstore.NewRepository(ctx, db, func(tx *gorm.DB) (collectionstore.OwnPublisher, error) {
		return productsourcing.NewOwnProductWriter(tx, authority)
	})
	if err != nil {
		return nil, err
	}
	sources, err := productsourcing.NewPublishedAcquisitionReader(ctx, db, live, permissions)
	if err != nil {
		return nil, err
	}
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
	if err != nil {
		return nil, err
	}
	service, err := collection.NewService(repository, authority, sources)
	if err != nil {
		return nil, err
	}
	history, err := newOwnProductHistoryReader(db)
	if err != nil {
		return nil, err
	}
	quotes, err := productsourcing.NewCollectionSourceQuoteReader(db)
	if err != nil {
		return nil, err
	}
	return service.WithSnapshots(snapshots).WithOwnHistory(history).WithSourceQuotes(quotes), nil
}
func newOwnProductHistoryReader(db *gorm.DB) (sourcing.OwnHistoryReadStore, error) {
	return productsourcing.NewOwnHistoryReader(db)
}

func buildProductCollectionModule(ctx context.Context, db *gorm.DB, dependencies routeAuthDependencies, permissions *authz.ListingKitAuthorizer, supply ...bool) (kernelmodule.Module, error) {
	service, err := buildProductCollectionService(ctx, db, dependencies, permissions, supply...)
	if err != nil {
		return nil, err
	}
	binder := productReviewCapabilityBinder{now: time.Now}
	return productCollectionModule{routes: collectionhttp.Routes(service, binder.Bind), service: service}, nil
}

type productCollectionModule struct {
	routes  []httproute.Descriptor
	service *collection.Service
}

func (productCollectionModule) Name() string { return "product-collection" }
func (productCollectionModule) Enabled(cfg *config.Config) bool {
	return cfg != nil && cfg.Workbench.Enabled
}
func (m productCollectionModule) Register(reg *kernelmodule.Registry) error {
	reg.AddRoutes(m.routes...)
	return nil
}
func validateCollectionDescriptor(route httproute.Descriptor) error {
	for _, expected := range append(collectionhttp.Routes(nil, nil), ownContentAgentRoutes(nil)...) {
		if expected.Method == route.Method && expected.Path == route.Path {
			if route.Module != expected.Module || route.Permission != expected.Permission || route.AuthPolicy != expected.AuthPolicy || route.OrganizationAccessPolicy != expected.OrganizationAccessPolicy || route.OrganizationTargetResolver != nil || route.RequestTimeout != expected.RequestTimeout || route.Handler == nil {
				return errors.New("collection route loses live actor-private permission boundary")
			}
			return nil
		}
	}
	return errors.New("collection route is not admitted")
}
