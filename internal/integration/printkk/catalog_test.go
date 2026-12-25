package printkk

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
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

const token = "printkk-fixture-api-key"
const secret = "fixture-secret"

var fixtureTime = time.UnixMilli(1750233945814).UTC()

func fixtureAccess() pod.CatalogAccess {
	s := collection.Scope{OrganizationID: "org-a", ActorID: "actor-a", MemberID: "member-a"}
	return pod.CatalogAccess{Scope: s, Connection: pod.SupplierConnection{OrganizationID: s.OrganizationID, Provider: "printkk", AccountID: "account-a", Revision: "rev-a"}, Recheck: func(context.Context) error { return nil }}
}
func reply(body string, status int) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}
}
func TestScalarGETSignatureOfficialCanonicalFormat(t *testing.T) {
	// Independent HMAC implementation with the synthetic secret and the
	// official documented parameter normalization; no supplier request.
	q, err := signedQuery("/api/v1/product/page", url.Values{"current": []string{"2"}, "productName": []string{"Black Tee"}, "productType": []string{"template"}, "size": []string{"10"}, "ignored": []string{"null"}, "empty": []string{""}}, fixtureTime, secret)
	require.NoError(t, err)
	require.Equal(t, "c8380d2e0c0cb95354486683cecb86ae8dd4f2638d93e5c0c56ea6c5d7dde3e1", q.Get("signature"))
	require.Equal(t, "5000", q.Get("recvWindow"))
	require.Equal(t, "1750233945814", q.Get("timestamp"))
	require.False(t, q.Has("ignored"))
	require.False(t, q.Has("empty"))
	require.Contains(t, q.Encode(), "productName=Black+Tee")
	for _, bad := range []url.Values{{"x": []string{"one", "two"}}, {"timestamp": []string{"1"}}, {"signature": []string{"fake"}}, {"file": []string{"x"}}} {
		_, err = signedQuery("/api/v1/product/page", bad, fixtureTime, secret)
		require.Error(t, err)
	}
}

func TestPrintKKCatalogRetainsLiteralSpecificationsAndProductPrintGroups(t *testing.T) {
	a := fixtureAccess()
	reads := 0
	keys := catalogKeys(func(_ context.Context, s collection.Scope, c pod.SupplierConnection) (CatalogCredentials, error) {
		require.Equal(t, a.Scope, s)
		require.Equal(t, a.Connection, c)
		reads++
		return CatalogCredentials{s, c, token, secret}, nil
	})
	var calls []string
	client, e := NewCatalogClient(catalogTransport(func(r *http.Request) (*http.Response, error) {
		require.Equal(t, "GET", r.Method)
		require.Equal(t, "https", r.URL.Scheme)
		require.Equal(t, "api.printkk.com", r.URL.Host)
		require.Equal(t, token, r.Header.Get("Api-Key"))
		require.Empty(t, r.Header.Get("Authorization"))
		require.Empty(t, r.Header.Get("Cookie"))
		require.Nil(t, r.Body)
		require.NotContains(t, r.URL.String(), token)
		require.NotContains(t, r.URL.String(), secret)
		q := r.URL.Query()
		signature := q.Get("signature")
		require.Len(t, signature, 64)
		q.Del("signature")
		q.Del("timestamp")
		q.Del("recvWindow")
		expected, err := signedQuery(r.URL.Path, q, fixtureTime, secret)
		require.NoError(t, err)
		require.Equal(t, expected.Encode(), r.URL.RawQuery)
		calls = append(calls, r.URL.Path)
		switch r.URL.Path {
		case "/api/v1/product/page":
			require.Equal(t, "2", q.Get("current"))
			require.Equal(t, "1", q.Get("size"))
			require.Equal(t, "Tee", q.Get("productName"))
			require.Equal(t, "template", q.Get("productType"))
			return reply(`{"code":200,"success":true,"data":{"current":2,"size":1,"total":2,"records":[{"productCode":"P-A","productName":"Tee","productImageUrl":"https://images.printkk.com/main.png","productEffectImageUrl":"https://images.printkk.com/effect.png"}]}}`, 200), nil
		case "/api/v1/product/P-A":
			return reply(`{"code":200,"success":true,"data":{"productCode":"P-A","productName":"Tee","productCategoryName":"Apparel","productSpecifications":[{"productSpecificationId":9007199254740993,"productSpecificationName":"Black M","productSpecificationOriginalPrice":12.3400},{"productSpecificationId":9007199254740994,"productSpecificationName":"White M"}],"productPrintAreas":[{"isWhole":1,"printAreas":[{"printAreaCode":101,"printAreaName":"Whole"}]},{"isWhole":0,"printAreas":[{"printAreaCode":102,"printAreaName":"Front"},{"printAreaCode":103,"printAreaName":"Back"}]}]}}`, 200), nil
		case "/api/v1/product/category":
			require.Equal(t, "template", q.Get("productType"))
			return reply(`{"code":200,"success":true,"data":[{"id":1,"name":"Clothing","parentId":0,"hasChildren":true,"children":[{"id":2,"name":"Tee","parentId":1,"hasChildren":false,"children":[]}]}]}`, 200), nil
		default:
			t.Fatalf("unexpected request %s", r.URL.Path)
			return nil, pod.ErrUnavailable
		}
	}), keys, func() time.Time { return fixtureTime })
	require.NoError(t, e)
	page, err := client.ListCatalog(t.Context(), a, pod.CatalogQuery{Page: 2, Size: 1, Keyword: "Tee", ProductType: "template"})
	require.NoError(t, err)
	require.EqualValues(t, 2, page.Total)
	require.Equal(t, "P-A", page.Items[0].ID)
	require.Len(t, calls, 1)
	s := pod.CatalogSelection{ProductID: "P-A"}
	d, err := client.ReadCatalog(t.Context(), a, s)
	require.NoError(t, err)
	require.Equal(t, s, d.Selection)
	require.Len(t, d.Variants, 2)
	require.Equal(t, "9007199254740993", d.Variants[0].ID)
	require.Equal(t, "Black M", d.Variants[0].Name)
	require.Empty(t, d.Variants[0].Options, "not inferred from name")
	require.Equal(t, &pod.CatalogAmount{Amount: "12.3400"}, d.Variants[0].OriginalPrice)
	require.Nil(t, d.Variants[1].OriginalPrice)
	require.Empty(t, d.Variants[0].Placements)
	require.Len(t, d.ProductPrintGroups, 2)
	require.True(t, d.ProductPrintGroups[0].Whole)
	require.False(t, d.ProductPrintGroups[1].Whole)
	require.Equal(t, "102", d.ProductPrintGroups[1].Areas[0].Code)
	require.Empty(t, d.ProductPrintGroups[1].Areas[0].Position)
	require.Nil(t, d.ProductPrintGroups[1].Areas[0].Geometry)
	require.Contains(t, d.Missing, "price_currency")
	require.Contains(t, d.Missing, "sellable_sku")
	require.Equal(t, specificationSHA256, d.Evidence[0].SpecificationSHA256)
	raw, _ := json.Marshal(d)
	require.NotContains(t, string(raw), token)
	require.NotContains(t, string(raw), secret)
	cat, err := client.ListCatalogCategories(t.Context(), a, "template")
	require.NoError(t, err)
	require.Equal(t, "2", cat.Items[0].Children[0].ID)
	require.Equal(t, []string{"/api/v1/product/page", "/api/v1/product/P-A", "/api/v1/product/category"}, calls)
	require.EqualValues(t, 3, reads)
}

