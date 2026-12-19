package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/aiworkbench"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	listingapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/listing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/app/productsourcing"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	workstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/aiworkbench"
	assetstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

// The original proposal/save, Catalog versions and object media in the
// existing offline integration fixture are real owners. This substitutes
// only the input to the business selection port, not the Chat/proof adapter.
type galleryOwnSelection struct{ selection asset.SourceSelection }

func (f galleryOwnSelection) ReadSourceSelection(_ context.Context, in asset.SourceSelectionRequest) (asset.SourceSelection, error) {
	s := f.selection
	if in.ContextKind != s.ContextKind || in.ItemID != s.ItemID || in.OriginalPublicationID != s.OriginalPublicationID ||
		in.OriginalSnapshotVersion != s.OriginalSnapshotVersion || in.EffectiveCatalogVersion != s.EffectiveCatalogVersion ||
		in.TargetPlatform != "product" || in.ApplyReceiptID != "" {
		return asset.SourceSelection{}, asset.ErrGalleryChanged
	}
	return s, nil
}
func checkGalleryOriginalOwnerProof(t *testing.T, chat *aiWorkbenchApplication, fixture *titleToShopifyFixture, media productsourcing.SourceMedia,
	conversation, message string, saved ownIntakeView, input ownIntakeInput) {
	t.Helper()
	scope := asset.GalleryScope{TenantID: "B", ActorID: "admin", MemberID: "member-B-admin", ConversationID: conversation, MessageID: message}
	ctx := authidentity.WithAuthenticatedIdentity(fixture.ctx, authidentity.AuthenticatedIdentity{TenantID: "B", UserID: "admin",
		HomeOrganizationID: "A", EffectiveOrganizationID: "B", EffectiveMemberID: "member-B-admin", TokenExpiresAt: time.Now().Add(time.Minute)})
	ctx, err := (productReviewCapabilityBinder{}).Bind(ctx, "Bearer admin")
	require.NoError(t, err)
	item, err := fixture.collections.ReadItem(ctx, saved.ItemID)
	require.NoError(t, err)
	pub, err := newOwnProductHistoryReader(fixture.ownerDB)
	require.NoError(t, err)
	fixture.collections.WithOwnHistory(pub)
	src := item.Item.Source
	selection := galleryOwnSelection{asset.SourceSelection{TenantID: "B", ActorID: "admin", MemberID: "member-B-admin",
		ContextKind: asset.ImageDeliveryCollectionSource, ItemID: item.Item.ID, ProductKey: src.ProductKey,
		OriginalPublicationID: src.PublicationID, OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product", OwnProduct: true}}
	engine := chatGalleryProofs{workbench: chat, collection: fixture.collections, materials: imageapp.DeliveryMaterials{
		Sources: selection, WriteSources: selection, Publications: pub, IdentifyOriginals: listingapp.SourceImages,
		LocalAdmission: func(context.Context, asset.SourceSelection) error { return nil },
		OwnedSource:    media.ReadAuthorizedPublished, OwnedReference: media.MatchesPublishedReference,
	}}
	owner := aiworkbench.Scope{OrganizationID: scope.TenantID, ActorID: scope.ActorID}
	for _, permit := range []string{authz.PermissionWorkbenchChatRead, authz.PermissionWorkbenchCollectionRead, authz.PermissionImageAgentRead,
		authz.PermissionWorkbenchChatUse, authz.PermissionWorkbenchCollectionManage, authz.PermissionImageAgentWrite} {
		_, err := chat.scopeIdentity(ctx, owner, permit)
		require.NoError(t, err, "test principal's existing permission: %s", permit)
	}
	chatRecord, err := chat.store.Get(ctx, owner, scope.ConversationID)
	require.NoError(t, err)
	require.True(t, messageListingConversation(chatRecord), "fixture uses an eligible underlying conversation")
	proofRecord, err := chat.store.ReadOwnIntake(ctx, owner, scope.ConversationID, scope.MessageID, scope.MemberID)
	require.NoError(t, err)
	require.NotNil(t, proofRecord)
	original, err := chat.readOwnIntakeProof(ctx, *proofRecord)
	require.NoError(t, err)
	require.NotNil(t, original.Item)
	version, err := fixture.collections.ReadOwnVersion(ctx, saved.ItemID, 1)
	require.NoError(t, err)
	require.Equal(t, original.Receipt.OperationID, version.Version.PublicationID)
	basis, err := engine.ResolveGallerySources(ctx, scope)
	require.NoError(t, err)
	require.Equal(t, scope, basis.Source.Scope)
	require.Equal(t, saved.Scene.PublicationID, basis.Source.PublicationID)
	require.Len(t, basis.Slots, 5)
	main := basis.Slots[0]
	require.NotNil(t, main.Input)
	require.Nil(t, main.Input.Candidate)
	require.Nil(t, basis.Slots[1].Input, "a recommended scene without accepted run must remain missing")
	if story := saved.Scene.Gallery.Storyboard; story != nil {
		require.Equal(t, imageagent.StoryboardStorage, story.Family)
		require.Equal(t, imageagent.GalleryStoryboardVersion, story.Policy)
		require.Equal(t, basis.StoryboardDigest, story.Digest)
		require.Equal(t, "In context", basis.Slots[1].LayoutTitle)
		require.Equal(t, []asset.GalleryFact{{Label: "Width", Value: "42 cm"}}, basis.Slots[4].Facts)
		require.NotNil(t, basis.Slots[4].Input)
		require.Equal(t, saved.Scene.PlanKey, ownIntakeSceneKey(workstore.OwnDraftCard{Scope: owner, Member: scope.MemberID, Conversation: conversation, Message: message}, proofRecord.Key, src.PublicationID, story.Policy+"/prepare"))
		chat.storyboardSupply = fixture.listing.Preparations
		batch, e := fixture.collections.ReadBatch(ctx, item.Item.BatchID)
		require.NoError(t, e)
		transferInput := preparation.TransferInput{BatchID: batch.ID, ExpectedRevision: batch.Revision, ItemIDs: []string{item.Item.ID}}
		transfer, e := chat.storyboardSupply.Transfer(ctx, saved.Scene.TransferKey, transferInput)
		require.NoError(t, e)
		bound, e := chat.storyboardSupply.ListSources(ctx, transfer.Preparation.ID, preparation.Query{Limit: 2})
		require.NoError(t, e)
		require.Len(t, bound.Items, 1)
		other, e := chat.storyboardSupply.Transfer(ctx, uuid.NewString(), transferInput)
		require.NoError(t, e)
		otherBound, e := chat.storyboardSupply.ListSources(ctx, other.Preparation.ID, preparation.Query{Limit: 2})
		require.NoError(t, e)
		require.Len(t, otherBound.Items, 1)
		require.Equal(t, bound.Items[0].Source, otherBound.Items[0].Source)
		require.NotEqual(t, bound.Items[0].ID, otherBound.Items[0].ID)
		id := imageagent.ExecutionIdentity{TenantID: scope.TenantID, UserID: scope.ActorID, MemberID: scope.MemberID, BusinessTaskID: bound.Items[0].ID}
		source := imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceListing, OperationID: id.BusinessTaskID,
			ProductID: src.ProductKey, OriginalPublicationID: src.PublicationID, OriginalVersion: 1, EffectiveVersion: 1}
		stage := &imageagent.GalleryStage{ConversationID: conversation, MessageID: message, FirstKey: saved.Scene.PlanKey, FirstAction: saved.Scene.ConfirmKey,
			StoryboardDigest: story.Digest, Shots: []imageagent.ImageSetSlotOriginal{{TaskID: "usage_scene", OriginalID: main.Input.OriginalID}}}
		require.True(t, chat.verifyChatGallery(ctx, id, stage, source), "attach only the one proposed missing scene to the original live generation authorization")
		wrongID, wrongSource := id, source
		wrongID.BusinessTaskID, wrongSource.OperationID = otherBound.Items[0].ID, otherBound.Items[0].ID
		require.False(t, chat.verifyChatGallery(ctx, wrongID, stage, wrongSource), "another preparation of the same product version cannot use this message's original key")
		require.Zero(t, fixture.shop.drafts, "lookups and rejected preparation binding do not send anything to a store")
		stage.StoryboardDigest = ""
		require.False(t, chat.verifyChatGallery(ctx, id, stage, source), "old stage shape must not bypass the new frozen plan")
		stage.StoryboardDigest = story.Digest
		stage.Shots = append(stage.Shots, imageagent.ImageSetSlotOriginal{TaskID: "product_overview", OriginalID: main.Input.OriginalID})
		require.False(t, chat.verifyChatGallery(ctx, id, stage, source), "do not add a redundant overview or generation charge")
		stage.Shots = stage.Shots[:1]
		chat.galleryStoryboardEnabled = false
		require.False(t, chat.verifyChatGallery(ctx, id, stage, source))
		chat.galleryStoryboardEnabled = true
	} else {
		require.Empty(t, basis.StoryboardDigest)
		require.Nil(t, basis.Slots[4].Input, "unconfirmed specifications must remain missing")
	}
	b, err := engine.ReadGalleryMaterial(ctx, basis.Source, *main.Input)
	require.NoError(t, err)
	hash := sha256.Sum256(b)
	require.Equal(t, main.Input.SHA256, hex.EncodeToString(hash[:]), "the original saved resource must carry its original byte proof")
	wrong := *main.Input
	wrong.OriginalID = uuid.NewString()
	_, err = engine.ReadGalleryMaterial(ctx, basis.Source, wrong)
	require.ErrorIs(t, err, asset.ErrGalleryChanged)
	another := scope
	another.MessageID = uuid.NewString()
	_, err = engine.ResolveGallerySources(ctx, another)
	require.ErrorIs(t, err, asset.ErrGalleryNotFound)
	require.NoError(t, engine.AuthorizeGalleryHistory(ctx, basis.Source))
	wrongSource := basis.Source
	wrongSource.PublicationID = uuid.NewString()
	require.ErrorIs(t, engine.AuthorizeGalleryHistory(ctx, wrongSource), asset.ErrGalleryNotFound)
	if proposalToChannelFixture(t) {
		// The private preview is not a listing approval. Keep this product
		// unchanged for the explicit original-image selection and publish.
		require.NoError(t, assetstore.InstallChatGallerySchema(ctx, fixture.ownerDB))
		repo, err := assetstore.NewChatGalleryRepository(ctx, fixture.ownerDB)
		require.NoError(t, err)
		service := asset.GalleryDelivery{Proofs: engine, Records: repo, Objects: imageapp.DeliveryStorage{}}
		for _, slot := range basis.Slots {
			preview, err := service.Preview(ctx, scope, asset.GalleryPreviewRequest{
				BasisDigest: basis.Digest(), Edit: asset.GallerySlotEdit{Role: slot.Role},
			})
			if slot.Role == asset.GalleryScene || slot.Role == asset.GallerySpecs {
				require.ErrorIs(t, err, asset.ErrGalleryIncomplete)
				continue
			}
			require.NoError(t, err, slot.Role)
			require.NotEmpty(t, preview.PNG)
			require.NotEqual(t, slot.Input.SHA256, preview.File.Digest)
		}
		return
	}
	var mutation collection.Mutation
	require.NoError(t, json.Unmarshal(input.Command, &mutation))
	mutation.Action = "revise_product"
	mutation.ItemID = item.Item.ID
	mutation.ExpectedRevision = item.Item.Revision
	mutation.ExpectedSourceVersion = src.Version
	mutation.ExpectedPublicationID = src.PublicationID
	mutation.Product.Title = "Revised only after the gallery original was frozen"
	_, err = fixture.collections.Mutate(ctx, uuid.NewString(), mutation.WithVerifiedStockFields())
	require.NoError(t, err)
	_, err = engine.ResolveGallerySources(ctx, scope)
	require.ErrorIs(t, err, asset.ErrGalleryChanged, "a new product version cannot be substituted into the original message")
	require.NoError(t, engine.AuthorizeGalleryHistory(ctx, basis.Source), "the exact original authorized product remains readable")
	require.NoError(t, engine.AuthorizeGalleryRecovery(ctx, basis.Source), "current write permission permits settling the original record after the product has moved on")
	notThisVersion := basis.Source
	notThisVersion.Version = 2
	require.ErrorIs(t, engine.AuthorizeGalleryHistory(ctx, notThisVersion), asset.ErrGalleryNotFound)
}
