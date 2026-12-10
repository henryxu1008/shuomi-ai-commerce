package listingapp

import (
	"context"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
	"slices"
	"testing"
	"time"
)

type selectedImageSourceFixture struct{ source preparation.AuthorizedSource }

type revisedCollectionFixture struct {
	collection.Repository
	item collection.Item
}

type managedImagePublication sourcing.PersistedPublication

func (f managedImagePublication) Read(context.Context, string, string) (sourcing.PersistedPublication, error) {
	return sourcing.PersistedPublication(f), nil
}

func TestImageSetSourcePreservesFrozenPublicOriginalWithManagedReader(t *testing.T) {
	_, scope, records, _, _, _, auth := uploadFixture(t)
	source := records.saved.Source
	const location = "https://storage.example.org/product-source/owner/hash"
	const public = "https://images.example.org/gallery.png"
	original := catalog.PublishedSnapshot{
		Identity:      catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: source.Source.ProductKey},
		PublicationID: source.Source.PublicationID, Version: 1,
		Snapshot: catalog.ProductSnapshot{Title: "Original", Images: []catalog.Image{{URL: location}, {URL: "https://127.0.0.1/hidden.png"}, {URL: public}}},
	}
	collections, err := collection.NewService(uploadCollections{}, auth, uploadUnusedSources{})
	require.NoError(t, err)
	sources := uploadSources{source: source}
	preparations, err := preparation.NewService(sources, collections, auth)
	require.NoError(t, err)
	selector, err := preparation.NewSourceSelector(preparations, collections, sources, uploadCatalog{original})
	require.NoError(t, err)
	selector, err = selector.WithExecution(auth, collection.ExecutionOwnerAuthority{Authorization: auth})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ctx = authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{
		TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID,
		EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute),
	})
	reader := ImageSetSources{ExecutionSources: selector, ExecutionAuthorization: deliveryManageFixture{auth}, Products: EffectiveProductReader{},
		Managed: &imageapp.ManagedOriginals{Publications: managedImagePublication{Receipt: sourcing.PublicationReceipt{
			OrganizationID: scope.OrganizationID, ActorID: scope.ActorID, ProductKey: original.Identity.ProductKey, CatalogPublicationID: original.PublicationID,
			CatalogVersion: 1, Producer: sourcing.ProducerDescriptor{Kind: "own_product", Version: "v1"}}, Snapshot: original.Snapshot},
			IdentifyOriginals: SourceImages, OwnedReference: func(_ context.Context, actor, url string) (bool, bool) {
				return url == location, actor == scope.ActorID && url == location
			},
		},
	}
	identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: scope.OrganizationID,
		UserID: scope.ActorID, MemberID: scope.MemberID, BusinessTaskID: source.ID}
	input := imageagent.PrepareImageSetInput{ContextID: source.ID, Target: imageagent.ImageTargetSelection{Platform: "product"}}
	legacy, err := reader.ReadImageSetSource(ctx, identity, input)
	require.NoError(t, err)
	originals := SourceImages(original)
	managedID, publicID := originals[0].ID, originals[2].ID
	require.Equal(t, map[string]int{managedID: 1, publicID: 3}, legacy.OriginalPositions)
	legacyIndex := slices.IndexFunc(legacy.Catalog.Assets, func(a imageagent.AuthorizedAsset) bool { return a.ID == managedID })
	require.NotEqual(t, -1, legacyIndex)
	require.Equal(t, location, legacy.Catalog.Assets[legacyIndex].URL)
	input.ListManagedOriginals = true
	current, err := reader.ReadImageSetSource(ctx, identity, input)
	require.NoError(t, err)
	require.Equal(t, legacy.OriginalPositions, current.OriginalPositions)
	currentIndex := slices.IndexFunc(current.Catalog.Assets, func(a imageagent.AuthorizedAsset) bool { return a.ID == managedID })
	require.NotEqual(t, -1, currentIndex)
	require.Empty(t, current.Catalog.Assets[currentIndex].URL)
	require.NotEmpty(t, current.Catalog.Assets[currentIndex].ManagedProductOriginalDigest())
	require.NotEqual(t, legacy.Catalog.Manifest.Hash, current.Catalog.Manifest.Hash)
	input.ListManagedOriginals = false
	reloaded, err := reader.ReadImageSetSource(ctx, identity, input)
	require.NoError(t, err)
	require.Equal(t, legacy.Catalog, reloaded.Catalog)
}

