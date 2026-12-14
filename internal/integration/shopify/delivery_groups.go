package shopify

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"time"

	domain "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
)

// Keep nested costs bounded. An incomplete inner connection is unknown,
// never evidence that a collection or a competing rule is absent.
const groupFields = `id conditions{
 originLocations(first:12){pageInfo{hasNextPage}nodes{id}}
 collections(first:12){pageInfo{hasNextPage}nodes{id}}
}`
const optionQuery = `query DeliveryOptions($id:ID!,$after:String){
 market(id:$id){id delivery{shipping{isEnabled optionDefinitions(first:3,after:$after,active:true){
 pageInfo{hasNextPage endCursor} nodes{
 __typename id currency isActive freeDeliveryMinimumValue{amount currencyCode}
 ... on DeliveryFlatRateOptionDefinition { name
  rateGroups(first:4){pageInfo{hasNextPage}nodes{` + groupFields + ` rate{price{amount currencyCode}}}}
 }
 ... on DeliveryValueBasedOptionDefinition { name
  rateGroups(first:4){pageInfo{hasNextPage}nodes{` + groupFields + ` rates(first:12){pageInfo{hasNextPage}nodes{
   minValue{amount currencyCode} maxValue{amount currencyCode} price{amount currencyCode}
  }}}}
 }
 }}}}}
}`

type deliveryMoney struct {
	Amount   string `json:"amount"`
	Currency string `json:"currencyCode"`
}
type deliveryTier struct {
	Price deliveryMoney   `json:"price"`
	Min   deliveryMoney   `json:"minValue"`
	Max   json.RawMessage `json:"maxValue"`
}
type deliveryGroup struct {
	ID         string `json:"id"`
	Conditions struct {
		Origins     channelConnection[channelID] `json:"originLocations"`
		Collections json.RawMessage              `json:"collections"`
	} `json:"conditions"`
	Rate  deliveryTier                    `json:"rate"`
	Rates channelConnection[deliveryTier] `json:"rates"`
}
type deliveryOption struct {
	Type     string                           `json:"__typename"`
	ID       string                           `json:"id"`
	Name     string                           `json:"name"`
	Active   bool                             `json:"isActive"`
	Currency string                           `json:"currency"`
	Free     json.RawMessage                  `json:"freeDeliveryMinimumValue"`
	Groups   channelConnection[deliveryGroup] `json:"rateGroups"`
}

func optionalDeliveryMoney(raw json.RawMessage, currency string) (string, bool) {
	if string(raw) == "null" {
		return "", true
	}
	var money deliveryMoney
	if !decodeAdminJSON(raw, &money) || money.Currency != currency || money.Amount == "" {
		return "", false
	}
	return money.Amount, true
}
func (o deliveryOption) parse(g deliveryGroup) (domain.DeliveryGroup, bool) {
	out := domain.DeliveryGroup{ID: g.ID, Option: o.Name, OptionID: o.ID}
	minimum, ok := optionalDeliveryMoney(o.Free, o.Currency)
	if !ok || g.ID == "" || !completeDeliveryPage(g.Conditions.Origins) || len(g.Conditions.Origins.Nodes) == 0 || addDeliveryCollections(&out, g.Conditions.Collections) != nil {
		return out, false
	}
	out.FreeOver = minimum
	for _, origin := range g.Conditions.Origins.Nodes {
		if !validGID(origin.ID, "Location") || slices.Contains(out.Origins, origin.ID) {
			return out, false
		}
		out.Origins = append(out.Origins, origin.ID)
	}
	slices.Sort(out.Origins)
	switch o.Type {
	case "DeliveryFlatRateOptionDefinition":
		if g.Rate.Price.Currency != o.Currency || g.Rate.Price.Amount == "" {
			return out, false
		}
		out.Rates = []domain.DeliveryRate{{Currency: o.Currency, Price: g.Rate.Price.Amount, Min: "0"}}
	case "DeliveryValueBasedOptionDefinition":
		if !completeDeliveryPage(g.Rates) || len(g.Rates.Nodes) == 0 {
			return out, false
		}
		for _, rate := range g.Rates.Nodes {
			max, ok := optionalDeliveryMoney(rate.Max, o.Currency)
			if !ok || rate.Price.Currency != o.Currency || rate.Min.Currency != o.Currency || rate.Min.Amount == "" || rate.Price.Amount == "" {
				return out, false
			}
			out.Rates = append(out.Rates, domain.DeliveryRate{Currency: o.Currency, Price: rate.Price.Amount, Min: rate.Min.Amount, Max: max})
		}
		slices.SortFunc(out.Rates, func(a, b domain.DeliveryRate) int {
			return cmp.Or(cmp.Compare(a.Min, b.Min), cmp.Compare(a.Max, b.Max), cmp.Compare(a.Price, b.Price))
		})
	default:
		return out, false
	}
	return out, true
}

