package httpapi

import (
	"context"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	imageapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/imageagent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

type carouselFacts struct {
	current asset.ImageSetInventory
	receipt asset.ApprovalCommit
}

func (f *carouselFacts) ReadImageSetInventory(context.Context, asset.InventoryScope) (asset.ImageSetInventory, error) {
	return f.current, nil
}
func (f *carouselFacts) ReadApprovalCommit(context.Context, string, string) (asset.ApprovalCommit, error) {
	return f.receipt, nil
}

func TestOriginalAdoptionProjectsOnlyTheCompleteVisibleCarousel(t *testing.T) {
	const pub = "publication"
	const hero = "https://photos.example/hero.jpg"
	const side = "https://photos.example/side.jpg"
	const supply = "77777777-7777-4777-8777-777777777777"
	const item = "11111111-1111-4111-8111-111111111111"
	id := imageagent.ExecutionIdentity{TenantID: "org", UserID: "actor", MemberID: "member"}
	hash := strings.Repeat("a", 64)
	for name, change := range map[string]func(*carouselFacts, *imageagent.ImageSetPreparation){
		"complete":             nil,
		"no selection receipt": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) { f.receipt.MissingMain = nil },
		"old head":             func(f *carouselFacts, _ *imageagent.ImageSetPreparation) { f.current.Head.ActionID = "old" },
		"different current images of same count": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) {
			f.current.Assets = asset.CloneApprovalCommit(f.receipt).Assets
			f.current.Assets[1].ID = "different"
		},
		"different publication": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) {
			f.receipt.MissingMain.Selection.OriginalPublicationID = "other"
		},
		"different effective version": func(_ *carouselFacts, p *imageagent.ImageSetPreparation) { p.Source.EffectiveVersion++ },
		"different applied revision":  func(_ *carouselFacts, p *imageagent.ImageSetPreparation) { p.Source.ApplyReceiptID = "other" },
		"historical":                  func(_ *carouselFacts, p *imageagent.ImageSetPreparation) { p.HistoricalSource = true },
		"artwork":                     func(_ *carouselFacts, p *imageagent.ImageSetPreparation) { p.GeneratedArtwork = true },
		"foreign source owner": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) {
			f.receipt.Assets[0].SourceApproval.MemberID = "other"
		},
		"not in authorized originals": func(_ *carouselFacts, p *imageagent.ImageSetPreparation) { p.Catalog.Assets = nil },
		"protected original": func(_ *carouselFacts, p *imageagent.ImageSetPreparation) {
			p.Catalog.Assets[0] = imageagent.ManagedProductOriginal("hero", strings.Repeat("a", 64), 100, 100)
		},
		"private secondary": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) {
			f.receipt.Assets[1].URL = "https://127.0.0.1/private"
		},
		"missing prior selection": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) { f.receipt.Assets[1].SelectionReceipt = nil },
		"design":                  func(f *carouselFacts, _ *imageagent.ImageSetPreparation) { f.receipt.Assets[1].Role = asset.RoleDesign },
		"detail": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) {
			f.receipt.Assets[1].Presentation.Group = "detail"
		},
		"variant": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) {
			f.receipt.Assets[1].Presentation.VariantID = "sku"
		},
		"color": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) {
			f.receipt.Assets[1].Presentation.Color = "blue"
		},
		"gap":       func(f *carouselFacts, _ *imageagent.ImageSetPreparation) { f.receipt.Assets[1].Presentation.Order = 3 },
		"duplicate": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) { f.receipt.Assets[1].Presentation.Order = 1 },
		"cover is not first": func(f *carouselFacts, _ *imageagent.ImageSetPreparation) {
			f.receipt.Assets[0].Presentation.Order = 2
			f.receipt.Assets[1].Presentation.Order = 1
		},
	} {
		t.Run(name, func(t *testing.T) {
			source := asset.SourceSelectionRequest{ContextKind: asset.ImageDeliverySupplySource, ItemID: supply, OriginalPublicationID: pub, OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1, TargetPlatform: "product"}
			f := &carouselFacts{receipt: asset.ApprovalCommit{MissingMain: &asset.AdoptMissingMainCommand{ActionID: "adopt", OriginalID: "hero", ExpectedHead: asset.ImageInventoryHead{ActionID: "prior", PayloadHash: hash}, Selection: source}, TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1, ActionID: "adopt",
				Assets: []asset.ApprovedAsset{
					{ID: "chosen", Role: asset.RoleMain, URL: hero, SourceAssetID: "hero", SourceApproval: &asset.SourceApprovalProvenance{ActorID: "actor", MemberID: "member", OriginalPublicationID: pub, OriginalSnapshotVersion: 1, ReferenceHash: asset.ReferenceHash("hero", hero)}, Presentation: &asset.ImagePresentation{Group: "carousel", Order: 1}},
					{ID: "kept", Role: asset.RoleGallery, URL: side, RunID: "run", SlotID: "side", PlanRevision: 1, Attempt: 1, SelectionReceipt: &asset.SelectionReceipt{ActionID: "prior", AssetID: "previous-side"}, GenerationEvidence: &asset.GenerationEvidence{IntentID: hash, Fingerprint: hash, SettlementProofDigest: hash, ArtifactHash: hash}, Presentation: &asset.ImagePresentation{Group: "carousel", Order: 2}},
				}}}
			f.current = asset.ImageSetInventory{Scope: asset.InventoryScope{TenantID: "org", ProductKey: "product", TargetPlatform: "product", SourceSnapshotVersion: 1}, Head: asset.ImageInventoryHead{ActionID: "adopt", PayloadHash: hash}, ApprovalActionID: "adopt", Assets: f.receipt.Assets}
			prepared := imageagent.ImageSetPreparation{OwnProduct: true, Source: imageagent.ImageSourceBinding{ContextKind: imageagent.ImageSourceOwnProduct, OperationID: item, OriginalPublicationID: pub, ProductID: "product", OriginalVersion: 1, EffectiveVersion: 1}, Catalog: imageagent.AssetCatalog{Assets: []imageagent.AuthorizedAsset{{Type: imageagent.AuthorizedAssetSource, ID: "hero", URL: hero, DisplayURL: hero}}}}
			if change != nil {
				change(f, &prepared)
			}
			app := fullImageApplication{approvals: f, inventories: f}
			gallery := app.selectedProductGallery(context.Background(), id, prepared)
			if change != nil {
				require.Empty(t, gallery)
				return
			}
			require.Equal(t, []gin.H{{"url": hero, "generated": false}, {"url": side, "generated": true}}, gallery)
			// Read-only selection is not a new authority to retrieve generated bytes.
			deliverySource := asset.SourceSelection{TenantID: "org", ProductKey: "product", ContextKind: asset.ImageDeliveryCollectionSource, ItemID: item, OriginalPublicationID: pub, OriginalSnapshotVersion: 1, EffectiveCatalogVersion: 1}
			download, err := imageapp.ReadApprovedDeliveryImages(context.Background(), f, deliverySource, "adopt")
			require.ErrorIs(t, err, asset.ErrSourceApprovalForbidden)
			require.Empty(t, download)

			// A previously approved public secondary need not be an upload or
			// a generated result. Its retained receipt does not invent generation.
			f.receipt.Assets[1].GenerationEvidence = nil
			f.receipt.Assets[1].Role = asset.RoleWhiteBackground
			require.Equal(t, []gin.H{{"url": hero, "generated": false}, {"url": side, "generated": false}},
				app.selectedProductGallery(context.Background(), id, prepared))
		})
	}
}
