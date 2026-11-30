package listingapp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"fmt"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/google/uuid"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

func TestShopifyMediaPreviewRequiresExactVariantsAndUniqueMain(t *testing.T) {
	local := []catalog.Variant{
		{SKU: "BLK-S", Attributes: []catalog.Attribute{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "S"}}, Images: []catalog.Image{{URL: "black"}}},
		{SKU: "BLK-M", Attributes: []catalog.Attribute{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "M"}}, Images: []catalog.Image{{URL: "black"}}},
		{SKU: "WHT-M", Attributes: []catalog.Attribute{{Name: "Color", Value: "White"}, {Name: "Size", Value: "M"}}, Images: []catalog.Image{{URL: "white"}}},
	}
	remote := []wire.DraftMediaVariant{
		{SKU: "BLK-M", MediaIDs: []string{"media"}, Options: []wire.DraftMediaOption{{Name: "Size", Value: "M"}, {Name: "Color", Value: "Black"}}},
		{SKU: "BLK-S", Options: []wire.DraftMediaOption{{Name: "Color", Value: "Black"}, {Name: "Size", Value: "S"}}},
		{SKU: "WHT-M", Options: []wire.DraftMediaOption{{Name: "Color", Value: "White"}, {Name: "Size", Value: "M"}}},
	}
	images := []ShopifyMediaPreviewImage{
		{ID: "main", Color: "Black", Role: asset.RoleMain, State: wire.DraftMediaPresent, mediaID: "media", sourceID: "black-original"},
		{ID: "white", Color: "White", Role: asset.RoleMain, State: wire.DraftMediaMissing, sourceID: "white-original"},
	}
	sources := []asset.SourceImage{{ID: "black-original", URL: "black"}, {ID: "white-original", URL: "white"}}
	got, ok := previewShopifyVariants(local, remote, images, sources)
	if !ok || len(got) != 3 || got[0].SKU != "BLK-S" || got[0].AssetID != "main" ||
		got[0].State != "different" || got[1].AssetID != "main" || got[1].State != "same" {
		t.Fatalf("same-color variants did not share their exact approved main: %+v, %t", got, ok)
	}
	ambiguous := append(images, ShopifyMediaPreviewImage{ID: "second", Color: "Black", Role: asset.RoleMain, State: wire.DraftMediaPresent, sourceID: "black-original"})
	if got, ok := previewShopifyVariants(local, remote, ambiguous, sources); !ok || got[0].State != "unverified" || got[1].AssetID != "" {
		t.Fatalf("multiple available mains must remain unverified: %+v, %t", got, ok)
	}
	remote[0].MediaIDs = []string{"another-media", "media"}
	if got, ok := previewShopifyVariants(local, remote, images, sources); !ok || got[1].State != "unverified" || got[1].CurrentAssetID != "" {
		t.Fatalf("multiple remote media cannot identify a primary image: %+v, %t", got, ok)
	}
	if got, ok := previewShopifyVariants(local, remote, images[:1], sources); !ok || got[0].AssetID != "" {
		t.Fatalf("an incomplete color dimension was guessed: %+v, %t", got, ok)
	}
	remote[0].Options[0].Value = "S"
	if _, ok := previewShopifyVariants(local, remote, images, sources); ok {
		t.Fatal("matching SKU with a different option was accepted")
	}
}

