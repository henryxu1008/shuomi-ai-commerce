package shopify

import (
	"encoding/hex"
	"encoding/json"
)

// DeliveryFacts are Shopify observations. The caller resolves the destination
// and determines whether the observed configuration covers each variant.
type DeliveryFacts struct {
	Version, ProductID, LocationID, RuleMarketID string
	LocationReady, MarketDriven                  bool
	Markets                                      []DeliveryMarket
	Profiles, MerchantProfiles                   []DeliveryProfile
	Stock                                        []DeliveryStock
	Groups                                       []DeliveryGroup
	Collections                                  map[string]DeliveryCollection
}

type DeliveryMarket struct {
	ID, Name, Shipping string
	Countries, Parents []string
	Unsupported        bool
}

type DeliveryProfile struct {
	ID      string
	Version int
}

type DeliveryStock struct {
	Identity          InventoryIdentity
	SKU               string
	Available         *int
	Matches, Physical bool
}

type DeliveryRate struct {
	Currency, Price, Min, Max string
}

type DeliveryGroup struct {
	ID, OptionID, Option string
	Origins, Collections []string
	Rates                []DeliveryRate
	FreeOver             string
}

type DeliveryCollection struct {
	ID, Title, SourceID, Revision string
	Member, CanAdd                bool
	Variants                      []string
	SourceEvidence                DeliverySourceEvidence
	ExpectedMembersDigest         string
	ObservedExclusion             json.RawMessage
	AddRestriction                string
}

type DeliverySourceEvidence struct {
	BindingDigest, MembersDigest string
}

func (e DeliverySourceEvidence) valid() bool {
	for _, digest := range []string{e.BindingDigest, e.MembersDigest} {
		decoded, err := hex.DecodeString(digest)
		if err != nil || len(decoded) != 32 || hex.EncodeToString(decoded) != digest {
			return false
		}
	}
	return true
}

type DeliveryRepairTarget struct {
	Revision, CollectionID, SourceID, Title string
	SourceEvidence                          DeliverySourceEvidence
	ExpectedMembersDigest                   string
}
