package shopify

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

type InventoryLocation struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	City    string `json:"city,omitempty"`
	Country string `json:"country,omitempty"`
}

type InitialInventoryInput struct {
	Version      int                 `json:"version"`
	LocationID   string              `json:"locationId"`
	LocationHash string              `json:"locationHash"`
	Rows         []InventoryQuantity `json:"rows"`
}
type InventoryQuantity struct {
	SourceID string `json:"sourceId"`
	Quantity *int   `json:"quantity"`
}
type InitialInventory struct {
	Version  int               `json:"version"`
	Location InventoryLocation `json:"location"`
	Rows     []InventoryRow    `json:"rows"`
}
type InventoryOption struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}
type InventoryRow struct {
	SourceID string            `json:"sourceId"`
	SKU      string            `json:"sku"`
	Options  []InventoryOption `json:"options,omitempty"`
	Quantity int               `json:"quantity"`
}

func inventoryDigest(value any) string {
	data, err := json.Marshal(value)
	if err != nil {
		return ""
	}
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}
func (l InventoryLocation) Hash() string { return inventoryDigest(l) }
func (i InitialInventory) Hash() string  { return inventoryDigest(i) }

var locationGID = regexp.MustCompile("^gid://shopify/Location/[1-9][0-9]{0,19}$")

func (l InventoryLocation) Valid() bool {
	_, err := strconv.ParseUint(strings.TrimPrefix(l.ID, "gid://shopify/Location/"), 10, 64)
	return err == nil && locationGID.MatchString(l.ID) && draftText(l.Name) && len(l.Name) <= 512 &&
		(l.City == "" || draftText(l.City) && len(l.City) <= 256) && (l.Country == "" || draftText(l.Country) && len(l.Country) <= 256)
}

// FreezeInitialInventory binds quantities to the effective catalog rows, independent of UI order.
func FreezeInitialInventory(in InitialInventoryInput, location InventoryLocation, snapshot catalog.ProductSnapshot) (*InitialInventory, error) {
	if in.Version != 1 || !location.Valid() || in.LocationID != location.ID || in.LocationHash != location.Hash() ||
		len(in.Rows) == 0 || len(in.Rows) > 30 || len(in.Rows) != len(snapshot.Variants) || InspectDraftProduct(snapshot).Problem != nil {
		return nil, ErrDraft
	}
	quantities := make(map[string]int, len(in.Rows))
	for _, row := range in.Rows {
		if _, exists := quantities[row.SourceID]; exists || !draftText(row.SourceID) || len(row.SourceID) > 128 || row.Quantity == nil || *row.Quantity < 0 || *row.Quantity > 2147483647 {
			return nil, ErrDraft
		}
		quantities[row.SourceID] = *row.Quantity
	}
	inv := &InitialInventory{Version: 1, Location: location}
	seen := map[string]bool{}
	for _, variant := range snapshot.Variants {
		quantity, ok := quantities[variant.SourceID]
		if !ok || variant.SKU == "" || seen[variant.SKU] {
			return nil, ErrDraft
		}
		delete(quantities, variant.SourceID)
		seen[variant.SKU] = true
		options := make([]InventoryOption, 0, len(variant.Attributes))
		for _, o := range variant.Attributes {
			options = append(options, InventoryOption{o.Name, o.Value})
		}
		slices.SortFunc(options, func(a, b InventoryOption) int { return cmp.Compare(a.Name, b.Name) })
		inv.Rows = append(inv.Rows, InventoryRow{SourceID: variant.SourceID, SKU: variant.SKU, Options: options, Quantity: quantity})
	}
	slices.SortFunc(inv.Rows, func(a, b InventoryRow) int { return cmp.Compare(a.SourceID, b.SourceID) })
	return inv, nil
}

func BuildInitialDraft(input Input, snapshot catalog.ProductSnapshot, assets asset.ApprovedAssetInventory, currency string, location InventoryLocation) (Draft, error) {
	if input.InitialInventory == nil {
		return Draft{}, ErrDraft
	}
	frozen, err := FreezeInitialInventory(*input.InitialInventory, location, snapshot)
	if err != nil {
		return Draft{}, err
	}
	input.InitialInventory = nil
	draft, err := BuildDraft(input, snapshot, assets, currency)
	if err != nil {
		return Draft{}, err
	}
	draft.InitialInventory = frozen
	return draft, nil
}

// Recheck the persisted target against the input, including every option, without trusting array positions.
func (d Draft) MatchesInitialInventory(in *InitialInventoryInput) bool {
	i := d.InitialInventory
	if i == nil || in == nil {
		return i == nil && in == nil
	}
	if len(d.Variants) != len(i.Rows) || len(i.Rows) == 0 || len(i.Rows) > 30 {
		return false
	}
	snapshot := catalog.ProductSnapshot{Title: d.Title}
	for _, v := range d.Variants {
		pos := slices.IndexFunc(i.Rows, func(r InventoryRow) bool { return r.SKU == v.SKU })
		if pos < 0 || len(v.Values) != len(d.Options) {
			return false
		}
		variant := catalog.Variant{SourceID: i.Rows[pos].SourceID, SKU: v.SKU}
		for j, option := range d.Options {
			variant.Attributes = append(variant.Attributes, catalog.Attribute{Name: option.Name, Value: v.Values[j]})
		}
		snapshot.Variants = append(snapshot.Variants, variant)
	}
	check, err := FreezeInitialInventory(*in, i.Location, snapshot)
	return err == nil && check.Hash() == i.Hash()
}
