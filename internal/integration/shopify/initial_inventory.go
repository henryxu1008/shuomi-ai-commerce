package shopify

import (
	"context"
	"slices"
)

const variantIdentityFields = `id sku selectedOptions { name value } inventoryItem { id }`
const createInventoryDraftQuery = `mutation CreateShopifyDraft($input: ProductSetInput!) {
 productSet(input:$input,synchronous: true){
 product { ` + productFields + ` variants(first:31){pageInfo{hasNextPage} nodes{` + variantIdentityFields + `}} }
 userErrors {code field}
 }
}`
const checkInventoryQuery = `query InitialInventory($id:ID!,$location:ID!){
 product(id:$id) {` + initialInventoryFields + `}}
`
const initialInventoryFields = inventoryProductFields + inventoryQuantityFields
const inventoryProductFields = `
 id status metafield(namespace:"$app",key:"product_upload_source"){value}
 variants(first:31){pageInfo{hasNextPage} nodes{
 id sku selectedOptions{name value} inventoryPolicy
 inventoryItem { id `
const inventoryQuantityFields = `tracked inventoryLevel(locationId:$location,includeInactive:true) {
 isActive location {id} quantities(names:["available"]){name quantity}
 } }
 }}
`

type InventoryIdentity struct{ VariantID, ItemID string }
type InventoryObservation struct {
	Available *int
	Tracked   *bool
	Matches   bool
}
type remoteQuantity struct {
	Name     string `json:"name"`
	Quantity *int   `json:"quantity"`
}
type inventoryVariant struct {
	ID      string             `json:"id"`
	SKU     string             `json:"sku"`
	Options []DraftMediaOption `json:"selectedOptions"`
	Policy  string             `json:"inventoryPolicy"`
	Item    struct {
		ID               string `json:"id"`
		Tracked          *bool  `json:"tracked"`
		RequiresShipping *bool  `json:"requiresShipping"`
		Level            struct {
			Active     *bool            `json:"isActive"`
			Location   channelID        `json:"location"`
			Quantities []remoteQuantity `json:"quantities"`
		} `json:"inventoryLevel"`
	} `json:"inventoryItem"`
}

// Align only complete, unique rows. A partial mapping cannot authorize a later publication.
func initialIdentities(d Draft, rows channelConnection[inventoryVariant]) []InventoryIdentity {
	if !validGID(d.InventoryLocation, "Location") || len(d.Variants) == 0 || len(d.Variants) > maxDraftVariants || !completeChannelProductPage(rows, len(d.Variants)) {
		return nil
	}
	out := make([]InventoryIdentity, len(d.Variants))
	seen := map[string]bool{}
	for _, row := range rows.Nodes {
		i := slices.IndexFunc(d.Variants, func(v DraftVariant) bool { return v.SKU == row.SKU })
		if i < 0 || row.SKU == "" || !validGID(row.ID, "ProductVariant") || !validGID(row.Item.ID, "InventoryItem") ||
			seen[row.ID] || seen[row.Item.ID] || out[i].VariantID != "" || len(d.Options) != len(d.Variants[i].Values) ||
			!matchChannelOptions(row.Options, d.Options, d.Variants[i].Values) {
			return nil
		}
		out[i] = InventoryIdentity{row.ID, row.Item.ID}
		seen[row.ID], seen[row.Item.ID] = true, true
	}
	return out
}

func checkQuantities(d Draft, ids []InventoryIdentity, rows channelConnection[inventoryVariant]) ([]InventoryObservation, error) {
	if len(ids) == 0 || !slices.Equal(initialIdentities(d, rows), ids) {
		return nil, ErrDraftUnverified
	}
	out := make([]InventoryObservation, len(ids))
	for i, id := range ids {
		row := rows.Nodes[slices.IndexFunc(rows.Nodes, func(v inventoryVariant) bool { return v.ID == id.VariantID })]
		level := row.Item.Level
		out[i].Tracked = row.Item.Tracked
		if level.Location.ID != d.InventoryLocation || level.Active == nil || !*level.Active || len(level.Quantities) != 1 || level.Quantities[0].Name != "available" {
			continue
		}
		actual := level.Quantities[0].Quantity
		out[i].Available = actual
		expected := d.Variants[i].Available
		out[i].Matches = expected != nil && actual != nil && *expected == *actual && row.Policy == "DENY" && row.Item.Tracked != nil && *row.Item.Tracked
	}
	return out, nil
}

func (c *AdminClient) CheckInitialInventory(ctx context.Context, expected Installation, token, productID string, d Draft, ids []InventoryIdentity) ([]InventoryObservation, error) {
	if !validGID(productID, "Product") || !sourceKeyPattern.MatchString(d.SourceKey) || !validGID(d.InventoryLocation, "Location") ||
		!c.inventoryAccess(ctx, expected, token) {
		return nil, ErrDraftUnverified
	}
	var data struct {
		Product *remoteProduct `json:"product"`
	}
	if err := c.query(ctx, expected.Domain, token, checkInventoryQuery, map[string]string{"id": productID, "location": d.InventoryLocation}, &data); err != nil ||
		data.Product == nil || data.Product.ID != productID || data.Product.Metafield.Value != d.SourceKey ||
		(data.Product.Status != "DRAFT" && data.Product.Status != "ACTIVE") {
		return nil, ErrDraftUnverified
	}
	// The original response can be missing. Align today's values for display only,
	// without treating a later read as proof of the identities at creation.
	if len(ids) == 0 {
		variants := data.Product.Variants
		rows, err := checkQuantities(d, initialIdentities(d, variants), variants)
		for i := range rows {
			rows[i].Matches = false
		}
		return rows, err
	}
	return checkQuantities(d, ids, data.Product.Variants)
}

func (c *AdminClient) inventoryAccess(ctx context.Context, expected Installation, token string) bool {
	return c.VerifyInventoryInstallation(ctx, expected, token, false) == nil
}

func (c *AdminClient) VerifyInventoryInstallation(ctx context.Context, expected Installation, token string, channel bool) error {
	if c == nil || !c.developmentStoresOnly {
		return ErrInstallationUnavailable
	}
	current, scopes, err := c.readInstallationScopes(ctx, expected.Domain, token, expected.AppID)
	if err != nil || current != expected || !containsScopes(scopes, InventoryScopes(channel)) {
		return ErrInstallationUnavailable
	}
	return nil
}

func (c *AdminClient) LookupInventoryDraft(ctx context.Context, expected Installation, token, source string) (ProductObservation, error) {
	if !sourceKeyPattern.MatchString(source) || !c.inventoryAccess(ctx, expected, token) || !c.shopifySourceDefinitionReady(ctx, expected.Domain, token) {
		return ProductObservation{}, ErrDraftUnverified
	}
	return c.FindDraftBySource(ctx, expected, token, source)
}
