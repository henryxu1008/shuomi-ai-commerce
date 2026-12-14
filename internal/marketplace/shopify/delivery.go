package shopify

import (
	"cmp"
	"encoding/hex"
	"encoding/json"
	"golang.org/x/text/currency"
	"math/big"
	"regexp"
	"slices"
)

// These are observations from one bounded read, never a local shipping table.
type DeliveryDestination struct {
	MarketID string `json:"marketId"`
	Country  string `json:"country"`
}
type DeliveryMarket struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Countries   []string `json:"countries"`
	Parents     []string `json:"parents,omitempty"`
	Shipping    string   `json:"shipping"`
	Unsupported bool     `json:"unsupported,omitempty"`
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
	Currency string `json:"currency"`
	Price    string `json:"price"`
	Min      string `json:"min"`
	Max      string `json:"max,omitempty"`
}
type DeliveryGroup struct {
	ID          string         `json:"id"`
	OptionID    string         `json:"optionId"`
	Option      string         `json:"option"`
	Origins     []string       `json:"origins"`
	Collections []string       `json:"collections"` // Only a verified GraphQL null covers every product.
	Rates       []DeliveryRate `json:"rates"`
	FreeOver    string         `json:"freeOver,omitempty"`
}
type DeliveryCollection struct {
	ID, Title, SourceID, Revision string
	Member, CanAdd                bool
	Variants                      []string               // null when whole product, meaningful only with Member.
	SourceEvidence                DeliverySourceEvidence `json:",omitzero"`
	ExpectedMembersDigest         string                 `json:"-"`
	// Retain the observed shape privately without changing the normalized digest.
	ObservedExclusion json.RawMessage `json:"-"`
	// Guidance only. Never part of the signed delivery snapshot or write eligibility.
	AddRestriction string `json:"-"`
}

// DeliverySourceEvidence contains the identity and complete selected-product
// set committed to by the restricted source check.
type DeliverySourceEvidence struct {
	BindingDigest string `json:"bindingDigest"`
	MembersDigest string `json:"membersDigest"`
}

func (e DeliverySourceEvidence) Valid() bool {
	for _, digest := range []string{e.BindingDigest, e.MembersDigest} {
		b, err := hex.DecodeString(digest)
		if err != nil || len(b) != 32 || hex.EncodeToString(b) != digest {
			return false
		}
	}
	return true
}

type DeliveryFacts struct {
	Version, ProductID, LocationID, RuleMarketID string
	LocationReady, MarketDriven                  bool
	Markets                                      []DeliveryMarket
	Profiles, MerchantProfiles                   []DeliveryProfile
	Stock                                        []DeliveryStock
	Groups                                       []DeliveryGroup
	Collections                                  map[string]DeliveryCollection
}

const (
	DeliveryMatched = "matched"
	DeliveryBlocked = "blocked"
	DeliveryUnknown = "undetermined"
)

type DeliveryRow struct {
	SKU       string `json:"sku"`
	Available *int   `json:"available"`
	Status    string `json:"status"`
	Reason    string `json:"reason,omitempty"`
	GroupID   string `json:"groupId,omitempty"`
}
type DeliveryRepair struct {
	Revision              string                 `json:"-"`
	CollectionID          string                 `json:"collectionId"`
	SourceID              string                 `json:"sourceId"`
	Title                 string                 `json:"title"`
	SourceEvidence        DeliverySourceEvidence `json:"-"`
	ExpectedMembersDigest string                 `json:"-"`
}
type DeliveryCheck struct {
	Destination         DeliveryDestination           `json:"destination"`
	Status              string                        `json:"status"`
	Reason              string                        `json:"reason,omitempty"`
	Rows                []DeliveryRow                 `json:"rows"`
	Groups              []DeliveryGroup               `json:"groups,omitempty"`
	Repair              *DeliveryRepair               `json:"repair,omitempty"`
	Digest              string                        `json:"digest,omitempty"`
	PublicationProof    DeliveryProof                 `json:"publicationProof,omitzero"`
	Checkout            string                        `json:"checkout"`
	ObservedCollections map[string]DeliveryCollection `json:"-"`
}

