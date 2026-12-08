package productsourcing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	s3 "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
	"image"
	"image/png"
	"testing"
)

func TestAnalysisReadsAuthorizedPublishedMediaWithoutWriteGrantOrPublicFallback(t *testing.T) {
	var b bytes.Buffer
	require.NoError(t, png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	raw := b.Bytes()
	h := sha256.Sum256(raw)
	hash := hex.EncodeToString(h[:])
	owner := collection.Scope{OrganizationID: "org", ActorID: "original-owner", MemberID: "original-member"}
	key := mediaKey(owner, collection.MediaIdentity{Hash: hash})
	storage := &mediaStorage{values: map[string]s3.ImmutableObjectPut{key: {Key: key, Data: raw, SizeBytes: int64(len(raw)), ContentType: "image/png"}}}
	ctx := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: "org", EffectiveOrganizationID: "org", UserID: "reader", EffectiveMemberID: "reader-member"})
	media := SourceMedia{Storage: storage}
	published := storage.PublicURL(key)
	metadata, err := media.ReadUploadedOriginal(ctx, "original-owner", published)
	require.NoError(t, err)
	require.Equal(t, asset.UploadedOriginal{Media: asset.ManualImageReference{Hash: hash, Bytes: int64(len(raw))}, Width: 2, Height: 2}, metadata)
	_, err = media.ReadUploadedOriginal(ctx, "wrong-owner", published)
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	_, err = media.ReadUploadedOriginal(ctx, "original-owner", "https://external.example/image.png")
	require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
	require.True(t, media.MatchesPublishedReference(ctx, "original-owner", published))
	require.False(t, media.MatchesPublishedReference(ctx, "wrong-owner", published))
	require.False(t, media.MatchesPublishedReference(ctx, "original-owner", "https://localhost:36520/"+key))
	otherOrg := authidentity.WithAuthenticatedIdentity(context.Background(), authidentity.AuthenticatedIdentity{TenantID: "other-org", EffectiveOrganizationID: "other-org", UserID: "reader", EffectiveMemberID: "reader-member"})
	require.False(t, media.MatchesPublishedReference(otherOrg, "original-owner", published))
	content, handled, err := (SourceMedia{Storage: storage}).ReadAuthorizedPublished(ctx, "original-owner", storage.PublicURL(key), 1024)
	require.NoError(t, err)
	require.True(t, handled)
	require.Equal(t, raw, content)
	require.Zero(t, storage.puts)
	_, handled, err = (SourceMedia{Storage: storage}).ReadAuthorizedPublished(ctx, "wrong-owner", storage.PublicURL(key), 1024)
	require.True(t, handled)
	require.Error(t, err)
	_, handled, err = (SourceMedia{}).ReadAuthorizedPublished(ctx, "original-owner", storage.PublicURL(key), 1024)
	require.True(t, handled)
	require.Error(t, err)
	_, handled, err = (SourceMedia{Storage: storage}).ReadAuthorizedPublished(ctx, "original-owner", "https://external.example/image.png", 1024)
	require.False(t, handled)
	require.NoError(t, err)
}

func TestReadApprovedManualMediaUsesDurableExecutionScope(t *testing.T) {
	ctx := context.Background()
	var pngImage bytes.Buffer
	require.NoError(t, png.Encode(&pngImage, image.NewRGBA(image.Rect(0, 0, 2, 2))))
	raw := pngImage.Bytes()
	digest := sha256.Sum256(raw)
	hash := hex.EncodeToString(digest[:])
	owner := collection.Scope{OrganizationID: "org", ActorID: "original-owner", MemberID: "original-member"}
	execution := collection.Scope{OrganizationID: "org", ActorID: "operator", MemberID: "operator-member"}
	key := mediaKey(owner, collection.MediaIdentity{Hash: hash})
	put := s3.ImmutableObjectPut{Key: key, Data: raw, SizeBytes: int64(len(raw)), ContentType: "image/png"}
	storage := &mediaStorage{values: map[string]s3.ImmutableObjectPut{key: put}}
	source := SourceMedia{Storage: storage}
	imageID, imageURL := "source-media-"+hash, storage.PublicURL(key)
	proof := asset.SourceApprovalProvenance{
		ActorID: owner.ActorID, MemberID: owner.MemberID, ReferenceHash: asset.ReferenceHash(imageID, imageURL),
		ManualMedia: &asset.ManualImageReference{Hash: hash, Bytes: int64(len(raw))},
	}
	approved := asset.ApprovedAsset{SourceAssetID: imageID, URL: imageURL, SourceApproval: &proof}
	got, err := source.ReadApprovedManualMedia(ctx, execution, approved, 1024)
	require.NoError(t, err)
	require.Equal(t, raw, got)

	other := execution
	other.OrganizationID = "other"
	_, err = source.ReadApprovedManualMedia(ctx, other, approved, 1024)
	require.ErrorIs(t, err, collection.ErrForbidden)
	proof.ManualMedia.Bytes++
	_, err = source.ReadApprovedManualMedia(ctx, execution, approved, 1024)
	require.ErrorIs(t, err, collection.ErrConflict)
	proof.ManualMedia.Bytes--
	put.Data = bytes.Clone(raw)
	put.Data[len(put.Data)-1] ^= 1
	storage.values[key] = put
	_, err = source.ReadApprovedManualMedia(ctx, execution, approved, 1024)
	require.ErrorIs(t, err, collection.ErrConflict)
	require.Zero(t, storage.puts)
}
