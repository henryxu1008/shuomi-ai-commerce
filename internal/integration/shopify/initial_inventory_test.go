package shopify

import (
	"context"
	"encoding/json"
	"github.com/stretchr/testify/require"
	"net/http"
	"strings"
	"testing"
)

const locationA = "gid://shopify/Location/17"

func TestDraftInitialInventoryInput(t *testing.T) {
	d := Draft{Title: "Sample", SourceKey: fixtureSourceKey, Currency: "USD", Variants: []DraftVariant{{SKU: "A", Price: "9.90"}}}
	input, err := d.input()
	require.NoError(t, err)
	plain, _ := json.Marshal(input)
	require.NotContains(t, string(plain), "inventory")
	d.InventoryLocation = locationA
	_, err = d.input()
	require.ErrorIs(t, err, ErrInvalidRequest)
	zero := 0
	d.Variants[0].Available = &zero
	input, err = d.input()
	require.NoError(t, err)
	raw, _ := json.Marshal(input.Variants)
	require.JSONEq(t, `[{"sku":"A","price":"9.90","optionValues":[{"optionName":"Title","name":"Default Title"}],"inventoryItem":{"tracked":true},"inventoryQuantities":[{"locationId":"gid://shopify/Location/17","name":"available","quantity":0}]}]`, string(raw))
	for _, location := range []string{"", "gid://shopify/Product/17", locationA + "?x", strings.Repeat("a", 200)} {
		d.InventoryLocation = location
		_, err = d.input()
		require.ErrorIs(t, err, ErrInvalidRequest)
	}
	d.InventoryLocation = locationA
	for _, bad := range []int{-1, 2147483648} {
		d.Variants[0].Available = &bad
		_, err = d.input()
		require.ErrorIs(t, err, ErrInvalidRequest)
	}
}

func TestInventoryIdentityAndObservation(t *testing.T) {
	d := Draft{InventoryLocation: locationA, SourceKey: fixtureSourceKey, Options: []DraftOption{{Name: "Size", Values: []string{"S", "M"}}}}
	rows := channelConnection[inventoryVariant]{}
	end := false
	rows.PageInfo.HasNextPage = &end
	for i, size := range []string{"S", "M"} {
		count := 34 - i
		tracked := true
		d.Variants = append(d.Variants, DraftVariant{SKU: size, Values: []string{size}, Available: &count})
		row := inventoryVariant{ID: "gid://shopify/ProductVariant/1" + string(rune('1'+i)), SKU: size, Options: []DraftMediaOption{{Name: "Size", Value: size}}, Policy: "DENY"}
		row.Item.ID = "gid://shopify/InventoryItem/8" + string(rune('1'+i))
		row.Item.Tracked = &tracked
		row.Item.Level.Active = &tracked
		row.Item.Level.Location.ID = locationA
		q := count
		row.Item.Level.Quantities = []remoteQuantity{{"available", &q}}
		rows.Nodes = append([]inventoryVariant{row}, rows.Nodes...)
	}
	ids := initialIdentities(d, rows)
	require.Len(t, ids, 2)
	report, err := checkQuantities(d, ids, rows)
	require.NoError(t, err)
	require.True(t, report[0].Matches && report[1].Matches)
	rows.Nodes[0].Item.Level.Quantities[0].Quantity, rows.Nodes[1].Item.Level.Quantities[0].Quantity = rows.Nodes[1].Item.Level.Quantities[0].Quantity, rows.Nodes[0].Item.Level.Quantities[0].Quantity
	report, err = checkQuantities(d, ids, rows)
	require.NoError(t, err)
	require.False(t, report[0].Matches || report[1].Matches)
	rows.Nodes[0].Item.Level.Quantities[0].Quantity = nil
	report, err = checkQuantities(d, ids, rows)
	require.NoError(t, err)
	require.Nil(t, report[1].Available)
	rows.Nodes[0].ID = "gid://shopify/ProductVariant/900"
	_, err = checkQuantities(d, ids, rows)
	require.Error(t, err)
	rows.PageInfo.HasNextPage = nil
	require.Empty(t, initialIdentities(d, rows))
}

