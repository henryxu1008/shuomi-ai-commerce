package shopify

import (
	"context"
	"encoding/json"
	domain "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/stretchr/testify/require"
	"net/http"
	"strings"
	"testing"
)

const marketFixture = `{"data":{"shop":{"features":{"marketDrivenShipping":true}},"markets":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/Market/1","name":"USA","status":"ACTIVE","type":"REGION","conditions":{"conditionTypes":["REGION"],"regionsCondition":{"applicationLevel":"SPECIFIED","regions":{"pageInfo":{"hasNextPage":false},"nodes":[{"__typename":"MarketRegionCountry","code":"US"}]}}},"parentMarkets":{"nodes":[],"pageInfo":{"hasNextPage":false}},"delivery":{"shipping":{"isEnabled":true}}}]}}}`

func testDeliveryAdmin(t *testing.T, missing string, handler func(string, map[string]any) string) *AdminClient {
	return NewDevelopmentAdminClient(&http.Client{Transport: transportFunc(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "/admin/api/2026-10/graphql.json", r.URL.Path)
		var body struct {
			Query     string
			Variables map[string]any
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		var data string
		if strings.Contains(body.Query, "ConfirmInstallation") {
			data = strings.Replace(installationFixture, `"currencyCode":"USD"`, `"currencyCode":"USD","plan":{"partnerDevelopment":true}`, 1)
			data = strings.Replace(data, `{"handle":"write_products"}`, `{"handle":"write_products"},{"handle":"read_locations"},{"handle":"read_inventory"},{"handle":"read_markets"},{"handle":"read_shipping"},{"handle":"write_publications"}`, 1)
			if missing != "" {
				data = strings.Replace(data, missing, "not_granted", 1)
			}
		} else {
			data = handler(body.Query, body.Variables)
		}
		resp := fixtureResponse(200, data)
		resp.Header = make(http.Header)
		if missing != "version" {
			resp.Header.Set("X-Shopify-API-Version", "2026-10")
		}
		return resp, nil
	})})
}
func TestDeliveryMarketsFailClosed(t *testing.T) {
	for _, scenario := range []string{"ok", "version", "read_markets", "read_shipping", "truncated", "legacy", "missing shipping", "missing conditions", "graphql"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			admin := testDeliveryAdmin(t, scenario, func(doc string, _ map[string]any) string {
				calls++
				require.Contains(t, doc, "marketDrivenShipping")
				require.NotContains(t, doc, "mutation")
				switch scenario {
				case "truncated":
					return strings.Replace(marketFixture, `"hasNextPage":false`, `"hasNextPage":true`, 1)
				case "missing shipping":
					return strings.Replace(marketFixture, `"shipping"`, `"other"`, 1)
				case "missing conditions":
					return strings.Replace(marketFixture, `"conditions"`, `"other"`, 1)
				case "legacy":
					return strings.Replace(marketFixture, "true", "false", 1)
				case "graphql":
					return strings.Replace(marketFixture, `{"data"`, `{"errors":[{}],"data"`, 1)
				}
				return marketFixture
			})
			markets, err := admin.DeliveryMarkets(context.Background(), productInstallation(), "test")
			if scenario == "ok" {
				require.NoError(t, err)
				require.Len(t, markets, 1)
				require.Equal(t, []string{"US"}, markets[0].Countries)
			} else {
				require.Error(t, err)
				require.Empty(t, markets)
			}
			if strings.HasPrefix(scenario, "read_") || scenario == "version" {
				require.Zero(t, calls)
			}
		})
	}
}

func TestDeliveryConditionNullVsMissing(t *testing.T) {
	for _, tc := range []struct {
		value string
		ok    bool
	}{{`null`, true}, {`{}`, false}, {`{"pageInfo":{"hasNextPage":true},"nodes":[]}`, false}, {"", false}} {
		var g domain.DeliveryGroup
		err := addDeliveryCollections(&g, json.RawMessage(tc.value))
		require.Equal(t, tc.ok, err == nil)
	}
}

