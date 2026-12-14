package shopify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	domain "github.com/henryxu1008/shuomi-ai-commerce/internal/marketplace/shopify"
	"github.com/stretchr/testify/require"
	"net/http"
	"strings"
	"testing"
	"time"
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

func TestDeliveryRequiresVerifiedSourceAndCompleteSelections(t *testing.T) {
	const creator = `{"id":"gid://shopify/App/42","shopifyDeveloped":true}`
	const exclusions = `{"matchType":"ALL","conditions":[],"selections":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`
	const selection = `{"product":{"id":"gid://shopify/Product/7"},"variantIds":null}`
	const prefix = `{"data":{"collection":{"id":"gid://shopify/Collection/2","updatedAt":"2026-12-01T00:00:00Z","resourcePublications":{"pageInfo":{"hasNextPage":false},"nodes":[]},"sources":[{"__typename":"CollectionConditionsSource","id":"gid://shopify/CollectionConditionsSource/2","app":` + creator + `,"shareable":false,"targetType":"PRODUCTS","inclusion":{"conditions":[],"selections":`
	const suffix = `},"exclusion":` + exclusions + `}]}}}`
	for _, scenario := range []string{"registered", "unregistered", "another creator", "creator became null", "missing variants", "already selected", "page not complete", "two pages"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			selCalls := 0
			client := testDeliveryAdmin(t, "", func(q string, vars map[string]any) string {
				require.NotContains(t, q, "mutation")
				if strings.Contains(q, "query DeliverySelections") {
					selCalls++
					page := `{"pageInfo":{"hasNextPage":false},"nodes":[` + selection + `]}`
					switch scenario {
					case "missing variants":
						page = strings.ReplaceAll(page, "variantIds", "missing")
					case "already selected":
						page = strings.ReplaceAll(page, "Product/7", "Product/9")
					case "page not complete":
						page = strings.ReplaceAll(page, `"hasNextPage":false`, `"hasNextPage":true`)
					case "two pages":
						if selCalls == 1 {
							page = strings.ReplaceAll(page, `"hasNextPage":false`, `"hasNextPage":true,"endCursor":"next"`)
						} else {
							require.Equal(t, "next", vars["after"])
							page = strings.ReplaceAll(page, "Product/7", "Product/8")
						}
					}
					return prefix + page + suffix
				}
				observed := creator
				switch scenario {
				case "another creator":
					observed = strings.ReplaceAll(creator, "App/42", "App/99")
				case "creator became null":
					observed = "null"
				}
				return strings.NewReplacer(`"app":null`, `"app":`+observed, `"exclusion":null`, `"exclusion":`+exclusions).Replace(sourceFixture)
			})
			r, err := client.deliveryReader(ctx, productInstallation(), "test")
			require.NoError(t, err)
			if scenario != "unregistered" {
				r.sourceScope = DeliverySourceScope{
					Registration: DeliverySourceRegistration{
						CollectionID: "gid://shopify/Collection/2", SourceID: "gid://shopify/CollectionConditionsSource/2",
						CreatorAppID: "gid://shopify/App/42", StoreVersion: 1, EvidenceDigest: strings.Repeat("b", 64),
						APIVersion: DeliveryVersion, VerifiedAt: time.Now().Add(-time.Minute),
					},
					BindingDigest: strings.Repeat("a", 64),
				}
			}
			got, err := r.collection(ctx, "gid://shopify/Product/9", "gid://shopify/Collection/2")
			require.NoError(t, err)
			if scenario == "registered" || scenario == "two pages" {
				require.True(t, got.CanAdd)
				require.True(t, got.SourceEvidence.Valid())
				require.JSONEq(t, exclusions, string(got.ObservedExclusion))
				require.Equal(t, r.sourceScope.BindingDigest, got.SourceEvidence.BindingDigest)
				require.NotEqual(t, got.ExpectedMembersDigest, got.SourceEvidence.MembersDigest)
				require.GreaterOrEqual(t, selCalls, 1)
				return
			}
			require.False(t, got.CanAdd)
			require.Empty(t, got.SourceEvidence)
		})
	}
}

