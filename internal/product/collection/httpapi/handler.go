package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/preparation"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	sigjson "sigs.k8s.io/json"
)

const BasePath = "/api/v1/workbench/collections"

type Service interface {
	Mutate(context.Context, string, collection.Mutation) (collection.Receipt, error)
	ListBatches(context.Context, collection.Query) (collection.Page[collection.Batch], error)
	ReadBatch(context.Context, string) (collection.Batch, error)
	ListItems(context.Context, string, collection.Query) (collection.Page[collection.Item], error)
	ReadItem(context.Context, string) (collection.ItemDetail, error)
	ListOwnHistory(context.Context, string, uint64, int) (collection.OwnHistoryPage, error)
	ReadOwnVersion(context.Context, string, uint64) (collection.OwnVersionDetail, error)
	ReadOperation(context.Context, string) (collection.Receipt, error)
}

func Routes(service Service, bind func(context.Context, string) (context.Context, error), adopted ...AdoptedSheinHandlers) []httproute.Descriptor {
	var shein AdoptedSheinHandlers
	if len(adopted) > 0 {
		shein = adopted[0]
	}
	specs := []struct{ method, path, action string }{
		{http.MethodGet, BasePath + "/batches", "batches"},
		{http.MethodGet, BasePath + "/batches/:batch_id", "batch"},
		{http.MethodGet, BasePath + "/own-products", "own"},
		{http.MethodGet, BasePath + "/batches/:batch_id/items", "items"},
		{http.MethodGet, BasePath + "/items/:item_id", "detail"},
		{http.MethodGet, BasePath + "/items/:item_id/history", "history"},
		{http.MethodGet, BasePath + "/items/:item_id/history/:version", "history-detail"},
		{http.MethodGet, BasePath + "/items/:item_id/adopted/:version/shein-preview", "adopted-shein-preview"},
		{http.MethodGet, BasePath + "/items/:item_id/adopted/:version/shein-preview/draft", "adopted-shein-draft"},
		{http.MethodPost, BasePath + "/items/:item_id/adopted/:version/shein-preview/draft", "save-adopted-shein-draft"},
		{http.MethodGet, BasePath + "/by-key/:key", "operation"},
		{http.MethodPost, BasePath + "/commands", "mutate"},
		{http.MethodPost, BasePath + "/imports/preview", "import-preview"},
		{http.MethodGet, BasePath + "/imports/template", "import-template"},
		{http.MethodPost, BasePath + "/media", "media-upload"},
		{http.MethodGet, BasePath + "/media/:hash", "media-read"},
	}
	result := make([]httproute.Descriptor, 0, len(specs))
	for _, spec := range specs {
		permission := collection.PermissionRead
		if spec.action == "mutate" || spec.action == "import-preview" || strings.HasPrefix(spec.action, "media-") {
			permission = collection.PermissionManage
		}
		if spec.action == "adopted-shein-draft" {
			permission = preparation.PermissionRead
		}
		if spec.action == "save-adopted-shein-draft" {
			permission = preparation.PermissionManage
		}
		result = append(result, httproute.Descriptor{Method: spec.method, Path: spec.path, Module: "product-collection", Permission: permission, AuthPolicy: httproute.AuthPolicyVerifiedIdentity, OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, RequestTimeout: collection.Timeout, Handler: httproute.WithRequestBodyReadTimeout(3e9, func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			if service == nil || bind == nil {
				writeError(c, collection.ErrUnavailable)
				return
			}
			ctx, err := bind(c.Request.Context(), c.GetHeader("Authorization"))
			if err != nil {
				writeError(c, collection.ErrForbidden)
				return
			}
			var value any
			switch spec.action {
			case "adopted-shein-draft", "save-adopted-shein-draft":
				value, err = handleAdoptedSheinDraft(c, ctx, shein)
			case "history", "history-detail", "adopted-shein-preview":
				hasEncoding := c.GetHeader("Content-Encoding") != "" || spec.action == "adopted-shein-preview" && len(c.Request.Header.Values("Content-Encoding")) != 0
				if c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 || len(c.Request.Header.Values("Idempotency-Key")) != 0 || hasEncoding {
					httproute.RejectUnreadRequestBody(c)
					writeError(c, collection.ErrInvalid)
					return
				}
				if spec.action == "history" {
					before, limit, e := parseHistoryQuery(c.Request)
					if e != nil {
						writeError(c, e)
						return
					}
					value, err = service.ListOwnHistory(ctx, c.Param("item_id"), before, limit)
				} else {
					version, e := collection.ParseHistoryVersion(c.Param("version"))
					if e != nil || c.Request.URL.RawQuery != "" || spec.action == "adopted-shein-preview" && c.Request.URL.ForceQuery {
						writeError(c, collection.ErrInvalid)
						return
					}
					if spec.action == "history-detail" {
						value, err = service.ReadOwnVersion(ctx, c.Param("item_id"), version)
					} else if !collection.ValidID(c.Param("item_id")) {
						err = collection.ErrInvalid
					} else if shein.Preview == nil {
						err = collection.ErrUnavailable
					} else {
						value, err = shein.Preview(ctx, c.Param("item_id"), version)
					}
				}
			case "media-upload", "media-read":
				media, ok := service.(interface {
					UploadMedia(context.Context, collection.MediaIdentity, []byte) (collection.MediaImage, error)
					ReadMedia(context.Context, collection.MediaIdentity) (collection.MediaImage, error)
				})
				if !ok {
					writeError(c, collection.ErrUnavailable)
					return
				}
				if c.GetHeader("Content-Encoding") != "" || len(c.Request.Header.Values("Idempotency-Key")) != 0 {
					writeError(c, collection.ErrInvalid)
					return
				}
				if spec.action == "media-read" {
					q, parseErr := url.ParseQuery(c.Request.URL.RawQuery)
					if parseErr != nil || len(q) != 1 || len(q["bytes"]) != 1 || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
						httproute.RejectUnreadRequestBody(c)
						writeError(c, collection.ErrInvalid)
						return
					}
					n, e := strconv.ParseInt(q.Get("bytes"), 10, 64)
					if e != nil {
						writeError(c, collection.ErrInvalid)
						return
					}
					value, err = media.ReadMedia(ctx, collection.MediaIdentity{Hash: c.Param("hash"), Bytes: n})
				} else {
					if c.Request.URL.RawQuery != "" || c.GetHeader("Content-Type") != "application/octet-stream" || len(c.Request.Header.Values("X-Content-SHA256")) != 1 || c.Request.Body == nil {
						writeError(c, collection.ErrInvalid)
						return
					}
					raw, e := io.ReadAll(io.LimitReader(c.Request.Body, collection.MaxMediaBytes+1))
					if e != nil || len(raw) > collection.MaxMediaBytes {
						writeError(c, collection.ErrInvalid)
						return
					}
					value, err = media.UploadMedia(ctx, collection.MediaIdentity{Hash: c.GetHeader("X-Content-SHA256"), Bytes: int64(len(raw))}, raw)
				}
			case "import-preview", "import-template":
				imports, ok := service.(interface {
					PreviewImport(context.Context, []byte) (collection.ImportPreview, error)
					ImportTemplate(context.Context) (collection.ImportTemplate, error)
				})
				if !ok {
					writeError(c, collection.ErrUnavailable)
					return
				}
				if c.Request.URL.RawQuery != "" || c.Request.Header.Get("Content-Encoding") != "" || len(c.Request.Header.Values("Idempotency-Key")) != 0 {
					writeError(c, collection.ErrInvalid)
					return
				}
				if spec.action == "import-template" {
					if c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 {
						httproute.RejectUnreadRequestBody(c)
						writeError(c, collection.ErrInvalid)
						return
					}
					value, err = imports.ImportTemplate(ctx)
				} else {
					if c.Request.Header.Get("Content-Type") != "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" || c.Request.Body == nil {
						writeError(c, collection.ErrInvalid)
						return
					}
					raw, e := io.ReadAll(io.LimitReader(c.Request.Body, collection.MaxPayloadBytes+1))
					if e != nil || len(raw) > collection.MaxPayloadBytes {
						writeError(c, collection.ErrInvalid)
						return
					}
					value, err = imports.PreviewImport(ctx, raw)
				}
			case "batches", "items", "own":
				query, queryErr := parseQuery(c.Request)
				if queryErr != nil {
					writeError(c, queryErr)
					return
				}
				if spec.action == "batches" {
					value, err = service.ListBatches(ctx, query)
				} else {
					value, err = service.ListItems(ctx, c.Param("batch_id"), query)
				}
			case "batch":
				if c.Request.URL.RawQuery != "" || c.Request.ContentLength != 0 || len(c.Request.TransferEncoding) != 0 || len(c.Request.Header.Values("Idempotency-Key")) != 0 || c.GetHeader("Content-Encoding") != "" {
					writeError(c, collection.ErrInvalid)
					return
				}
				value, err = service.ReadBatch(ctx, c.Param("batch_id"))
			case "detail", "operation":
				if c.Request.URL.RawQuery != "" {
					writeError(c, collection.ErrInvalid)
					return
				}
				if spec.action == "detail" {
					var detail collection.ItemDetail
					detail, err = service.ReadItem(ctx, c.Param("item_id"))
					value = struct {
						collection.ItemDetail
						AdoptedSheinPreviewAvailable bool `json:"adoptedSheinPreviewAvailable,omitempty"`
					}{detail, shein.Preview != nil && detail.Item.Source.Kind == "own" && detail.Item.ArchivedAt == nil}
				} else {
					value, err = service.ReadOperation(ctx, c.Param("key"))
				}
			case "mutate":
				key, input, inputErr := readMutation(c.Request)
				if inputErr != nil {
					writeError(c, inputErr)
					return
				}
				value, err = service.Mutate(ctx, key, input)
			}
			if err != nil {
				writeError(c, err)
				return
			}
			raw, err := json.Marshal(value)
			responseLimit := collection.MaxPayloadBytes
			if spec.action == "detail" || spec.action == "history-detail" {
				responseLimit = collection.MaxDetailResponseBytes
			}
			if err != nil || len(raw) > responseLimit {
				writeError(c, collection.ErrUnavailable)
				return
			}
			c.Data(http.StatusOK, "application/json; charset=utf-8", raw)
		})})
	}
	return result
}
func parseQuery(request *http.Request) (collection.Query, error) {
	values, err := urlQuery(request.URL.RawQuery)
	if err != nil {
		return collection.Query{}, err
	}
	query := collection.Query{After: values["after"], Keyword: values["keyword"], Limit: 50}
	if values["limit"] != "" {
		query.Limit, err = strconv.Atoi(values["limit"])
	}
	if err != nil || query.Validate() != nil {
		return collection.Query{}, collection.ErrInvalid
	}
	return query, nil
}
func readMutation(request *http.Request) (string, collection.Mutation, error) {
	var input collection.Mutation
	keys := request.Header.Values("Idempotency-Key")
	media, params, err := mime.ParseMediaType(request.Header.Get("Content-Type"))
	if request.URL.RawQuery != "" || len(keys) != 1 || !collection.ValidID(keys[0]) || err != nil || media != "application/json" || params["charset"] != "" && !strings.EqualFold(params["charset"], "utf-8") || request.Header.Get("Content-Encoding") != "" && request.Header.Get("Content-Encoding") != "identity" || request.Body == nil {
		return "", input, collection.ErrInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(request.Body, collection.MaxPayloadBytes+1))
	if err != nil {
		return "", input, collection.ErrInvalid
	}
	input, err = ParseMutation(raw)
	if err != nil {
		return "", input, err
	}
	return keys[0], input, nil
}

