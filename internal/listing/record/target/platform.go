package target

import (
	"context"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	shopify "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	temugoods "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/goods"
	tiktok "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/tiktokshop"
	walmart "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/walmart"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
	"reflect"
	"time"
)

// ValidPlatformRecord rejects ambiguous payloads at persistence boundaries.
// The current qualified SHEIN path and the TEMU variant stay explicit.
func ValidPlatformRecord(value TargetRecord) bool {
	if value.PODPrivateMainImage != nil && !value.PODPrivateMainImage.ValidFor(value) {
		return false
	}

	if value.Input.Shopify != nil || value.Shopify != nil || value.Merchant.Platform == storecenter.PlatformShopify {
		return validShopifyRecord(value)
	}
	if value.Input.Amazon != nil || value.Amazon != nil || value.Merchant.Platform == storecenter.PlatformAmazon {
		return validAmazonTarget(value)
	}
	if value.LocalTrial != nil || value.Input.LocalTrial != nil {
		return validLocalRecord(value)
	}
	if value.Input.WalmartRules != nil {
		return false
	}
	if value.Input.Walmart != nil {
		return value.Walmart != nil && value.WalmartRuleSnapshot != nil && value.Input.TikTok == nil && value.Input.Temu == nil && value.Input.TikTokRules == nil && value.Input.TemuRules == nil && value.TikTok == nil && value.TikTokRuleSnapshot == nil && value.Temu == nil && value.TemuRuleSnapshot == nil && len(value.TikTokImageObservations) == 0 && len(value.TemuImageObservations) == 0 && len(value.ImageObservations) == 0 && len(value.ProofObservations) == 0 && reflect.DeepEqual(value.Input.Draft, goods.OfficialDraftInput{}) && reflect.DeepEqual(value.Result, goods.OfficialDraft{}) && value.Merchant.ValidWalmartApplication() && value.Walmart.Selection == value.Input.Walmart.Selection && value.WalmartRuleSnapshot.Selection == value.Input.Walmart.Selection && value.RulesHash == value.WalmartRuleSnapshot.Hash() && value.Walmart.RulesHash == value.RulesHash && value.Walmart.ValidateWire() == nil
	}
	if value.Walmart != nil || value.WalmartRuleSnapshot != nil || len(value.WalmartImageObservations) > 0 || value.Merchant.Platform == storecenter.PlatformWalmart {
		return false
	}
	if value.Input.TikTokRules != nil {
		return false
	}
	if value.Input.TikTok != nil {
		return value.TikTok != nil && value.TikTokRuleSnapshot != nil && value.Input.Temu == nil && value.Input.TemuRules == nil && value.Temu == nil && value.TemuRuleSnapshot == nil && len(value.TemuImageObservations) == 0 && value.Merchant.ValidTikTokApplication() && value.TikTokRuleSnapshot.Selection == value.Input.TikTok.Selection && value.RulesHash == tiktok.RuleHash(*value.TikTokRuleSnapshot) && reflect.DeepEqual(value.Input.Draft, goods.OfficialDraftInput{}) && reflect.DeepEqual(value.Result, goods.OfficialDraft{}) && len(value.ImageObservations) == 0 && len(value.ProofObservations) == 0
	}
	if value.TikTok != nil || value.TikTokRuleSnapshot != nil || len(value.TikTokImageObservations) > 0 || value.Merchant.Platform == storecenter.PlatformTikTokShop {
		return false
	}
	if value.Input.Temu == nil {
		return value.Temu == nil && value.TemuRuleSnapshot == nil && len(value.TemuImageObservations) == 0 && value.Input.TemuRules == nil && value.Merchant.Site == "shein-us" && value.Merchant.Platform != storecenter.PlatformTemu
	}
	return value.Temu != nil && value.TemuRuleSnapshot != nil && value.Input.TemuRules == nil &&
		value.Merchant.ValidTemuApplication() && value.Input.Temu.Mode == string(value.Merchant.MerchantMode) &&
		value.Temu.Mode == value.Input.Temu.Mode && value.TemuRuleSnapshot.Mode == value.Input.Temu.Mode &&
		value.TemuRuleSnapshot.Selection == value.Input.Temu.Selection && value.RulesHash == temugoods.RuleHash(*value.TemuRuleSnapshot) &&
		reflect.DeepEqual(value.Input.Draft, goods.OfficialDraftInput{}) && reflect.DeepEqual(value.Result, goods.OfficialDraft{}) &&
		len(value.ImageObservations) == 0 && len(value.ProofObservations) == 0
}