func TestInventoryLocationAndDraftBoundOnce(t *testing.T) {
	ctx := context.Background()
	const node = `{"id":"gid://shopify/Location/17","name":"East","address":{"city":"A","country":"USA"},"isActive":true,"isFulfillmentService":false,"fulfillsOnlineOrders":true}`
	for _, scenario := range []string{"ok", "lost scope", "missing flag", "inactive", "service", "not online", "repeat cursor", "duplicate", "moved"} {
		t.Run(scenario, func(t *testing.T) {
			calls, creates := 0, 0
			admin := NewDevelopmentAdminClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				var q struct {
					Query     string
					Variables map[string]any
				}
				require.NoError(t, json.NewDecoder(req.Body).Decode(&q))
				switch {
				case strings.Contains(q.Query, "ConfirmInstallation"):
					scopes := strings.Replace(installationFixture, `"currencyCode":"USD"`, `"currencyCode":"USD","plan":{"partnerDevelopment":true}`, 1)
					if scenario != "lost scope" {
						scopes = strings.Replace(scopes, `{"handle":"write_products"}`, `{"handle":"write_products"},{"handle":"read_locations"},{"handle":"read_inventory"}`, 1)
					}
					return fixtureResponse(200, scopes), nil
				case strings.Contains(q.Query, "metafieldDefinition"):
					return fixtureResponse(200, sourceDefinitionFixture), nil
				case strings.Contains(q.Query, "locations("):
					calls++
					require.Contains(t, q.Query, "includeLegacy:false")
					require.Contains(t, q.Query, "primary: location")
					if calls == 1 || scenario == "repeat cursor" {
						return fixtureResponse(200, `{"data":{"locations":{"pageInfo":{"hasNextPage":true,"endCursor":"next"},"nodes":[]},"primary":{"id":"gid://shopify/Location/17"}}}`), nil
					}
					require.Equal(t, "next", q.Variables["after"])
					body := node
					switch scenario {
					case "missing flag":
						body = strings.Replace(body, `"isFulfillmentService":false,`, "", 1)
					case "inactive":
						body = strings.Replace(body, "true", "false", 1)
					case "service":
						body = strings.Replace(body, "false", "true", 1)
					case "not online":
						body = strings.Replace(body, `"fulfillsOnlineOrders":true`, `"fulfillsOnlineOrders":false`, 1)
					case "duplicate":
						body += "," + node
					}
					return fixtureResponse(200, `{"data":{"locations":{"pageInfo":{"hasNextPage":false},"nodes":[`+body+`]},"primary":{"id":"gid://shopify/Location/17"}}}`), nil
				case strings.Contains(q.Query, "location(id:"):
					body := node
					if scenario == "moved" {
						body = strings.Replace(body, "East", "West", 1)
					}
					return fixtureResponse(200, `{"data":{"location":`+body+`}}`), nil
				case strings.Contains(q.Query, "productSet("):
					creates++
					raw, _ := json.Marshal(q.Variables)
					require.NotContains(t, string(raw), "identifier")
					require.Contains(t, string(raw), `"quantity":0`)
					return fixtureResponse(200, `{"data":{"productSet":{"userErrors":[],"product":{"id":"gid://shopify/Product/15","status":"DRAFT","metafield":{"value":"`+fixtureSourceKey+`"},"variants":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/ProductVariant/91","sku":"A","selectedOptions":[{"name":"Title","value":"Default Title"}],"inventoryItem":{"id":"gid://shopify/InventoryItem/11"}}]}}}}}`), nil
				default:
					t.Fatal("unexpected request")
					return nil, nil
				}
			})})
			locations, primary, err := admin.InitialInventoryLocations(ctx, productInstallation(), "fixture-token")
			if scenario != "ok" && scenario != "moved" {
				require.Empty(t, locations)
				require.Zero(t, creates)
				return
			}
			require.NoError(t, err)
			require.Len(t, locations, 1)
			require.Equal(t, locationA, primary)
			w, err := admin.VerifyInitialDraftWrite(ctx, productInstallation(), "fixture-token", locations[0])
			if scenario == "moved" {
				require.Error(t, err)
				require.Zero(t, creates)
				return
			}
			require.NoError(t, err)
			zero := 0
			d := Draft{Title: "Sample", Currency: "USD", SourceKey: fixtureSourceKey, InventoryLocation: locationA, Variants: []DraftVariant{{SKU: "A", Price: "9.90", Available: &zero}}}
			got, err := w.Create(ctx, d)
			require.NoError(t, err)
			require.Len(t, got.InventoryIDs, 1)
			_, err = w.Create(ctx, d)
			require.Error(t, err)
			require.Equal(t, 1, creates)
		})
	}
}
