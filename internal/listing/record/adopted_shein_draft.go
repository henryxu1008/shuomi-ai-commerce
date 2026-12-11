package record

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

type AdoptedSheinSKU struct {
	Label     string                `json:"label,omitempty"`
	Packaging *catalog.SKUPackaging `json:"packaging,omitempty"`
}

// AdoptedSheinCopy is the bounded, buyer-facing portion of a local draft.
type AdoptedSheinCopy struct {
	ItemID        string            `json:"itemId"`
	Version       uint64            `json:"version,string"`
	Title         string            `json:"title"`
	SellingPoints []string          `json:"sellingPoints"`
	SKUs          []AdoptedSheinSKU `json:"skus"`
}

type AdoptedSheinSource struct {
	Scope         collection.Scope
	ItemID        string
	BatchID       string
	ProductKey    string
	Version       uint64
	PublicationID string
	ApplyID       string
}

type AdoptedSheinDraft struct {
	ID      string           `json:"draftId"`
	Preview AdoptedSheinCopy `json:"preview"`
	Digest  string           `json:"-"`
}

func ValidAdoptedSheinDigest(value string) bool {
	raw, err := hex.DecodeString(value)
	return len(raw) == sha256.Size && err == nil && strings.ToLower(value) == value
}

func AdoptedSheinDigest(source AdoptedSheinSource, doc AdoptedSheinCopy) (string, error) {
	source.BatchID = ""
	raw, err := json.Marshal(struct {
		Source AdoptedSheinSource
		Copy   AdoptedSheinCopy
	}{source, doc})
	if err != nil || len(raw) > MaxPayloadBytes || source.ItemID != doc.ItemID || source.Version != doc.Version {
		return "", ErrTooLarge
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

type AdoptedSheinDraftStore interface {
	ReadAdoptedSheinDraft(context.Context, AdoptedSheinSource) (AdoptedSheinDraft, error)
	SaveAdoptedSheinDraft(context.Context, AdoptedSheinSource, string, func(context.Context) error, func(context.Context) (AdoptedSheinCopy, error)) (AdoptedSheinDraft, error)
}
