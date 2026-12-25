package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	podapp "github.com/henryxu1008/shuomi-ai-commerce/internal/app/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/pod"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/supplymarket"
)

func SupplierCatalogRoutes(s *podapp.SupplierBindings, bind func(context.Context, string) (context.Context, error)) []httproute.Descriptor {
	specs := []spec{
		{"GET", "/supplier-accounts", "accounts", supplymarket.PermissionRead},
		{"POST", "/supplier-accounts/configure", "configure", authz.PermissionWorkbenchSourceAccountManage},
		{"POST", "/supplier-accounts/verify", "verify", authz.PermissionWorkbenchSourceAccountManage},
		{"GET", "/supplier-catalog/list", "list", supplymarket.PermissionRead},
		{"GET", "/supplier-catalog/detail", "detail", supplymarket.PermissionRead},
		{"GET", "/supplier-catalog/categories", "categories", supplymarket.PermissionRead},
	}
	routes := make([]httproute.Descriptor, 0, len(specs))
	for _, sp := range specs {
		access := httproute.OrganizationAccessPolicyCachedRead
		if sp.method == "POST" {
			access = httproute.OrganizationAccessPolicyLiveWrite
		}
		routes = append(routes, httproute.Descriptor{Method: sp.method, Path: BasePath + sp.path, Module: "supply-market", Permission: sp.permission, AuthPolicy: httproute.AuthPolicyCurrentIdentity, OrganizationAccessPolicy: access, RequestTimeout: 25 * time.Second, Handler: httproute.WithRequestBodyReadTimeout(5*time.Second, func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			c.Header("X-Content-Type-Options", "nosniff")
			if s == nil || bind == nil {
				writeError(c, pod.ErrUnavailable)
				return
			}
			if sp.method == "GET" && (c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) > 0 || c.Request.Body != nil && c.Request.Body != http.NoBody) {
				httproute.RejectUnreadRequestBody(c)
				writeError(c, pod.ErrInvalid)
				return
			}
			ctx, e := bind(c.Request.Context(), c.GetHeader("Authorization"))
			if e != nil {
				writeError(c, pod.ErrForbidden)
				return
			}
			var value any
			switch sp.action {
			case "accounts":
				if c.Request.URL.RawQuery != "" {
					writeError(c, pod.ErrInvalid)
					return
				}
				value, e = s.Metadata(ctx)
			case "configure":
				var cmd pod.SupplierBindingCommand
				key, err := readBody(c.Request, &cmd)
				if err != nil || key != cmd.OperationID {
					writeError(c, pod.ErrInvalid)
					return
				}
				value, e = s.Configure(ctx, cmd)
			case "verify":
				var cmd struct {
					Provider       string `json:"provider"`
					AccountID      string `json:"accountId"`
					Revision       string `json:"revision"`
					OperationID    string `json:"operationId"`
					TestGeneration string `json:"testGeneration"`
				}
				key, err := readBody(c.Request, &cmd)
				if err != nil || key != cmd.OperationID {
					writeError(c, pod.ErrInvalid)
					return
				}
				result, err := s.Verify(ctx, podapp.CatalogAccountSelection{Provider: cmd.Provider, AccountID: cmd.AccountID, Revision: cmd.Revision}, key, cmd.TestGeneration)
				e = err
				if e == nil {
					out := map[string]any{"binding": result.Binding}
					if result.Page != nil {
						out["page"] = wireCatalogPage(*result.Page)
					}
					value = out
				}
			case "list", "detail", "categories":
				account, q, err := catalogArguments(c.Request.URL.RawQuery, sp.action)
				if err != nil {
					writeError(c, err)
					return
				}
				switch sp.action {
				case "list":
					page, err := catalogInt(q.Get("page"))
					if err != nil {
						writeError(c, err)
						return
					}
					size, err := catalogInt(q.Get("size"))
					if err != nil {
						writeError(c, err)
						return
					}
					result, err := s.Catalog.List(ctx, account, pod.CatalogQuery{Page: page, Size: size, Keyword: q.Get("keyword"), CategoryID: q.Get("categoryId"), ProductType: q.Get("productType")})
					e = err
					if e == nil {
						value = wireCatalogPage(result)
					}
				case "detail":
					result, err := s.Catalog.Detail(ctx, account, pod.CatalogSelection{ProductID: q.Get("productId"), ManufacturerID: q.Get("manufacturerId")})
					e = err
					if e == nil {
						value = wireCatalogDetail(result)
					}
				case "categories":
					result, err := s.Catalog.Categories(ctx, account, q.Get("productType"))
					e = err
					if e == nil {
						value = map[string]any{"connection": wireConnection(result.Connection), "productType": result.ProductType, "items": wireCategories(result.Items)}
					}
				}
			}
			if e != nil {
				writeError(c, e)
				return
			}
			raw, e := json.Marshal(value)
			if e != nil || len(raw) > 2<<20 {
				writeError(c, pod.ErrUnavailable)
				return
			}
			c.Data(200, "application/json; charset=utf-8", raw)
		})})
	}
	return routes
}
func catalogInt(s string) (int, error) {
	n, e := strconv.Atoi(s)
	if e != nil || n < 1 || strconv.Itoa(n) != s {
		return 0, pod.ErrInvalid
	}
	return n, nil
}
func catalogArguments(raw, action string) (podapp.CatalogAccountSelection, url.Values, error) {
	zero := podapp.CatalogAccountSelection{}
	if len(raw) > 2048 {
		return zero, nil, pod.ErrInvalid
	}
	q, e := url.ParseQuery(raw)
	if e != nil {
		return zero, nil, pod.ErrInvalid
	}
	allowed := map[string]bool{"provider": true, "accountId": true, "revision": true}
	switch action {
	case "list":
		for _, k := range []string{"page", "size", "keyword", "categoryId", "productType"} {
			allowed[k] = true
		}
	case "detail":
		allowed["productId"] = true
		allowed["manufacturerId"] = true
	case "categories":
		allowed["productType"] = true
	default:
		return zero, nil, pod.ErrInvalid
	}
	for k, v := range q {
		if !allowed[k] || len(v) != 1 {
			return zero, nil, pod.ErrInvalid
		}
	}
	a := podapp.CatalogAccountSelection{Provider: q.Get("provider"), AccountID: q.Get("accountId"), Revision: q.Get("revision")}
	rev, e := pod.ParseSupplierRevision(a.Revision)
	if e != nil || rev < 1 || !pod.ValidCatalogProvider(a.Provider) || !collection.ValidID(a.AccountID) {
		return zero, nil, pod.ErrInvalid
	}
	return a, q, nil
}