// ParseMutation keeps type, presence and size validation shared by Collection
// and the explicit Workbench own-product confirmation.
func ParseMutation(raw []byte) (collection.Mutation, error) {
	var input collection.Mutation
	if len(raw) > collection.MaxPayloadBytes || !utf8.Valid(raw) {
		return input, collection.ErrInvalid
	}
	strict, err := sigjson.UnmarshalStrict(raw, &input, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
	if err != nil || len(strict) > 0 || !ownVariantNumbersDeclared(raw) || !revisionVersionDeclared(raw, input) {
		return input, collection.ErrInvalid
	}
	return input.WithVerifiedStockFields(), nil
}
func writeError(c *gin.Context, err error) {
	status, code := http.StatusServiceUnavailable, "DEPENDENCY_UNAVAILABLE"
	switch {
	case errors.Is(err, collection.ErrStorageExceeded):
		status, code = http.StatusConflict, "STORAGE_LIMIT_EXCEEDED"
	case errors.Is(err, collection.ErrInvalid):
		status, code = http.StatusBadRequest, "INVALID_REQUEST"
	case errors.Is(err, collection.ErrForbidden):
		status, code = http.StatusForbidden, "PERMISSION_DENIED"
	case errors.Is(err, collection.ErrNotFound):
		status, code = http.StatusNotFound, "NOT_FOUND"
	case errors.Is(err, collection.ErrConflict):
		status, code = http.StatusConflict, "REVISION_CONFLICT"
	case errors.Is(err, collection.ErrUnknown), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		status, code = http.StatusConflict, "OUTCOME_UNKNOWN"
	}
	c.JSON(status, gin.H{"code": code})
}
