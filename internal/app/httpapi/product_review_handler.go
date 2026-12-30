package httpapi

import (
	"context"
	"errors"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/catalog"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	sigjson "sigs.k8s.io/json"
)

// The isolated #36 profile retains its original route and database grants.
func productReviewRoutes(s *review.Service, bind func(context.Context, string) (context.Context, error)) []httproute.Descriptor {
	return productReviewRoutesForProfile(s, bind, false)
}

func productAgentReviewRoutes(s *review.Service, bind func(context.Context, string) (context.Context, error), projections ...productReviewContextProjector) []httproute.Descriptor {
	return productReviewRoutesForProfile(s, bind, true, projections...)
}

func productReviewRoutesForProfile(s *review.Service, bind func(context.Context, string) (context.Context, error), drafts bool, projections ...productReviewContextProjector) []httproute.Descriptor {
	base := "/api/product/text-proposals"
	type spec struct{ method, path, kind string }
	specs := []spec{
		{"GET", base, "list"}, {"GET", base + "/:proposal_id", "get"},
		{"POST", base + "/:proposal_id/decisions", "decision"},
		{"POST", base + "/:proposal_id/apply", "apply"},
		{"POST", base + "/:proposal_id/decisions/receipt", "decision-receipt"},
		{"POST", base + "/:proposal_id/apply/receipt", "apply-receipt"},
	}
	if drafts {
		specs = append(specs, spec{"POST", base + "/:proposal_id/draft", "draft"})
	}
	routes := make([]httproute.Descriptor, 0, len(specs))
	for _, spec := range specs {
		policy, permission := httproute.OrganizationAccessPolicyLiveWrite, authz.PermissionLocalAgentWrite
		if spec.kind == "get" || spec.kind == "list" {
			policy = httproute.OrganizationAccessPolicyCachedRead
			permission = authz.PermissionLocalAgentWrite
		}
		routes = append(routes, httproute.Descriptor{Method: spec.method, Path: spec.path, Module: "product-review", Permission: permission, AuthPolicy: httproute.AuthPolicyVerifiedIdentity, OrganizationAccessPolicy: policy, Handler: func(c *gin.Context) {
			// Read routes also need the current source authorization capability.
			// Projection availability cannot determine whether access is checked.
			if bind == nil {
				writeProductReviewError(c, review.ErrUnavailable)
				return
			}
			ctx, err := bind(c.Request.Context(), c.GetHeader("Authorization"))
			if err != nil {
				writeProductReviewError(c, err)
				return
			}
			c.Request = c.Request.WithContext(ctx)
			if err := reviewBodyDeadline(c); err != nil {
				writeProductReviewError(c, err)
				return
			}
			if spec.kind == "list" {
				listProductReviews(c, s)
				return
			}
			if spec.kind == "draft" {
				productReviewDraft(c, s)
				return
			}
			if len(projections) == 1 && projections[0] != nil {
				c.Set(productReviewContextProjectorKey, projections[0])
			}
			productReviewRequest(c, s, spec.kind)
		}})
	}
	return routes
}

// The service timeout starts after decoding. Context cancellation alone
// cannot interrupt a socket blocked in Read. net/http resets the deadline
// for the next request. In-process recorders have no socket.
func reviewBodyDeadline(c *gin.Context) error {
	if c.Request.Body == nil || c.Request.Body == http.NoBody {
		return nil
	}
	deadline := time.Now().Add(review.Timeout)
	if bound, ok := c.Request.Context().Deadline(); ok && bound.Before(deadline) {
		deadline = bound
	}
	err := http.NewResponseController(c.Writer).SetReadDeadline(deadline)
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		return review.ErrUnavailable
	}
	return nil
}

func readProductReviewGETBody(c *gin.Context) error {
	body, err := io.ReadAll(io.LimitReader(c.Request.Body, 1))
	var transport net.Error
	if c.Request.Context().Err() != nil || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) || errors.As(err, &transport) && transport.Timeout() {
		return context.DeadlineExceeded
	}
	if err != nil {
		return review.ErrUnavailable
	}
	if len(body) != 0 {
		return review.ErrInvalid
	}
	return nil
}

func listProductReviews(c *gin.Context, service *review.Service) {
	if err := readProductReviewGETBody(c); err != nil {
		writeProductReviewError(c, err)
		return
	}
	rawQuery := c.Request.URL.RawQuery
	if len(rawQuery) > maxProductReviewQueryBytes {
		writeProductReviewError(c, review.ErrInvalid)
		return
	}
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		writeProductReviewError(c, review.ErrInvalid)
		return
	}
	request, err := parseProductReviewCollectionQuery(query)
	if err != nil {
		writeProductReviewError(c, err)
		return
	}
	page, err := service.List(c.Request.Context(), request)
	if err != nil {
		writeProductReviewError(c, err)
		return
	}
	wire, err := marshalProductReviewPage(page)
	if c.Request.Context().Err() != nil {
		writeProductReviewError(c, c.Request.Context().Err())
		return
	}
	if err != nil || len(wire) > maxProductReviewResponseBytes {
		writeProductReviewError(c, review.ErrUnavailable)
		return
	}
	setProductReviewHeaders(c)
	c.Data(http.StatusOK, "application/json; charset=utf-8", wire)
}