func (r *deliveryReader) groups(ctx context.Context, id string) ([]domain.DeliveryGroup, error) {
	out := []domain.DeliveryGroup{}
	seen := map[string]bool{}
	err := visitChannelPages(func(after *string) (channelConnection[deliveryOption], error) {
		var data struct {
			Market struct {
				ID       string `json:"id"`
				Delivery struct {
					Shipping struct {
						Enabled bool                              `json:"isEnabled"`
						Options channelConnection[deliveryOption] `json:"optionDefinitions"`
					} `json:"shipping"`
				} `json:"delivery"`
			} `json:"market"`
		}
		err := r.read(ctx, optionQuery, map[string]any{"id": id, "after": after}, &data)
		if err != nil || data.Market.ID != id || !data.Market.Delivery.Shipping.Enabled {
			return channelConnection[deliveryOption]{}, ErrDeliveryIncomplete
		}
		return data.Market.Delivery.Shipping.Options, nil
	}, func(o deliveryOption) bool {
		if !o.Active || o.ID == "" || o.Name == "" || seen[o.ID] || !currencyPattern.MatchString(o.Currency) || !completeDeliveryPage(o.Groups) || len(o.Groups.Nodes) == 0 {
			return false
		}
		seen[o.ID] = true
		for _, g := range o.Groups.Nodes {
			parsed, ok := o.parse(g)
			if !ok || seen[g.ID] {
				return false
			}
			seen[g.ID] = true
			out = append(out, parsed)
		}
		return true
	})
	if err != nil {
		return nil, ErrDeliveryIncomplete
	}
	slices.SortFunc(out, func(a, b domain.DeliveryGroup) int { return cmp.Compare(a.ID, b.ID) })
	return out, nil
}

const deliveryCollectionPublications = `resourcePublications:resourcePublicationsV2(first:1,onlyPublished:false){pageInfo{hasNextPage}nodes{__typename}}`
const deliveryCollectionExclusion = `exclusion{matchType conditions{__typename} selections(first:1){pageInfo{hasNextPage} nodes{__typename}}}`
const deliveryCollectionQuery = `query DeliveryCollection($id:ID!,$product:ID!,$after:String) {
 collection(id:$id){id title updatedAt
  ` + deliveryCollectionPublications + `
  sources {__typename id app{id shopifyDeveloped} ... on CollectionConditionsSource{
    shareable targetType inclusion{conditions{__typename}} ` + deliveryCollectionExclusion + `
  }}
 }
 product(id:$product){id inCollection(id:$id)
 variantsInCollection(collectionId:$id,first:50,after:$after){pageInfo{hasNextPage endCursor}nodes{id}}}
}`

type sourceNode struct {
	Type      string          `json:"__typename"`
	ID        string          `json:"id"`
	App       json.RawMessage `json:"app"`
	Shareable *bool           `json:"shareable"`
	Target    string          `json:"targetType"`
	Inclusion struct {
		Conditions []json.RawMessage                    `json:"conditions"`
		Selections channelConnection[deliverySelection] `json:"selections"`
	} `json:"inclusion"`
	Exclusion json.RawMessage `json:"exclusion"`
}
type collectionNode struct {
	ID           string                             `json:"id"`
	Title        string                             `json:"title"`
	UpdatedAt    time.Time                          `json:"updatedAt"`
	Publications channelConnection[json.RawMessage] `json:"resourcePublications"`
	Sources      []sourceNode                       `json:"sources"`
}

func deliveryExclusionRestriction(raw json.RawMessage) string {
	if string(raw) == "null" {
		return ""
	}
	var exclusion struct {
		MatchType  json.RawMessage                    `json:"matchType"`
		Conditions []json.RawMessage                  `json:"conditions"`
		Selections channelConnection[json.RawMessage] `json:"selections"`
	}
	if !decodeAdminJSON(raw, &exclusion) || exclusion.Conditions == nil || exclusion.Selections.Nodes == nil ||
		exclusion.Selections.PageInfo.HasNextPage == nil {
		return "collection_rules_unverified"
	}
	switch string(exclusion.MatchType) {
	case "null", `"ALL"`, `"ANY"`:
	default:
		return "collection_rules_unverified"
	}
	if len(exclusion.Conditions) > 0 || len(exclusion.Selections.Nodes) > 0 {
		return "collection_excluded"
	}
	// This query starts at the beginning. Only a complete empty first page
	// establishes there are no manual exclusions.
	if !completeDeliveryPage(exclusion.Selections) {
		return "collection_rules_unverified"
	}
	return ""
}