func (f revisedCollectionFixture) ReadItem(context.Context, collection.Scope, string) (collection.Item, error) {
	return f.item, nil
}

func TestOwnProductImageSourceReadsCollectionVersionWithoutSupplyRecord(t *testing.T) {
	_, scope, _, _, _, _, auth := uploadFixture(t)
	const itemID = "11111111-1111-4111-8111-111111111111"
	snapshot := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: "own-product"},
		Version: 1, PublicationID: "original-publication", Snapshot: catalog.ProductSnapshot{Title: "Product", Images: []catalog.Image{
			{URL: "https://images.example.org/front.png"}, {URL: "https://images.example.org/side.png"},
		}}}
	item := collection.Item{ID: itemID, Source: collection.Source{Kind: "own", ProductKey: snapshot.Identity.ProductKey,
		PublicationID: snapshot.PublicationID, Version: snapshot.Version}}
	items, err := collection.NewService(revisedCollectionFixture{item: item}, auth, uploadUnusedSources{})
	require.NoError(t, err)
	items.WithSnapshots(uploadCatalog{snapshot})
	reader := OwnProductImageSources{Items: items, Authorization: auth, Products: imageapp.EffectiveImageProductReader{}, Write: true}
	ctx := authidentity.WithAuthenticatedIdentity(t.Context(), authidentity.AuthenticatedIdentity{
		TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID,
		EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute),
	})
	identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: scope.OrganizationID,
		UserID: scope.ActorID, MemberID: scope.MemberID, BusinessTaskID: itemID}
	input := imageagent.PrepareImageSetInput{ContextKind: imageagent.ImageSourceOwnProduct, ContextID: itemID,
		Target: imageagent.ImageTargetSelection{Platform: "product"}, EffectiveCatalogVersion: 1}
	prepared, err := reader.ReadImageSetSource(ctx, identity, input)
	require.NoError(t, err)
	require.Equal(t, imageagent.ImageSourceOwnProduct, prepared.Source.ContextKind)
	require.Equal(t, snapshot.PublicationID, prepared.Source.OriginalPublicationID)
	require.Len(t, prepared.Catalog.Assets, 2)
	input.EffectiveCatalogVersion = 2
	_, err = reader.ReadImageSetSource(ctx, identity, input)
	require.ErrorIs(t, err, imageagent.ErrRevisionConflict)
	input.EffectiveCatalogVersion = 1
	newer := snapshot
	newer.Version, newer.PublicationID = 2, "updated-publication"
	item.Source.Version, item.Source.PublicationID = newer.Version, newer.PublicationID
	currentItems, err := collection.NewService(revisedCollectionFixture{item: item}, auth, uploadUnusedSources{})
	require.NoError(t, err)
	currentItems.WithSnapshots(uploadCatalog{newer})
	reader.Items = ownImageHistoryFixture{Service: currentItems, original: collection.OwnVersionDetail{Item: item,
		Version: collection.OwnVersion{Version: snapshot.Version, PublicationID: snapshot.PublicationID}, Product: snapshot.Snapshot}}
	_, err = reader.ReadImageSetSource(ctx, identity, input)
	require.ErrorIs(t, err, imageagent.ErrRevisionConflict, "an old source cannot start or modify an image task")
	reader.Write = false
	readback, err := reader.ReadImageSetSource(ctx, identity, input)
	require.NoError(t, err)
	require.True(t, readback.HistoricalSource)
	require.Equal(t, prepared.Source, readback.Source)
	require.Equal(t, prepared.Catalog, readback.Catalog)
	auth.denied = true
	_, err = reader.ReadImageSetSource(ctx, identity, input)
	require.Error(t, err, "an old source still requires the current member permission")
	auth.denied = false
	identity.MemberID = "wrong-member"
	_, err = reader.ReadImageSetSource(ctx, identity, input)
	require.ErrorIs(t, err, imageagent.ErrIdentityRequired)
}

type ownImageHistoryFixture struct {
	*collection.Service
	original collection.OwnVersionDetail
}

func (f ownImageHistoryFixture) ReadOwnVersion(_ context.Context, id string, version uint64) (collection.OwnVersionDetail, error) {
	if id != f.original.Item.ID || version != f.original.Version.Version {
		return collection.OwnVersionDetail{}, collection.ErrNotFound
	}
	return f.original, nil
}