// ResolveDeliveryMarket follows one unambiguous active region and its effective
// shipping configuration. Selecting a market never overrides buyer matching.
func ResolveDeliveryMarket(markets []DeliveryMarket, to DeliveryDestination) (string, string) {
	if to.MarketID == "" || len(to.Country) != 2 {
		return "", "choose_destination"
	}
	all := make(map[string]DeliveryMarket, len(markets))
	matches := 0
	for _, m := range markets {
		if m.ID == "" || all[m.ID].ID != "" || m.Unsupported {
			return "", "market_unclear"
		}
		all[m.ID] = m
		if slices.Contains(m.Countries, to.Country) {
			matches++
			if m.ID != to.MarketID {
				return "", "market_unclear"
			}
		}
	}
	if matches != 1 {
		return "", "market_unclear"
	}
	id := to.MarketID
	for range markets {
		m, ok := all[id]
		if !ok || len(m.Parents) > 1 {
			return "", "market_unclear"
		}
		switch m.Shipping {
		case "enabled":
			return id, ""
		case "disabled":
			return id, "shipping_off"
		case "inherit":
			if len(m.Parents) == 0 {
				return id, "shipping_off"
			}
			id = m.Parents[0]
		default:
			return "", "market_unclear"
		}
	}
	return "", "market_unclear"
}

func deliveryMoney(s string) *big.Rat {
	if !pricePattern.MatchString(s) {
		return nil
	}
	r, _ := new(big.Rat).SetString(s)
	return r
}

func (g DeliveryGroup) coversAmounts(code string) bool {
	unit, err := currency.ParseISO(code)
	if err != nil || unit.String() != code {
		return false
	}
	scale, increment := currency.Standard.Rounding(unit)
	step := new(big.Rat).SetFrac(big.NewInt(int64(increment)), new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(scale)), nil))
	valid := func(v *big.Rat) bool { return v != nil && new(big.Rat).Quo(v, step).IsInt() }
	if g.FreeOver != "" && !valid(deliveryMoney(g.FreeOver)) {
		return false
	}
	rates := slices.Clone(g.Rates)
	for _, r := range rates {
		min := deliveryMoney(r.Min)
		if !valid(min) || r.Currency != code || !valid(deliveryMoney(r.Price)) {
			return false
		}
		if r.Max != "" {
			if max := deliveryMoney(r.Max); !valid(max) || max.Cmp(min) < 0 {
				return false
			}
		}
	}
	slices.SortFunc(rates, func(a, b DeliveryRate) int { return deliveryMoney(a.Min).Cmp(deliveryMoney(b.Min)) })
	covered := new(big.Rat)
	for _, r := range rates {
		if deliveryMoney(r.Min).Cmp(covered) > 0 {
			return false
		}
		if r.Max == "" {
			return true
		}
		if next := new(big.Rat).Add(deliveryMoney(r.Max), step); next.Cmp(covered) > 0 {
			covered = next
		}
	}
	return false
}

