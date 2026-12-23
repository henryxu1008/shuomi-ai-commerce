package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agent"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/agentconfig"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/authz"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/commercetool"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/httproute"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/collection"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/review"
	"github.com/henryxu1008/shuomi-ai-commerce/internal/product/selection"
)

type listingAdviceDTO struct {
	RunID      string `json:"runId"`
	ContextID  string `json:"contextId"`
	RequestKey string `json:"requestKey"`
	Revision   string `json:"revision"`
	selection.ListingAdvice
}

// This projection is intentionally independent of execution (including the
// native readRun endpoint's expired-run finalization and usage projection).
func (a *productSelectionApplication) listingAdvice(ctx context.Context, contextID, key string) (listingAdviceDTO, error) {
	run, frozen, err := loadAuthorizedDecisionRun(ctx, contextID, key, agent.SelectionContextKind,
		commercetool.AgentRef{ID: agentconfig.SelectionAgentID, Version: agentconfig.SelectionAgentVersion},
		a.currentIdentity, a.store, a.configuration, a.inspector.AuthorizeHistory)
	if err != nil {
		if errors.Is(err, agent.ErrConflict) || errors.Is(err, agentconfig.ErrConflict) {
			return listingAdviceDTO{}, agentconfig.ErrNotFound
		}
		return listingAdviceDTO{}, err
	}
	s := run.State
	if !s.Request.WorkbenchContextRef.Absent() || s.Scope != frozen.Scope {
		return listingAdviceDTO{}, agentconfig.ErrNotFound
	}
	advice, err := a.inspector.ProjectListingAdvice(ctx, s, collection.Scope{
		OrganizationID: frozen.Scope.OrganizationID, ActorID: frozen.Scope.ActorID, MemberID: frozen.MemberID,
	}, a.catalog)
	if err != nil {
		return listingAdviceDTO{}, err
	}
	return listingAdviceDTO{RunID: s.RunID, ContextID: contextID, RequestKey: key,
		Revision: strconv.FormatUint(s.Revision, 10), ListingAdvice: advice}, nil
}

func selectionListingAdviceRoute(app selectionHTTPService, bind func(context.Context, string, string) (context.Context, error)) httproute.Descriptor {
	return httproute.Descriptor{Method: http.MethodGet, Path: productSelectionBase + "/contexts/:context_id/runs/:request_key/listing-advice",
		Module: "product-selection-agent", Permission: authz.PermissionLocalAgentWrite, AuthPolicy: httproute.AuthPolicyVerifiedIdentity,
		OrganizationAccessPolicy: httproute.OrganizationAccessPolicyLiveWrite, RequestTimeout: 2 * time.Minute,
		Handler: httproute.WithRequestBodyReadTimeout(3*time.Second, func(c *gin.Context) {
			c.Header("Cache-Control", "no-store")
			contextID, key := c.Param("context_id"), c.Param("request_key")
			reject := func(err error) {
				// A read timeout has no unknown write or charge to reconcile.
				if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					err = agent.ErrUnavailable
				}
				writeSelectionError(c, err, "", "", false)
			}
			if !agentconfig.UUID(contextID) || !agentconfig.UUID(key) || c.Request.URL.RawQuery != "" {
				reject(agent.ErrInvalid)
				return
			}
			if err := readProductReviewGETBody(c); err != nil {
				if errors.Is(err, review.ErrInvalid) {
					err = agent.ErrInvalid
				}
				reject(err)
				return
			}
			if app == nil || bind == nil {
				reject(agent.ErrUnavailable)
				return
			}
			ctx, err := bind(c.Request.Context(), c.GetHeader("Authorization"), "listing-advice")
			if err != nil {
				reject(err)
				return
			}
			advice, err := app.listingAdvice(ctx, contextID, key)
			if err != nil {
				reject(err)
				return
			}
			c.JSON(http.StatusOK, advice)
		})}
}
