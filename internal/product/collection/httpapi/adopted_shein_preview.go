package httpapi

import (
	"context"
	"io"
	"mime"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/listing/record"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	sigjson "sigs.k8s.io/json"
)

type AdoptedSheinPreview = record.AdoptedSheinCopy
type AdoptedSheinSKU = record.AdoptedSheinSKU

type AdoptedSheinPreviewResponse struct {
	AdoptedSheinPreview
	CanOpenDraft bool   `json:"canOpenDraft,omitempty"`
	SaveDigest   string `json:"saveDigest,omitempty"`
}

type AdoptedSheinHandlers struct {
	Preview func(context.Context, string, uint64) (AdoptedSheinPreviewResponse, error)
	Read    func(context.Context, string, uint64) (record.AdoptedSheinDraft, error)
	Save    func(context.Context, string, uint64, string) (record.AdoptedSheinDraft, error)
}

func handleAdoptedSheinDraft(c *gin.Context, ctx context.Context, shein AdoptedSheinHandlers) (any, error) {
	r := c.Request
	id := c.Param("item_id")
	version, err := collection.ParseHistoryVersion(c.Param("version"))
	if err != nil || !collection.ValidID(id) || r.URL.RawQuery != "" || r.URL.ForceQuery || len(r.Header.Values("Idempotency-Key")) != 0 || len(r.Header.Values("Content-Encoding")) != 0 {
		httproute.RejectUnreadRequestBody(c)
		return nil, collection.ErrInvalid
	}
	if r.Method == http.MethodGet {
		if r.ContentLength != 0 || len(r.TransferEncoding) != 0 {
			httproute.RejectUnreadRequestBody(c)
			return nil, collection.ErrInvalid
		}
		if shein.Read == nil {
			return nil, collection.ErrNotFound
		}
		return shein.Read(ctx, id, version)
	}
	media, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(params) != 0 || r.Body == nil {
		httproute.RejectUnreadRequestBody(c)
		return nil, collection.ErrInvalid
	}
	raw, err := io.ReadAll(io.LimitReader(r.Body, 257))
	if err != nil || len(raw) > 256 {
		return nil, collection.ErrInvalid
	}
	var input struct {
		ExpectedDigest string `json:"expectedDigest"`
	}
	problems, err := sigjson.UnmarshalStrict(raw, &input, sigjson.DisallowDuplicateFields, sigjson.DisallowUnknownFields)
	if err != nil || len(problems) != 0 || !record.ValidAdoptedSheinDigest(input.ExpectedDigest) {
		return nil, collection.ErrInvalid
	}
	if shein.Save == nil {
		return nil, collection.ErrNotFound
	}
	return shein.Save(ctx, id, version, input.ExpectedDigest)
}
