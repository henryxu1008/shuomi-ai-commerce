package submission

import (
	"testing"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/stretchr/testify/require"
)

func TestShopifySourceRequiresPODWriteAdmission(t *testing.T) {
	env, err := collection.OwnEnvelope(collection.StableID("fixture-product"), collection.OwnProduct{Title: "Fixture"})
	require.NoError(t, err)
	ordinary := env.Identity.SourceKey()
	env.Identity.SourcePlatform = collection.PODShopifyDraftSourcePlatform
	canonical := env.Identity.SourceKey()
	for _, tt := range []struct {
		name, kind, key string
		blocked         bool
	}{
		{"ordinary own", "own", ordinary, false},
		{"canonical own POD", "own", canonical, true},
		{"canonical key is protected even with another kind", "market", canonical, true},
		{"legacy finished retained binding", "sds_finished", ordinary, true},
		{"similar prefix is not a canonical key", "own", canonical + " with space", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.blocked, ShopifySourceRequiresPODWriteAdmission(preparation.SourceItem{
				Source: collection.Source{Kind: tt.kind, ProductKey: tt.key},
			}))
		})
	}
}
