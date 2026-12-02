package productsourcing

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	s3 "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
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