const ruleFixture = `{"data":{"market":{"id":"gid://shopify/Market/1","delivery":{"shipping":{"isEnabled":true,"optionDefinitions":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"option","__typename":"DeliveryFlatRateOptionDefinition","isActive":true,"currency":"USD","name":"Standard","freeDeliveryMinimumValue":{"currencyCode":"USD","amount":"70"},"rateGroups":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"g1","conditions":{"collections":null,"originLocations":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/Location/2"}]}},"rate":{"price":{"amount":"8","currencyCode":"USD"}}}]}}]}}}}}}`
const sourceFixture = `{"data":{"collection":{"id":"gid://shopify/Collection/2","title":"Existing","updatedAt":"2026-12-01T00:00:00Z","resourcePublications":{"pageInfo":{"hasNextPage":false},"nodes":[]},"sources":[{"__typename":"CollectionConditionsSource","id":"gid://shopify/CollectionConditionsSource/2","app":null,"shareable":false,"targetType":"PRODUCTS","inclusion":{"conditions":[]},"exclusion":null}]},"product":{"id":"gid://shopify/Product/9","inCollection":false,"variantsInCollection":null}}}`

func TestDeliverySourceNeedsPositiveEvidence(t *testing.T) {
	for _, tc := range []struct{ from, to, reason string }{
		{"CollectionConditionsSource/2", "CollectionConditionsSource/non-numeric", "collection_identity"},
		{`"shareable":false`, `"shareable":null`, "collection_owner"},
		{`"conditions":[]`, `"conditions":null`, "collection_rules_unverified"},
		{`"targetType":"PRODUCTS"`, `"targetType":"VARIANTS"`, "collection_type"},
		{`"hasNextPage":false`, `"hasNextPage":true`, "collection_visibility"},
	} {
		var fixture struct {
			Data struct {
				Collection collectionNode `json:"collection"`
			} `json:"data"`
		}
		require.NoError(t, json.Unmarshal([]byte(strings.Replace(sourceFixture, tc.from, tc.to, 1)), &fixture))
		source, reason := fixture.Data.Collection.source()
		require.Empty(t, source)
		require.Equal(t, tc.reason, reason)
	}
}

