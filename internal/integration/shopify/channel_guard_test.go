package shopify

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelPublicationGuardChecksLaterPagesAndCatalogs(t *testing.T) {
	const product = "gid://shopify/Product/55"
	channel := OnlineStorePublication{PublicationID: "gid://shopify/Publication/6", ChannelID: "gid://shopify/Channel/7"}
	for _, scenario := range []string{"eligible", "staged market association", "scheduled online store", "incorrect POS channel", "another auto-published channel"} {
		t.Run(scenario, func(t *testing.T) {
			seen := map[string]int{}
			admin := NewDevelopmentAdminClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
				var q struct {
					Query     string
					Variables map[string]any
				}
				require.NoError(t, json.NewDecoder(req.Body).Decode(&q))
				catalog := q.Variables["catalog"]
				switch {
				case strings.Contains(q.Query, "ConfirmInstallation"):
					scopes := strings.Replace(installationFixture, `{"handle":"write_products"}`, `{"handle":"write_products"},{"handle":"read_publications"},{"handle":"write_publications"}`, 1)
					scopes = strings.Replace(scopes, `"currencyCode":"USD"`, `"currencyCode":"USD","plan":{"partnerDevelopment":true}`, 1)
					return fixtureResponse(200, scopes), nil
				case strings.Contains(q.Query, "ChannelPublicationList"):
					if catalog == "APP" && q.Variables["after"] == nil {
						return fixtureResponse(200, `{"data":{"publications":{"pageInfo":{"hasNextPage":true,"endCursor":"page-two"},"nodes":[]}}}`), nil
					}
					if catalog == "APP" {
						require.Equal(t, "page-two", q.Variables["after"])
						reply := `{"data":{"publications":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/Publication/6","autoPublish":false,"channels":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/Channel/7","handle":"online_store"}]}}]}}}`
						if scenario == "incorrect POS channel" {
							reply = strings.ReplaceAll(reply, "online_store", "pos")
						}
						if scenario == "another auto-published channel" {
							reply = strings.Replace(reply, `"nodes":[{"id":"gid://shopify/Publication/6"`, `"nodes":[{"id":"gid://shopify/Publication/9","autoPublish":true},{"id":"gid://shopify/Publication/6"`, 1)
						}
						return fixtureResponse(200, reply), nil
					}
					return fixtureResponse(200, `{"data":{"publications":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}`), nil
				case strings.Contains(q.Query, "ChannelPublicationAssociations"):
					seen[catalog.(string)]++
					if scenario == "scheduled online store" && catalog == "APP" {
						return fixtureResponse(200, `{"data":{"product":{"id":"gid://shopify/Product/55","resourcePublicationsV2":{"pageInfo":{"hasNextPage":false},"nodes":[{"isPublished":false,"publication":{"id":"gid://shopify/Publication/6"}}]}}}}`), nil
					}
					if scenario == "staged market association" && catalog == "MARKET" {
						return fixtureResponse(200, `{"data":{"product":{"id":"gid://shopify/Product/55","resourcePublicationsV2":{"pageInfo":{"hasNextPage":false},"nodes":[{"publication":{"id":"gid://shopify/Publication/9"}}]}}}}`), nil
					}
					return fixtureResponse(200, `{"data":{"product":{"id":"gid://shopify/Product/55","resourcePublicationsV2":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`), nil
				case strings.Contains(q.Query, "ChannelPublicationStatus"):
					return fixtureResponse(200, `{"data":{"product":{"id":"gid://shopify/Product/55","status":"DRAFT","publishedOnPublication":false}}}`), nil
				default:
					t.Fatalf("unexpected Shopify document %s", q.Query)
					return nil, nil
				}
			})})
			_, _, err := admin.PrepareGuardedChannelWrite(context.Background(), productInstallation(), "fixture-token", product, channel)
			if scenario != "eligible" {
				require.ErrorIs(t, err, ErrChannelScopeUnverified)
				return
			}
			require.NoError(t, err)
			require.Equal(t, map[string]int{"APP": 1, "MARKET": 1, "COMPANY_LOCATION": 1, "NONE": 1}, seen)
		})
	}
}
