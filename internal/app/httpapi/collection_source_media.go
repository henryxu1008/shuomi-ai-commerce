package httpapi

import (
	"context"
	"github.com/google/uuid"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/config"
	acquisitionstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/acquisition"
	reviewstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/ledger/storagecapacity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/modulecontract"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	collectionhttp "github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/httpapi"
	"gorm.io/gorm"
	"time"
)

// The existing source-media composition owns its immutable read port. Caller
// has already authorized the exact published Catalog/ApprovedAsset identity.
func (m *collectionSourceMediaDependencies) readAuthorizedPublished(ctx context.Context, originalActor, url string, maximum int64) ([]byte, bool, error) {
	var storage productsourcing.SourceMediaStorage
	if m != nil {
		storage = m.Storage
	}
	return (productsourcing.SourceMedia{Storage: storage}).ReadAuthorizedPublished(ctx, originalActor, url, maximum)
}

func (m *collectionSourceMediaDependencies) readUploadedOriginal(ctx context.Context, actor, savedURL string) (asset.UploadedOriginal, error) {
	return (productsourcing.SourceMedia{Storage: m.Storage}).ReadUploadedOriginal(ctx, actor, savedURL)
}

func (m *collectionSourceMediaDependencies) readApprovedManualMedia(ctx context.Context, scope collection.Scope, approved asset.ApprovedAsset, maximum int64) ([]byte, error) {
	return (productsourcing.SourceMedia{Storage: m.Storage}).ReadApprovedManualMedia(ctx, scope, approved, maximum)
}

func (m *collectionSourceMediaDependencies) matchesPublishedReference(ctx context.Context, originalActor, url string) bool {
	return m != nil && (productsourcing.SourceMedia{Storage: m.Storage}).MatchesPublishedReference(ctx, originalActor, url)
}

func (m *collectionSourceMediaDependencies) classifyPublishedReference(ctx context.Context, originalActor, url string) (bool, bool) {
	return (productsourcing.SourceMedia{Storage: m.Storage}).ClassifyPublishedReference(ctx, originalActor, url)
}

// NewShopifyTrialOwnedSourceReader exposes only the current authorized
// published-object read to the dedicated Shopify media trial.
func NewShopifyTrialOwnedSourceReader(base string) (func(context.Context, string, string, int64) ([]byte, bool, error), error) {
	return productsourcing.NewShopifyTrialSourceMediaReader(base)
}

func buildCurrentOwnIntake(parent *productAgentApplication, media *collectionSourceMediaDependencies, resolver organizationIdentityResolver, permissions *authz.ListingKitAuthorizer) (*ownIntakeApplication, error) {
	if media == nil {
		return buildOwnIntakeApplication(parent, nil)
	}
	reader, err := media.ownIntakeReader(resolver, permissions)
	if err != nil {
		return nil, err
	}
	return buildOwnIntakeApplication(parent, reader)
}

func (m *collectionSourceMediaDependencies) ownIntakeReader(resolver organizationIdentityResolver, permissions *authz.ListingKitAuthorizer) (func(context.Context, string, int64) ([]byte, bool, error), error) {
	authority, err := collection.NewContextAuthorizer(&productReviewLiveOrganizationAccess{resolver: resolver, now: time.Now}, permissions)
	if err != nil {
		return nil, err
	}
	source := productsourcing.SourceMedia{Storage: m.Storage, Authorization: authority, TrialURLs: m.TrialURLs}
	return source.ReadOwnIntake, nil
}