func TestDeliveryReadRulesAndSources(t *testing.T) {
	ctx := context.Background()
	for _, scenario := range []string{"ok", "incomplete", "shared", "automatic", "excluded", "empty exclusions", "unread exclusions", "missing exclusion fields", "exclusion field error", "app", "public", "member", "variant", "missing", "inactive", "unsupported", "multiple pages"} {
		t.Run(scenario, func(t *testing.T) {
			calls := 0
			client := testDeliveryAdmin(t, "", func(q string, v map[string]any) string {
				require.NotContains(t, q, "mutation")
				if strings.Contains(q, "optionDefinitions") {
					switch scenario {
					case "incomplete":
						return strings.Replace(ruleFixture, `"collections":null`, `"x":null`, 1)
					case "unsupported":
						return strings.Replace(ruleFixture, "DeliveryFlatRateOptionDefinition", "DeliverySomethingNew", 1)
					case "inactive":
						return strings.Replace(ruleFixture, `"isActive":true`, `"isActive":false`, 1)
					}
					return ruleFixture
				}
				require.Contains(t, q, "variantsInCollection")
				calls++
				switch scenario {
				case "missing":
					return strings.Replace(sourceFixture, "variantsInCollection", "missing", 1)
				case "shared":
					return strings.Replace(sourceFixture, `"shareable":false`, `"shareable":true`, 1)
				case "automatic":
					return strings.Replace(sourceFixture, `"conditions":[]`, `"conditions":[{}]`, 1)
				case "excluded":
					return strings.Replace(sourceFixture, `"exclusion":null`, `"exclusion":{"matchType":"ALL","conditions":[{"__typename":"CollectionSourceExclusionProductCondition"}],"selections":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`, 1)
				case "empty exclusions":
					return strings.Replace(sourceFixture, `"exclusion":null`, `"exclusion":{"matchType":"ALL","conditions":[],"selections":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`, 1)
				case "unread exclusions":
					return strings.Replace(sourceFixture, `"exclusion":null`, `"exclusion":{"matchType":"ALL","conditions":[],"selections":{"pageInfo":{"hasNextPage":true},"nodes":[]}}`, 1)
				case "missing exclusion fields":
					return strings.Replace(sourceFixture, `"exclusion":null`, `"exclusion":{"matchType":"ALL","conditions":[]}`, 1)
				case "exclusion field error":
					return strings.Replace(sourceFixture, `{"data":`, `{"errors":[{"message":"Access denied","path":["collection","sources",0,"exclusion"]}],"data":`, 1)
				case "app":
					return strings.Replace(sourceFixture, `"app":null`, `"app":{}`, 1)
				case "public":
					return strings.Replace(sourceFixture, `"nodes":[]`, `"nodes":[{}]`, 1)
				case "member":
					return strings.Replace(sourceFixture, `"inCollection":false`, `"inCollection":true`, 1)
				case "variant", "multiple pages":
					page := `{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/ProductVariant/12"}]}`
					if scenario == "multiple pages" && calls == 1 {
						page = `{"pageInfo":{"hasNextPage":true,"endCursor":"more"},"nodes":[{"id":"gid://shopify/ProductVariant/11"}]}`
					}
					return strings.Replace(sourceFixture, `"inCollection":false,"variantsInCollection":null`, `"inCollection":true,"variantsInCollection":`+page, 1)
				}
				return sourceFixture
			})
			r, err := client.deliveryReader(ctx, productInstallation(), "test")
			require.NoError(t, err)
			groups, err := r.groups(ctx, "gid://shopify/Market/1")
			if scenario == "incomplete" || scenario == "unsupported" || scenario == "inactive" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Len(t, groups, 1)
			require.Equal(t, "70", groups[0].FreeOver)
			c, err := r.collection(ctx, "gid://shopify/Product/9", "gid://shopify/Collection/2")
			if scenario == "missing" || scenario == "exclusion field error" {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, scenario == "ok" || scenario == "empty exclusions", c.CanAdd)
			want := map[string]string{"shared": "collection_shared", "automatic": "collection_automatic", "excluded": "collection_excluded", "unread exclusions": "collection_rules_unverified", "missing exclusion fields": "collection_rules_unverified", "app": "collection_app", "public": "collection_channels"}
			require.Equal(t, want[scenario], c.AddRestriction)
			if scenario == "multiple pages" {
				require.Len(t, c.Variants, 2)
				require.Equal(t, 2, calls)
			}
			if scenario == "variant" {
				require.Len(t, c.Variants, 1)
			}
		})
	}
}

