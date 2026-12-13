package listingapp

import (
	"context"
	"encoding/hex"
	"slices"

	wire "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/shopify"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

// ShopifyDraftMediaCheck reports the current read, separately from the creation receipt.
type ShopifyDraftMediaCheck struct {
	Status     string `json:"status"`
	ImageCount int    `json:"imageCount,omitempty"`
	Variants   int    `json:"variants,omitempty"`
}

func expandedShopifyMediaRecord(view PublicationView, saved record.TargetRecord) bool {
	if saved.ID == "" || saved.ID != view.RecordID || saved.Shopify == nil || saved.Input.Shopify == nil ||
		len(saved.Shopify.Images) < shopify.ExpandedDraftImages || len(saved.Shopify.Images) != len(saved.Input.Shopify.ImageIDs) {
		return false
	}
	target, err := submission.ShopifyDraftTarget(saved.Merchant, saved.Source.Source.ProductKey)
	return err == nil && target == view.shopifyTarget
}

func (s *ShopifyStatusService) checkDraftMedia(ctx context.Context, subject storecenter.ProductExecutionSubject, view PublicationView, saved record.TargetRecord) *ShopifyDraftMediaCheck {
	unverified := &ShopifyDraftMediaCheck{Status: "unverified"}
	if s.Assets == nil {
		return unverified
	}
	scope := asset.InventoryScope{TenantID: view.shopifyScope.OrganizationID, ProductKey: saved.Source.Source.ProductKey,
		TargetPlatform: "product", SourceSnapshotVersion: saved.EffectiveVersion}
	inventory, err := s.Assets.GetApprovedInventory(ctx, scope)
	if err != nil || inventory.Scope != scope || collection.Digest(inventory) != saved.InventoryHash {
		return unverified
	}
	hashes := make([]string, 0, len(saved.Input.Shopify.ImageIDs))
	for i, id := range saved.Input.Shopify.ImageIDs {
		index := slices.IndexFunc(inventory.Assets, func(image asset.ApprovedAsset) bool { return image.ID == id })
		if index < 0 || inventory.Assets[index].URL != saved.Shopify.Images[i].URL || inventory.Assets[index].GenerationEvidence == nil {
			return unverified
		}
		digest := inventory.Assets[index].GenerationEvidence.ArtifactHash
		if len(digest) != 64 || slices.Contains(hashes, digest) {
			return unverified
		}
		hashes = append(hashes, digest)
	}
	subject.Purpose = storecenter.ProductPurposeStatus
	evidence, err := s.Store.ReadNewShopifyDraftMedia(ctx, subject, view.binding, view.Shopify.ID)
	if err != nil || evidence.ID != view.Shopify.ID {
		return unverified
	}
	result := compareShopifyDraftMedia(*saved.Shopify, hashes, evidence)
	return &result
}

func compareShopifyDraftMedia(draft shopify.Draft, hashes []string, evidence wire.DraftMediaEvidence) ShopifyDraftMediaCheck {
	unverified := ShopifyDraftMediaCheck{Status: "unverified"}
	if len(evidence.Gallery) != len(hashes) || len(evidence.Variants) != len(draft.Variants) {
		return unverified
	}
	pending := false
	for i, media := range evidence.Gallery {
		if media.Type != "IMAGE" {
			return unverified
		}
		switch media.Status {
		case "UPLOADED", "PROCESSING":
			pending = true
		case "READY":
			if hex.EncodeToString(media.Hash[:]) != hashes[i] {
				return unverified
			}
		default:
			return unverified
		}
	}
	if pending {
		return ShopifyDraftMediaCheck{Status: "processing"}
	}
	seen := make(map[string]bool, len(draft.Variants))
	mapped := 0
	for _, expected := range draft.Variants {
		index := slices.IndexFunc(evidence.Variants, func(actual wire.DraftMediaVariant) bool {
			return matchesShopifyDraftVariant(draft.Options, expected, actual)
		})
		if index < 0 || seen[evidence.Variants[index].ID] {
			return unverified
		}
		actual := evidence.Variants[index]
		seen[actual.ID] = true
		if expected.ImageIndex == 0 {
			continue
		}
		if expected.ImageIndex < 0 || expected.ImageIndex > len(evidence.Gallery) || len(actual.MediaIDs) != 1 ||
			actual.MediaIDs[0] != evidence.Gallery[expected.ImageIndex-1].ID {
			return unverified
		}
		mapped++
	}
	return ShopifyDraftMediaCheck{Status: "verified", ImageCount: len(hashes), Variants: mapped}
}

func matchesShopifyDraftVariant(options []shopify.DraftOption, expected shopify.DraftVariant, actual wire.DraftMediaVariant) bool {
	if expected.SKU != "" && expected.SKU != actual.SKU {
		return false
	}
	if len(options) == 0 {
		return len(actual.Options) == 1 && actual.Options[0] == (wire.DraftMediaOption{Name: "Title", Value: "Default Title"})
	}
	if len(actual.Options) != len(options) || len(expected.Values) != len(options) {
		return false
	}
	for i, option := range options {
		if !slices.Contains(actual.Options, wire.DraftMediaOption{Name: option.Name, Value: expected.Values[i]}) {
			return false
		}
	}
	return true
}
