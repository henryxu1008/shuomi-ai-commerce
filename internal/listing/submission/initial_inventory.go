package submission

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"slices"
	"strconv"
	"strings"
)

type ShopifyInventoryProof struct {
	Version  int               `json:"version"`
	Expected string            `json:"expected"`
	Source   string            `json:"source"`
	Anchored bool              `json:"anchored"`
	Rows     []inventoryAnchor `json:"rows,omitempty"`
}
type inventoryAnchor struct {
	SourceID string                    `json:"sourceId"`
	RowHash  string                    `json:"rowHash"`
	Identity shopify.InventoryIdentity `json:"identity"`
}

func inventoryEvidence(d shopify.Draft, ids []shopify.InventoryIdentity, recovered bool) *ShopifyInventoryProof {
	i := d.InitialInventory
	if i == nil {
		return nil
	}
	p := &ShopifyInventoryProof{Version: 1, Expected: i.Hash(), Source: "creation"}
	// The original custom ID proves the product only. A later read cannot establish historical variant identity.
	if recovered {
		p.Source = "lookup"
		return p
	}
	if len(ids) != len(i.Rows) || len(ids) != len(d.Variants) || len(ids) == 0 {
		return p
	}
	rows := make([]inventoryAnchor, 0, len(ids))
	for _, r := range i.Rows {
		pos := slices.IndexFunc(d.Variants, func(v shopify.DraftVariant) bool { return r.SKU == v.SKU })
		if pos < 0 {
			return p
		}
		rows = append(rows, inventoryAnchor{r.SourceID, collection.Digest(r), ids[pos]})
	}
	p.Rows, p.Anchored = rows, true
	if !p.valid() {
		p.Rows, p.Anchored = nil, false
	}
	return p
}
func validInventoryGID(id, kind string) bool {
	digits, ok := strings.CutPrefix(id, "gid://shopify/"+kind+"/")
	n, e := strconv.ParseUint(digits, 10, 64)
	return ok && n > 0 && e == nil && strconv.FormatUint(n, 10) == digits
}
func (p *ShopifyInventoryProof) valid() bool {
	if p == nil || p.Version != 1 || !isExecutionDigest(p.Expected) || (p.Source != "creation" && p.Source != "lookup") {
		return false
	}
	if !p.Anchored {
		return len(p.Rows) == 0
	}
	if p.Source != "creation" || len(p.Rows) == 0 || len(p.Rows) > 30 {
		return false
	}
	last := ""
	seen := map[string]bool{}
	for _, r := range p.Rows {
		id := r.Identity
		if r.SourceID <= last || !isExecutionDigest(r.RowHash) || seen[id.ItemID] || seen[id.VariantID] || !validInventoryGID(id.ItemID, "InventoryItem") || !validInventoryGID(id.VariantID, "ProductVariant") {
			return false
		}
		last = r.SourceID
		seen[id.ItemID], seen[id.VariantID] = true, true
	}
	return true
}
func (p *ShopifyInventoryProof) identities(d shopify.Draft) []shopify.InventoryIdentity {
	if !p.valid() || !p.Anchored || d.InitialInventory == nil || p.Expected != d.InitialInventory.Hash() || len(p.Rows) != len(d.InitialInventory.Rows) || len(p.Rows) != len(d.Variants) {
		return nil
	}
	ids := make([]shopify.InventoryIdentity, len(p.Rows))
	for j, r := range d.InitialInventory.Rows {
		pos := slices.IndexFunc(d.Variants, func(v shopify.DraftVariant) bool { return r.SKU == v.SKU })
		if pos < 0 || ids[pos].ItemID != "" || r.SourceID != p.Rows[j].SourceID || collection.Digest(r) != p.Rows[j].RowHash {
			return nil
		}
		ids[pos] = p.Rows[j].Identity
	}
	return ids
}
func (r OfficialReceipt) InventoryIdentities(d shopify.Draft) []shopify.InventoryIdentity {
	return r.ShopifyInventory.identities(d)
}
func (r OfficialReceipt) shopifyResponseHash() string {
	if r.ShopifyInventory == nil {
		return collection.Digest(*r.Shopify)
	}
	if !r.ShopifyInventory.valid() {
		return ""
	}
	return collection.Digest([]any{r.Shopify, r.ShopifyInventory})
}
func (r OfficialReceipt) MatchesInventory(intent OfficialIntent) bool {
	if r.ShopifyInventory == nil {
		return intent.InitialInventoryHash == ""
	}
	return r.ShopifyInventory.valid() && r.ShopifyInventory.Expected == intent.InitialInventoryHash
}