type retainedVersionFixture struct{ original, current catalog.PublishedSnapshot }

func (f retainedVersionFixture) GetSnapshot(_ context.Context, _ catalog.SnapshotIdentity, version uint64) (catalog.PublishedSnapshot, error) {
	if version == f.original.Version {
		return f.original, nil
	}
	if version == f.current.Version {
		return f.current, nil
	}
	return catalog.PublishedSnapshot{}, preparation.ErrNotFound
}

func TestRetainedConsumerKeepsOriginalAfterOwnCollectionRevision(t *testing.T) {
	_, scope, records, _, _, _, auth := uploadFixture(t)
	source := records.saved.Source
	original := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: source.Source.ProductKey}, PublicationID: source.Source.PublicationID, Version: 1, Snapshot: catalog.ProductSnapshot{Title: "original draft source"}}
	current := original
	current.Version = 2
	current.PublicationID = collection.StableID(source.ID, "edit")
	current.Snapshot = catalog.ProductSnapshot{Title: "edited library source"}
	item := collection.Item{ID: source.CollectionItemID, Revision: source.CollectionRevision + 1, Source: collection.Source{Kind: "own", ProductKey: current.Identity.ProductKey, PublicationID: current.PublicationID, Version: 2}}
	collections, err := collection.NewService(revisedCollectionFixture{item: item}, auth, uploadUnusedSources{})
	require.NoError(t, err)
	versions := retainedVersionFixture{original, current}
	collections.WithSnapshots(versions)
	sources := uploadSources{source: source}
	preparations, err := preparation.NewService(sources, collections, auth)
	require.NoError(t, err)
	selector, err := preparation.NewSourceSelector(preparations, collections, sources, versions)
	require.NoError(t, err)
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)})
	detail, err := collections.ReadItem(ctx, item.ID)
	require.NoError(t, err)
	require.Equal(t, "edited library source", detail.Product.Title)
	selected, err := selector.Select(ctx, source.ID)
	require.NoError(t, err)
	_, retained, snapshot, err := selected.Read(ctx)
	require.NoError(t, err)
	require.EqualValues(t, 1, retained.Source.Version)
	require.EqualValues(t, 1, snapshot.Version)
	require.Equal(t, "original draft source", snapshot.Snapshot.Title)
}

func (f selectedImageSourceFixture) Select(context.Context, string) (preparation.AuthorizedSource, error) {
	return f.source, nil
}

