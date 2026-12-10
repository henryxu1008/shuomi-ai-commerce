package imageagentapp_test

import (
	"context"
	"testing"

	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

type deliveryPublication sourcing.PersistedPublication

func (p deliveryPublication) Read(_ context.Context, org, id string) (sourcing.PersistedPublication, error) {
	if p.Receipt.OrganizationID != org || p.Receipt.CatalogPublicationID != id {
		return sourcing.PersistedPublication{}, sourcing.ErrSourcePublicationNotFound
	}
	return sourcing.PersistedPublication(p), nil
}

func TestImageDeliveryReadsExactSupplySourceIdentity(t *testing.T) {
	const uploaded = "https://localhost:36520/source-media-assets/source-media-trial/product-source/owned/hash"
	published := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: "org", ProductKey: "own-fixture"},
		Version: 3, PublicationID: "publication", Snapshot: catalog.ProductSnapshot{Images: []catalog.Image{{URL: uploaded}, {URL: "https://localhost:36520/unmanaged.png"}}}}
	source := asset.SourceSelection{TenantID: "org", ActorID: "actor", MemberID: "member", ItemID: "source", ProductKey: "own-fixture",
		OriginalPublicationID: "publication", OriginalSnapshotVersion: 3, EffectiveCatalogVersion: 3, OwnProduct: true,
		TargetPlatform: "product", ContextKind: "supply"}
	originals := listingapp.SourceImages(published)
	reader := imageapp.DeliveryMaterials{
		Publications: deliveryPublication{Receipt: sourcing.PublicationReceipt{OrganizationID: "org", ActorID: "actor", ProductKey: "own-fixture",
			CatalogVersion: 3, CatalogPublicationID: "publication", Producer: sourcing.ProducerDescriptor{Kind: "own_product", Version: "v1"}},
			Snapshot: published.Snapshot},
		IdentifyOriginals: listingapp.SourceImages,
		OwnedReference: func(_ context.Context, actor, rawURL string) bool {
			return actor == "actor" && rawURL == uploaded
		},
		OwnedSource: func(_ context.Context, actor, rawURL string, maximum int64) ([]byte, bool, error) {
			require.Equal(t, "actor", actor)
			if rawURL != uploaded {
				return nil, false, nil
			}
			require.EqualValues(t, 3<<20, maximum)
			return []byte("verified own original"), true, nil
		},
		ExternalSource: func(context.Context, imageagent.AuthorizedAsset, int64) ([]byte, error) {
			t.Fatal("managed image must not fall back to external reader")
			return nil, nil
		},
	}
	managed, err := reader.ManagedOriginals(t.Context(), source)
	require.NoError(t, err)
	require.Equal(t, originals[:1], managed)
	content, err := reader.ReadDeliveryMaterial(t.Context(), source, asset.DeliveryMaterial{SourceID: originals[0].ID})
	require.NoError(t, err)
	require.Equal(t, "verified own original", string(content))
	_, err = reader.ReadDeliveryMaterial(t.Context(), source, asset.DeliveryMaterial{SourceID: "other"})
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	_, err = reader.ReadDeliveryMaterial(t.Context(), source, asset.DeliveryMaterial{SourceID: originals[1].ID})
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	wrongVersion := source
	wrongVersion.OriginalSnapshotVersion++
	_, err = reader.ManagedOriginals(t.Context(), wrongVersion)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	_, err = reader.ReadDeliveryMaterial(t.Context(), wrongVersion, asset.DeliveryMaterial{SourceID: originals[0].ID})
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	source.ActorID = "other"
	_, err = reader.ManagedOriginals(t.Context(), source)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	_, err = reader.ReadDeliveryMaterial(t.Context(), source, asset.DeliveryMaterial{SourceID: originals[0].ID})
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
}

func TestReusableDeliveryReadsOnlySharedOriginalsFromTheAuthorizedPublication(t *testing.T) {
	const primary = "https://images.example.org/shared-a.png"
	const wrongVariant = "https://images.example.org/red-only.png"
	const private = "https://example.org/source-media/product-source/shared-b.png"
	const unauthorized = "https://images.example.org/unlisted.png"
	published := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: "org", ProductKey: "product"},
		Version: 4, PublicationID: "publication", Snapshot: catalog.ProductSnapshot{
			Images:   []catalog.Image{{URL: primary}, {URL: unauthorized}, {URL: private}},
			Variants: []catalog.Variant{{Images: []catalog.Image{{URL: wrongVariant}}}},
		}}
	originals := listingapp.SourceImages(published)
	materials := imageapp.DeliveryMaterials{
		Publications: deliveryPublication{Receipt: sourcing.PublicationReceipt{OrganizationID: "org", ActorID: "actor", ProductKey: "product",
			CatalogVersion: 4, CatalogPublicationID: "publication", Producer: sourcing.ProducerDescriptor{Kind: "own_product", Version: "v1"}}, Snapshot: published.Snapshot},
		IdentifyOriginals: listingapp.SourceImages,
		OwnedReference: func(_ context.Context, actor, url string) bool {
			return actor == "actor" && url == private
		},
		ExternalSource: func(context.Context, imageagent.AuthorizedAsset, int64) ([]byte, error) {
			t.Fatal("planning material selection must not fetch image bytes")
			return nil, nil
		},
	}
	source := asset.SourceSelection{TenantID: "org", ActorID: "actor", MemberID: "member", ProductKey: "product",
		OriginalPublicationID: "publication", OriginalSnapshotVersion: 4, EffectiveCatalogVersion: 4,
		Images: []asset.SourceImage{originals[3], originals[0]}}
	result, err := materials.ReadReusableDeliveryMaterials(t.Context(), source, asset.DeliveryReuseOriginals)
	require.NoError(t, err)
	require.Equal(t, []asset.DeliveryMaterial{{SourceID: originals[0].ID}, {SourceID: originals[2].ID}}, result)

	source.ProductKey = "another-product"
	_, err = materials.ReadReusableDeliveryMaterials(t.Context(), source, asset.DeliveryReuseOriginals)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
}