func PublicationReady(value TargetRecord) bool {
	if value.Merchant.Platform == storecenter.PlatformShopify && collection.IsPODShopifyDraftProductKey(value.Source.Source.ProductKey) && value.PODPrivateMainImage == nil {
		return false
	}
	if value.LocalTrial != nil || value.Input.LocalTrial != nil {
		return false
	}
	if value.Input.ColorPartition != nil || !ValidPlatformRecord(value) {
		return false
	}
	if value.Merchant.Platform == storecenter.PlatformShopify {
		return true
	}
	if value.Merchant.Platform == storecenter.PlatformAmazon {
		return value.Amazon.ValidUntil.After(value.CreatedAt)
	}
	if value.Merchant.Platform == storecenter.PlatformWalmart {
		return value.Walmart.ValidateWire() == nil
	}
	if value.Merchant.Platform == storecenter.PlatformTikTokShop {
		return value.TikTok.ReadyForUpload
	}
	if value.Merchant.Platform == storecenter.PlatformTemu {
		return value.Temu.ReadyForUpload && len(value.Temu.SubmissionPayload) > 0
	}
	return value.Result.ReadyForUpload
}

type preparedPlatform struct {
	shopify       *shopify.Draft
	amazon        *AmazonTarget
	walmart       *walmart.Draft
	walmartRules  *walmart.RuleSnapshot
	walmartImages []walmart.ImageObservation
	merchant      storecenter.ProductMerchantBinding
	rulesHash     string
	shein         goods.OfficialDraft
	images        []goods.OfficialImageObservation
	proofs        []goods.OfficialStockProofObservation
	temu          *temugoods.Draft
	temuRules     *temugoods.RuleSnapshot
	temuImages    []temugoods.ImageObservation
	tiktok        *tiktok.Draft
	tiktokRules   *tiktok.RuleSnapshot
	tiktokImages  []tiktok.ImageObservation
	sheinRules    goods.OfficialRuleSnapshot
}

