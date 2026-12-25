package printify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/stretchr/testify/require"
)

type catalogTransport func(*http.Request) (*http.Response, error)

func (f catalogTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type catalogKeys func(context.Context, collection.Scope, pod.SupplierConnection) (CatalogCredentials, error)

func (f catalogKeys) ReadCatalogCredential(ctx context.Context, s collection.Scope, c pod.SupplierConnection) (CatalogCredentials, error) {
	return f(ctx, s, c)
}

const token = "fixture-printify-catalog-token"

func fixtureAccess() pod.CatalogAccess {
	s := collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	return pod.CatalogAccess{Scope: s, Connection: pod.SupplierConnection{OrganizationID: s.OrganizationID, Provider: "printify", AccountID: "account-a", Revision: "revision-a"}, Recheck: func(context.Context) error { return nil }}
}
func reply(body string, status int) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}
func TestPrintifyCatalogExactReadContract(t *testing.T) {
	a := fixtureAccess()
	var requests []string
	count := 0
	keys := catalogKeys(func(_ context.Context, s collection.Scope, c pod.SupplierConnection) (CatalogCredentials, error) {
		count++
		require.Equal(t, a.Scope, s)
		require.Equal(t, a.Connection, c)
		return CatalogCredentials{s, c, token}, nil
	})
	now := time.Date(2026, 12, 25, 1, 0, 0, 0, time.UTC)
	c, err := NewCatalogClient(catalogTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "GET", r.Method)
		require.Equal(t, "https", r.URL.Scheme)
		require.Equal(t, "api.printify.com", r.URL.Host)
		require.Empty(t, r.Header.Get("Cookie"))
		require.Equal(t, "Bearer "+token, r.Header.Get("Authorization"))
		require.Nil(t, r.Body)
		_, ok := r.Context().Deadline()
		require.True(t, ok)
		requests = append(requests, r.URL.RequestURI())
		switch r.URL.RequestURI() {
		case "/v1/catalog/blueprints.json":
			return reply(`[{"id":6,"title":"Tee Black","images":["https://images.printify.com/blue.jpg"],"token":"fixture-printify-catalog-token"},{"id":12,"title":"Other","images":[]}]`, 200), nil
		case "/v1/catalog/blueprints/6.json":
			return reply(`{"id":6,"title":"Tee Black","brand":"Gildan","model":"5000","images":["https://images.printify.com/blue.jpg"]}`, 200), nil
		case "/v1/catalog/blueprints/6/print_providers.json":
			return reply(`[{"id":7,"title":"Printer A","location":{"country":"US","city":"City"}},{"id":9,"title":"Printer B"}]`, 200), nil
		case "/v1/catalog/blueprints/6/print_providers/7/variants.json?show-out-of-stock=0":
			return reply(`{"id":7,"title":"Printer A","variants":[{"id":123,"title":"Black / M","options":{"color":"Black","size":"M"},"placeholders":[{"position":"front","decoration_method":"dtf","width":3100,"height":4000},{"position":"front","decoration_method":"dtg","width":3500,"height":4500}],"decoration_methods":["dtg","dtf"]},{"id":124,"title":"Printed label only","placeholders":[{"position":"back","decoration_method":"dtg"}]}]}`, 200), nil
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
			return nil, pod.ErrUnavailable
		}
	}), keys, func() time.Time { return now })
	require.NoError(t, err)
	page, err := c.ListCatalog(t.Context(), a, pod.CatalogQuery{Page: 1, Size: 1, Keyword: "tee"})
	require.NoError(t, err)
	require.EqualValues(t, 1, page.Total)
	require.Equal(t, "6", page.Items[0].ID)
	require.Len(t, requests, 1, "list never fans out")
	require.Equal(t, specificationSHA256, page.Evidence.SpecificationSHA256)
	pageBytes, _ := json.Marshal(page)
	require.NotContains(t, string(pageBytes), token)
	d, err := c.ReadCatalog(t.Context(), a, pod.CatalogSelection{ProductID: "6"})
	require.NoError(t, err)
	require.Len(t, d.Manufacturers, 2)
	require.Empty(t, d.Variants)
	require.Equal(t, []string{"/v1/catalog/blueprints.json", "/v1/catalog/blueprints/6.json", "/v1/catalog/blueprints/6/print_providers.json"}, requests)
	s := pod.CatalogSelection{ProductID: "6", ManufacturerID: "7"}
	d, err = c.ReadCatalog(t.Context(), a, s)
	require.NoError(t, err)
	require.Equal(t, s, d.Selection)
	require.Equal(t, pod.CatalogAvailableSubset, d.VariantFilter)
	require.Equal(t, "6", d.Product.ID)
	require.Equal(t, "123", d.Variants[0].ID)
	require.Equal(t, []pod.CatalogOption{{Name: "color", Value: "Black"}, {Name: "size", Value: "M"}}, d.Variants[0].Options)
	require.Equal(t, "front", d.Variants[0].Placements[0].Position)
	require.Equal(t, "dtf", d.Variants[0].Placements[0].DecorationMethod)
	require.Equal(t, &pod.CatalogGeometry{Width: 3100, Height: 4000, Unit: "px"}, d.Variants[0].Placements[0].Geometry)
	require.Equal(t, "dtg", d.Variants[0].Placements[1].DecorationMethod)
	require.Empty(t, d.Variants[1].Options, "no title parsing")
	require.Nil(t, d.Variants[1].Placements[0].Geometry)
	require.Nil(t, d.Variants[0].OriginalPrice)
	require.Equal(t, count, len(requests))
	require.Len(t, d.Evidence, 3)
	version := d.StableVersion()
	now = now.Add(time.Hour)
	d2, err := c.ReadCatalog(t.Context(), a, s)
	require.NoError(t, err)
	require.Equal(t, version, d2.StableVersion())
	require.NotEqual(t, d.Evidence[0].ObservedAt, d2.Evidence[0].ObservedAt)
	raw, _ := json.Marshal(d)
	require.NotContains(t, string(raw), token)
	_, err = c.ReadCatalog(t.Context(), a, pod.CatalogSelection{ProductID: "6", ManufacturerID: "999"})
	require.ErrorIs(t, err, pod.ErrNotFound)
	require.Equal(t, "/v1/catalog/blueprints/6/print_providers.json", requests[len(requests)-1], "no unverified factory read")
}