func TestPrintKKFailuresNeverExposeCredentialOrPartialFacts(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"code":200,"success":false,"msg":"fixture-secret"}`, 200},
		{`{"code":400,"success":true,"msg":"failure"}`, 200},
		{`{"code":200,"code":400,"success":true,"data":{}}`, 200},
		{`{"code":200,"success":true,"data":{"current":2,"size":10,"total":0,"records":[]}}`, 200},
		{`{"code":200,"success":true,"data":{"current":1,"size":10,"total":1,"records":[]}}`, 200},
		{`{"code":200,"success":true,"data":{"current":1,"size":10,"total":1,"records":[{"productCode":"P-A","productName":null}]}}`, 200},
		{"private " + secret, 401}, {"private " + secret, 429},
	} {
		a := fixtureAccess()
		reads, sends := 0, 0
		keys := catalogKeys(func(_ context.Context, s collection.Scope, c pod.SupplierConnection) (CatalogCredentials, error) {
			reads++
			return CatalogCredentials{s, c, token, secret}, nil
		})
		c, e := NewCatalogClient(catalogTransport(func(*http.Request) (*http.Response, error) { sends++; return reply(tc.body, tc.status), nil }), keys, func() time.Time { return fixtureTime })
		require.NoError(t, e)
		p, err := c.ListCatalog(t.Context(), a, pod.CatalogQuery{Page: 1, Size: 10})
		require.Error(t, err, tc.body)
		require.Empty(t, p)
		require.NotContains(t, err.Error(), secret)
		require.NotContains(t, err.Error(), token)
		require.Equal(t, 1, sends)
		require.Equal(t, 1, reads)
		a.Recheck = func(context.Context) error { return pod.ErrForbidden }
		_, err = c.ListCatalog(t.Context(), a, pod.CatalogQuery{Page: 1, Size: 10})
		require.ErrorIs(t, err, pod.ErrForbidden)
		require.Equal(t, 1, reads)
		require.Equal(t, 1, sends)
	}
}

func TestPrintKKDetailRequiresExactProductAndNativeSpecificationIdentity(t *testing.T) {
	for _, body := range []string{
		`{"productCode":"OTHER","productName":"Tee"}`,
		`{"productCode":"P-A","productName":"Tee","productSpecifications":[{"productSpecificationId":1,"productSpecificationName":"One"},{"productSpecificationId":1,"productSpecificationName":"Duplicate"}]}`,
		`{"productCode":"P-A","productName":"Tee","productSpecifications":[{"productSpecificationId":1,"productSpecificationName":"One","productSpecificationOriginalPrice":"12.30"}]}`,
		`{"productCode":"P-A","productName":"Tee","productPrintAreas":[{"printAreas":[{"printAreaCode":9,"printAreaName":"Front"}]}]}`,
	} {
		a := fixtureAccess()
		keys := catalogKeys(func(_ context.Context, s collection.Scope, c pod.SupplierConnection) (CatalogCredentials, error) {
			return CatalogCredentials{s, c, token, secret}, nil
		})
		c, err := NewCatalogClient(catalogTransport(func(r *http.Request) (*http.Response, error) {
			require.Equal(t, "/api/v1/product/P-A", r.URL.Path)
			return reply(`{"code":200,"success":true,"data":`+body+`}`, 200), nil
		}), keys, func() time.Time { return fixtureTime })
		require.NoError(t, err)
		d, err := c.ReadCatalog(t.Context(), a, pod.CatalogSelection{ProductID: "P-A"})
		require.ErrorIs(t, err, pod.ErrUnknown)
		require.Empty(t, d)
	}
}
