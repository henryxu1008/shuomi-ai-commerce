package aiworkbench

import (
	"encoding/hex"
	"regexp"
	"time"

	"github.com/google/uuid"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
)

// ListingReference links a private conversation to records owned by Product and
// Listing. It carries no catalog content, execution status or authority to send.
type ListingReference struct {
	ItemID        string                   `json:"itemId,omitempty"`
	PreparationID string                   `json:"preparationId,omitempty"`
	SourceID      string                   `json:"sourceId,omitempty"`
	StoreID       string                   `json:"storeId,omitempty"`
	PlanID        string                   `json:"planId,omitempty"`
	Release       *ListingReleaseReference `json:"release,omitempty"`
}

type ListingReleaseReference struct {
	Key     string                `json:"key"`
	Preview ListingReleasePreview `json:"preview"`
}

type ListingReleasePreview struct {
	Delivery      shopify.DeliveryProof `json:"delivery,omitzero"`
	SourceID      string                `json:"sourceId"`
	StoreID       string                `json:"storeId"`
	ReceiptID     string                `json:"receiptId"`
	ProductID     string                `json:"productId"`
	PublicationID string                `json:"publicationId"`
	PreviewHash   string                `json:"previewHash"`
	ExpiresAt     time.Time             `json:"expiresAt"`
}

var listingProductGID = regexp.MustCompile(`^gid://shopify/Product/[1-9][0-9]{0,19}$`)
var listingPublicationGID = regexp.MustCompile(`^gid://shopify/Publication/[1-9][0-9]{0,19}$`)

func (r ListingReference) Valid() bool {
	for _, id := range []string{r.ItemID, r.PreparationID, r.SourceID, r.StoreID, r.PlanID} {
		if id != "" && !listingUUID(id) {
			return false
		}
	}
	if r.SourceID != "" && (r.ItemID == "" || r.PreparationID == "") || r.PlanID != "" && (r.SourceID == "" || r.StoreID == "") {
		return false
	}
	if r.Release == nil {
		return true
	}
	p := r.Release.Preview
	hash, err := hex.DecodeString(p.PreviewHash)
	return (p.Delivery == (shopify.DeliveryProof{}) || p.Delivery.Valid()) && listingUUID(r.Release.Key) && listingUUID(p.ReceiptID) && r.SourceID != "" && r.StoreID != "" &&
		p.SourceID == r.SourceID && p.StoreID == r.StoreID && listingProductGID.MatchString(p.ProductID) &&
		listingPublicationGID.MatchString(p.PublicationID) && err == nil && len(hash) == 32 && !p.ExpiresAt.IsZero()
}

func listingUUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}
