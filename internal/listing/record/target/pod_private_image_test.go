package target

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"github.com/stretchr/testify/require"
)

type podTargetStore struct {
	binding storecenter.ProductMerchantBinding
}

func (s podTargetStore) ShopifyTargetBinding(_ context.Context, owner collection.Scope, id string) (storecenter.ProductMerchantBinding, error) {
	if id != s.binding.StoreID || owner.OrganizationID != s.binding.OrganizationID {
		return storecenter.ProductMerchantBinding{}, ErrForbidden
	}
	return s.binding, nil
}
func TestPODTargetReadsApprovedPrivateImageFromOriginalVersion(t *testing.T) {
	scope := collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	authority := targetAuth{scope}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: scope.OrganizationID, EffectiveOrganizationID: scope.OrganizationID, UserID: scope.ActorID, EffectiveMemberID: scope.MemberID, TokenExpiresAt: time.Now().Add(time.Minute)})
	collections, e := collection.NewService(targetCollectionRepo{}, authority, targetUnusedSources{})
	require.NoError(t, e)
	productKey := "user_input:" + collection.PODShopifyDraftSourcePlatform + ":" + uuid.NewString()
	source := preparation.SourceItem{ID: uuid.NewString(), PreparationID: uuid.NewString(), CollectionItemID: uuid.NewString(), CollectionRevision: 1, Source: collection.Source{ProductKey: productKey, PublicationID: uuid.NewString(), Version: 1, Kind: "own"}}
	repo := targetPrepRepo{source: source}
	prep, e := preparation.NewService(repo, collections, authority)
	require.NoError(t, e)
	original := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: scope.OrganizationID, ProductKey: productKey}, PublicationID: source.Source.PublicationID, Version: 1, Snapshot: catalog.ProductSnapshot{Title: "T-shirt", Variants: []catalog.Variant{{SourceID: "tee-m", SKU: "TEE-M", Attributes: []catalog.Attribute{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "M"}}}}}}
	selections, e := preparation.NewSourceSelector(prep, collections, repo, targetCatalog{original})
	require.NoError(t, e)
	merchant := storecenter.ProductMerchantBinding{Platform: storecenter.PlatformShopify, Site: "shopify", OrganizationID: scope.OrganizationID, StoreID: uuid.NewString(), ApplicationID: "gid://shopify/App/812", ApplicationRevision: "shopify-admin-2026-10", Shopify: storecenter.ShopifyMerchantBinding{ShopKey: uuid.NewString(), Currency: "USD"}, StoreVersion: 1, ConnectionRevision: 1, SupplierIdentityHash: collection.Digest("fixture shop")}
	records := &targetRecords{values: map[string]TargetReceipt{}, hashes: map[string]string{}}
	refs := 0
	changeAfterRead := false
	approval := PODPrivateMainImage{Owner: scope, OperationID: uuid.NewString(), PublicationID: original.PublicationID, Version: 1, ProductKey: productKey, FinishedDigest: collection.Digest("finished"), SHA256: collection.Digest("private-image"), ApprovalID: uuid.NewString(), ArtifactID: uuid.NewString(), Slot: "main", MIME: "image/png", Size: 1234, ApprovedPrice: "19.95", ApprovedCurrency: "USD"}
	input := TargetInput{SourceID: source.ID, StoreID: merchant.StoreID, EffectiveVersion: 1, Shopify: &shopify.Input{Currency: "USD", Prices: []string{"19.95"}}}
	deps := TargetDependencies{Sources: selections, Products: OriginalTargetProduct{}, Assets: targetAssets{}, Rules: targetRules{}, Records: records, Images: targetTestImages{}, Authorizer: authority, ShopifyStores: podTargetStore{merchant}}
	none, e := NewTargetService(deps)
	require.NoError(t, e)
	_, e = none.Create(ctx, uuid.NewString(), input)
	require.ErrorIs(t, e, ErrNotReady)
	deps.PODPrivateImage = func(_ context.Context, owner collection.Scope, s preparation.SourceItem, p catalog.PublishedSnapshot) (PODPrivateMainImage, error) {
		require.Equal(t, scope, owner)
		require.Equal(t, source, s)
		require.Equal(t, original.PublicationID, p.PublicationID)
		require.EqualValues(t, 1, p.Version)
		refs++
		result := approval
		if changeAfterRead && refs > 1 {
			result.ApprovalID = uuid.NewString()
		}
		return result, nil
	}
	service, e := NewTargetService(deps)
	require.NoError(t, e)
	k := uuid.NewString()
	saved, e := service.Create(ctx, k, input)
	require.NoError(t, e)
	require.Equal(t, &approval, saved.Record.PODPrivateMainImage)
	require.Empty(t, saved.Record.Shopify.Images)
	require.True(t, PublicationReady(saved.Record))
	require.Equal(t, 2, refs, "rules capture and target commit recheck")
	replay, e := service.Create(ctx, k, input)
	require.NoError(t, e)
	require.True(t, replay.Replayed)
	require.Equal(t, 2, refs, "original receipt read does not access private storage again")
	wrongAmount := input
	wrongAmount.Shopify = &shopify.Input{Currency: "USD", Prices: []string{"3.99"}}
	_, e = service.Create(ctx, uuid.NewString(), wrongAmount)
	require.ErrorIs(t, e, ErrNotReady)
	refs = 0
	changeAfterRead = true
	_, e = service.Create(ctx, uuid.NewString(), input)
	require.ErrorIs(t, e, ErrConflict)
	require.Equal(t, 1, records.writes)
}
