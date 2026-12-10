package imageagentapp

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/asset"
	"github.com/stretchr/testify/require"
)

func TestOwnProductDeliveryReusesRetainedApprovalOnlyForExactPublication(t *testing.T) {
	approved := asset.SourceSelectionRequest{ContextKind: asset.ImageDeliverySupplySource,
		ItemID: "77777777-7777-4777-8777-777777777777", OriginalPublicationID: "catalog-publication",
		OriginalSnapshotVersion: 2, EffectiveCatalogVersion: 3, TargetPlatform: "product",
		ApplyReceiptID: "99999999-9999-4999-8999-999999999999"}
	current := approved
	current.ContextKind = asset.ImageDeliveryOwnProductSource
	current.ItemID = "11111111-1111-4111-8111-111111111111"
	require.True(t, matchesApprovedDeliverySource(approved, approved))
	require.True(t, matchesApprovedDeliverySource(approved, current))
	require.False(t, matchesApprovedDeliverySource(current, approved))
	other := current
	other.OriginalPublicationID = "other-publication"
	require.False(t, matchesApprovedDeliverySource(approved, other))
	other = current
	other.EffectiveCatalogVersion++
	require.False(t, matchesApprovedDeliverySource(approved, other))
	other = current
	other.ApplyReceiptID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	require.False(t, matchesApprovedDeliverySource(approved, other))
}