func (n collectionNode) source(scope DeliverySourceScope) (id, restriction string) {
	switch {
	case len(n.Sources) != 1:
		return "", "collection_sources"
	case len(n.Publications.Nodes) != 0:
		return "", "collection_channels"
	case !completeDeliveryPage(n.Publications):
		return "", "collection_visibility"
	}
	s := n.Sources[0]
	switch {
	case s.Type != "CollectionConditionsSource" || s.Target != "PRODUCTS":
		return "", "collection_type"
	case !validGID(s.ID, "CollectionConditionsSource"):
		return "", "collection_identity"
	case s.Shareable == nil || len(s.App) == 0:
		return "", "collection_owner"
	case *s.Shareable:
		return "", "collection_shared"
	}
	if scope.Registration.CollectionID == n.ID && n.ID != "" {
		if !scope.matches(s) {
			return "", "collection_app"
		}
	} else if string(s.App) != "null" {
		return "", "collection_app"
	}
	switch {
	case s.Inclusion.Conditions == nil:
		return "", "collection_rules_unverified"
	case len(s.Inclusion.Conditions) != 0:
		return "", "collection_automatic"
	}
	if reason := deliveryExclusionRestriction(s.Exclusion); reason != "" {
		return "", reason
	}
	return s.ID, ""
}
func (r *deliveryReader) collection(ctx context.Context, product, id string) (domain.DeliveryCollection, error) {
	var out domain.DeliveryCollection
	var whole bool
	err := visitChannelPages(func(after *string) (channelConnection[channelID], error) {
		var data struct {
			Collection collectionNode `json:"collection"`
			Product    struct {
				ID       string          `json:"id"`
				Member   *bool           `json:"inCollection"`
				Variants json.RawMessage `json:"variantsInCollection"`
			} `json:"product"`
		}
		var page channelConnection[channelID]
		err := r.read(ctx, deliveryCollectionQuery, map[string]any{"id": id, "product": product, "after": after}, &data)
		n, p := data.Collection, data.Product
		if err != nil || n.ID != id || n.UpdatedAt.IsZero() || n.Sources == nil || n.Title == "" || p.ID != product || p.Member == nil || len(p.Variants) == 0 {
			return page, ErrDeliveryIncomplete
		}
		rev := n.UpdatedAt.UTC().Format(time.RFC3339Nano)
		source, restriction := n.source(r.sourceScope)
		if after == nil {
			out = domain.DeliveryCollection{ID: id, Title: n.Title, SourceID: source, Revision: rev, Member: *p.Member, AddRestriction: restriction}
			out.CanAdd = !out.Member && out.SourceID != ""
			if r.sourceScope.Registration.CollectionID == id && source != "" {
				out.ObservedExclusion = n.Sources[0].Exclusion
			}
			whole = string(p.Variants) == "null"
		} else if out.Revision != rev || out.SourceID != source || out.Member != *p.Member || string(p.Variants) == "null" {
			return page, ErrDeliveryIncomplete
		}
		if whole {
			no := false
			page.PageInfo.HasNextPage = &no
			page.Nodes = []channelID{}
		} else if !decodeAdminJSON(p.Variants, &page) {
			return page, ErrDeliveryIncomplete
		}
		return page, nil
	}, func(v channelID) bool {
		if !validGID(v.ID, "ProductVariant") || slices.Contains(out.Variants, v.ID) {
			return false
		}
		out.Variants = append(out.Variants, v.ID)
		return true
	})
	if err != nil || (!whole && out.Member != (len(out.Variants) > 0)) {
		return domain.DeliveryCollection{}, ErrDeliveryIncomplete
	}
	slices.Sort(out.Variants)
	if r.sourceScope.Registration.CollectionID == id {
		if out.SourceID != "" {
			evidence, expected, e := r.deliverySelections(ctx, product, out)
			if e == nil {
				out.SourceEvidence, out.ExpectedMembersDigest = evidence, expected
			} else {
				out.CanAdd, out.SourceID, out.AddRestriction = false, "", "collection_rules_unverified"
			}
		}
		if out.Member && !out.SourceEvidence.Valid() {
			return domain.DeliveryCollection{}, ErrDeliveryIncomplete
		}
	}
	return out, nil
}