func TestBoundDeliveryAdditionRechecksBeforeSendAndVerifiesMemberSet(t *testing.T) {
	const collectionID = "gid://shopify/Collection/2"
	const sourceID = "gid://shopify/CollectionConditionsSource/2"
	const product = "gid://shopify/Product/9"
	const first = "gid://shopify/Product/7"
	const second = "gid://shopify/Product/8"
	const job = "gid://shopify/Job/51"
	for _, scenario := range []string{"confirmed", "selection drift before send", "owner revoked before send", "Shopify refusal", "same member count with wrong product", "creator changed after send", "exclusion added after send"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := context.Background()
			sends, guards := 0, 0
			refresh := false
			client := testDeliveryAdmin(t, "", func(q string, v map[string]any) string {
				var app, revision string
				app = `{"id":"gid://shopify/App/42","shopifyDeveloped":true}`
				revision = "2026-12-01T00:00:00Z"
				exclusion := `{"matchType":"ALL","conditions":[],"selections":{"pageInfo":{"hasNextPage":false},"nodes":[]}}`
				members := []string{first, second}
				if sends > 0 {
					revision = "2026-12-01T00:00:01Z"
					members = append(members, product)
					if scenario == "same member count with wrong product" {
						members[1] = "gid://shopify/Product/11"
					}
					if scenario == "creator changed after send" {
						app = "null"
					}
					if scenario == "exclusion added after send" {
						exclusion = strings.Replace(exclusion, `"nodes":[]`, `"nodes":[{"__typename":"CollectionExclusionProductSelection"}]`, 1)
					}
				} else if refresh && scenario == "selection drift before send" {
					members[1] = "gid://shopify/Product/11"
				}
				switch {
				case strings.Contains(q, "mutation AddDeliveryProduct"):
					sends++
					require.Equal(t, map[string]any{"product": product, "id": collectionID, "source": sourceID}, v)
					require.Contains(t, q, "selectionsToAdd:[{productId:$product}]")
					require.NotContains(t, q, "variantIds")
					if scenario == "Shopify refusal" {
						return `{"data":{"collectionUpdate":{"collection":null,"job":null,"userErrors":[{"field":["collection","sourcesToUpdate"],"message":"This source cannot be edited"}]}}}`
					}
					return `{"data":{"collectionUpdate":{"collection":{"id":"` + collectionID + `","updatedAt":"2026-12-01T00:00:01Z"},"job":{"id":"` + job + `"},"userErrors":[]}}}`
				case strings.Contains(q, "query DeliveryJob"):
					return `{"data":{"job":{"id":"` + job + `","done":true}}}`
				case strings.Contains(q, "query DeliverySelections"):
					nodes := []string{}
					for _, member := range members {
						nodes = append(nodes, `{"product":{"id":"`+member+`"},"variantIds":null}`)
					}
					fixture := strings.NewReplacer(
						`"product":{"id":"gid://shopify/Product/9","inCollection":false,"variantsInCollection":null}`, `"_":null`,
						`"inclusion":{"conditions":[]}`, `"inclusion":{"conditions":[],"selections":{"pageInfo":{"hasNextPage":false},"nodes":[`+strings.Join(nodes, ",")+`]}}`,
						`"app":null`, `"app":`+app, `"exclusion":null`, `"exclusion":`+exclusion, "2026-12-01T00:00:00Z", revision,
					).Replace(sourceFixture)
					return fixture
				default:
					return strings.NewReplacer(
						`"inCollection":false`, fmt.Sprintf(`"inCollection":%t`, sends > 0), `"app":null`, `"app":`+app,
						`"exclusion":null`, `"exclusion":`+exclusion,
						"2026-12-01T00:00:00Z", revision,
					).Replace(sourceFixture)
				}
			})
			scope := DeliverySourceScope{
				Registration: DeliverySourceRegistration{
					CollectionID: collectionID, SourceID: sourceID, CreatorAppID: "gid://shopify/App/42",
					StoreVersion: 1, APIVersion: DeliveryVersion, EvidenceDigest: strings.Repeat("a", 64), VerifiedAt: time.Now().Add(-time.Minute),
				},
				BindingDigest: strings.Repeat("b", 64),
			}
			r, err := client.deliveryReader(ctx, productInstallation(), "test")
			require.NoError(t, err)
			r.sourceScope = scope
			observed, err := r.collection(ctx, product, collectionID)
			require.NoError(t, err)
			require.True(t, observed.CanAdd)
			require.Zero(t, sends)
			target := domain.DeliveryRepair{
				CollectionID: collectionID, SourceID: sourceID, Title: observed.Title, Revision: observed.Revision,
				SourceEvidence: observed.SourceEvidence, ExpectedMembersDigest: observed.ExpectedMembersDigest,
			}
			writer, err := client.PrepareDeliveryAddition(ctx, productInstallation(), "test", product, target, scope)
			require.NoError(t, err)
			refresh = true
			result, err := writer.Add(ctx, func(context.Context) error {
				guards++
				if scenario == "owner revoked before send" {
					return errors.New("window closed")
				}
				return nil
			})
			if scenario == "selection drift before send" || scenario == "owner revoked before send" {
				require.ErrorIs(t, err, ErrDeliveryIncomplete)
				require.Zero(t, sends)
				return
			}
			require.NoError(t, err)
			if scenario == "Shopify refusal" {
				require.True(t, result.Rejected)
				require.Empty(t, result.JobID)
				require.Len(t, result.Digest, 64)
				_, err = writer.Add(ctx, func(context.Context) error { return nil })
				require.Error(t, err)
				require.Equal(t, 1, sends)
				return
			}
			require.Equal(t, job, result.JobID)
			require.Equal(t, 1, guards)
			require.Equal(t, 1, sends)
			evidence := domain.DeliverySourceEvidence{BindingDigest: scope.BindingDigest, MembersDigest: target.ExpectedMembersDigest}
			full := client.VerifyDeliveryMember(ctx, productInstallation(), "test", product, collectionID, sourceID, job, evidence, scope)
			require.Equal(t, scenario == "confirmed", full)
			drift := scope
			drift.BindingDigest = strings.Repeat("c", 64)
			require.False(t, client.VerifyDeliveryMember(ctx, productInstallation(), "test", product, collectionID, sourceID, job, evidence, drift))
			_, err = writer.Add(ctx, func(context.Context) error { return nil })
			require.Error(t, err)
			require.Equal(t, 1, sends)
		})
	}
}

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
		source, reason := fixture.Data.Collection.source(DeliverySourceScope{})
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
			f, err := client.DeliveryFacts(context.Background(), productInstallation(), "test", product, d, to, DeliverySourceScope{})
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
			writer, err := client.PrepareDeliveryAddition(context.Background(), productInstallation(), "test", product, target, DeliverySourceScope{})
			if scenario == "drift" || scenario == "member" {
				require.Error(t, err)
				require.Zero(t, count)
				return
			}
			require.NoError(t, err)
			copy := *writer
			got, err := writer.Add(context.Background(), nil)
			if scenario == "success" || scenario == "job" {
				require.NoError(t, err)
				require.Equal(t, scenario == "job", got.JobID != "")
				require.NotEmpty(t, got.Digest)
			} else {
				require.Error(t, err)
			}
			_, err = copy.Add(context.Background(), nil)
			require.Error(t, err)
			require.Equal(t, 1, count)
		})
	}
}
