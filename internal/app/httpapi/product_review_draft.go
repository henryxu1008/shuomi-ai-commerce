package httpapi

import (
	"encoding/json"
	"mime"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authidentity"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
)

func productReviewDraft(c *gin.Context, service *review.Service) {
	setProductReviewHeaders(c)
	req := c.Request
	id, ok := authidentity.AuthenticatedIdentityFromContext(req.Context())
	if !ok || id.TenantID != id.EffectiveOrganizationID {
		writeProductReviewError(c, review.ErrForbidden)
		return
	}
	// These headers only constrain the current live grant. Never accept a
	// stale tab's edits into another user, organization or membership.
	matches := func(header, current string) bool {
		values := req.Header.Values(header)
		return len(values) == 1 && authidentity.IsBoundedIdentifier(current) && values[0] == current
	}
	if !matches("X-Expected-Organization-ID", id.EffectiveOrganizationID) {
		writeWorkbenchProtocolError(c, http.StatusConflict, "ORGANIZATION_CONTEXT_CHANGED", "Organization context changed")
		return
	}
	if !matches("X-Expected-User-ID", id.UserID) || !matches("X-Expected-Member-ID", id.EffectiveMemberID) {
		writeWorkbenchProtocolError(c, http.StatusConflict, "IDENTITY_CONTEXT_CHANGED", "Review identity changed")
		return
	}
	media, params, err := mime.ParseMediaType(req.Header.Get("Content-Type"))
	if err != nil || media != "application/json" || len(req.Header.Values("Content-Type")) != 1 ||
		(len(params) != 0 && (len(params) != 1 || !strings.EqualFold(params["charset"], "utf-8"))) ||
		req.URL.RawQuery != "" || req.URL.ForceQuery || len(req.Header.Values("Content-Encoding")) != 0 || len(req.Header.Values("Idempotency-Key")) != 0 {
		writeProductReviewError(c, review.ErrInvalid)
		return
	}
	var in review.DraftInput
	raw, err := decodeProductReviewBody(c, &in, review.MaxDraftBytes)
	if err != nil {
		writeProductReviewError(c, err)
		return
	}
	if !validDraftFieldPresence(raw, in.Action) {
		writeProductReviewError(c, review.ErrInvalid)
		return
	}
	view, err := service.Draft(req.Context(), c.Param("proposal_id"), id.EffectiveMemberID, in)
	if err != nil {
		writeProductReviewError(c, err)
		return
	}
	wire, err := json.Marshal(view)
	if err != nil || len(wire) > review.MaxDraftBytes {
		writeProductReviewError(c, review.ErrUnavailable)
		return
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", wire)
}

// Strict decoding rejects unknown and duplicate fields but maps JSON null
// to Go zero values. In particular, null must never erase a user's text.
func validDraftFieldPresence(raw []byte, action string) bool {
	var fields map[string]any
	if json.Unmarshal(raw, &fields) != nil || fields == nil {
		return false
	}
	for key, value := range fields {
		if value == nil {
			return false
		}
		switch key {
		case "scope":
			if action != "save" || value == "" {
				return false
			}
		case "values":
			values, ok := value.(map[string]any)
			if !ok || action != "save" {
				return false
			}
			for _, text := range values {
				if text == nil {
					return false
				}
			}
		case "draft_version", "mutation_id":
			if action == "read" {
				return false
			}
		}
	}
	return true
}