func (c DeliveryCollection) contains(variant string) bool {
	return c.Member && (c.Variants == nil || slices.Contains(c.Variants, variant))
}
func (f DeliveryFacts) issue(d Draft, to DeliveryDestination, quantities map[string]int) string {
	if f.Version != "2026-10" || !f.MarketDriven {
		return "market_model"
	}
	if d.InitialInventory == nil || d.InitialInventory.Location.ID == "" || d.InitialInventory.Location.ID != f.LocationID || f.ProductID == "" || len(d.Variants) == 0 ||
		len(f.Stock) != len(d.Variants) || len(f.Stock) != len(d.InventoryIDs) || len(f.Stock) != len(d.InitialInventory.Rows) {
		return "stock_unverified"
	}
	for _, row := range d.InitialInventory.Rows {
		if _, duplicate := quantities[row.SKU]; duplicate || row.SKU == "" {
			return "stock_unverified"
		}
		quantities[row.SKU] = row.Quantity
	}
	seenSKU := map[string]bool{}
	for i, s := range f.Stock {
		_, present := quantities[s.SKU]
		if s.Identity.ItemID == "" || s.Identity.VariantID == "" || s.Identity != d.InventoryIDs[i] || s.SKU != d.Variants[i].SKU || !present || seenSKU[s.SKU] || s.Available == nil || !s.Physical {
			return "stock_unverified"
		}
		seenSKU[s.SKU] = true
	}
	if !f.LocationReady {
		return "location_unavailable"
	}
	market, reason := ResolveDeliveryMarket(f.Markets, to)
	if reason != "" {
		return reason
	}
	if market != f.RuleMarketID {
		return "market_unclear"
	}
	if f.Profiles == nil || f.MerchantProfiles == nil || !slices.Equal(f.Profiles, f.MerchantProfiles) {
		return "other_shipping"
	}
	if f.Groups == nil {
		return "rules_incomplete"
	}
	seen := map[string]bool{}
	for _, g := range f.Groups {
		if g.ID == "" || seen[g.ID] || g.Option == "" || len(g.Origins) == 0 || g.Collections != nil && len(g.Collections) == 0 {
			return "rules_incomplete"
		}
		seen[g.ID] = true
		if !slices.Contains(g.Origins, f.LocationID) {
			continue
		}
		if !g.coversAmounts(d.Currency) {
			return "rate_incomplete"
		}
		for _, id := range g.Collections {
			c := f.Collections[id]
			if id == "" || c.ID != id || c.Revision == "" || (!c.Member && len(c.Variants) > 0) {
				return "membership_unverified"
			}
		}
	}
	return ""
}

// CheckDelivery never infers a rate by combining an origin in one group with
// a collection in a different group. Times are not part of the semantic digest.
func CheckDelivery(d Draft, f DeliveryFacts, to DeliveryDestination) DeliveryCheck {
	out := DeliveryCheck{Destination: to, Status: DeliveryMatched, Checkout: "not_tested", Rows: make([]DeliveryRow, len(d.Variants))}
	for i, v := range d.Variants {
		out.Rows[i].SKU = v.SKU
	}
	quantities := map[string]int{}
	issue := f.issue(d, to, quantities)
	if issue != "" {
		out.Status = DeliveryUnknown
		if issue == "shipping_off" || issue == "location_unavailable" {
			out.Status = DeliveryBlocked
		}
		out.Reason = issue
		for i := range out.Rows {
			out.Rows[i].Status = out.Status
			out.Rows[i].Reason = issue
		}
		return out
	}
	digestVersion := 1
	for _, observed := range f.Collections {
		if observed.SourceEvidence != (DeliverySourceEvidence{}) {
			digestVersion = 2
			break
		}
	}
	out.Digest = inventoryDigest([]any{digestVersion, to, f})
	out.ObservedCollections = f.Collections
	candidates := map[string]string{}
	originCollections := map[string]DeliveryCollection{}
	for _, g := range f.Groups {
		if !slices.Contains(g.Origins, f.LocationID) {
			continue
		}
		out.Groups = append(out.Groups, g)
		for _, id := range g.Collections {
			c := f.Collections[id]
			originCollections[id] = c
			if !c.Member && c.CanAdd && c.SourceID != "" && c.Title != "" {
				candidates[id] = g.ID
			}
		}
	}
	slices.SortFunc(out.Groups, func(a, b DeliveryGroup) int { return cmp.Compare(a.ID, b.ID) })
	canRepair := len(candidates) == 1
	missing := false
	for i, s := range f.Stock {
		row := &out.Rows[i]
		row.Available = s.Available
		switch {
		case *s.Available < 1:
			row.Reason = "no_stock"
		case !s.Matches || *s.Available != quantities[s.SKU]:
			row.Reason = "stock_changed"
		case len(out.Groups) == 0:
			row.Reason = "origin_missing"
		default:
			for _, g := range out.Groups {
				if g.Collections == nil || slices.ContainsFunc(g.Collections, func(id string) bool { return f.Collections[id].contains(s.Identity.VariantID) }) {
					row.GroupID = g.ID
					break
				}
			}
			if row.GroupID == "" {
				row.Reason = "collection_missing"
				missing = true
			}
		}
		row.Status = DeliveryMatched
		if row.Reason != "" {
			row.Status = DeliveryBlocked
			out.Status = DeliveryBlocked
			if row.Reason != "collection_missing" {
				canRepair = false
			}
		}
	}
	if missing && len(candidates) != 1 {
		if len(originCollections) > 1 {
			out.Reason = "collection_choice"
		} else {
			for _, c := range originCollections {
				out.Reason = c.AddRestriction
				if c.Member {
					out.Reason = "collection_partial"
				}
			}
		}
	}
	if out.Status == DeliveryBlocked && canRepair {
		for id, group := range candidates {
			c := f.Collections[id]
			out.Repair = &DeliveryRepair{
				CollectionID: id, SourceID: c.SourceID, Title: c.Title, Revision: c.Revision,
				SourceEvidence: c.SourceEvidence, ExpectedMembersDigest: c.ExpectedMembersDigest,
			}
			for i := range out.Rows {
				if out.Rows[i].Status == DeliveryBlocked {
					out.Rows[i].GroupID = group
				}
			}
		}
	}
	if out.Status == DeliveryMatched {
		out.PublicationProof = DeliveryProof{
			Version: DeliveryPublicationProofVersion, MarketID: to.MarketID, Country: to.Country,
			Digest: publicationDeliveryDigest(f, to),
		}
	}
	return out
}