func (s *TargetService) preparePlatform(ctx context.Context, scope collection.Scope, input TargetInput, inventory asset.ApprovedAssetInventory, product catalog.PublishedSnapshot) (preparedPlatform, error) {
	if input.Shopify != nil {
		if s.dependencies.ShopifyStores == nil {
			return preparedPlatform{}, ErrUnavailable
		}
		merchant, err := s.dependencies.ShopifyStores.ShopifyTargetBinding(ctx, scope, input.StoreID)
		if err != nil || merchant.OrganizationID != scope.OrganizationID || merchant.StoreID != input.StoreID || !merchant.ValidShopifyApplication() {
			return preparedPlatform{}, ErrNotReady
		}
		var draft shopify.Draft
		if initial := input.Shopify.InitialInventory; initial != nil {
			stores, ok := s.dependencies.ShopifyStores.(ShopifyInventoryStore)
			if !ok || initial.LocationID == "" {
				return preparedPlatform{}, ErrNotReady
			}
			location, e := stores.ShopifyLocation(ctx, scope, merchant, initial.LocationID, storecenter.ProductPurposeListingTarget)
			if e != nil {
				return preparedPlatform{}, ErrNotReady
			}
			draft, err = shopify.BuildInitialDraft(*input.Shopify, product.Snapshot, inventory, merchant.Shopify.Currency, location)
		} else {
			draft, err = shopify.BuildDraft(*input.Shopify, product.Snapshot, inventory, merchant.Shopify.Currency)
		}
		if err != nil {
			return preparedPlatform{}, ErrNotReady
		}
		return preparedPlatform{shopify: &draft, merchant: merchant, rulesHash: collection.Digest(merchant.Shopify)}, nil
	}
	if input.Amazon != nil {
		if s.dependencies.Amazon == nil {
			return preparedPlatform{}, ErrUnavailable
		}
		binding, amazon, err := s.dependencies.Amazon.PrepareAmazon(ctx, scope, input.StoreID, *input.Amazon, product, inventory)
		if err != nil {
			return preparedPlatform{}, err
		}
		if !binding.ValidAmazonApplication() || binding.OrganizationID != scope.OrganizationID || binding.StoreID != input.StoreID {
			return preparedPlatform{}, ErrNotReady
		}
		return preparedPlatform{merchant: binding, rulesHash: amazon.Draft.RuleHash, amazon: &amazon}, nil
	}
	if input.Walmart != nil {
		if s.dependencies.WalmartRules == nil {
			return preparedPlatform{}, ErrUnavailable
		}
		merchant, rules, e := s.dependencies.WalmartRules.ReadWalmartTargetRules(ctx, scope, input.StoreID, input.Walmart.Selection)
		if e != nil {
			return preparedPlatform{}, e
		}
		if merchant.OrganizationID != scope.OrganizationID || merchant.StoreID != input.StoreID || !merchant.ValidWalmartApplication() || !time.Now().Before(merchant.ServiceExpiresAt) || !time.Now().Before(merchant.CredentialExpiresAt) {
			return preparedPlatform{}, ErrNotReady
		}
		images, e := ProbeWalmartTargetImages(ctx, s.dependencies.WalmartImages, *input.Walmart, inventory)
		if e != nil {
			return preparedPlatform{}, e
		}
		result, e := walmart.BuildDraft(*input.Walmart, rules, walmart.SKUNamespace(merchant.SupplierIdentityHash, merchant.Walmart.GrantID), product.Identity.ProductKey, WalmartSourceSKUKeys(product.Snapshot))
		if e != nil {
			return preparedPlatform{}, ErrNotReady
		}
		return preparedPlatform{merchant: merchant, rulesHash: rules.Hash(), walmart: &result, walmartRules: &rules, walmartImages: images}, nil
	}
	if input.TikTok != nil {
		if s.dependencies.TikTokRules == nil {
			return preparedPlatform{}, ErrUnavailable
		}
		merchant, snapshot, err := s.dependencies.TikTokRules.ReadTikTokTargetRules(ctx, scope, input.StoreID, input.TikTok.Selection)
		if err != nil {
			return preparedPlatform{}, err
		}
		if merchant.OrganizationID != scope.OrganizationID || merchant.StoreID != input.StoreID || !merchant.ValidTikTokApplication() || merchant.StoreVersion < 1 || merchant.ConnectionRevision < 1 || !time.Now().Before(merchant.ServiceExpiresAt) || !time.Now().Before(merchant.CredentialExpiresAt) {
			return preparedPlatform{}, ErrNotReady
		}
		var observations []tiktok.ImageObservation
		if s.dependencies.TikTokImages != nil {
			for _, required := range tiktok.RequiredImages(*input.TikTok) {
				for _, approved := range inventory.Assets {
					if approved.ID == required.AssetID {
						observed, e := s.dependencies.TikTokImages.ProbeTikTok(ctx, approved, required.UseCase)
						if e == nil && observed.AssetID == approved.ID && observed.UseCase == required.UseCase {
							observations = append(observations, observed)
						}
						break
					}
				}
			}
		}
		result := tiktok.BuildDraft(*input.TikTok, snapshot, inventory, observations)
		return preparedPlatform{merchant: merchant, rulesHash: tiktok.RuleHash(snapshot), tiktok: &result, tiktokRules: &snapshot, tiktokImages: observations}, nil
	}
	if input.Temu != nil {
		if s.dependencies.TemuRules == nil {
			return preparedPlatform{}, ErrUnavailable
		}
		merchant, snapshot, err := s.dependencies.TemuRules.ReadTemuTargetRules(ctx, scope, input.StoreID, input.Temu.Selection)
		if err != nil {
			return preparedPlatform{}, err
		}
		if merchant.OrganizationID != scope.OrganizationID || merchant.StoreID != input.StoreID || !merchant.ValidTemuApplication() || merchant.StoreVersion < 1 || merchant.ConnectionRevision < 1 || input.Temu.Mode != string(merchant.MerchantMode) || snapshot.Mode != string(merchant.MerchantMode) || !time.Now().Before(merchant.ServiceExpiresAt) || !time.Now().Before(merchant.CredentialExpiresAt) {
			return preparedPlatform{}, ErrNotReady
		}
		images := ProbeTemuTargetImages(ctx, s.dependencies.TemuImages, *input.Temu, inventory)
		result := temugoods.Build(*input.Temu, snapshot, inventory, images)
		return preparedPlatform{merchant: merchant, rulesHash: temugoods.RuleHash(snapshot), temu: &result, temuRules: &snapshot, temuImages: images}, nil
	}
	merchant, rules, err := s.dependencies.Rules.ReadTargetRules(ctx, scope, input.StoreID, input.Draft)
	if err != nil {
		return preparedPlatform{}, err
	}
	if s.localTrial != nil {
		if !s.validLocalMerchant(scope, input, merchant, rules) || len(input.Draft.Images) > 0 {
			return preparedPlatform{}, ErrForbidden
		}
		result := goods.AssessOfficial(input.Draft, rules, inventory, nil, nil).Native()
		return preparedPlatform{merchant: merchant, rulesHash: collection.Digest(rules), shein: result, sheinRules: rules}, nil
	}
	if rules.Authority == "local_trial" {
		return preparedPlatform{}, ErrForbidden
	}
	if merchant.OrganizationID != scope.OrganizationID || merchant.StoreID != input.StoreID || merchant.Site != "shein-us" || merchant.StoreVersion < 1 || merchant.ConnectionRevision < 1 || !merchant.ValidApplication() || string(rules.ApplicationMode) != string(merchant.ApplicationType) || len(merchant.SupplierIdentityHash) != 64 || !time.Now().Before(merchant.ServiceExpiresAt) {
		return preparedPlatform{}, ErrNotReady
	}
	observations, err := ProbeTargetImages(ctx, s.dependencies.Images, input.Draft, inventory)
	if err != nil {
		return preparedPlatform{}, err
	}
	proofs, err := ProbeTargetStockProofs(ctx, s.dependencies.Images, input.Draft)
	if err != nil {
		return preparedPlatform{}, err
	}
	result := goods.AssessOfficial(input.Draft, rules, inventory, observations, proofs).Native()
	return preparedPlatform{merchant: merchant, rulesHash: collection.Digest(rules), shein: result, sheinRules: rules, images: observations, proofs: proofs}, nil
}
