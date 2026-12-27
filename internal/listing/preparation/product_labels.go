package preparation

import (
	"context"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
)

// An empty source identifies the first original item in a whole batch.
// A plan for a subset must instead name a member of its frozen selection.
type ProductPick struct {
	PreparationID string `json:"preparation_id"`
	SourceID      string `json:"source_id,omitempty"`
}

type ProductLabel struct {
	Title string `json:"title"`
	SKU   string `json:"sku,omitempty"`
}

// Some source platforms allow longer fields than the listing summary.
// Keep usable fields intact without truncating identifiers.
func productLabel(title, sku string) *ProductLabel {
	if len(title) > 2000 {
		title = ""
	}
	if len(sku) > 200 {
		sku = ""
	}
	if title == "" && sku == "" {
		return nil
	}
	return &ProductLabel{Title: title, SKU: sku}
}

type representativeReader interface {
	ReadRepresentatives(context.Context, Scope, []ProductPick) (map[ProductPick]SourceItem, error)
}

// ProductLabels supplements a supply read only when the same member also has
// Data access. Missing labels never substitute another product or version.
func (s *SourceSelector) ProductLabels(ctx context.Context, picks []ProductPick) map[ProductPick]*ProductLabel {
	if s == nil || ctx == nil || len(picks) == 0 || len(picks) > 100 {
		return nil
	}
	reader, ok := s.sources.(representativeReader)
	snapshots, canVisit := s.snapshots.(catalog.SnapshotPageReader)
	if !ok || !canVisit {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	scope, err := s.service.authorize(ctx, PermissionRead)
	if err != nil {
		return nil
	}
	owner, err := s.dataOwner(ctx, scope)
	if err != nil {
		return nil
	}
	expected := make(map[ProductPick]bool, len(picks))
	for _, p := range picks {
		if !collection.ValidID(p.PreparationID) || p.SourceID != "" && !collection.ValidID(p.SourceID) {
			return nil
		}
		expected[p] = true
	}
	rows, err := reader.ReadRepresentatives(ctx, scope, picks)
	if err != nil || len(rows) == 0 {
		return nil
	}
	items := make([]SourceItem, 0, len(rows))
	bySource := make(map[string][]ProductPick)
	for p, item := range rows {
		if !expected[p] || !validRetainedSource(item) || item.PreparationID != p.PreparationID || p.SourceID != "" && item.ID != p.SourceID {
			return nil
		}
		if len(bySource[item.ID]) == 0 {
			items = append(items, item)
		}
		bySource[item.ID] = append(bySource[item.ID], p)
	}
	labels := make(map[ProductPick]*ProductLabel, len(rows))
	err = s.visitRetained(ctx, scope, owner, snapshots, items, func(item SourceItem, snapshot catalog.PublishedSnapshot) {
		var sku string
		if variants := snapshot.Snapshot.Variants; len(variants) > 0 {
			sku = variants[0].SKU
		}
		label := productLabel(snapshot.Snapshot.Title, sku)
		if label == nil {
			return
		}
		for _, p := range bySource[item.ID] {
			labels[p] = label
		}
	})
	if err != nil {
		return nil
	}
	return labels
}