func buildProductCollectionModuleWithSourceMedia(ctx context.Context, db *gorm.DB, dependencies routeAuthDependencies, permissions *authz.ListingKitAuthorizer, cfg *config.Config, media *collectionSourceMediaDependencies, reviewDB *gorm.DB, capability acquisitionstore.RuntimeCapabilities) (modulecontract.Module, error) {
	if err := configureCollectionSourceMediaTrial(media, cfg); err != nil {
		return nil, err
	}
	service, err := buildProductCollectionService(ctx, db, dependencies, permissions, capability)
	if err != nil {
		return nil, err
	}
	if cfg != nil && cfg.ProductCollectionSourceMedia.Enabled {
		if media == nil || media.Storage == nil {
			return nil, collection.ErrUnavailable
		}
		authority, err := collection.NewContextAuthorizer(&productReviewLiveOrganizationAccess{resolver: dependencies.organizationResolver, now: time.Now}, permissions)
		if err != nil {
			return nil, err
		}
		if cfg.StorageCapacity && media.Capacity == nil {
			return nil, collection.ErrUnavailable
		}
		service.WithMedia(productsourcing.SourceMedia{Storage: media.Storage, Authorization: authority, Capacity: media.Capacity, TrialURLs: media.TrialURLs})
	}
	var shein collectionhttp.AdoptedSheinHandlers
	saveEnabled := capability.AdoptedSheinDrafts
	if saveEnabled && reviewDB == nil {
		return nil, collection.ErrUnavailable
	}
	if reviewDB != nil {
		applied, err := reviewstore.NewAppliedPublicationReader(reviewDB)
		if err != nil {
			return nil, err
		}
		access := &productReviewLiveOrganizationAccess{resolver: dependencies.organizationResolver, now: time.Now}
		shein, err = buildAdoptedSheinHandlers(service, applied, db, access, permissions, saveEnabled)
		if err != nil {
			return nil, err
		}
	}
	binder := productReviewCapabilityBinder{now: time.Now}
	return productCollectionModule{routes: collectionhttp.Routes(service, binder.Bind, shein), service: service}, nil
}

// Runtime constructs the current storage adapter; HTTP only consumes its port.
type collectionSourceMediaDependencies struct {
	Capacity  *storagecapacity.Meter
	Storage   productsourcing.SourceMediaStorage
	TrialURLs *productsourcing.IsolatedTrialSourceMediaURLPolicy
}

func configureCollectionSourceMediaTrial(media *collectionSourceMediaDependencies, cfg *config.Config) error {
	if cfg == nil || !cfg.ProductCollectionSourceMediaIsolatedTrial {
		if media != nil {
			media.TrialURLs = nil
		}
		return nil
	}
	if !cfg.StorageCapacity || !cfg.ProductCollectionSourceMedia.Enabled || media == nil || media.Storage == nil || media.Capacity == nil {
		return collection.ErrUnavailable
	}
	storage := cfg.ProductCollectionSourceMedia
	id, parseErr := uuid.Parse(cfg.ProductCollectionSourceMediaIsolatedTrialDeploymentID)
	if parseErr != nil || id == uuid.Nil || id.String() != cfg.ProductCollectionSourceMediaIsolatedTrialDeploymentID {
		return collection.ErrUnavailable
	}
	if storage.S3.ArtifactMode != "aws" || !storage.S3.UsePathStyle || storage.IsolatedTrialGeneratedURLs {
		return collection.ErrUnavailable
	}
	policy, err := productsourcing.NewIsolatedTrialSourceMediaURLPolicy(storage.PublicBase, storage.S3.Bucket, storage.S3.Endpoint)
	if err != nil {
		return err
	}
	media.TrialURLs = policy
	return nil
}

func WithCollectionSourceMedia(storage productsourcing.SourceMediaStorage) CurrentApplicationOption {
	return func(o *currentApplicationOptions) {
		o.collectionSourceMedias++
		o.collectionSourceMedia = &collectionSourceMediaDependencies{Storage: storage}
	}
}

func (m *collectionSourceMediaDependencies) readImageTaskFill(authority imageMediaScopeAuthority) func(context.Context, asset.SourceSelection, asset.ManualImageReference) ([]byte, error) {
	media := productsourcing.SourceMedia{Storage: m.Storage, Authorization: authority, Capacity: m.Capacity, TrialURLs: m.TrialURLs}
	return func(ctx context.Context, source asset.SourceSelection, ref asset.ManualImageReference) ([]byte, error) {
		owner := collection.Scope{OrganizationID: source.TenantID, ActorID: source.ActorID, MemberID: source.MemberID}
		return media.ReadOwnedTaskMedia(ctx, owner, collection.MediaIdentity{Hash: ref.Hash, Bytes: ref.Bytes})
	}
}

func newImageSetManualMedia(media *collectionSourceMediaDependencies, authority imageMediaScopeAuthority) asset.ManualImageReader {
	return imageapp.ImageSetManualMedia{Media: productsourcing.SourceMedia{Storage: media.Storage, Authorization: authority, Capacity: media.Capacity, TrialURLs: media.TrialURLs}}
}