func TestShopifyMediaPreviewUsesOnlyAnAdoptedOwnedSourceForItsExactColor(t *testing.T) {
	ctx := context.Background()
	source := asset.SourceSelection{OriginalPublicationID: "publication", OriginalSnapshotVersion: 1, ActorID: "actor", MemberID: "member"}
	var approved []asset.ApprovedAsset
	var variants []catalog.Variant
	var remote []wire.DraftMediaVariant
	fileByURL := make(map[string][]byte)
	for index, color := range []string{"Black", "Gray", "White"} {
		url := "https://localhost/source-media-assets/test/product-source/owner/" + color
		id := color + "-source"
		var content bytes.Buffer
		img := image.NewGray(image.Rect(0, 0, 1, 1))
		img.Pix[0] = byte(index)
		if err := png.Encode(&content, img); err != nil {
			t.Fatal(err)
		}
		fileByURL[url] = content.Bytes()
		ref := asset.ReferenceHash(id, url)
		source.Images = append(source.Images, asset.SourceImage{ID: id, URL: url, ReferenceHash: ref})
		approved = append(approved, asset.ApprovedAsset{
			ID: color + "-main", Role: asset.RoleMain, URL: url, SourceAssetID: id,
			SourceApproval: &asset.SourceApprovalProvenance{OriginalPublicationID: "publication", OriginalSnapshotVersion: 1,
				ActorID: "actor", MemberID: "member", ReferenceHash: ref},
		})
		for _, size := range []string{"S", "M"} {
			sku := color + "-" + size
			variants = append(variants, catalog.Variant{SKU: sku, Images: []catalog.Image{{URL: url}}, Attributes: []catalog.Attribute{{Name: "Color", Value: color}, {Name: "Size", Value: size}}})
			remote = append(remote, wire.DraftMediaVariant{ID: fmt.Sprintf("gid://shopify/ProductVariant/%d", len(variants)), SKU: sku, Options: []wire.DraftMediaOption{{Name: "Color", Value: color}, {Name: "Size", Value: size}}})
		}
	}
	reads := 0
	service := ShopifyMediaPreviewService{
		ReadImage: func(context.Context, asset.SourceSelection, asset.ApprovedAsset, int64) ([]byte, error) {
			t.Fatal("an adopted source entered the generation reader")
			return nil, nil
		},
		ReadSourceImage: func(_ context.Context, owner, url string, max int64) ([]byte, bool, error) {
			if owner != "actor" || max != wire.MaxStagedDraftImageBytes {
				t.Fatalf("unexpected read scope: %s, %d", owner, max)
			}
			reads++
			return fileByURL[url], true, nil
		},
	}
	inventory := asset.ImageSetInventory{
		Assets: approved, ApprovalActionID: "adopted",
		Head: asset.ImageInventoryHead{ActionID: "adopted", PayloadHash: collection.Digest("adopted-source-fixture")},
	}
	images, proofs, positions, err := service.previewImages(ctx, source, inventory)
	if err != nil || reads != 3 || len(proofs) != 3 || len(positions) != 3 {
		t.Fatalf("adopted PNGs were not eligible for a proof: reads=%d proofs=%d positions=%d err=%v", reads, len(proofs), len(positions), err)
	}
	operation := submission.ShopifyMediaOperation{
		ID: uuid.NewString(), Owner: collection.Scope{OrganizationID: "org", ActorID: "actor", MemberID: "member"},
		ShopKey: uuid.NewString(), Generation: 1, SourceKey: "own-product", ProductID: "gid://shopify/Product/44",
	}
	evidence := wire.DraftMediaEvidence{ID: operation.ProductID, Variants: remote}
	for i := 1; i <= 4; i++ {
		content := fmt.Sprintf("old-image-%d", i)
		evidence.Gallery = append(evidence.Gallery, wire.DraftGalleryEvidence{
			ID: fmt.Sprintf("gid://shopify/MediaImage/%d", i), Type: "IMAGE", Status: "READY",
			DraftMediaFingerprint: wire.DraftMediaFingerprint{Size: int64(len(content)), Hash: sha256.Sum256([]byte(content))},
		})
	}
	selected := shopifyMediaSourceEvidence{source: source, inventory: inventory, images: images, proofs: proofs, positions: positions,
		selection: asset.SourceSelectionRequest{OriginalPublicationID: source.OriginalPublicationID, OriginalSnapshotVersion: source.OriginalSnapshotVersion}}
	preview, plan, err := projectShopifyMediaEvidence(ShopifyMediaPreviewRequest{}, operation, selected, variants, 1, evidence, "", time.Now().Add(time.Minute))
	if err != nil || !plan.Valid() || len(plan.Images) != 3 || len(plan.GalleryIDs) != 4 || len(plan.Covers) != 6 {
		t.Fatalf("the adopted PNGs did not produce a trial plan: %+v, %v", plan, err)
	}
	for i, cover := range plan.Covers {
		if cover.ImageHash != fmt.Sprintf("%x", proofs[i/2].Hash) || preview.Variants[i].AssetID != approved[i/2].ID {
			t.Fatalf("incorrect cover for %s: %+v", preview.Variants[i].SKU, cover)
		}
	}
	variants[2].Images = append(variants[2].Images, variants[0].Images[0])
	_, plan, err = projectShopifyMediaEvidence(ShopifyMediaPreviewRequest{}, operation, selected, variants, 1, evidence, "", time.Now().Add(time.Minute))
	if err != nil || plan.Valid() {
		t.Fatalf("a source shared across colors was used as a color-specific cover: %+v, %v", plan, err)
	}
	otherApproval := *approved[0].SourceApproval
	otherApproval.MemberID = "different-member"
	approved[0].SourceApproval = &otherApproval
	_, proofs, _, err = service.previewImages(ctx, source, asset.ImageSetInventory{Assets: approved})
	if err != nil || reads != 5 || len(proofs) != 2 {
		t.Fatalf("a mismatched approval accessed source media: reads=%d proofs=%d err=%v", reads, len(proofs), err)
	}
}
