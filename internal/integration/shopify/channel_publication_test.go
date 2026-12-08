package shopify

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestChannelPublicationWireCorrelatesAndUsesOneMutation(t *testing.T) {
	const product = "gid://shopify/Product/55"
	const publication = "gid://shopify/Publication/6"
	var mutations []string
	active, published := false, false
	admin := NewDevelopmentAdminClient(&http.Client{Transport: transportFunc(func(req *http.Request) (*http.Response, error) {
		var request struct {
			Query     string
			Variables map[string]any
		}
		require.NoError(t, json.NewDecoder(req.Body).Decode(&request))
		switch {
		case strings.Contains(request.Query, "ConfirmInstallation"):
			scopes := strings.Replace(installationFixture, `{"handle":"write_products"}`, `{"handle":"write_products"},{"handle":"read_publications"},{"handle":"write_publications"}`, 1)
			scopes = strings.Replace(scopes, `"currencyCode":"USD"`, `"currencyCode":"USD","plan":{"partnerDevelopment":true}`, 1)
			return fixtureResponse(http.StatusOK, scopes), nil
		case strings.Contains(request.Query, "ChannelPublicationList"):
			if request.Variables["catalog"] == "APP" {
				return fixtureResponse(200, `{"data":{"publications":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/Publication/6","autoPublish":false,"channels":{"pageInfo":{"hasNextPage":false},"nodes":[{"id":"gid://shopify/Channel/7","handle":"online_store"}]}}]}}}`), nil
			}
			return fixtureResponse(200, `{"data":{"publications":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}`), nil
		case strings.Contains(request.Query, "ChannelPublicationAssociations"):
			return fixtureResponse(200, `{"data":{"product":{"id":"gid://shopify/Product/55","resourcePublicationsV2":{"pageInfo":{"hasNextPage":false},"nodes":[]}}}}`), nil
		case strings.Contains(request.Query, "ChannelPublicationStatus"):
			status := "DRAFT"
			if active {
				status = "ACTIVE"
			}
			response, err := json.Marshal(map[string]any{"data": map[string]any{"product": map[string]any{"id": product, "status": status, "publishedOnPublication": published}}})
			require.NoError(t, err)
			return fixtureResponse(http.StatusOK, string(response)), nil
		case strings.Contains(request.Query, "productUpdate"):
			require.Contains(t, request.Query, "userErrors { field message }")
			mutations = append(mutations, "activate")
			require.Equal(t, map[string]any{"product": map[string]any{"id": product, "status": "ACTIVE"}}, request.Variables)
			active = true
			return fixtureResponse(http.StatusOK, `{"data":{"productUpdate":{"product":{"id":"gid://shopify/Product/55","status":"ACTIVE"},"userErrors":[]}}}`), nil
		case strings.Contains(request.Query, "publishablePublish"):
			mutations = append(mutations, "publish")
			require.Equal(t, map[string]any{"id": product, "input": []any{map[string]any{"publicationId": publication}}}, request.Variables)
			published = true
			return fixtureResponse(http.StatusOK, `{"data":{"publishablePublish":{"publishable":{"id":"gid://shopify/Product/55"},"userErrors":[]}}}`), nil
		default:
			t.Fatalf("unexpected query %s", request.Query)
			return nil, nil
		}
	})})
	ctx := context.Background()
	installation := productInstallation()
	channel := OnlineStorePublication{PublicationID: publication, ChannelID: "gid://shopify/Channel/7"}
	writer, _, err := admin.PrepareGuardedChannelWrite(ctx, installation, "fixture-token", product, channel)
	require.NoError(t, err)
	require.NoError(t, writer.Activate(ctx))
	require.Error(t, writer.Activate(ctx))
	observation, err := admin.FindChannelPublication(ctx, installation, "fixture-token", product, publication)
	require.NoError(t, err)
	require.Equal(t, ChannelPublicationObservation{ProductID: product, Active: true}, observation)
	writer, _, err = admin.PrepareGuardedChannelWrite(ctx, installation, "fixture-token", product, channel)
	require.NoError(t, err)
	require.NoError(t, writer.Publish(ctx))
	require.Error(t, writer.Publish(ctx))
	observation, err = admin.FindChannelPublication(ctx, installation, "fixture-token", product, publication)
	require.NoError(t, err)
	require.Equal(t, ChannelPublicationObservation{ProductID: product, Active: true, Published: true}, observation)
	require.Equal(t, []string{"activate", "publish"}, mutations)
}
