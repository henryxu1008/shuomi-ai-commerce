package httpapi

import (
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection/intake"
	"github.com/stretchr/testify/require"
)

func TestGalleryDetailChoicesExcludePublishedCoverAndCurrentMainIndependently(t *testing.T) {
	publication := uuid.NewString()
	card := workstore.OwnDraftCard{
		Scope:  aiworkbench.Scope{OrganizationID: "tenant", ActorID: "user"},
		Member: "member", Conversation: uuid.NewString(), Message: uuid.NewString(),
	}
	current := collection.Source{PublicationID: publication, ProductKey: "synthetic-product", Version: 1}
	g := savedGallery{}
	product := catalog.ProductSnapshot{CategoryPath: []string{"slippers"}}
	proposal := intake.Proposal{}
	own := map[string]*asset.GalleryInput{}
	var photos []collection.OwnIntakeImage
	add := func(name, hash, use string, trace catalog.Trace) string {
		url := "https://gallery-origin.invalid/" + name + ".jpg"
		digest := strings.Repeat(hash, 64)
		g.Originals = append(g.Originals, url)
		photos = append(photos, collection.OwnIntakeImage{URL: url, Hash: digest})
		product.Images = append(product.Images, catalog.Image{URL: url, Trace: trace})
		proposal.Photos = append(proposal.Photos, intake.PhotoChoice{ID: digest, Use: use})
		own[url] = &asset.GalleryInput{OriginalID: collection.StableID("tenant", publication, "source-image", url), SHA256: digest}
		return url
	}
	cover := add("published-cover", "a", "common", catalog.Trace{})
	_ = add("cover-another-url", "a", "common", catalog.Trace{})
	planned := add("planned-main-different-from-cover", "b", "common", catalog.Trace{})
	_ = add("planned-main-another-url", "b", "common", catalog.Trace{})
	repeatCurrent := add("accepted-generated-main-same-bytes", "c", "common", catalog.Trace{})
	near := add("user-can-choose-this", "d", "common", catalog.Trace{})
	unreadable := add("missing-owner-proof", "e", "common", catalog.Trace{})
	_ = add("sku-only", "f", "variant", catalog.Trace{})
	_ = add("not-confirmed", "0", "common", catalog.Trace{NeedsReview: true})
	g.Shots = []savedShot{{Purpose: "product_identity", Decision: "recommend", Image: planned},
		{Purpose: "detail_closeup", Decision: "covered", Image: cover}}
	story, err := buildSavedStoryboard(card, current, product, cover, &g, photos, proposal)
	require.NoError(t, err)
	require.Nil(t, story.Slots[3].original)
	require.Len(t, story.detailOriginals, 3, "cover and planned main aliases, SKU-only and unconfirmed originals stay out")
	delete(own, unreadable)
	candidate := &asset.GalleryInput{OriginalID: own[planned].OriginalID, SHA256: own[repeatCurrent].SHA256,
		Candidate: &asset.GalleryCandidate{RunID: uuid.NewString(), PlanRevision: 1, Attempt: 1, SlotID: "product_identity",
			AssetID: "already-approved-candidate", ResultDigest: strings.Repeat("9", 64)}}
	src := asset.GallerySource{Scope: asset.GalleryScope{TenantID: "tenant", ActorID: "user", MemberID: "member", ConversationID: card.Conversation, MessageID: card.Message},
		ProductKey: current.ProductKey, ItemID: uuid.NewString(), PublicationID: publication, Version: 1}
	basis := galleryStoryboardBasis(src, story, own, map[string]*asset.GalleryInput{"product_identity": candidate})
	require.Equal(t, candidate, basis.Slots[0].Input)
	require.Nil(t, basis.Slots[3].Input)
	choices := basis.DetailChoices()
	require.Len(t, choices, 1, "exclude both a missing owner proof and bytes equal to the actual accepted generated main")
	require.Equal(t, near, choices[0].Image)
}
