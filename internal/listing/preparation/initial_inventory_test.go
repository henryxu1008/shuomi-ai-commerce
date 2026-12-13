package preparation

import (
	"github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
)

func TestInventoryConfirmationBoundToOneSelection(t *testing.T) {
	frozen := &shopify.InitialInventory{Version: 1}
	c := &ShopifyUploadConfirmation{InitialInventory: frozen, InitialInventoryHash: frozen.Hash()}
	v := UploadPlanItemView{Step: OperationUpload, Facts: UploadPlanFacts{ShopifyConfirmation: c}}
	v.Item.SourceID = "source"
	in := UploadPlanContinueInput{SourceIDs: []string{"source"}}
	require.False(t, in.MatchesInventory(v))
	in.InitialInventoryHash = strings.Repeat("b", 64)
	require.False(t, in.MatchesInventory(v))
	in.InitialInventoryHash = c.InitialInventoryHash
	require.True(t, in.MatchesInventory(v))
	in.SourceIDs = []string{"other"}
	require.False(t, in.MatchesInventory(v))
	v.Facts.ShopifyConfirmation = nil
	require.False(t, in.MatchesInventory(v))
	in.InitialInventoryHash = ""
	require.True(t, in.MatchesInventory(v))
}