// Keep observation-only collection revisions available to the adapter and the
// original addition protocol. A new publication compares independent reads.
func publicationDeliveryDigest(f DeliveryFacts, to DeliveryDestination) string {
	type collectionFacts struct {
		ID, Title, SourceID string
		Member, CanAdd      bool
		Variants            []string
		SourceEvidence      DeliverySourceEvidence
	}
	collections := make(map[string]collectionFacts, len(f.Collections))
	for id, c := range f.Collections {
		collections[id] = collectionFacts{
			ID: c.ID, Title: c.Title, SourceID: c.SourceID, Member: c.Member, CanAdd: c.CanAdd,
			Variants: c.Variants, SourceEvidence: c.SourceEvidence,
		}
	}
	return inventoryDigest([]any{
		"shopify-publication-delivery-v2", to, f.Version, f.ProductID, f.LocationID, f.RuleMarketID,
		f.LocationReady, f.MarketDriven, f.Markets, f.Profiles, f.MerchantProfiles, f.Stock, f.Groups, collections,
	})
}

const DeliveryPublicationProofVersion = 2

// DeliveryProof is comparable so the existing phase / alias identity comparison
// is exact after a JSON round trip. A zero value preserves historical bytes.
type DeliveryProof struct {
	Version  int    `json:"version"`
	MarketID string `json:"marketId"`
	Country  string `json:"country"`
	Digest   string `json:"digest"`
}

var deliveryMarketID = regexp.MustCompile(`^gid://shopify/Market/[1-9][0-9]{0,19}$`)
var deliveryCountry = regexp.MustCompile(`^[A-Z]{2}$`)

func (p DeliveryProof) Valid() bool {
	data, err := hex.DecodeString(p.Digest)
	return (p.Version == 1 || p.Version == DeliveryPublicationProofVersion) && len(data) == 32 && err == nil && deliveryMarketID.MatchString(p.MarketID) && deliveryCountry.MatchString(p.Country)
}
func (p DeliveryProof) Destination() DeliveryDestination {
	return DeliveryDestination{MarketID: p.MarketID, Country: p.Country}
}
func (p DeliveryProof) Allows(version int, check DeliveryCheck) bool {
	if version == 0 {
		return p == (DeliveryProof{})
	}
	if version != 1 || !p.Valid() || check.Status != DeliveryMatched || check.Destination != p.Destination() {
		return false
	}
	if p.Version == DeliveryPublicationProofVersion {
		return p == check.PublicationProof
	}
	return p == check.Proof()
}
func (c DeliveryCheck) Proof() DeliveryProof {
	return DeliveryProof{Version: 1, MarketID: c.Destination.MarketID, Country: c.Destination.Country, Digest: c.Digest}
}
