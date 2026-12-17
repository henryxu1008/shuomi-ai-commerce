package target

import (
	"encoding/hex"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// PODPrivateMainImage names a confidential approved image bound to one Own
// publication. It has no URL, storage key, credential or remote listing permit.
type PODPrivateMainImage struct {
	ApprovedPrice    string           `json:"approvedPrice,omitempty"`
	ApprovedCurrency string           `json:"approvedCurrency,omitempty"`
	Owner            collection.Scope `json:"owner"`
	OperationID      string           `json:"operationId"`
	FinishedDigest   string           `json:"finishedDigest"`
	PublicationID    string           `json:"publicationId"`
	Version          uint64           `json:"version,string"`
	ProductKey       string           `json:"productKey"`
	ApprovalID       string           `json:"approvalId"`
	ArtifactID       string           `json:"artifactId"`
	Slot             string           `json:"slot"`
	SHA256           string           `json:"sha256"`
	MIME             string           `json:"mime"`
	Size             int64            `json:"size"`
}

const PODPrivateMainImageMaxBytes = 3 << 20

func (m PODPrivateMainImage) ValidFor(r TargetRecord) bool {
	x := r.Source.Source
	return r.Shopify != nil && r.Input.Shopify != nil && r.Merchant.ValidShopifyApplication() &&
		m.Owner.Validate() == nil && m.Owner.OrganizationID == r.Merchant.OrganizationID &&
		x.Kind == "own" && collection.IsPODShopifyDraftProductKey(x.ProductKey) && m.ProductKey == x.ProductKey &&
		collection.ValidID(m.PublicationID) && m.PublicationID == x.PublicationID && m.Version == 1 &&
		m.Version == x.Version && m.Version == r.EffectiveVersion && r.ApplyReceiptID == "" &&
		collection.ValidID(m.OperationID) && collection.ValidID(m.ApprovalID) && collection.ValidID(m.ArtifactID) &&
		m.Slot == "main" && podHex(m.SHA256) && podHex(m.FinishedDigest) &&
		m.Size > 0 && m.Size <= PODPrivateMainImageMaxBytes && (m.MIME == "image/jpeg" || m.MIME == "image/png") &&
		m.ApprovedCurrency == "USD" && m.ApprovedCurrency == r.Shopify.Currency && m.ApprovedCurrency == r.Input.Shopify.Currency && m.ApprovedPrice != "" && len(r.Input.Shopify.Prices) == 1 && m.ApprovedPrice == r.Input.Shopify.Prices[0] && len(r.Shopify.Variants) == 1 && m.ApprovedPrice == r.Shopify.Variants[0].Price && r.Shopify.Variants[0].ImageIndex == 0 && len(r.Shopify.Images) == 0 &&
		len(r.Input.Shopify.ImageIDs) == 0 && len(r.Input.Shopify.VariantImageIDs) == 0 &&
		r.Shopify.InitialInventory == nil && r.Input.Shopify.InitialInventory == nil
}
func podHex(v string) bool {
	b, e := hex.DecodeString(v)
	return e == nil && len(b) == 32 && hex.EncodeToString(b) == v
}
