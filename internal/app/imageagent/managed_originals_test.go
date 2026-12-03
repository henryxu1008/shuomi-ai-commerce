package imageagentapp_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"testing"

	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/sourcing"
	"github.com/stretchr/testify/require"
)

func TestManagedGenerationOriginalsUseExactPublishedBytes(t *testing.T) {
	const front = "https://storage.test/product-source/front"
	const side = "https://storage.test/product-source/side"
	bound := imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceListing, OwnProduct: true,
		OperationID: "operation", ProductID: "fixture", OriginalPublicationID: "publication", OriginalVersion: 3, EffectiveVersion: 3}
	identity := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol,
		TenantID: "org", UserID: "actor", MemberID: "member", BusinessTaskID: bound.OperationID}
	ctx := authidentity.WithAuthenticatedIdentity(t.Context(), authidentity.AuthenticatedIdentity{
		TenantID: "org", EffectiveOrganizationID: "org", UserID: "actor", EffectiveMemberID: "member"})
	published := catalog.PublishedSnapshot{Identity: catalog.SnapshotIdentity{TenantID: "org", ProductKey: "fixture"},
		Version: 3, PublicationID: "publication", Snapshot: catalog.ProductSnapshot{Images: []catalog.Image{{URL: front}, {URL: side}}}}
	frames := map[string][]byte{}
	for i, location := range []string{front, side} {
		var encoded bytes.Buffer
		require.NoError(t, png.Encode(&encoded, image.NewNRGBA(image.Rect(0, 0, 48+i, 48))))
		frames[location] = encoded.Bytes()
	}
	media := imageapp.ManagedOriginals{Publications: deliveryPublication{Receipt: sourcing.PublicationReceipt{
		OrganizationID: "org", ActorID: "actor", ProductKey: "fixture", CatalogVersion: 3, CatalogPublicationID: "publication",
		Producer: sourcing.ProducerDescriptor{Kind: "own_product", Version: "v1"}}, Snapshot: published.Snapshot},
		IdentifyOriginals: listingapp.SourceImages,
		OwnedReference: func(_ context.Context, actor, location string) (bool, bool) {
			return true, actor == "actor" && frames[location] != nil
		},
		OwnedSource: func(_ context.Context, actor, location string, maximum int64) ([]byte, bool, error) {
			require.Equal(t, "actor", actor)
			require.LessOrEqual(t, maximum, int64(3<<20))
			return frames[location], frames[location] != nil, nil
		},
	}
	originals := listingapp.SourceImages(published)
	managed, err := media.Catalog(ctx, identity, bound, originals)
	require.NoError(t, err)
	require.Len(t, managed, 2)
	for _, original := range originals {
		entry := managed[original.ID]
		require.Empty(t, entry.URL)
		require.Equal(t, original.ReferenceHash, entry.ManagedProductOriginalDigest())
		data, err := media.Read(ctx, identity, bound, entry, 8<<20)
		require.NoError(t, err)
		require.Equal(t, frames[original.URL], data)
	}
	wrongMember := identity
	wrongMember.MemberID = "other"
	_, err = media.Read(ctx, wrongMember, bound, managed[originals[0].ID], 3<<20)
	require.ErrorIs(t, err, imageagent.ErrIdentityRequired)
	wrongVersion := bound
	wrongVersion.OriginalVersion--
	_, err = media.Read(ctx, identity, wrongVersion, managed[originals[0].ID], 3<<20)
	require.Error(t, err)
	forged := imageagent.ManagedProductOriginal(originals[0].ID, fmt.Sprintf("%x", sha256.Sum256([]byte("other reference"))), 48, 48)
	_, err = media.Read(ctx, identity, bound, forged, 3<<20)
	require.ErrorIs(t, err, imageagent.ErrRevisionConflict)
}
