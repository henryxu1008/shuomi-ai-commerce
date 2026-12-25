package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	podapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/integration/credentialprotection"
	podstore "github.com/henryxu1008/shuomi-ai-commerce/internal/integration/persistence/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
	"github.com/stretchr/testify/require"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type catalogFixtureIdentity struct {
	scope  collection.Scope
	manage bool
}
type catalogFixtureAuth struct{}
type catalogFixtureKey struct{}

func (catalogFixtureAuth) Authorize(ctx context.Context, p string) (collection.Scope, error) {
	a, ok := ctx.Value(catalogFixtureKey{}).(catalogFixtureIdentity)
	if !ok || p != supplymarket.PermissionRead && !(a.manage && p == authz.PermissionWorkbenchSourceAccountManage) {
		return collection.Scope{}, pod.ErrForbidden
	}
	return a.scope, nil
}

type catalogFixtureTransport struct{ calls atomic.Int32 }

func (c *catalogFixtureTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	c.calls.Add(1)
	body := ""
	if r.Method != "GET" {
		return nil, pod.ErrUnavailable
	}
	switch r.URL.Host + r.URL.Path {
	case "api.printify.com/v1/catalog/blueprints.json":
		if r.Header.Get("Authorization") != "Bearer fixture-pf-key" {
			return nil, pod.ErrForbidden
		}
		body = `[{"id":6,"title":"Fixture Tee"}]`
	case "api.printify.com/v1/catalog/blueprints/6.json":
		body = `{"id":6,"title":"Fixture Tee"}`
	case "api.printify.com/v1/catalog/blueprints/6/print_providers.json":
		body = `[{"id":7,"title":"Fixture Factory"}]`
	case "api.printify.com/v1/catalog/blueprints/6/print_providers/7/variants.json":
		body = `{"id":7,"variants":[{"id":8,"title":"Blue M","options":{"color":"Blue","size":"M"},"placeholders":[{"position":"front","decoration_method":"dtg","width":100,"height":200}]}]}`
	case "api.printkk.com/api/v1/product/page":
		if r.Header.Get("Api-Key") != "fixture-kk-key" {
			return nil, pod.ErrForbidden
		}
		size := r.URL.Query().Get("size")
		if size != "1" && size != "10" {
			return nil, pod.ErrInvalid
		}
		body = `{"success":true,"code":200,"data":{"current":1,"size":` + size + `,"total":1,"records":[{"productCode":"6","productName":"Fixture KK Mug"}]}}`
	case "api.printkk.com/api/v1/product/6":
		body = `{"success":true,"code":200,"data":{"productCode":"6","productName":"Fixture KK Mug","productSpecifications":[{"productSpecificationId":9007199254740993,"productSpecificationName":"Large","productSpecificationOriginalPrice":2.00}],"productPrintAreas":[{"isWhole":1,"printAreas":[{"printAreaCode":8,"printAreaName":"Whole"}]}]}}`
	default:
		return nil, pod.ErrUnavailable
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body))}, nil
}
func newCatalogHTTPFixture(t *testing.T) (*gin.Engine, *catalogFixtureTransport) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	c, e := tcpostgres.Run(ctx, "postgres:16-alpine", tcpostgres.WithDatabase("pod_http_catalog_fixture"), tcpostgres.WithUsername("catalog_fixture_owner"), tcpostgres.WithPassword("isolated-catalog-http"), tcpostgres.BasicWaitStrategies())
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, c.Terminate(context.Background())) })
	dsn, e := c.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, e)
	db, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	require.NoError(t, e)
	pool, e := db.DB()
	require.NoError(t, e)
	t.Cleanup(func() { require.NoError(t, pool.Close()) })
	require.NoError(t, podstore.InstallSupplierBindingSchema(db))
	repo, e := podstore.NewSupplierBindingRepository(ctx, db)
	require.NoError(t, e)
	protection, e := credentialprotection.NewAESGCM("pod-catalog-fixture-key", make([]byte, 32))
	require.NoError(t, e)
	transport := &catalogFixtureTransport{}
	service, e := podapp.NewSupplierBindings(catalogFixtureAuth{}, repo, protection, transport, time.Now)
	require.NoError(t, e)
	require.Zero(t, int(transport.calls.Load()))
	router := gin.New()
	for _, r := range SupplierCatalogRoutes(service, func(ctx context.Context, token string) (context.Context, error) {
		switch token {
		case "Bearer manager-a":
			return context.WithValue(ctx, catalogFixtureKey{}, catalogFixtureIdentity{collection.Scope{"org-a", "actor-a", "member-a"}, true}), nil
		case "Bearer reader-a":
			return context.WithValue(ctx, catalogFixtureKey{}, catalogFixtureIdentity{collection.Scope{"org-a", "actor-b", "member-b"}, false}), nil
		case "Bearer manager-b":
			return context.WithValue(ctx, catalogFixtureKey{}, catalogFixtureIdentity{collection.Scope{"org-b", "actor-c", "member-c"}, true}), nil
		}
		return ctx, pod.ErrForbidden
	}) {
		router.Handle(r.Method, r.Path, r.Handler)
	}
	return router, transport
}

