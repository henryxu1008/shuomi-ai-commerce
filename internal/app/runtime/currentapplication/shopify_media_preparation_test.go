package currentapplication

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestShopifyMediaPreparationManifestAdmitsOnlyBoundedOwners(t *testing.T) {
	fixture := shopifyMediaTrialManifestFixture(t)
	product := fixture.ShopifyMediaTrial.ProductServing
	product.Database = "product_shopify_media_1639"
	assets := fixture.ShopifyMediaTrial.AssetDatabase
	assets.Database = "product_assets_shopify_media_1639"
	roles := DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "organization_membership_runtime", Password: "fixture", Database: "membership_fixture", MaxConnections: 2}
	money := DatabaseConfig{Host: "127.0.0.1", Port: 5432, User: "money_owner_runtime", Password: "fixture", Database: "money_fixture", MaxConnections: 2}
	fixture.StoreCenter, fixture.ShopifyMediaTrial = nil, nil
	fixture.ProductAcquisitionDatabase = &product
	fixture.StorageCapacity, fixture.MoneyOwnerDatabase = true, &money
	raw, err := json.Marshal(fixture)
	require.NoError(t, err)
	var document map[string]any
	require.NoError(t, json.Unmarshal(raw, &document))
	preparation := map[string]any{
		"organizationId": "org-test", "actorId": "actor-test", "memberId": "member-test",
		"saveKey": "00000000-0000-4000-8000-000000000001", "assetDatabase": assets, "rolePolicyDatabase": roles,
	}
	document["shopifyMediaTrialPreparation"] = preparation
	admit := func() error {
		body, err := json.Marshal(document)
		require.NoError(t, err)
		cfg, err := DecodeConfigDocument(body)
		if err != nil {
			return err
		}
		return cfg.validate()
	}
	require.NoError(t, admit())
	document["shopifyPairingTrial"] = true
	require.Error(t, admit())
	delete(document, "shopifyPairingTrial")
	document["acquisitionPlans"] = true
	require.Error(t, admit())
	delete(document, "acquisitionPlans")
	product.Database = "product_supply"
	document["productAcquisitionDatabase"] = product
	require.Error(t, admit())
}
