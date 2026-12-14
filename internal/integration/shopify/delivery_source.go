package shopify

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"slices"
	"time"

	domain "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
)

// DeliverySourceRegistration is loaded only from the Store owner's private
// development window. No Shopify response can create a registration.
type DeliverySourceRegistration struct {
	CollectionID, SourceID, CreatorAppID string
	EvidenceDigest, APIVersion           string
	VerifiedAt                           time.Time
	StoreVersion                         int64
}

func (p DeliverySourceRegistration) Valid(now time.Time) bool {
	b, err := hex.DecodeString(p.EvidenceDigest)
	return validGID(p.CollectionID, "Collection") && validGID(p.SourceID, "CollectionConditionsSource") &&
		validGID(p.CreatorAppID, "App") && err == nil && len(b) == 32 && hex.EncodeToString(b) == p.EvidenceDigest &&
		p.APIVersion == DeliveryVersion && p.StoreVersion > 0 && !p.VerifiedAt.IsZero() && !p.VerifiedAt.After(now)
}

// DeliverySourceScope binds the registration to the authenticated Store
// installation. The binding digest never comes from a Chat request.
type DeliverySourceScope struct {
	Registration  DeliverySourceRegistration
	BindingDigest string
}

func (p DeliverySourceScope) matches(s sourceNode) bool {
	var creator struct {
		ID               string `json:"id"`
		ShopifyDeveloped bool   `json:"shopifyDeveloped"`
	}
	return p.Registration.Valid(time.Now()) && s.ID == p.Registration.SourceID &&
		decodeAdminJSON(s.App, &creator) && creator.ID == p.Registration.CreatorAppID && creator.ShopifyDeveloped
}

type deliverySelection struct {
	Product    channelID       `json:"product"`
	VariantIDs json.RawMessage `json:"variantIds"`
}

const deliverySelectionsQuery = `query DeliverySelections($id:ID!,$after:String) {
 collection(id:$id){id updatedAt ` + deliveryCollectionPublications + `
  sources{__typename id app{id shopifyDeveloped} ... on CollectionConditionsSource{
   shareable targetType ` + deliveryCollectionExclusion + `
   inclusion{conditions{__typename} selections(first:50,after:$after){
    pageInfo{hasNextPage endCursor} nodes{product{id} variantIds}
   }}
  }}
 }
}`

func deliveryMembersDigest(members []string) string {
	slices.Sort(members)
	body, _ := json.Marshal(members)
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}

func (r *deliveryReader) deliverySelections(ctx context.Context, product string, observed domain.DeliveryCollection) (domain.DeliverySourceEvidence, string, error) {
	members := []string{}
	err := visitChannelPages(func(after *string) (channelConnection[deliverySelection], error) {
		var data struct {
			Collection collectionNode `json:"collection"`
		}
		var empty channelConnection[deliverySelection]
		if err := r.read(ctx, deliverySelectionsQuery, map[string]any{"id": observed.ID, "after": after}, &data); err != nil {
			return empty, err
		}
		n := data.Collection
		source, reason := n.source(r.sourceScope)
		if n.ID != observed.ID || n.UpdatedAt.UTC().Format(time.RFC3339Nano) != observed.Revision ||
			source == "" || source != observed.SourceID || reason != "" {
			return empty, ErrDeliveryIncomplete
		}
		return n.Sources[0].Inclusion.Selections, nil
	}, func(s deliverySelection) bool {
		if !validGID(s.Product.ID, "Product") || string(s.VariantIDs) != "null" || slices.Contains(members, s.Product.ID) {
			return false
		}
		members = append(members, s.Product.ID)
		return true
	})
	if err != nil || observed.Member != slices.Contains(members, product) || len(observed.Variants) != 0 {
		return domain.DeliverySourceEvidence{}, "", ErrDeliveryIncomplete
	}
	e := domain.DeliverySourceEvidence{BindingDigest: r.sourceScope.BindingDigest, MembersDigest: deliveryMembersDigest(members)}
	if !e.Valid() {
		return domain.DeliverySourceEvidence{}, "", ErrDeliveryIncomplete
	}
	if !observed.Member {
		members = append(members, product)
	}
	return e, deliveryMembersDigest(members), nil
}
