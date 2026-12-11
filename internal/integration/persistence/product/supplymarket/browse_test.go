package supplymarketpersistence

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
	"github.com/stretchr/testify/require"
)

func TestProjectVisibleSelectionsNeverGuessesBetweenOriginals(t *testing.T) {
	const release = "r"
	a := collection.Receipt{ItemID: "a1111111-1111-4111-8111-111111111111"}
	b := collection.Receipt{ItemID: "b1111111-1111-4111-8111-111111111111"}
	refs := []selectionReference{{release, a}, {release, a}, {release, b}, {release, a}}
	for _, tt := range []struct {
		name    string
		visible map[string]collection.Receipt
		added   bool
		item    string
	}{
		{"no visible copy", nil, false, ""},
		{"replays of one visible item count once", map[string]collection.Receipt{a.ItemID: a}, true, a.ItemID},
		{"two visible items are ambiguous even after another replay", map[string]collection.Receipt{a.ItemID: a, b.ItemID: b}, true, ""},
		{"mismatching item is not visible proof", map[string]collection.Receipt{a.ItemID: b}, false, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			result := map[string]supplymarket.MarketData{release: {Added: new(false)}}
			projectVisibleSelections(result, refs, tt.visible)
			require.Equal(t, tt.added, *result[release].Added)
			require.Equal(t, tt.item, result[release].SavedItemID)
		})
	}
}
