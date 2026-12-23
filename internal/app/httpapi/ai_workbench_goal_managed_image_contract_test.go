package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/s3"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

// Exercise the managed source owner instead of constructing a plausible choice response.
// Storage bytes and the account are synthetic; the publication, permissions, ordinary
// Chat message, item selection and GET are the same production owners as the public flow.
func (f *titleToShopifyFixture) checkManagedGoalImageContract(t *testing.T, a *aiWorkbenchApplication, s *httptest.Server, own listingapp.OwnProductImageSources, readers imageapp.ImageSetSourceRouter, raw []byte) {
	t.Helper()
	auth := titleListingAuth{collection.Scope{OrganizationID: "B", ActorID: "admin", MemberID: "member-B-admin"}}
	media := productsourcing.SourceMedia{Authorization: auth, Storage: &ownIntakeFixtureMedia{objects: map[string]s3.ImmutableObjectPut{}}}
	sh := sha256.Sum256(raw)
	stored, err := media.Upload(f.ctx, collection.MediaIdentity{Hash: hex.EncodeToString(sh[:]), Bytes: int64(len(raw))}, raw)
	require.NoError(t, err)
	require.NotEmpty(t, stored.URL)
	saved, err := f.collections.Mutate(f.ctx, uuid.NewString(), collection.Mutation{Action: "create_product", Product: &collection.OwnProduct{Title: "Managed fixture bottle", Images: []string{stored.URL}}})
	require.NoError(t, err)
	require.NotEmpty(t, saved.ItemID)
	pub, err := newOwnProductHistoryReader(f.ownerDB)
	require.NoError(t, err)
	own.Managed = &imageapp.ManagedOriginals{Publications: pub, IdentifyOriginals: listingapp.SourceImages, OwnedReference: media.ClassifyPublishedReference, OwnedSource: media.ReadAuthorizedPublished}
	identity := authidentity.AuthenticatedIdentity{TenantID: "B", EffectiveOrganizationID: "B", UserID: "admin", EffectiveMemberID: "member-B-admin"}
	ctx := authidentity.WithAuthenticatedIdentity(f.ctx, identity)
	id := imageagent.ExecutionIdentity{ScopeProtocol: imageagent.OrganizationScopeProtocol, TenantID: "B", UserID: "admin", MemberID: "member-B-admin", BusinessTaskID: saved.ItemID}
	subject, err := own.ReadImageSetSource(ctx, id, imageagent.PrepareImageSetInput{ContextKind: imageagent.ImageSourceOwnProduct, ContextID: saved.ItemID, OriginalCatalogVersion: 1, EffectiveCatalogVersion: 1, Target: imageagent.ImageTargetSelection{Platform: "product"}, DescribeOriginalSource: true, ListManagedOriginals: true})
	require.NoError(t, err)
	require.Len(t, subject.Catalog.Assets, 1)
	original := subject.Catalog.Assets[0]
	require.NotEmpty(t, original.ManagedProductOriginalDigest())
	require.Empty(t, original.URL)
	// Preparation and command binding store the authorized ownership separately.
	bound := subject.Source
	bound.OwnProduct = subject.OwnProduct
	material, err := own.Managed.Read(ctx, id, bound, original, 4<<20)
	require.NoError(t, err)
	require.Equal(t, raw, material)
	wrong := id
	wrong.MemberID = "other-member"
	_, err = own.Managed.Read(ctx, wrong, bound, original, 4<<20)
	require.ErrorIs(t, err, imageagent.ErrIdentityRequired)
	installed := a.messageListings.contentImages.readSources
	readers.OwnProduct = own
	a.messageListings.contentImages.readSources = readers
	defer func() { a.messageListings.contentImages.readSources = installed }()
	create := workbenchCreateFixtureBody(t, s, "admin", "B", aiworkbench.ScopeSelection{Kind: "general"}, false)
	var ordinary struct{ Conversation aiworkbench.Conversation }
	require.NoError(t, json.Unmarshal(titleListingHTTP(t, s, "POST", workbenchChatBase, uuid.NewString(), json.RawMessage(create), 200), &ordinary))
	goal := f.startSyntheticGoal(t, a, s, ordinary.Conversation.ID, aiworkbench.TaskSelection{Subject: aiworkbench.Subject{ID: saved.ItemID}})
	path := workbenchChatBase + "/" + ordinary.Conversation.ID + "/listing/goals/" + goal.id + "/image/status"
	body := titleListingHTTP(t, s, "GET", path, "", nil, 200)
	require.NotContains(t, string(body), stored.URL)
	var view goalEditView
	require.NoError(t, json.Unmarshal(body, &view))
	require.Equal(t, "choose", view.State)
	require.Len(t, view.Originals, 1)
	require.Len(t, view.Options, 1)
	require.Equal(t, original.ID, view.Originals[0].ID)
	require.NotEmpty(t, view.Originals[0].Label)
	expectPath := "/api/workbench/collections/items/" + saved.ItemID + "/images/originals/" + original.ID
	parsed, err := url.ParseRequestURI(view.Originals[0].URL)
	require.NoError(t, err)
	require.Equal(t, expectPath, parsed.Path)
	require.Equal(t, subject.Source.OriginalPublicationID, parsed.Query().Get("publicationId"))
	compareGoalManagedChoose(t, body)
}

func compareGoalManagedChoose(t *testing.T, body []byte) {
	t.Helper()
	path := filepath.Join("..", "..", "..", "web", "listingkit-ui", "e2e", "fixtures", "listing-goal-managed-choose.json")
	// Frozen from this Go HTTP endpoint; Edge/BFF consumes the same response.
	fixture, err := os.ReadFile(path)
	require.NoError(t, err)
	normalized := func(raw []byte) string {
		var v goalEditView
		require.NoError(t, json.Unmarshal(raw, &v))
		require.Len(t, v.Originals, 1)
		require.Len(t, v.Options, 1)
		im := v.Originals[0]
		uri, err := url.ParseRequestURI(im.URL)
		require.NoError(t, err)
		parts := strings.Split(uri.Path, "/")
		require.Len(t, parts, 9)
		require.Equal(t, im.ID, parts[8])
		require.NoError(t, uuid.Validate(parts[5]))
		require.NoError(t, uuid.Validate(im.ID))
		pub := uri.Query().Get("publicationId")
		require.NoError(t, uuid.Validate(pub))
		option, err := hex.DecodeString(v.Options[0].ID)
		require.NoError(t, err)
		require.Len(t, option, 32)
		// No normalization of shape, labels or URLs except the identities minted for this run.
		return strings.NewReplacer(parts[5], "ITEM", pub, "PUBLICATION", im.ID, "ORIGINAL", v.Options[0].ID, "OPTION").Replace(string(raw))
	}
	require.JSONEq(t, normalized(fixture), normalized(body))
}
