package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/sirupsen/logrus"
	"gorm.io/gorm"

	listinghttp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing/httpapi"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	memberstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/organization/membership"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
)

// NewShopifyMediaTrialPreparation serves only existing business routes, before
// the ordinary application can assemble provider, commercial or worker ports.
func NewShopifyMediaTrialPreparation(ctx context.Context, cfg *config.Config, logger *logrus.Logger, productDB, assetDB, roleDB *gorm.DB, scope collection.Scope, saveKey string) (*http.Server, error) {
	if ctx == nil || cfg == nil || logger == nil || productDB == nil || assetDB == nil || roleDB == nil ||
		productDB == assetDB || productDB == roleDB || assetDB == roleDB || scope.Validate() != nil || !collection.ValidID(saveKey) {
		return nil, errors.New("Shopify media preparation dependencies unavailable")
	}
	workbench, err := buildDefaultWorkbenchContextModule(cfg, logger)
	if err != nil {
		return nil, err
	}
	if workbench.module == nil || workbench.authDependencies == nil {
		return nil, errors.New("Shopify media preparation identity unavailable")
	}
	permissions, err := authz.NewListingKitAuthorizer(cfg.ListingKit.PlatformAdminUsers, cfg.ListingKit.PlatformAdminRoles)
	if err != nil {
		return nil, err
	}
	if err := memberstore.VerifyRuntimePermissions(ctx, roleDB); err != nil {
		return nil, fmt.Errorf("verify preparation role policy database: %w", err)
	}
	policies, err := memberstore.NewRepository(ctx, roleDB, cfg.ListingKit.Zitadel.ProjectID)
	if err != nil {
		return nil, err
	}
	permissions.SetRolePolicyReader(policies)
	deps := *workbench.authDependencies
	deps.authorizer = permissions
	workbench.handler.SetWorkbenchAuthorizer(permissions)
	workbench.handler.SetStorageCapacityAvailable(cfg.StorageCapacity)

	// Verify the existing dedicated Product ACL as installed. No write port
	// for listing execution or image generation is composed from those grants.
	collections, err := buildProductCollectionService(ctx, productDB, deps, permissions, acquisitionstore.RuntimeCapabilities{Collections: true, SupplyChain: true, ImageSets: true})
	if err != nil {
		return nil, fmt.Errorf("build preparation Product collection: %w", err)
	}
	materials, err := buildSourceMaterialsModule(ctx, productDB, assetDB, deps, permissions, collections, nil)
	if err != nil {
		return nil, fmt.Errorf("build preparation Source Materials: %w", err)
	}
	registry := modulecontract.NewRegistry()
	if err := workbench.module.Register(registry); err != nil {
		return nil, err
	}
	binder := productReviewCapabilityBinder{}
	productRoutes := collectionhttp.Routes(mediaTrialCollection{Service: collections, saveKey: saveKey}, binder.Bind)
	routes := shopifyMediaPreparationRoutes(scope, registry.Routes(), productRoutes, materials.routes)
	return buildCurrentApplicationHTTPServer(routes, deps), nil
}

type mediaTrialCollection struct {
	collectionhttp.Service
	saveKey string
}

func (c mediaTrialCollection) Mutate(ctx context.Context, key string, input collection.Mutation) (collection.Receipt, error) {
	singleProduct := input.Action == "create_product" || input.Action == "import_products" && len(input.Products) == 1
	if key != c.saveKey || !singleProduct {
		return collection.Receipt{}, collection.ErrForbidden
	}
	return c.Service.Mutate(ctx, key, input)
}

func shopifyMediaPreparationRoutes(scope collection.Scope, identityRoutes, productRoutes, materialRoutes []httproute.Descriptor) []httproute.Descriptor {
	var routes []httproute.Descriptor
	for _, route := range identityRoutes {
		if route.Method == http.MethodGet && route.Path == "/api/v1/workbench/context" {
			routes = append(routes, route)
		}
	}
	for _, route := range productRoutes {
		switch route.Method + " " + route.Path {
		case "POST " + collectionhttp.BasePath + "/commands",
			"GET " + collectionhttp.BasePath + "/own-products",
			"GET " + collectionhttp.BasePath + "/batches",
			"GET " + collectionhttp.BasePath + "/batches/:batch_id",
			"GET " + collectionhttp.BasePath + "/batches/:batch_id/items",
			"GET " + collectionhttp.BasePath + "/items/:item_id",
			"GET " + collectionhttp.BasePath + "/by-key/:key":
			routes = append(routes, route)
		}
	}
	for _, route := range materialRoutes {
		if listinghttp.IsPreparationRoute(route.Method, route.Path) || listinghttp.IsSourceMaterialRoute(route.Method, route.Path) {
			routes = append(routes, route)
		}
	}
	for i := range routes {
		handler := routes[i].Handler
		routes[i].Handler = func(c *gin.Context) {
			identity, ok := authidentity.AuthenticatedIdentityFromContext(c.Request.Context())
			if !ok || identity.TenantID != scope.OrganizationID || identity.EffectiveOrganizationID != scope.OrganizationID ||
				identity.UserID != scope.ActorID || identity.EffectiveMemberID != scope.MemberID {
				c.AbortWithStatus(http.StatusForbidden)
				return
			}
			handler(c)
		}
	}
	return routes
}
