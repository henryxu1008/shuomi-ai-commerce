package httpapi

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"image"
	"image/png"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

func openDirectGoalChat(t *testing.T, s *httptest.Server) string {
	t.Helper()
	body := workbenchCreateFixtureBody(t, s, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	var opened struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", workbenchChatBase, uuid.NewString(), json.RawMessage(body), 200), &opened))
	return opened.Conversation.ID
}
func (f *titleToShopifyFixture) checkDirectManagedPhoto(t *testing.T, a *aiWorkbenchApplication, s *httptest.Server) {
	t.Helper()
	auth := titleListingAuth{collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}}
	media := productsourcing.SourceMedia{Authorization: auth, Storage: f.directMedia.Storage}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 48, 64))))
	sum := sha256.Sum256(buf.Bytes())
	hash := hex.EncodeToString(sum[:])
	saved, err := media.Upload(f.ctx, collection.MediaIdentity{Hash: hash, Bytes: int64(buf.Len())}, buf.Bytes())
	require.NoError(t, err)
	item, err := f.collections.Mutate(f.ctx, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Managed photo fixture", Images: []string{saved.URL}}})
	require.NoError(t, err)
	chat := openDirectGoalChat(t, s)
	goal := f.startSyntheticGoal(t, a, s, chat, aiworkbench.TaskSelection{Subject: aiworkbench.Subject{ID: item.ItemID}})
	path := workbenchChatBase + "/" + chat + "/listing/goals/" + goal.id + "/image/"
	raw := titleListingHTTP(t, s, "GET", path+"originals", "", nil, 200)
	require.NotContains(t, string(raw), saved.URL)
	var v directPhotos
	require.NoError(t, json.Unmarshal(raw, &v))
	require.Equal(t, "originals", v.State, v.Reason)
	require.Len(t, v.Originals, 1)
	p := v.Originals[0]
	uri, err := url.ParseRequestURI(p.URL)
	require.NoError(t, err)
	require.Equal(t, "/api/workbench/collections/items/"+item.ItemID+"/images/originals/"+p.ID, uri.Path)
	require.Equal(t, "商品原图 1", p.Label)
	require.EqualValues(t, 1, v.ItemVersion)
	require.Len(t, uri.Query(), 3)
	require.Equal(t, "1", uri.Query().Get("effectiveCatalogVersion"))
	require.Equal(t, "1", uri.Query().Get("originalCatalogVersion"))
	require.True(t, acquisitionHTTPUUID(uri.Query().Get("publicationId")))
	// A private object with extra fields would bypass the bounded UI contract.
	require.JSONEq(t, string(mustEncodeGoalFixture(t, map[string]any{"itemVersion": v.ItemVersion, "state": "originals", "originals": []map[string]string{{"id": p.ID, "label": p.Label, "url": p.URL, "selectionDigest": p.SelectionDigest}}})), string(raw))
	require.Regexp(t, "^[0-9a-f]{64}$", p.SelectionDigest)
	// This is the protected Go endpoint backing the BFF URL, not a test file URL.
	preview := strings.Replace(p.URL, "/api/workbench/", "/api/v1/workbench/", 1)
	require.Equal(t, buf.Bytes(), titleListingHTTP(t, s, "GET", preview, "", nil, 200))
	f.snapshots.headUnknown.Store(true)
	require.NotEqual(t, buf.Bytes(), titleListingHTTP(t, s, "GET", preview, "", nil, 409))
	f.snapshots.headUnknown.Store(false)
	code, data, e := acquisitionHTTPRequest(s, "GET", preview, "admin2", "A", "", "")
	require.NoError(t, e)
	require.Contains(t, []int{403, 404}, code)
	require.NotEqual(t, buf.Bytes(), data)
	key := uuid.NewString()
	result := titleListingHTTP(t, s, "POST", path+"adopt-original", key, directSelection(v), 200)
	require.NotContains(t, string(result), saved.URL)
	require.Equal(t, "approved", directPhotoView(t, s, path).State)
	detail, err := f.collections.ReadItem(f.ctx, item.ItemID)
	require.NoError(t, err)
	actual, err := f.listing.Assets.GetApprovedInventory(f.ctx, asset.InventoryScope{TenantID: "B", ProductKey: detail.Item.Source.ProductKey, TargetPlatform: "product", SourceSnapshotVersion: 1})
	require.NoError(t, err)
	require.Len(t, actual.Assets, 1)
	main := actual.Assets[0]
	require.Equal(t, asset.RoleMain, main.Role)
	require.Nil(t, main.GenerationEvidence)
	require.NotNil(t, main.SourceApproval)
	require.NotNil(t, main.SourceApproval.ManualMedia)
	require.Equal(t, hash, main.SourceApproval.ManualMedia.Hash)
	require.EqualValues(t, buf.Len(), main.SourceApproval.ManualMedia.Bytes)
	require.Equal(t, "source-media-"+hash, main.SourceAssetID)
	require.Equal(t, 48, main.Width)
	require.Equal(t, 64, main.Height)
	// Store the byte digest only as private-media provenance, never as a URL digest.
	require.Equal(t, asset.ReferenceHash(main.SourceAssetID, main.URL), main.SourceApproval.ReferenceHash)
	require.NotEqual(t, hash, main.SourceApproval.ReferenceHash)
	require.False(t, strings.Contains(string(result), hash))
}

func (f *titleToShopifyFixture) installDirectPhotoReader(t *testing.T, a *aiWorkbenchApplication) {
	t.Helper()
	f.directMedia = &collectionSourceMediaDependencies{Storage: &ownIntakeFixtureMedia{objects: map[string]s3.ImmutableObjectPut{}}}
	auth := titleListingAuth{collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}}
	var err error
	f.directPreview, err = a.composeGoalOriginals(f.ownerDB, f.directMedia, auth, "")
	require.NoError(t, err)
	require.NotNil(t, f.directPreview)
	f.listing.Approvals.WithUploadedOriginals(f.directMedia.readUploadedOriginal, f.imageSources.RequireCurrentUploadedOriginal)
}