func productReviewRequest(c *gin.Context, s *review.Service, kind string) {
	ctx := c.Request.Context()
	if c.Request.URL.RawQuery != "" {
		reviewResponse(c, review.View{}, review.ErrInvalid)
		return
	}
	var v review.View
	var err error
	if kind == "get" {
		if err = readProductReviewGETBody(c); err != nil {
			reviewResponse(c, v, err)
			return
		}
		v, err = s.Get(ctx, c.Param("proposal_id"))
		reviewResponse(c, v, err)
		return
	}
	var decision review.DecisionInput
	var apply review.ApplyInput
	var input any
	switch kind {
	case "decision", "decision-receipt":
		input = &decision
	case "apply", "apply-receipt":
		input = &apply
	default:
		reviewResponse(c, v, review.ErrInvalid)
		return
	}
	if _, err = decodeProductReviewBody(c, input, 32<<10); err != nil {
		reviewResponse(c, v, err)
		return
	}
	keys := c.Request.Header.Values("Idempotency-Key")
	if len(keys) != 1 {
		reviewResponse(c, v, review.ErrInvalid)
		return
	}
	if kind == "decision-receipt" || kind == "apply-receipt" {
		id := c.Param("proposal_id")
		var found bool
		if kind == "decision-receipt" {
			found, err = s.ReadDecisionReceipt(ctx, keys[0], id, decision)
		} else {
			found, err = s.ReadApplyReceipt(ctx, keys[0], id, apply)
		}
		if err != nil {
			writeProductReviewError(c, err)
			return
		}
		setProductReviewHeaders(c)
		c.JSON(http.StatusOK, gin.H{"proposal_id": id, "found": found})
		return
	}
	switch kind {
	case "decision":
		v, err = s.Decide(ctx, keys[0], c.Param("proposal_id"), decision)
	case "apply":
		v, err = s.Apply(ctx, keys[0], c.Param("proposal_id"), apply)
	}
	reviewResponse(c, v, err)
}

func decodeProductReviewBody(c *gin.Context, input any, limit int64) ([]byte, error) {
	if c.Request.Body == nil {
		return nil, review.ErrInvalid
	}
	body := http.MaxBytesReader(c.Writer, c.Request.Body, limit)
	defer body.Close()
	raw, err := io.ReadAll(body)
	var ne net.Error
	if c.Request.Context().Err() != nil || errors.As(err, &ne) && ne.Timeout() {
		return nil, context.DeadlineExceeded
	}
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return nil, review.ErrTooLarge
	}
	if err != nil || !validReviewJSONUnicode(raw) {
		return nil, review.ErrInvalid
	}
	if violations, err := sigjson.UnmarshalStrict(raw, input); err != nil || len(violations) > 0 {
		return nil, review.ErrInvalid
	}
	return raw, nil
}

// encoding/json replaces malformed string encodings. Reject those encodings
// before the established strict decoder, so an edit never silently changes text.
func validReviewJSONUnicode(raw []byte) bool {
	if !utf8.Valid(raw) {
		return false
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] != '\\' {
			continue
		}
		i++
		if i >= len(raw) {
			return false
		}
		if raw[i] != 'u' {
			continue
		}
		if i+4 >= len(raw) {
			return false
		}
		code, e := strconv.ParseUint(string(raw[i+1:i+5]), 16, 16)
		if e != nil {
			return false
		}
		i += 4
		if code >= 0xDC00 && code <= 0xDFFF {
			return false
		}
		if code >= 0xD800 && code <= 0xDBFF {
			if i+6 >= len(raw) || raw[i+1] != '\\' || raw[i+2] != 'u' {
				return false
			}
			low, e := strconv.ParseUint(string(raw[i+3:i+7]), 16, 16)
			if e != nil || low < 0xDC00 || low > 0xDFFF {
				return false
			}
			i += 6
		}
	}
	return true
}
func reviewResponse(c *gin.Context, v review.View, err error) {
	if err == nil {
		var projection *productKnowledgeDTO
		if projector, ok := c.Get(productReviewContextProjectorKey); ok {
			projection = projector.(productReviewContextProjector)(c.Request.Context(), v.ContextProvenance)
		}
		var mode *productReviewModeDTO
		if projector, ok := c.Get(productReviewModeProjectorKey); ok {
			mode = projector.(productReviewModeProjector)(c.Request.Context(), v.Execution)
		}
		wire, marshalErr := marshalProductReviewProjection(v, projection, mode)
		if marshalErr != nil || len(wire) > maxProductReviewResponseBytes {
			writeProductReviewError(c, review.ErrUnavailable)
			return
		}
		setProductReviewHeaders(c)
		c.Data(http.StatusOK, "application/json; charset=utf-8", wire)
		return
	}
	writeProductReviewError(c, err)
}

func setProductReviewHeaders(c *gin.Context) {
	c.Header("Cache-Control", "no-store")
	c.Header("X-Content-Type-Options", "nosniff")
}

func writeProductReviewError(c *gin.Context, err error) {
	status, code := 503, "unavailable"
	switch {
	case errors.Is(err, review.ErrInvalid):
		status, code = 400, "invalid_request"
	case errors.Is(err, review.ErrForbidden):
		status, code = 403, "permission_denied"
	case errors.Is(err, review.ErrNotFound), errors.Is(err, catalog.ErrSnapshotNotReady):
		status, code = 404, "not_found"
	case errors.Is(err, catalog.ErrStaleSnapshot):
		status, code = 409, "stale_product_version"
	case errors.Is(err, review.ErrConflict), errors.Is(err, catalog.ErrPublicationConflict):
		status, code = 409, "operation_conflict"
	case errors.Is(err, review.ErrTooLarge):
		status, code = 413, "input_too_large"
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		status, code = 504, "deadline_exceeded"
	}
	setProductReviewHeaders(c)
	c.JSON(status, gin.H{"error": code})
}
