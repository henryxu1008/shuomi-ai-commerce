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
	published := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: "org", ProductKey: "own-fixture"},
		Version: 3, PublicationID: "publication", Snapshot: catalog.ProductSnapshot{Images: []catalog.Image{{URL: "https://example.test/photo.jpg"}}}}
	source := asset.SourceSelection{TenantID: "org", ActorID: "actor", MemberID: "member", ItemID: "source", ProductKey: "own-fixture",
		OriginalPublicationID: "publication", OriginalSnapshotVersion: 3, EffectiveCatalogVersion: 3, OwnProduct: true,
		TargetPlatform: "product", ContextKind: "supply", Images: listingapp.SourceImages(published)}
	reader := imageapp.DeliveryMaterials{
		Publications: deliveryPublication{Receipt: sourcing.PublicationReceipt{OrganizationID: "org", ActorID: "actor", ProductKey: "own-fixture",
			CatalogVersion: 3, CatalogPublicationID: "publication", Producer: sourcing.ProducerDescriptor{Kind: "own_product", Version: "v1"}},
			Snapshot: published.Snapshot},
		IdentifyOriginals: listingapp.SourceImages,
		OwnedSource: func(_ context.Context, actor, rawURL string, maximum int64) ([]byte, bool, error) {
			require.Equal(t, "actor", actor)
			require.Equal(t, "https://example.test/photo.jpg", rawURL)
			require.EqualValues(t, 3<<20, maximum)
			return []byte("verified own original"), true, nil
		},
		ExternalSource: func(context.Context, imageagent.AuthorizedAsset, int64) ([]byte, error) {
			t.Fatal("managed image must not fall back to external reader")
			return nil, nil
		},
	}
	content, err := reader.ReadDeliveryMaterial(t.Context(), source, asset.DeliveryMaterial{SourceID: source.Images[0].ID})
	require.NoError(t, err)
	require.Equal(t, "verified own original", string(content))
	_, err = reader.ReadDeliveryMaterial(t.Context(), source, asset.DeliveryMaterial{SourceID: "other"})
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	source.ActorID = "other"
	_, err = reader.ReadDeliveryMaterial(t.Context(), source, asset.DeliveryMaterial{SourceID: source.Images[0].ID})
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
}