func TestSupplierCatalogHTTPPostgresOneShotAndIsolation(t *testing.T) {
	router, transport := newCatalogHTTPFixture(t)
	call := func(method, path, role, key, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, BasePath+path, strings.NewReader(body))
		if method == "GET" {
			req.Body = http.NoBody
		}
		req.Header.Set("Authorization", "Bearer "+role)
		if key != "" {
			req.Header.Set("Idempotency-Key", key)
			req.Header.Set("Content-Type", "application/json")
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}
	require.Equal(t, 200, call("GET", "/supplier-accounts", "manager-a", "", "").Code)
	require.Zero(t, int(transport.calls.Load()))
	op := uuid.NewString()
	body := `{"provider":"printify","accountId":"","expectedRevision":"0","operationId":"` + op + `","action":"save","token":"fixture-pf-key"}`
	require.Equal(t, 403, call("POST", "/supplier-accounts/configure", "reader-a", op, body).Code)
	r := call("POST", "/supplier-accounts/configure", "manager-a", op, body)
	require.Equal(t, 200, r.Code, r.Body.String())
	require.NotContains(t, r.Body.String(), "fixture-pf-key")
	require.Zero(t, int(transport.calls.Load()))
	var b pod.SupplierBindingMetadata
	require.NoError(t, json.Unmarshal(r.Body.Bytes(), &b))
	require.False(t, b.Verified)
	q := "?provider=printify&accountId=" + b.AccountID + "&revision=" + b.Revision + "&page=1&size=10"
	require.Equal(t, 403, call("GET", "/supplier-catalog/list"+q, "manager-a", "", "").Code)
	test := uuid.NewString()
	verify := `{"provider":"printify","accountId":"` + b.AccountID + `","revision":"1","operationId":"` + test + `","testGeneration":"0"}`
	require.Equal(t, 403, call("POST", "/supplier-accounts/verify", "reader-a", test, verify).Code)
	r = call("POST", "/supplier-accounts/verify", "manager-a", test, verify)
	require.Equal(t, 200, r.Code, r.Body.String())
	require.Contains(t, r.Body.String(), "Fixture Tee")
	require.Equal(t, 1, int(transport.calls.Load()))
	r = call("POST", "/supplier-accounts/verify", "manager-a", test, verify)
	require.Equal(t, 200, r.Code)
	require.NotContains(t, r.Body.String(), "Fixture Tee")
	require.Equal(t, 1, int(transport.calls.Load()))
	require.Equal(t, 403, call("GET", "/supplier-catalog/list"+q, "manager-b", "", "").Code)
	require.Equal(t, 400, call("GET", "/supplier-catalog/list"+q+"&provider=printkk", "reader-a", "", "").Code)
	r = call("GET", "/supplier-catalog/list"+q, "reader-a", "", "")
	require.Equal(t, 200, r.Code, r.Body.String())
	require.Contains(t, r.Body.String(), "Fixture Tee")
	require.Equal(t, 2, int(transport.calls.Load()))
	require.NotContains(t, r.Body.String(), "fixture-pf-key")
}