func TestPrintifyRejectsInvalidAuthorityRedirectsAndMalformedCatalog(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		status     int
	}{
		{"redirect", "", 302}, {"rate limit", "private " + token, 429}, {"duplicate", "`ignored`", 200},
		{"duplicate field", `[{"id":1,"id":2,"title":"Tee"}]`, 200}, {"duplicate id", `[{"id":1,"title":"Tee"},{"id":1,"title":"Tee"}]`, 200},
		{"null", `null`, 200}, {"missing id", `[{"title":"Tee"}]`, 200},
	} {
		t.Run(tt.name, func(t *testing.T) {
			a := fixtureAccess()
			reads, sends := 0, 0
			keys := catalogKeys(func(ctx context.Context, s collection.Scope, c pod.SupplierConnection) (CatalogCredentials, error) {
				reads++
				return CatalogCredentials{s, c, token}, nil
			})
			c, e := NewCatalogClient(catalogTransport(func(r *http.Request) (*http.Response, error) {
				sends++
				resp := reply(tt.body, tt.status)
				if tt.status == 302 {
					resp.Header.Set("Location", "https://example.invalid/steal")
				}
				return resp, nil
			}), keys, time.Now)
			require.NoError(t, e)
			_, err := c.ListCatalog(t.Context(), a, pod.CatalogQuery{Page: 1, Size: 10})
			require.Error(t, err)
			require.NotContains(t, err.Error(), token)
			require.EqualValues(t, 1, sends)
			require.EqualValues(t, 1, reads)
			a.Recheck = func(context.Context) error { return pod.ErrForbidden }
			_, err = c.ListCatalog(t.Context(), a, pod.CatalogQuery{Page: 1, Size: 10})
			require.ErrorIs(t, err, pod.ErrForbidden)
			require.EqualValues(t, 1, reads)
			require.EqualValues(t, 1, sends)
			a.Recheck = func(context.Context) error { return nil }
			_, err = c.ReadCatalog(t.Context(), a, pod.CatalogSelection{ProductID: "../7"})
			require.ErrorIs(t, err, pod.ErrInvalid)
			require.EqualValues(t, 1, reads)
			require.EqualValues(t, 1, sends)
		})
	}
}

func TestPrintifyVariantResponseIsBoundToTheSelectedManufacturer(t *testing.T) {
	a := fixtureAccess()
	keys := catalogKeys(func(_ context.Context, s collection.Scope, c pod.SupplierConnection) (CatalogCredentials, error) {
		return CatalogCredentials{s, c, token}, nil
	})
	c, err := NewCatalogClient(catalogTransport(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/v1/catalog/blueprints/6.json":
			return reply(`{"id":6,"title":"Tee"}`, 200), nil
		case "/v1/catalog/blueprints/6/print_providers.json":
			return reply(`[{"id":7,"title":"Maker"}]`, 200), nil
		default:
			return reply(`{"id":6,"variants":[]}`, 200), nil
		}
	}), keys, time.Now)
	require.NoError(t, err)
	d, err := c.ReadCatalog(t.Context(), a, pod.CatalogSelection{ProductID: "6", ManufacturerID: "7"})
	require.ErrorIs(t, err, pod.ErrUnknown)
	require.Empty(t, d)
}
