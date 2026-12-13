package submission

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	record "github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record/target"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/goods"
	model "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shein/model"
	temugoods "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/temu/goods"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/storecenter"
)

type OfficialIntent struct {
	InitialInventoryHash string                             `json:"initialInventoryHash,omitempty"`
	ShopifyChannel       *ShopifyChannelIntent              `json:"shopifyChannel,omitempty"`
	Amazon               *AmazonIntent                      `json:"amazon,omitempty"`
	Key                  string                             `json:"key"`
	Owner                collection.Scope                   `json:"owner"`
	Kind                 string                             `json:"kind"`
	Shelf                *SheinShelfIntent                  `json:"shelf,omitempty"`
	RecordID             string                             `json:"record_id"`
	RecordHash           string                             `json:"record_hash"`
	Source               preparation.SourceItem             `json:"source"`
	Target               ExecutionTarget                    `json:"target"`
	Binding              storecenter.ProductMerchantBinding `json:"binding"`
	PayloadFingerprint   string                             `json:"payload_fingerprint"`
	InputHash            string                             `json:"input_hash"`
	Image                *goods.OfficialImageObservation    `json:"image,omitempty"`
	TemuImage            *temugoods.ImageObservation        `json:"temuImage,omitempty"`
	TemuImages           []TemuImageReference               `json:"temuImages,omitempty"`
	TemuRenewalFrom      string                             `json:"temuRenewalFrom,omitempty"`
	TikTok               *TikTokStageIntent                 `json:"tiktok,omitempty"`
	Walmart              *WalmartFeedIntent                 `json:"walmart,omitempty"`
	CreatedAt            time.Time                          `json:"created_at"`
}
type OfficialIntentCommit struct {
	source preparation.AuthorizedSource
	intent OfficialIntent
	hash   string
}

// EncodeOfficialIntent returns the immutable document and its fingerprint
// for persistence adapters working inside a Submission transaction.
func EncodeOfficialIntent(value OfficialIntent) (body []byte, bodyHash string, err error) {
	if err := ValidateOfficialIntent(value); err != nil {
		return nil, "", err
	}
	body, err = json.Marshal(value)
	if err != nil || len(body) > MaxExecutionPayloadBytes {
		return nil, "", ErrExecutionEvidenceRequired
	}
	sum := sha256.Sum256(body)
	return body, hex.EncodeToString(sum[:]), nil
}

func (p OfficialIntentCommit) Read(ctx context.Context) (OfficialIntent, error) {
	scope, source, _, err := p.source.Read(ctx)
	if err != nil || scope != p.intent.Owner || source != p.intent.Source || ValidateOfficialIntent(p.intent) != nil || collection.Digest(p.intent) != p.hash {
		return OfficialIntent{}, ErrExecutionEvidenceRequired
	}
	return cloneOfficialIntent(p.intent)
}
func cloneOfficialIntent(value OfficialIntent) (OfficialIntent, error) {
	raw, err := json.Marshal(value)
	if err != nil || len(raw) > MaxExecutionPayloadBytes {
		return OfficialIntent{}, ErrExecutionEvidenceRequired
	}
	var copy OfficialIntent
	if json.Unmarshal(raw, &copy) != nil {
		return OfficialIntent{}, ErrExecutionEvidenceRequired
	}
	return copy, nil
}

