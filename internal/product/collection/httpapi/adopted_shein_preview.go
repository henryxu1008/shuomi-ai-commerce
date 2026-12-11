package httpapi

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
)

type AdoptedSheinPreview struct {
	ItemID        string            `json:"itemId"`
	Version       uint64            `json:"version,string"`
	Title         string            `json:"title"`
	SellingPoints []string          `json:"sellingPoints"`
	SKUs          []AdoptedSheinSKU `json:"skus"`
}

type AdoptedSheinSKU struct {
	Label     string                `json:"label,omitempty"`
	Packaging *catalog.SKUPackaging `json:"packaging,omitempty"`
}

type ReadAdoptedSheinPreview func(context.Context, string, uint64) (AdoptedSheinPreview, error)