func TestDeliverySnapshot(t *testing.T) {
	const product = "gid://shopify/Product/9"
	const stock = `{"data":{"location":{"id":"gid://shopify/Location/2","isActive":true,"fulfillsOnlineOrders":true,"isFulfillmentService":false},"product":{"id":"gid://shopify/Product/9","status":"DRAFT","requiresSellingPlan":false,"metafield":{"value":"` + fixtureSourceKey + `"},"variants":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/ProductVariant/11","sku":"S","selectedOptions":[{"name":"Size","value":"S"}],"inventoryPolicy":"DENY","inventoryItem":{"id":"gid://shopify/InventoryItem/81","requiresShipping":true,"tracked":true,"inventoryLevel":{"isActive":true,"location":{"id":"gid://shopify/Location/2"},"quantities":[{"name":"available","quantity":34}]}}}]}}}}`
	const profiles = `{"data":{"deliveryProfiles":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/DeliveryProfile/12","version":2}]}}}`
	qty := 34
	d := Draft{InventoryLocation: "gid://shopify/Location/2", SourceKey: fixtureSourceKey, Options: []DraftOption{{Name: "Size", Values: []string{"S"}}}, InventoryIDs: []InventoryIdentity{{"gid://shopify/ProductVariant/11", "gid://shopify/InventoryItem/81"}}, Variants: []DraftVariant{{SKU: "S", Values: []string{"S"}, Available: &qty}}}
	to := domain.DeliveryDestination{MarketID: "gid://shopify/Market/1", Country: "US"}
	for _, scenario := range []string{"ok", "profile drift", "unknown item", "app"} {
		t.Run(scenario, func(t *testing.T) {
			count := 0
			client := testDeliveryAdmin(t, "", func(q string, v map[string]any) string {
				require.NotContains(t, q, "mutation")
				switch {
				case strings.Contains(q, "deliveryProfiles"):
					count++
					if scenario == "profile drift" && count > 2 || scenario == "app" && strings.Contains(q, "merchantOwnedOnly") {
						return strings.Replace(profiles, `"version":2`, `"version":4`, 1)
					}
					return profiles
				case strings.Contains(q, "marketDrivenShipping"):
					return marketFixture
				case strings.Contains(q, "optionDefinitions"):
					return ruleFixture
				case strings.Contains(q, "requiresShipping"):
					if scenario == "unknown item" {
						return strings.Replace(stock, "Item/81", "Item/82", 1)
					}
					return stock
				default:
					t.Fatalf("unexpected query %s", q)
					return ""
				}
			})
			f, err := client.DeliveryFacts(context.Background(), productInstallation(), "test", product, d, to)
			if scenario == "ok" {
				require.NoError(t, err)
				require.Len(t, f.Stock, 1)
				require.True(t, f.Stock[0].Matches)
				require.Equal(t, 4, count)
				require.Equal(t, "gid://shopify/Market/1", f.RuleMarketID)
			} else {
				require.Error(t, err)
			}
		})
	}
}

func TestDeliveryRepairOneDelta(t *testing.T) {
	product := "gid://shopify/Product/9"
	target := domain.DeliveryRepair{CollectionID: "gid://shopify/Collection/2", SourceID: "gid://shopify/CollectionConditionsSource/2", Title: "Existing", Revision: "2026-12-01T00:00:00Z"}
	for _, scenario := range []string{"success", "job", "lost", "userErrors", "unknown", "member", "drift"} {
		t.Run(scenario, func(t *testing.T) {
			count := 0
			client := testDeliveryAdmin(t, "", func(q string, v map[string]any) string {
				if strings.Contains(q, "variantsInCollection") {
					if scenario == "drift" {
						return strings.Replace(sourceFixture, "2026-12-01", "2026-12-02", 1)
					}
					if scenario == "member" {
						return strings.Replace(sourceFixture, `"inCollection":false`, `"inCollection":true`, 1)
					}
					return sourceFixture
				}
				require.Contains(t, q, "collectionUpdate(")
				require.NotContains(t, q, "variantIds")
				require.Equal(t, map[string]any{"id": target.CollectionID, "source": target.SourceID, "product": product}, v)
				count++
				const reply = `{"data":{"collectionUpdate":{"collection":{"id":"gid://shopify/Collection/2","updatedAt":"2026-12-14T10:30:00Z"},"job":null,"userErrors":[]}}}`
				switch scenario {
				case "job":
					return strings.Replace(reply, `"job":null`, `"job":{"id":"gid://shopify/Job/7c3e9f2a-4b1d-4e6a-9f08-2d5c81b7a3e4"}`, 1)
				case "userErrors":
					return strings.Replace(reply, `"userErrors":[]`, `"userErrors":[{}]`, 1)
				case "unknown":
					return strings.Replace(reply, `"job":null,`, "", 1)
				case "lost":
					return ""
				}
				return reply
			})
			writer, err := client.PrepareDeliveryAddition(context.Background(), productInstallation(), "test", product, target)
			if scenario == "drift" || scenario == "member" {
				require.Error(t, err)
				require.Zero(t, count)
				return
			}
			require.NoError(t, err)
			copy := *writer
			got, err := writer.Add(context.Background())
			if scenario == "success" || scenario == "job" {
				require.NoError(t, err)
				require.Equal(t, scenario == "job", got.JobID != "")
				require.NotEmpty(t, got.Digest)
			} else {
				require.Error(t, err)
			}
			_, err = copy.Add(context.Background())
			require.Error(t, err)
			require.Equal(t, 1, count)
		})
	}
}
