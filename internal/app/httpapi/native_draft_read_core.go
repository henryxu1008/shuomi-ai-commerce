package httpapi

import (
	"context"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	officialstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/official"
	prepstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/preparation"
	recordstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/listing/record"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	catalogstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/catalog"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/workbenchcontext"
	"gorm.io/gorm"
	"time"
)

type nativeDraftReadCore struct {
	app         *listingapp.Application
	collections *collection.Service
	repository  *prepstore.Repository
}

// Current Preparation needs only Product source and Collection owners.
// Reviews, official receipts, store credentials, Asset and Temporal belong to
// the independently admitted execution composition.
func composePreparationCore(ctx context.Context, db *gorm.DB, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, collections *collection.Service) (nativeDraftReadCore, error) {
	var empty nativeDraftReadCore
	if db == nil || collections == nil || deps.organizationResolver == nil || permissions == nil {
		return empty, preparation.ErrUnavailable
	}
	live := &productReviewLiveOrganizationAccess{resolver: deps.organizationResolver, now: time.Now}
	auth, err := preparation.NewContextAuthorizer(live, permissions)
	if err != nil {
		return empty, err
	}
	repo, err := prepstore.NewRepository(ctx, db)
	if err != nil {
		return empty, err
	}
	preps, err := preparation.NewService(repo, collections, auth)
	if err != nil {
		return empty, err
	}
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
	if err != nil {
		return empty, err
	}
	sources, err := preparation.NewSourceSelector(preps, collections, repo, snapshots)
	if err != nil {
		return empty, err
	}
	return nativeDraftReadCore{app: &listingapp.Application{Preparations: preps, Sources: sources, Authorization: auth}, collections: collections, repository: repo}, nil
}

// Both serving modes consume the same native, live-authorized read owners.
func buildNativeDraftReadCore(ctx context.Context, db *gorm.DB, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, constrain func(preparation.Authorizer) preparation.Authorizer, capability acquisitionstore.RuntimeCapabilities) (nativeDraftReadCore, error) {
	core, err := buildNativeDraftBase(ctx, db, deps, permissions, constrain, capability)
	if err != nil {
		return nativeDraftReadCore{}, err
	}
	receipts, err := officialstore.NewOfficialRepository(ctx, db)
	if err != nil {
		return nativeDraftReadCore{}, err
	}
	core.app.PublicationReceipts = receipts
	return core, nil
}

// Full listing wires its own official repository for both reads and execution.
// Standalone draft readers only receive the receipt reader above.
func buildNativeDraftBase(ctx context.Context, db *gorm.DB, deps routeAuthDependencies, permissions *authz.ListingKitAuthorizer, constrain func(preparation.Authorizer) preparation.Authorizer, capability acquisitionstore.RuntimeCapabilities) (nativeDraftReadCore, error) {
	var empty nativeDraftReadCore
	resolver, ok := deps.organizationResolver.(*workbenchcontext.Resolver)
	if !ok || resolver == nil || permissions == nil || db == nil || !capability.SupplyChain {
		return empty, preparation.ErrUnavailable
	}
	collections, err := buildProductCollectionService(ctx, db, deps, permissions, capability)
	if err != nil {
		return empty, err
	}
	live := &productReviewLiveOrganizationAccess{resolver: resolver, now: time.Now}
	baseAuth, err := preparation.NewContextAuthorizer(live, permissions)
	if err != nil {
		return empty, err
	}
	var auth preparation.Authorizer = baseAuth
	if constrain != nil {
		auth = constrain(auth)
	}
	repo, err := prepstore.NewRepository(ctx, db)
	if err != nil {
		return empty, err
	}
	preps, err := preparation.NewService(repo, collections, auth)
	if err != nil {
		return empty, err
	}
	snapshots, err := catalogstore.NewBoundedSnapshotReader(db, sourcing.MaxEncodedSnapshotBytes)
	if err != nil {
		return empty, err
	}
	sources, err := preparation.NewSourceSelector(preps, collections, repo, snapshots)
	if err != nil {
		return empty, err
	}
	// Only Review observations are needed here. Constructing the title
	// proposal producer would require unrelated execution/operation tables.
	reviews, err := newProductReviewRepository(db)
	if err != nil {
		return empty, err
	}
	records, err := recordstore.NewRepository(ctx, db)
	if err != nil {
		return empty, err
	}
	app := &listingapp.Application{Preparations: preps, Sources: sources, Records: records, Authorization: auth, Products: listingapp.EffectiveProductReader{Reviews: reviews, Snapshots: snapshots}, StageProjection: listingapp.ReviewProjection{Facts: stageFacts{repo}, Reviews: reviews}}
	return nativeDraftReadCore{app, collections, repo}, nil
}

// Bind Product Review to the exact read-only transaction that owns the
// cursor. No connection or transaction is exposed to the domain layer.
type stageFacts struct{ *prepstore.Repository }

func (s stageFacts) ReadStageWindow(ctx context.Context, scope preparation.Scope, q preparation.StageQuery, visit listingapp.StageReviewVisitor) (preparation.StageWindow, error) {
	return s.Repository.ReadStageWindow(ctx, scope, q, func(tx *gorm.DB, batch []preparation.SourceStageFacts, refs []string) error {
		if visit == nil {
			return preparation.ErrUnavailable
		}
		records, err := reviewstore.ReadOwnedBatch(ctx, tx, review.Scope{Org: scope.OrganizationID, Actor: scope.ActorID}, refs)
		if err != nil {
			return preparation.ErrUnavailable
		}
		return visit(batch, records)
	})
}