func TestSupplySetSourceReusesRetainedSourceOwnerAndLiveExecutionAuthorization(t *testing.T) {
	_, scope, records, _, _, _, auth := uploadFixture(t)
	original := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: records.saved.Source.Source.ProductKey}, PublicationID: records.saved.Source.Source.PublicationID, Version: 1, Snapshot: catalog.ProductSnapshot{Title: "Original", Images: []catalog.Image{{URL: "https://images.example/source.png"}}}}
	collections, err := collection.NewService(uploadCollections{}, auth, uploadUnusedSources{})
	require.NoError(t, err)
	sources := uploadSources{source: records.saved.Source}
	preparations, err := preparation.NewService(sources, collections, auth)
	require.NoError(t, err)
	selector, err := preparation.NewSourceSelector(preparations, collections, sources, uploadCatalog{original})
	require.NoError(t, err)
	selector, err = selector.WithExecution(auth, collection.ExecutionOwnerAuthority{Authorization: auth})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	ctx = authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)})
	reader := ImageSetSources{ExecutionSources: selector, ExecutionAuthorization: auth, Products: EffectiveProductReader{}}
	identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: scope.OrganizationID, UserID: scope.ActorID, MemberID: scope.MemberID, BusinessTaskID: records.saved.Source.ID}
	input := imageagent.PrepareImageSetInput{ContextID: records.saved.Source.ID, Target: imageagent.ImageTargetSelection{Platform: "product"}}
	result, err := reader.ReadImageSetSource(ctx, identity, input)
	require.NoError(t, err)
	require.Equal(t, records.saved.Source.Source.ProductKey, result.Source.ProductID)
	require.Equal(t, records.saved.Source.ID, result.Source.OperationID)
	require.Equal(t, records.saved.Source.Source.PublicationID, result.Source.OriginalPublicationID)
	require.Len(t, result.Catalog.Assets, 1)
	require.Equal(t, collection.StableID(scope.OrganizationID, records.saved.Source.Source.PublicationID, "source-image", result.Catalog.Assets[0].URL), result.Catalog.Assets[0].ID)
	selected, err := selector.SelectForExecution(ctx, scope, input.ContextID)
	require.NoError(t, err)
	selectionReader := SourceImageReader{Sources: selectedImageSourceFixture{selected}, Products: EffectiveProductReader{}, Authorization: auth}
	selection, err := selectionReader.ReadSourceSelection(ctx, asset.SourceSelectionRequest{ItemID: input.ContextID, OriginalPublicationID: original.PublicationID, OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"})
	require.NoError(t, err, "generic asset approval uses the same explicit source owner")
	require.Equal(t, "product", selection.TargetPlatform)
	require.Equal(t, result.Catalog.Assets[0].ID, selection.Images[0].ID)
	temuSelection, err := selectionReader.ReadSourceSelection(ctx, asset.SourceSelectionRequest{ItemID: input.ContextID, OriginalPublicationID: original.PublicationID, OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "temu"})
	require.NoError(t, err, "TEMU source approval must use the current source and original live authority")
	require.Equal(t, "temu", temuSelection.TargetPlatform)
	require.Equal(t, selection.Images, temuSelection.Images)
	auth.denied = true
	_, err = reader.ReadImageSetSource(ctx, identity, input)
	require.Error(t, err, "per-dispatch source permissions must be live")
	auth.denied = false
	identity.MemberID = "replaced-member"
	_, err = reader.ReadImageSetSource(ctx, identity, input)
	require.ErrorIs(t, err, imageagent.ErrIdentityRequired)
}

type deliveryManageFixture struct{ auth *uploadAuth }

func (a deliveryManageFixture) AuthorizeExecution(ctx context.Context, scope collection.Scope, permission string) error {
	if permission != preparation.PermissionManage {
		return preparation.ErrForbidden
	}
	return a.auth.AuthorizeExecution(ctx, scope, permission)
}

func TestFileDeliveryCanAuthorizeProductWithOnlyManagedUploads(t *testing.T) {
	_, scope, records, _, _, _, auth := uploadFixture(t)
	source := records.saved.Source
	original := catalog.PublishedSnapshot{
		Identity:      catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: source.Source.ProductKey},
		PublicationID: source.Source.PublicationID, Version: 1,
		Snapshot: catalog.ProductSnapshot{Title: "Original", Images: []catalog.Image{{URL: "https://localhost:36520/source-media-assets/test/product-source/owner/hash"}}},
	}
	collections, err := collection.NewService(uploadCollections{}, auth, uploadUnusedSources{})
	require.NoError(t, err)
	sources := uploadSources{source: source}
	preparations, err := preparation.NewService(sources, collections, auth)
	require.NoError(t, err)
	selector, err := preparation.NewSourceSelector(preparations, collections, sources, uploadCatalog{original})
	require.NoError(t, err)
	selector, err = selector.WithExecution(auth, collection.ExecutionOwnerAuthority{Authorization: auth})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ctx = authidentity.WithAuthenticatedIdentity(ctx, authidentity.AuthenticatedIdentity{
		TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID,
		EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute),
	})
	reader := ImageSetSources{ExecutionSources: selector, ExecutionAuthorization: deliveryManageFixture{auth}, Products: EffectiveProductReader{}}
	identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: scope.OrganizationID,
		UserID: scope.ActorID, MemberID: scope.MemberID, BusinessTaskID: source.ID}
	input := imageagent.PrepareImageSetInput{ContextID: source.ID, Target: imageagent.ImageTargetSelection{Platform: "product"}}
	_, err = reader.ReadImageSetSource(ctx, identity, input)
	require.ErrorIs(t, err, imageagent.ErrRevisionConflict)
	delivery := reader.ForDeliveryWrite()
	result, err := delivery.ReadImageSetSource(ctx, identity, input)
	require.NoError(t, err)
	require.True(t, result.OwnProduct)
	require.Equal(t, source.Source.PublicationID, result.Source.OriginalPublicationID)
	require.Empty(t, result.Catalog.Assets)
	auth.denied = true
	_, err = delivery.ReadImageSetSource(ctx, identity, input)
	require.ErrorIs(t, err, preparation.ErrForbidden)
}