// PrepareOfficialIntent binds execution to the exact private source and saved
// record. It retains references and fingerprints, never a second product body.
func PrepareOfficialIntent(ctx context.Context, sourceProof preparation.AuthorizedSource, saved record.TargetRecord, key string, payload []byte, image *goods.OfficialImageObservation) (OfficialIntentCommit, error) {
	scope, source, _, err := sourceProof.Read(ctx)
	if err != nil || saved.Source != source || saved.Merchant.OrganizationID != scope.OrganizationID || !saved.Result.ReadyForUpload || !collection.ValidID(saved.ID) || !authidentity.IsBoundedIdentifier(key) || len(payload) < 1 || len(payload) > MaxExecutionPayloadBytes {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	body := OfficialIntent{Key: key, Owner: scope, Kind: "publish", RecordID: saved.ID, RecordHash: collection.Digest(saved), Source: source, Binding: saved.Merchant, Target: ExecutionTarget{Platform: "shein", StoreID: saved.Merchant.StoreID}, CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	action := OfficialPublishAction
	if image == nil {
		body.Target.SubjectID, err = ProductSubjectID(source.Source.ProductKey, saved.Merchant.Site)
		if !MatchesPublicationRecord(saved, payload) {
			return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
		}
	} else {
		if !goods.ValidImageObservation(*image) || image.RemoteURL != "" || image.ResponseHash != "" || !matchesSelectedImage(saved, *image) {
			return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
		}
		var input model.TransformImage
		if json.Unmarshal(payload, &input) != nil || input.OriginalURL != image.SourceURL || input.Type != image.Type {
			return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
		}
		canonical, _ := json.Marshal(input)
		if !bytes.Equal(canonical, payload) {
			return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
		}
		body.Kind, body.Image, action = "image", image, OfficialImageAction
		body.Target.SubjectID, err = ImageSubjectID(image.ContentHash, saved.Merchant.Site, image.Type)
	}
	if err != nil {
		return OfficialIntentCommit{}, err
	}
	body.PayloadFingerprint = digestExecutionParts(body.Target.Platform, body.Target.StoreID, body.Target.SubjectID, action, string(payload))
	body.InputHash = OfficialIntentInputHash(body)
	body, err = cloneOfficialIntent(body)
	if err != nil || ValidateOfficialIntent(body) != nil {
		return OfficialIntentCommit{}, ErrExecutionEvidenceRequired
	}
	return OfficialIntentCommit{source: sourceProof, intent: body, hash: collection.Digest(body)}, nil
}
func OfficialIntentInputHash(value OfficialIntent) string {
	if value.InitialInventoryHash != "" {
		h := value.InitialInventoryHash
		value.InitialInventoryHash = ""
		return collection.Digest([]string{OfficialIntentInputHash(value), h})
	}
	if value.ShopifyChannel != nil {
		return collection.Digest(ShopifyChannelPayload(value))
	}
	if value.Target.Platform == "amazon" {
		return collection.Digest([]any{value.Kind, value.Owner, value.RecordID, value.RecordHash, value.Source, value.Target, value.Binding, value.PayloadFingerprint, value.Amazon})
	}
	if value.Shelf != nil {
		return collection.Digest(ShelfPayload(value))
	}
	if value.Target.Platform == "walmart" {
		return collection.Digest([]any{value.Kind, value.Owner, value.RecordID, value.RecordHash, value.Source, value.Target, value.Binding, value.PayloadFingerprint, value.Walmart})
	}
	if value.Target.Platform == "tiktokshop" {
		return collection.Digest([]any{value.Kind, value.Owner, value.RecordID, value.RecordHash, value.Source, value.Target, value.Binding, value.PayloadFingerprint, value.TikTok})
	}
	if value.Target.Platform == "temu" {
		return collection.Digest([]any{value.Kind, value.Owner, value.RecordID, value.RecordHash, value.Source, value.Target, value.Binding, value.PayloadFingerprint, value.TemuImage, value.TemuImages, value.TemuRenewalFrom})
	}
	// Canonical image effects can be reused by another authorized source with
	// identical bytes/input and the same merchant. First-origin audit is retained.
	if value.Kind == "image" {
		return collection.Digest([]string{value.Kind, value.PayloadFingerprint, value.Binding.SupplierIdentityHash, value.Binding.ApplicationRevision})
	}
	return collection.Digest([]any{value.Kind, value.Owner, value.RecordID, value.RecordHash, value.Source, value.Target, value.Binding, value.PayloadFingerprint})
}
func ValidateOfficialIntent(value OfficialIntent) error {
	if value.InitialInventoryHash != "" && (value.Target.Platform != "shopify" || value.Kind != "publish" || value.ShopifyChannel != nil || !isExecutionDigest(value.InitialInventoryHash)) {
		return ErrExecutionEvidenceRequired
	}
	if !authidentity.IsBoundedIdentifier(value.Key) || value.Owner.Validate() != nil || !collection.ValidID(value.RecordID) || !isExecutionDigest(value.RecordHash) || !collection.ValidID(value.Source.ID) ||
		!validOfficialBindingForTarget(value.Binding, value.Target) || !collection.ValidID(value.Target.StoreID) || value.Binding.OrganizationID != value.Owner.OrganizationID ||
		value.Binding.StoreVersion < 1 || value.Binding.ConnectionRevision < 1 || !value.Binding.ValidApplication() ||
		!isExecutionDigest(value.PayloadFingerprint) || value.CreatedAt.IsZero() || OfficialIntentInputHash(value) != value.InputHash {
		return ErrExecutionEvidenceRequired
	}
	if value.Target.Platform == "amazon" {
		return validateAmazonIntent(value)
	}
	if value.Amazon != nil || !isExecutionDigest(value.Binding.SupplierIdentityHash) ||
		(value.Binding.ServiceExpiresAt.IsZero() && !shopifyDraftMayHaveNoServicePeriod(value.Target, value.Kind, value.ShopifyChannel != nil)) {
		return ErrExecutionEvidenceRequired
	}
	if value.Shelf != nil || value.Kind == "shelf_on" {
		return validateShelfIntent(value)
	}
	if value.ShopifyChannel != nil || value.Kind == ShopifyReleaseKind || value.Kind == ShopifyRequestKind || ShopifyChannelActionForKind(value.Kind) != "" {
		return validateShopifyChannelIntent(value)
	}
	if value.Target.Platform == "shopify" {
		return validateShopifyIntent(value)
	}
	if value.Target.Platform == "walmart" {
		return validateWalmartIntent(value)
	}
	if value.Walmart != nil {
		return ErrExecutionEvidenceRequired
	}
	if value.Target.Platform == "temu" {
		return validateTemuIntent(value)
	}
	if value.Target.Platform == "tiktokshop" {
		return validateTikTokIntent(value)
	}
	if value.TikTok != nil || value.TemuImage != nil || len(value.TemuImages) > 0 || value.TemuRenewalFrom != "" {
		return ErrExecutionEvidenceRequired
	}
	var subject string
	var err error
	if value.Kind == "publish" && value.Image == nil {
		subject, err = ProductSubjectID(value.Source.Source.ProductKey, value.Binding.Site)
	} else if value.Kind == "image" && value.Image != nil && goods.ValidImageObservation(*value.Image) && value.Image.RemoteURL == "" && value.Image.ResponseHash == "" {
		subject, err = ImageSubjectID(value.Image.ContentHash, value.Binding.Site, value.Image.Type)
	} else {
		return ErrExecutionEvidenceRequired
	}
	if err != nil || value.Target.SubjectID != subject {
		return ErrExecutionEvidenceRequired
	}
	return nil
}
func MatchesPublicationRecord(saved record.TargetRecord, raw []byte) bool {
	if !saved.Result.ReadyForUpload || len(raw) > MaxExecutionPayloadBytes {
		return false
	}
	var sent model.PublishProduct
	if json.Unmarshal(raw, &sent) != nil {
		return false
	}
	canonical, err := json.Marshal(sent)
	if err != nil || !bytes.Equal(canonical, raw) {
		return false
	}
	localBytes, err := json.Marshal(saved.Result.Product)
	if err != nil {
		return false
	}
	var local model.PublishProduct
	if json.Unmarshal(localBytes, &local) != nil {
		return false
	}
	clearURLs := func(p *model.PublishProduct, requireOfficial bool) bool {
		valid := true
		clear := func(info *model.ImageInfo) {
			if info == nil {
				return
			}
			for i := range info.Images {
				if requireOfficial && !goods.IsOfficialImageReference(info.Images[i].URL) {
					valid = false
				}
				info.Images[i].URL = ""
			}
		}
		clear(p.ImageInfo)
		for i := range p.SKCs {
			clear(&p.SKCs[i].ImageInfo)
			for j := range p.SKCs[i].SiteDetailImages {
				for k := range p.SKCs[i].SiteDetailImages[j].Images {
					if requireOfficial && !goods.IsOfficialImageReference(p.SKCs[i].SiteDetailImages[j].Images[k].URL) {
						valid = false
					}
					p.SKCs[i].SiteDetailImages[j].Images[k].URL = ""
				}
			}
			for j := range p.SKCs[i].SKUs {
				clear(p.SKCs[i].SKUs[j].ImageInfo)
			}
		}
		return valid
	}
	if !clearURLs(&sent, true) || !clearURLs(&local, false) {
		return false
	}
	return collection.Digest(sent) == collection.Digest(local)
}
func matchesSelectedImage(saved record.TargetRecord, observation goods.OfficialImageObservation) bool {
	for _, slot := range saved.Input.Draft.Images {
		if slot.AssetID != observation.AssetID || slot.Type != observation.Type {
			continue
		}
		var images []model.ProductImage
		switch slot.Group {
		case "spu":
			if saved.Result.Product.ImageInfo != nil {
				images = saved.Result.Product.ImageInfo.Images
			}
		case "skc":
			if slot.SKC >= 0 && slot.SKC < len(saved.Result.Product.SKCs) {
				images = saved.Result.Product.SKCs[slot.SKC].ImageInfo.Images
			}
		case "sku":
			if slot.SKC >= 0 && slot.SKC < len(saved.Result.Product.SKCs) && slot.SKU >= 0 && slot.SKU < len(saved.Result.Product.SKCs[slot.SKC].SKUs) && saved.Result.Product.SKCs[slot.SKC].SKUs[slot.SKU].ImageInfo != nil {
				images = saved.Result.Product.SKCs[slot.SKC].SKUs[slot.SKU].ImageInfo.Images
			}
		case "detail":
			if slot.SKC >= 0 && slot.SKC < len(saved.Result.Product.SKCs) {
				for _, detail := range saved.Result.Product.SKCs[slot.SKC].SiteDetailImages {
					for _, image := range detail.Images {
						images = append(images, model.ProductImage{Type: 7, Sort: image.Sort, URL: image.URL})
					}
				}
			}
		}
		for _, image := range images {
			if image.Type == slot.Type && image.Sort == slot.Sort && image.URL == observation.SourceURL {
				return true
			}
		}
	}
	return false
}

type OfficialIntentRepository interface {
	PrepareOfficial(context.Context, OfficialIntentCommit) (OfficialIntent, error)
	ReadOfficialIntent(context.Context, collection.Scope, string) (OfficialIntent, error)
}
