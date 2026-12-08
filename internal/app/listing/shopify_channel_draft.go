package listingapp

import (
	"context"
	"encoding/hex"
	"errors"
	"slices"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/submission"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type shopifyChannelDraft struct {
	receipt     submission.OfficialReceipt
	target      record.TargetRecord
	imageHashes []string
}

// readOriginalShopifyDraft verifies the locally confirmed draft. A store-wide
// publication view may show a receipt but does not grant permission to use it.
func (s *UploadService) readOriginalShopifyDraft(ctx context.Context, scope collection.Scope, sourceID, storeID, receiptID string) (shopifyChannelDraft, error) {
	return s.loadOriginalShopifyDraft(ctx, scope, sourceID, storeID, receiptID, true)
}

func (s *UploadService) loadOriginalShopifyDraft(ctx context.Context, scope collection.Scope, sourceID, storeID, receiptID string, forWrite bool) (shopifyChannelDraft, error) {
	if s == nil || ctx == nil || scope.Validate() != nil ||
		!collection.ValidID(sourceID) || !collection.ValidID(storeID) || !collection.ValidID(receiptID) {
		return shopifyChannelDraft{}, record.ErrForbidden
	}
	ctx, cancel := context.WithTimeout(ctx, submission.ExecutionTimeout)
	defer cancel()
	if forWrite {
		if err := s.authorize(ctx, scope); err != nil {
			return shopifyChannelDraft{}, err
		}
	} else if s.dependencies.Authorization.AuthorizeExecution(ctx, scope, preparation.PermissionRead) != nil ||
		s.dependencies.Authorization.AuthorizeExecution(ctx, scope, collection.PermissionRead) != nil {
		return shopifyChannelDraft{}, record.ErrForbidden
	}
	if s.dependencies.ShopifyStores == nil {
		return shopifyChannelDraft{}, record.ErrUnavailable
	}

	receipt, err := s.dependencies.Receipts.ReadOfficial(ctx, scope, receiptID)
	if errors.Is(err, submission.ErrExecutionNotFound) {
		return shopifyChannelDraft{}, record.ErrForbidden
	}
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if submission.ValidateOfficialReceipt(receipt) != nil || receipt.ID != receiptID || receipt.Owner != scope ||
		receipt.Shopify == nil || receipt.Shopify.Status != "DRAFT" || receipt.Binding.StoreID != storeID {
		return shopifyChannelDraft{}, record.ErrConflict
	}
	intent, err := s.dependencies.Intents.ReadOfficialIntent(ctx, scope, receipt.IntentKey)
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if submission.ValidateOfficialIntent(intent) != nil || intent.Owner != scope || intent.Key != receipt.IntentKey ||
		intent.RecordID != receipt.RecordID || intent.Target != receipt.Target || intent.Binding != receipt.Binding ||
		intent.PayloadFingerprint != receipt.PayloadFingerprint || intent.Source.ID != sourceID {
		return shopifyChannelDraft{}, record.ErrConflict
	}

	saved, err := s.dependencies.Records.ReadTargetRecord(ctx, scope, intent.RecordID)
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if saved.ID != intent.RecordID || saved.Source != intent.Source || saved.Merchant != intent.Binding ||
		record.IsLocalTrial(saved) || collection.Digest(saved) != intent.RecordHash {
		return shopifyChannelDraft{}, record.ErrConflict
	}
	if !forWrite {
		if _, err := s.source(ctx, scope, saved); err != nil {
			return shopifyChannelDraft{}, err
		}
		current, err := s.dependencies.ShopifyStores.Binding(ctx, scope, storeID, storecenter.ProductPurposeStatus)
		if err != nil {
			return shopifyChannelDraft{}, err
		}
		if current.OrganizationID != scope.OrganizationID || current.StoreID != storeID ||
			current.Shopify.ShopKey != receipt.Binding.Shopify.ShopKey || current.ApplicationID != receipt.Binding.ApplicationID {
			return shopifyChannelDraft{}, record.ErrConflict
		}
		return shopifyChannelDraft{receipt: receipt, target: saved}, nil
	}
	proof, inventory, err := s.shopifyDraftFacts(ctx, scope, saved)
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if err := s.channelDraftContentCurrent(ctx, scope, saved, proof); err != nil {
		return shopifyChannelDraft{}, err
	}
	current, err := s.dependencies.ShopifyStores.Binding(ctx, scope, storeID, storecenter.ProductPurposePublish)
	if err != nil {
		return shopifyChannelDraft{}, err
	}
	if current != receipt.Binding {
		return shopifyChannelDraft{}, record.ErrConflict
	}

	hashes := make([]string, 0, len(saved.Input.Shopify.ImageIDs))
	for _, id := range saved.Input.Shopify.ImageIDs {
		index := slices.IndexFunc(inventory.Assets, func(a asset.ApprovedAsset) bool { return a.ID == id })
		if index < 0 {
			return shopifyChannelDraft{}, record.ErrNotReady
		}
		a := inventory.Assets[index]
		var hash string
		if a.GenerationEvidence != nil {
			hash = a.GenerationEvidence.ArtifactHash
		} else if a.SourceApproval != nil && a.SourceApproval.ManualMedia != nil {
			hash = a.SourceApproval.ManualMedia.Hash
		}
		if decoded, err := hex.DecodeString(hash); err != nil || len(decoded) != 32 {
			return shopifyChannelDraft{}, record.ErrNotReady
		}
		hashes = append(hashes, hash)
	}
	return shopifyChannelDraft{receipt: receipt, target: saved, imageHashes: hashes}, nil
}

func (s *UploadService) channelDraftContentCurrent(ctx context.Context, scope collection.Scope, saved record.TargetRecord, proof preparation.AuthorizedSource) error {
	effective, ok := s.dependencies.Products.(EffectiveProductReader)
	if !ok || saved.Source.Source.Kind != "own" {
		return nil
	}
	_, _, original, err := proof.Read(ctx)
	if err != nil {
		return err
	}
	adopted, err := effective.AdoptedContent(ctx, scope, original)
	if err != nil {
		return err
	}
	if adopted != nil && (saved.ApplyReceiptID != adopted.ApplyReceiptID || saved.EffectiveVersion != adopted.Version) {
		return record.ErrNotReady
	}
	return nil
}
